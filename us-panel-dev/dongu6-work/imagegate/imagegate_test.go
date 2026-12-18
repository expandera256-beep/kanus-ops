package imagegate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---- test doubles (fixtures; NOT a tariff) ----

type fixtureRates map[string]int // test-only numbers to exercise mechanics

func (f fixtureRates) Rate(model, size string) (int, bool) { v, ok := f[model+"/"+size]; return v, ok }

type acct struct {
	kind            string
	valid           bool
	credits, reserv int
}
type resv struct {
	key     string
	amount  int
	settled bool
	commit  int
}
type fakeLedger struct {
	mu       sync.Mutex
	accts    map[string]*acct
	res      map[string]*resv
	reserves atomic.Int32
	settles  atomic.Int32
	n        int
}

func newLedger() *fakeLedger {
	return &fakeLedger{accts: map[string]*acct{
		"sub-key":   {kind: "sub", valid: true, credits: 100},
		"sub-key-2": {kind: "sub", valid: true, credits: 100},
		"poor-key":  {kind: "sub", valid: true, credits: 2},
		"use-key":   {kind: "use", valid: true, credits: 3600},
		"dead-key":  {kind: "sub", valid: false, credits: 100},
	}, res: map[string]*resv{}}
}
func (l *fakeLedger) Lookup(key string, _ time.Time) (LicenseInfo, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.accts[key]
	if !ok {
		return LicenseInfo{}, false
	}
	return LicenseInfo{Valid: a.valid, Kind: a.kind, Available: a.credits - a.reserv}, true
}
func (l *fakeLedger) Reserve(key string, amount int, ttl time.Duration, _ time.Time) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reserves.Add(1)
	a := l.accts[key]
	if a.credits-a.reserv < amount {
		return "", ErrNoCredit
	}
	a.reserv += amount
	l.n++
	id := fmt.Sprintf("r%d", l.n)
	l.res[id] = &resv{key: key, amount: amount}
	return id, nil
}
func (l *fakeLedger) SettleAmount(key, id string, amount int, _ time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.settles.Add(1)
	r, ok := l.res[id]
	if !ok || r.key != key || amount < 0 || amount > r.amount {
		return ErrInvalid
	}
	if r.settled {
		if r.commit == amount {
			return nil
		}
		return ErrInvalid
	}
	a := l.accts[key]
	a.reserv -= r.amount
	a.credits -= amount
	r.settled, r.commit = true, amount
	return nil
}
func (l *fakeLedger) balance(key string) (int, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.accts[key].credits, l.accts[key].reserv
}

type openAdmission struct{}

func (openAdmission) Admit(string) Decision { return Decision{Accept: true} }

type fakeEngine struct {
	mu       sync.Mutex
	produced int
	err      error
	calls    []string
}

func (e *fakeEngine) Generate(_ context.Context, j Job) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, j.Model)
	if e.produced < 0 {
		return j.N, nil
	}
	return e.produced, e.err
}

const okBody = `{"model":"klein","prompt":"İstanbul'da yağmurlu bir akşam","size":"1344x768","n":2}`
const idem = "test-idem-key-0000000001"

func req(method, path, body, key, idk string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	if idk != "" {
		r.Header.Set("Idempotency-Key", idk)
	}
	return r
}

func do(g http.Handler, r *http.Request) (*httptest.ResponseRecorder, map[string]any) {
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return w, m
}

func errCode(m map[string]any) (string, any) {
	e, _ := m["error"].(map[string]any)
	if e == nil {
		return "", nil
	}
	c, _ := e["code"].(string)
	return c, e["reason"]
}

func readyGate(l *fakeLedger, e *fakeEngine) *Gate {
	return &Gate{Ledger: l, Rates: fixtureRates{"klein/1344x768": 3, "klein/1024x1024": 2, "schnell/1024x1024": 1}, Admission: openAdmission{}, Engine: e}
}

// ---- tests ----

func TestTariffPendingFailsClosedNoReservationNoEngine(t *testing.T) {
	l, e := newLedger(), &fakeEngine{produced: -1}
	g := &Gate{Ledger: l, Rates: PendingRates{}, Admission: openAdmission{}, Engine: e}
	w, m := do(g, req("POST", "/v1/image", okBody, "sub-key", idem))
	code, reason := errCode(m)
	if w.Code != 503 || code != "not_ready" || reason != "tariff_pending" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if l.reserves.Load() != 0 || len(e.calls) != 0 {
		t.Fatal("tariff pending must not reserve or start the engine")
	}
	if c, r := l.balance("sub-key"); c != 100 || r != 0 {
		t.Fatal(c, r)
	}
}

