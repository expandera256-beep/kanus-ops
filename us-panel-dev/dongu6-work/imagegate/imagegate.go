// Package imagegate is a fail-closed /v1/image integration skeleton for
// licensesrv, following US_V1_IMAGE_SOZLESMESI_20261108.md r2 (sha256
// e4ee10ce…65e8ce) and Demir's t78s286 decisions:
//   - numeric credit tariff is PENDING: with the default PendingRates every
//     otherwise-valid request ends in 503 not_ready/tariff_pending, before
//     any reservation, job or GPU/control-plane effect;
//   - "use" (hourly) plans: temporary 403 plan_kind_not_supported;
//   - async 202 Accepted + GET /v1/image/jobs/{id} polling;
//   - failed/partial generation settles only produced×rate, idempotently
//     (the rest of the hold is released = credit refund);
//   - no visible or automatic klein→schnell fallback; schnell is BLOCKED
//     (HF 401) and answers 503 model_not_staged.
//
// NOT DEPLOYED. No GPU is started by this package: Admission/Engine are
// interfaces; the defaults refuse. Döngü 2, 17.12.2026 TSİ.
package imagegate

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	MaxBody        = 32 << 10
	ReservationTTL = 45 * time.Minute
	OutputWindow   = 24 * time.Hour
)

var (
	ErrNoCredit = errors.New("insufficient credit")
	ErrInvalid  = errors.New("invalid")
)

// RateTable maps (model,size) to integer credits per image. ok=false means
// the tariff is not decided: the handler must fail closed.
type RateTable interface {
	Rate(model, size string) (credits int, ok bool)
}

// PendingRates is the production default until Demir sets the tariff.
type PendingRates struct{}

func (PendingRates) Rate(string, string) (int, bool) { return 0, false }

// LicenseInfo is the read-only entitlement view.
type LicenseInfo struct {
	Valid     bool
	Kind      string // "sub" | "use"
	Available int
}

// Ledger is the credit ledger (licensesrv.Store adapter in a later cycle).
type Ledger interface {
	Lookup(key string, now time.Time) (LicenseInfo, bool)
	Reserve(key string, amount int, ttl time.Duration, now time.Time) (string, error)
	// SettleAmount commits amount (0..reserved) and releases the rest.
	// Must be idempotent for an identical repeat.
	SettleAmount(key, reservationID string, amount int, now time.Time) error
}

// Decision of the (read-only) admission snapshot.
type Decision struct {
	Accept bool
	Reason string // when !Accept: boot_pending, daily_runtime, max_uptime, engine_unavailable, ...
}

// Admission must not wake a GPU or refresh idle when merely consulted.
type Admission interface {
	Admit(model string) Decision
}

// ClosedAdmission is the default: no engine is reachable from this skeleton.
type ClosedAdmission struct{}

func (ClosedAdmission) Admit(string) Decision {
	return Decision{Accept: false, Reason: "engine_unavailable"}
}

// Engine runs an accepted job. It returns how many images were produced
// (0..n) and an error describing a failure/partial reason.
type Engine interface {
	Generate(ctx context.Context, job Job) (produced int, err error)
}

type Job struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"` // queued, running, succeeded, partial, failed
	Model     string    `json:"model"`
	Size      string    `json:"size"`
	N         int       `json:"n"`
	Produced  int       `json:"produced"`
	Reason    string    `json:"partial_reason,omitempty"`
	Reserved  int       `json:"-"`
	Committed int       `json:"-"`
	Released  int       `json:"-"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"outputs_expire_at"`
	Fallback  struct {
		Used     bool `json:"used"`
		Attempts int  `json:"attempts"`
	} `json:"fallback"`

	owner, idem, fingerprint, prompt, resv string
	settled                                bool
}

type Gate struct {
	Ledger    Ledger
	Rates     RateTable
	Admission Admission
	Engine    Engine
	JobStore  *PersistentJobStore
	Now       func() time.Time

	mu    sync.Mutex
	jobs  map[string]*Job
	idem  map[string]string // owner+"\x00"+key -> job id
	wg    sync.WaitGroup
	start func(func()) // test hook; default go
}

func (g *Gate) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

var (
	idemRE    = regexp.MustCompile(`^[A-Za-z0-9._:-]{16,128}$`)
	sizes     = map[string]bool{"1024x1024": true, "1344x768": true, "768x1344": true}
	models    = map[string]bool{"klein": true, "flux.2-klein-4b": true, "schnell": true}
	staged    = map[string]bool{"klein": true, "flux.2-klein-4b": true} // schnell: HF 401 BLOCKED
	known     = map[string]bool{"model": true, "prompt": true, "size": true, "n": true}
	forbids   = map[string]bool{"width": true, "height": true, "batch": true, "batch_size": true, "scheduler": true, "steps": true, "guidance": true, "dtype": true, "seed": true, "amount": true, "ttl": true, "idempotency_key": true, "allow_fallback": true, "fallback": true, "negative_prompt": true}
	maxPrompt = 2000
)

type apiErr struct {
	Code, Message, Field, Reason string
	Status                       int
}

func writeErr(w http.ResponseWriter, e apiErr) {
	body := map[string]any{"error": map[string]any{"code": e.Code, "message": e.Message, "field": nullable(e.Field), "reason": nullable(e.Reason), "retry_after": nil}, "credits": map[string]int{"reserved": 0, "committed": 0, "released": 0}}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(body)
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func bad(code, field string) apiErr {
	return apiErr{Code: code, Message: "geçersiz istek", Field: field, Status: 400}
}

type request struct {
	Model, Prompt, Size string
	N                   int
}

// parseStrict: one JSON object, no duplicate/unknown/forbidden keys, no trailing data.
func parseStrict(body []byte) (request, *apiErr) {
	req := request{Model: "klein", Size: "1024x1024", N: 1}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		e := bad("invalid_json", "")
		return req, &e
	}
	seen := map[string]bool{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			e := bad("invalid_json", "")
			return req, &e
		}
		k, _ := kt.(string)
		if seen[k] {
			e := bad("invalid_json", k)
			return req, &e
		}
		seen[k] = true
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			e := bad("invalid_json", k)
			return req, &e
		}
		if forbids[k] {
			e := bad("unsupported_parameter", k)
			return req, &e
		}
		if !known[k] {
			e := bad("unknown_field", k)
			return req, &e
		}
		switch k {
		case "model":
			var s *string
			if json.Unmarshal(raw, &s) != nil || s == nil || !models[*s] {
				e := bad("invalid_model", k)
				return req, &e
			}
			req.Model = *s
		case "prompt":
			var s *string
			if json.Unmarshal(raw, &s) != nil || s == nil {
				e := bad("invalid_prompt", k)
				return req, &e
			}
			req.Prompt = *s
		case "size":
			var s *string
			if json.Unmarshal(raw, &s) != nil || s == nil || !sizes[*s] {
				e := bad("invalid_size", k)
				return req, &e
			}
			req.Size = *s
		case "n":
			var num json.Number
			// json.Number also accepts a quoted "2": require a bare JSON number token.
			if len(raw) == 0 || raw[0] == '"' || json.Unmarshal(raw, &num) != nil || strings.ContainsAny(num.String(), ".eE") {
				e := bad("invalid_n", k)
				return req, &e
			}
			v, err := num.Int64()
			if err != nil || v < 1 || v > 4 {
				e := bad("invalid_n", k)
				return req, &e
			}
			req.N = int(v)
		}
	}
	if _, err := dec.Token(); err != nil { // closing '}'
		e := bad("invalid_json", "")
		return req, &e
	}
	if _, err := dec.Token(); err != io.EOF {
		e := bad("invalid_json", "")
		return req, &e
	}
	p := strings.TrimSpace(req.Prompt)
	if p == "" || !utf8.ValidString(p) || strings.IndexFunc(p, func(r rune) bool { return r < 0x20 && r != '\n' && r != '\t' }) >= 0 {
		e := bad("invalid_prompt", "prompt")
		return req, &e
	}
	if utf8.RuneCountInString(p) > maxPrompt {
		e := apiErr{Code: "prompt_too_long", Message: "istem çok uzun", Field: "prompt", Status: 413}
		return req, &e
	}
	req.Prompt = p
	return req, nil
}