func TestNilRatesAlsoFailClosed(t *testing.T) {
	l := newLedger()
	g := &Gate{Ledger: l, Rates: PendingRates{}}
	if w, _ := do(g, req("POST", "/v1/image", okBody, "sub-key", idem)); w.Code != 503 {
		t.Fatal(w.Code)
	}
}

func TestUsePlanTemporary403(t *testing.T) {
	l, e := newLedger(), &fakeEngine{produced: -1}
	g := readyGate(l, e)
	w, m := do(g, req("POST", "/v1/image", okBody, "use-key", idem))
	if code, _ := errCode(m); w.Code != 403 || code != "plan_kind_not_supported" || l.reserves.Load() != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestAuthAndEntitlement(t *testing.T) {
	l := newLedger()
	g := readyGate(l, &fakeEngine{produced: -1})
	for _, c := range []struct {
		key  string
		want int
	}{{"", 401}, {"unknown-key", 401}, {"dead-key", 403}} {
		if w, _ := do(g, req("POST", "/v1/image", okBody, c.key, idem)); w.Code != c.want {
			t.Fatalf("%q: %d", c.key, w.Code)
		}
	}
	if l.reserves.Load() != 0 {
		t.Fatal("reserved on auth failure")
	}
}

func TestStrictValidation(t *testing.T) {
	l := newLedger()
	g := readyGate(l, &fakeEngine{produced: -1})
	big := `{"prompt":"` + strings.Repeat("a", MaxBody) + `"}`
	cases := []struct {
		name, body, code string
		status           int
	}{
		{"dup key", `{"prompt":"a","prompt":"b"}`, "invalid_json", 400},
		{"trailing", `{"prompt":"a"} {}`, "invalid_json", 400},
		{"not object", `["a"]`, "invalid_json", 400},
		{"unknown", `{"prompt":"a","style":"x"}`, "unknown_field", 400},
		{"fallback", `{"prompt":"a","allow_fallback":true}`, "unsupported_parameter", 400},
		{"fallback2", `{"prompt":"a","fallback":"schnell"}`, "unsupported_parameter", 400},
		{"width", `{"prompt":"a","width":512}`, "unsupported_parameter", 400},
		{"amount", `{"prompt":"a","amount":1}`, "unsupported_parameter", 400},
		{"body idem", `{"prompt":"a","idempotency_key":"xxxxxxxxxxxxxxxxxx"}`, "unsupported_parameter", 400},
		{"hf model", `{"prompt":"a","model":"black-forest-labs/FLUX.2-klein-4B"}`, "invalid_model", 400},
		{"null model", `{"prompt":"a","model":null}`, "invalid_model", 400},
		{"case model", `{"prompt":"a","model":"Klein"}`, "invalid_model", 400},
		{"size X", `{"prompt":"a","size":"1024X1024"}`, "invalid_size", 400},
		{"size unicode", `{"prompt":"a","size":"1024×1024"}`, "invalid_size", 400},
		{"n0", `{"prompt":"a","n":0}`, "invalid_n", 400},
		{"n5", `{"prompt":"a","n":5}`, "invalid_n", 400},
		{"n frac", `{"prompt":"a","n":1.5}`, "invalid_n", 400},
		{"n string", `{"prompt":"a","n":"2"}`, "invalid_n", 400},
		{"empty prompt", `{"prompt":"   "}`, "invalid_prompt", 400},
		{"ctrl prompt", "{\"prompt\":\"a\\u0007b\"}", "invalid_prompt", 400},
		{"long prompt", `{"prompt":"` + strings.Repeat("ş", maxPrompt+1) + `"}`, "prompt_too_long", 413},
		{"body too large", big, "body_too_large", 413},
	}
	for _, c := range cases {
		w, m := do(g, req("POST", "/v1/image", c.body, "sub-key", idem))
		if code, _ := errCode(m); w.Code != c.status || code != c.code {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body.String())
		}
	}
	// headers
	r := req("POST", "/v1/image", okBody, "sub-key", idem)
	r.Header.Set("Content-Type", "text/plain")
	if w, _ := do(g, r); w.Code != 415 {
		t.Error("content-type", w.Code)
	}
	if w, m := do(g, req("POST", "/v1/image", okBody, "sub-key", "")); w.Code != 400 || func() bool { c, _ := errCode(m); return c != "missing_idempotency_key" }() {
		t.Error("missing idem", w.Code)
	}
	if w, _ := do(g, req("POST", "/v1/image", okBody, "sub-key", "short")); w.Code != 400 {
		t.Error("bad idem", w.Code)
	}
	w, _ := do(g, req("GET", "/v1/image", "", "sub-key", idem))
	if w.Code != 405 || w.Header().Get("Allow") != "POST" {
		t.Error("method", w.Code)
	}
	if l.reserves.Load() != 0 {
		t.Fatal("reserved on invalid request")
	}
}