func fingerprint(r request) string {
	b, _ := json.Marshal([]any{r.Model, r.Prompt, r.Size, r.N})
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func newID() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand")
	}
	return "img_" + hex.EncodeToString(b)
}

func bearer(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return "", false
	}
	k := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	return k, k != ""
}

func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/v1/image":
		g.post(w, r)
	case strings.HasPrefix(r.URL.Path, "/v1/image/jobs/"):
		g.poll(w, r, strings.TrimPrefix(r.URL.Path, "/v1/image/jobs/"))
	default:
		http.NotFound(w, r)
	}
}

func (g *Gate) post(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeErr(w, apiErr{Code: "method_not_allowed", Message: "yöntem", Status: 405})
		return
	}
	// 1. transport + strict validation (no ledger, no GPU)
	mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		writeErr(w, apiErr{Code: "unsupported_media_type", Message: "JSON gerekli", Status: 415})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
	if err != nil || len(body) > MaxBody {
		writeErr(w, apiErr{Code: "body_too_large", Message: "gövde çok büyük", Status: 413})
		return
	}
	idem := r.Header.Get("Idempotency-Key")
	if idem == "" {
		writeErr(w, bad("missing_idempotency_key", ""))
		return
	}
	if !idemRE.MatchString(idem) {
		writeErr(w, bad("invalid_idempotency_key", ""))
		return
	}
	req, perr := parseStrict(body)
	if perr != nil {
		writeErr(w, *perr)
		return
	}
	// 2. identity
	key, ok := bearer(r)
	if !ok {
		writeErr(w, apiErr{Code: "license", Message: "lisans", Status: 401})
		return
	}
	if g.Ledger == nil {
		writeErr(w, apiErr{Code: "service_unavailable", Message: "lisans defteri hazır değil", Status: 503})
		return
	}
	now := g.now()
	info, found := g.Ledger.Lookup(key, now)
	if !found {
		writeErr(w, apiErr{Code: "license", Message: "lisans", Status: 401})
		return
	}
	// 3. entitlement gate (before idempotency, readiness and wake)
	if !info.Valid {
		writeErr(w, apiErr{Code: "license_inactive", Message: "lisans aktif değil", Status: 403})
		return
	}
	if info.Kind == "use" {
		writeErr(w, apiErr{Code: "plan_kind_not_supported", Message: "saatlik plan görselle henüz eşlenmedi", Reason: "pending_mapping", Status: 403})
		return
	}
	if info.Kind != "sub" {
		writeErr(w, apiErr{Code: "plan_kind_not_supported", Message: "plan", Status: 403})
		return
	}
	fp := fingerprint(req)
	slot := hashIdemSlot(key + "\x00" + idem)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initJobsLocked()
	// 4. idempotency (replay never reserves, wakes or charges)
	if id, ok := g.idem[slot]; ok {
		j := g.jobs[id]
		if j.fingerprint != fp {
			writeErr(w, apiErr{Code: "idempotency_key_reused", Message: "anahtar farklı istekle kullanıldı", Status: 409})
			return
		}
		g.writeJob(w, j, http.StatusAccepted)
		return
	}
	// tariff: PENDING => fail closed, nothing reserved
	rate, rateOK := 0, false
	if g.Rates != nil {
		rate, rateOK = g.Rates.Rate(req.Model, req.Size)
	}
	if !rateOK || rate <= 0 {
		writeErr(w, apiErr{Code: "not_ready", Message: "görsel kredi tarifesi henüz belirlenmedi", Reason: "tariff_pending", Status: 503})
		return
	}
	amount := rate * req.N
	if info.Available < amount {
		writeErr(w, apiErr{Code: "insufficient_credit", Message: "yetersiz kredi", Status: 402})
		return
	}
	// 5. admission (read-only). No fallback to another model.
	if !staged[req.Model] {
		writeErr(w, apiErr{Code: "not_ready", Message: "model hazır değil", Reason: "model_not_staged", Status: 503})
		return
	}
	adm := Admission(ClosedAdmission{})
	if g.Admission != nil {
		adm = g.Admission
	}
	if d := adm.Admit(req.Model); !d.Accept {
		writeErr(w, apiErr{Code: "not_ready", Message: "görsel motoru hazır değil", Reason: d.Reason, Status: 503})
		return
	}
	if g.Engine == nil {
		writeErr(w, apiErr{Code: "not_ready", Message: "motor yok", Reason: "engine_unavailable", Status: 503})
		return
	}
	// 6. reservation + job acceptance in one critical section
	resv, err := g.Ledger.Reserve(key, amount, ReservationTTL, now)
	if err != nil {
		if errors.Is(err, ErrNoCredit) {
			writeErr(w, apiErr{Code: "insufficient_credit", Message: "yetersiz kredi", Status: 402})
			return
		}
		writeErr(w, apiErr{Code: "not_ready", Message: "rezervasyon yapılamadı", Reason: "reservation_failed", Status: 503})
		return
	}
	j := &Job{ID: newID(), Status: "queued", Model: req.Model, Size: req.Size, N: req.N, Reserved: amount, CreatedAt: now, ExpiresAt: now.Add(OutputWindow), owner: key, idem: idem, fingerprint: fp, prompt: req.Prompt, resv: resv}
	g.jobs[j.ID] = j
	g.idem[slot] = j.ID
	g.persistLocked()
	g.wg.Add(1)
	run := func() { defer g.wg.Done(); g.run(j.ID, rate) }
	if g.start != nil {
		g.start(run)
	} else {
		go run()
	}
	g.writeJob(w, j, http.StatusAccepted)
}