func TestAsyncAcceptPollAndCommit(t *testing.T) {
	l, e := newLedger(), &fakeEngine{produced: -1}
	g := readyGate(l, e)
	w, m := do(g, req("POST", "/v1/image", okBody, "sub-key", idem))
	if w.Code != 202 || !strings.HasPrefix(w.Header().Get("Location"), "/v1/image/jobs/img_") || w.Header().Get("X-US-Metered") != "1" {
		t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body.String())
	}
	id := m["job"].(map[string]any)["id"].(string)
	g.Wait()
	w, m = do(g, req("GET", "/v1/image/jobs/"+id, "", "sub-key", ""))
	job := m["job"].(map[string]any)
	cr := m["credits"].(map[string]any)
	if w.Code != 200 || job["status"] != "succeeded" || cr["committed"].(float64) != 6 || cr["released"].(float64) != 0 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if fb := job["fallback"].(map[string]any); fb["used"] != false {
		t.Fatal("fallback used")
	}
	if c, r := l.balance("sub-key"); c != 94 || r != 0 {
		t.Fatal(c, r)
	}
}

func TestFailedGenerationRefundsIdempotently(t *testing.T) {
	l, e := newLedger(), &fakeEngine{produced: 0, err: errors.New("CUDA out of memory")}
	g := readyGate(l, e)
	w, m := do(g, req("POST", "/v1/image", okBody, "sub-key", idem))
	if w.Code != 202 {
		t.Fatal(w.Code)
	}
	id := m["job"].(map[string]any)["id"].(string)
	g.Wait()
	if c, r := l.balance("sub-key"); c != 100 || r != 0 {
		t.Fatalf("hold not released: credits=%d reserved=%d", c, r)
	}
	_, m = do(g, req("GET", "/v1/image/jobs/"+id, "", "sub-key", ""))
	job := m["job"].(map[string]any)
	if job["status"] != "failed" || job["partial_reason"] != "engine_oom" {
		t.Fatal(m)
	}
	// replay: same job, no new reservation, no new engine call, no double settle
	for i := 0; i < 3; i++ {
		w, m2 := do(g, req("POST", "/v1/image", okBody, "sub-key", idem))
		if w.Code != 202 || m2["job"].(map[string]any)["id"] != id {
			t.Fatal("replay", w.Code)
		}
	}
	g.Wait()
	if l.reserves.Load() != 1 || l.settles.Load() != 1 || len(e.calls) != 1 {
		t.Fatalf("reserves=%d settles=%d calls=%d", l.reserves.Load(), l.settles.Load(), len(e.calls))
	}
	// the ledger itself is idempotent for an identical repeat
	if err := l.SettleAmount("sub-key", "r1", 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := l.SettleAmount("sub-key", "r1", 3, time.Now()); err == nil {
		t.Fatal("conflicting repeat accepted")
	}
}

func TestPartialCommitsOnlyProduced(t *testing.T) {
	l, e := newLedger(), &fakeEngine{produced: 1, err: context.DeadlineExceeded}
	g := readyGate(l, e)
	body := `{"prompt":"kedi","size":"1344x768","n":3}`
	w, m := do(g, req("POST", "/v1/image", body, "sub-key", idem))
	if w.Code != 202 {
		t.Fatal(w.Code)
	}
	id := m["job"].(map[string]any)["id"].(string)
	g.Wait()
	_, m = do(g, req("GET", "/v1/image/jobs/"+id, "", "sub-key", ""))
	cr := m["credits"].(map[string]any)
	if m["job"].(map[string]any)["status"] != "partial" || m["job"].(map[string]any)["partial_reason"] != "deadline" || cr["committed"].(float64) != 3 || cr["released"].(float64) != 6 {
		t.Fatal(m)
	}
	if c, r := l.balance("sub-key"); c != 97 || r != 0 {
		t.Fatal(c, r)
	}
}

func TestIdempotencyKeyReuseConflict(t *testing.T) {
	l := newLedger()
	g := readyGate(l, &fakeEngine{produced: -1})
	do(g, req("POST", "/v1/image", okBody, "sub-key", idem))
	w, m := do(g, req("POST", "/v1/image", `{"prompt":"başka"}`, "sub-key", idem))
	if code, _ := errCode(m); w.Code != 409 || code != "idempotency_key_reused" {
		t.Fatal(w.Code)
	}
	// same key under another license is independent
	if w, _ := do(g, req("POST", "/v1/image", `{"prompt":"başka"}`, "sub-key-2", idem)); w.Code != 202 {
		t.Fatal(w.Code)
	}
	g.Wait()
}

func TestSchnellBlockedAndNoFallback(t *testing.T) {
	l, e := newLedger(), &fakeEngine{produced: 0, err: errors.New("engine crashed")}
	g := readyGate(l, e)
	w, m := do(g, req("POST", "/v1/image", `{"model":"schnell","prompt":"a"}`, "sub-key", idem))
	if code, reason := errCode(m); w.Code != 503 || code != "not_ready" || reason != "model_not_staged" {
		t.Fatal(w.Code, w.Body.String())
	}
	if l.reserves.Load() != 0 {
		t.Fatal("reserved for unstaged model")
	}
	// klein failure must not silently retry on schnell
	do(g, req("POST", "/v1/image", `{"prompt":"a"}`, "sub-key", "test-idem-key-0000000002"))
	g.Wait()
	if len(e.calls) != 1 || e.calls[0] != "klein" {
		t.Fatalf("engine calls %v", e.calls)
	}
}

func TestDefaultAdmissionIsClosed(t *testing.T) {
	l, e := newLedger(), &fakeEngine{produced: -1}
	g := &Gate{Ledger: l, Rates: fixtureRates{"klein/1344x768": 3}, Engine: e}
	w, m := do(g, req("POST", "/v1/image", okBody, "sub-key", idem))
	if _, reason := errCode(m); w.Code != 503 || reason != "engine_unavailable" || l.reserves.Load() != 0 || len(e.calls) != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestInsufficientCreditDoesNotShrinkN(t *testing.T) {
	l := newLedger()
	g := readyGate(l, &fakeEngine{produced: -1})
	w, m := do(g, req("POST", "/v1/image", okBody, "poor-key", idem))
	if code, _ := errCode(m); w.Code != 402 || code != "insufficient_credit" || l.reserves.Load() != 0 {
		t.Fatal(w.Code)
	}
}

func TestPollIsOwnerScoped(t *testing.T) {
	l := newLedger()
	g := readyGate(l, &fakeEngine{produced: -1})
	_, m := do(g, req("POST", "/v1/image", okBody, "sub-key", idem))
	id := m["job"].(map[string]any)["id"].(string)
	g.Wait()
	if w, _ := do(g, req("GET", "/v1/image/jobs/"+id, "", "sub-key-2", "")); w.Code != 404 {
		t.Fatal("foreign job visible", w.Code)
	}
	if w, _ := do(g, req("GET", "/v1/image/jobs/"+id, "", "", "")); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w, _ := do(g, req("POST", "/v1/image/jobs/"+id, "", "sub-key", "")); w.Code != 405 {
		t.Fatal(w.Code)
	}
}

func TestConcurrentSameKeySingleReservation(t *testing.T) {
	l, e := newLedger(), &fakeEngine{produced: -1}
	g := readyGate(l, e)
	var wg sync.WaitGroup
	ids := make(chan string, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w, m := do(g, req("POST", "/v1/image", okBody, "sub-key", idem))
			if w.Code == 202 {
				ids <- m["job"].(map[string]any)["id"].(string)
			}
		}()
	}
	wg.Wait()
	close(ids)
	g.Wait()
	seen := map[string]bool{}
	n := 0
	for id := range ids {
		seen[id] = true
		n++
	}
	if n != 32 || len(seen) != 1 || l.reserves.Load() != 1 || len(e.calls) != 1 {
		t.Fatalf("n=%d jobs=%d reserves=%d calls=%d", n, len(seen), l.reserves.Load(), len(e.calls))
	}
}