// run executes the job and settles produced×rate; failure releases the hold.
func (g *Gate) run(id string, rate int) {
	g.mu.Lock()
	j := g.jobs[id]
	j.Status = "running"
	g.persistLocked()
	snap := *j
	g.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), ReservationTTL)
	defer cancel()
	produced, err := g.Engine.Generate(ctx, snap)
	if produced < 0 {
		produced = 0
	}
	if produced > snap.N {
		produced = snap.N
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if j.settled {
		return
	}
	amount := produced * rate
	if serr := g.Ledger.SettleAmount(j.owner, j.resv, amount, g.now()); serr != nil {
		// keep the job non-terminal for ops; the ledger TTL expiry releases the hold
		j.Status, j.Reason = "failed", "settlement_failed"
		return
	}
	j.settled, j.Produced, j.Committed, j.Released = true, produced, amount, j.Reserved-amount
	switch {
	case err == nil && produced == snap.N:
		j.Status = "succeeded"
	case produced > 0:
		j.Status, j.Reason = "partial", reasonOf(err)
	default:
		j.Status, j.Reason = "failed", reasonOf(err)
	}
	g.persistLocked()
}

func reasonOf(err error) string {
	switch {
	case err == nil:
		return "engine_error"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case strings.Contains(strings.ToLower(err.Error()), "out of memory"):
		return "engine_oom"
	}
	return "engine_error"
}

func (g *Gate) writeJob(w http.ResponseWriter, j *Job, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-US-Metered", "1")
	if code == http.StatusAccepted {
		w.Header().Set("Location", "/v1/image/jobs/"+j.ID)
	}
	w.WriteHeader(code)
	out := map[string]any{"job": j, "credits": map[string]any{"unit": "credits", "reserved": j.Reserved, "committed": j.Committed, "released": j.Released}}
	_ = json.NewEncoder(w).Encode(out)
}

func (g *Gate) poll(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeErr(w, apiErr{Code: "method_not_allowed", Message: "yöntem", Status: 405})
		return
	}
	key, ok := bearer(r)
	if !ok {
		writeErr(w, apiErr{Code: "license", Message: "lisans", Status: 401})
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initJobsLocked()
	j, ok := g.jobs[id]
	if !ok || (j.owner != key && j.owner != ownerDigest(key)) { // never reveal another license's job
		writeErr(w, apiErr{Code: "not_found", Message: "iş bulunamadı", Status: 404})
		return
	}
	g.writeJob(w, j, http.StatusOK)
}

// Wait blocks until all started jobs finished (tests / graceful stop).
func (g *Gate) Wait() { g.wg.Wait() }
