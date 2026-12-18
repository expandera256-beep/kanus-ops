// RECONSTRUCTED — NOT ORIGINAL (Demir t123u onaylı Döngü 4B, 2026-12-18)

package imagegate

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kiyas/licensesrv"
)

func mintPlanIntoStore(t *testing.T, st *licensesrv.Store, storePath string, orderID int64, productID int64, plan licensesrv.Plan, now time.Time) string {
	t.Helper()
	h := &licensesrv.Handler{
		Store: st,
		Cfg: licensesrv.Config{
			WebhookSecret: "test-whsec",
			LicenseSecret: "test-licsec",
			Plans:         map[int64]licensesrv.Plan{productID: plan},
			Now:           func() time.Time { return now },
		},
	}
	body := fmt.Sprintf("{\"id\":%d,\"email\":\"buyer%d@example.test\",\"financial_status\":\"paid\",\"line_items\":[{\"id\":1,\"product_id\":%d,\"quantity\":1}]}", orderID, orderID, productID)
	mac := hmac.New(sha256.New, []byte("test-whsec"))
	mac.Write([]byte(body))
	r := httptest.NewRequest(http.MethodPost, "/webhooks/shopify/orders-paid", strings.NewReader(body))
	r.Header.Set("X-Shopify-Topic", "orders/paid")
	r.Header.Set("X-Shopify-Webhook-Id", fmt.Sprintf("wh-opta-%d", orderID))
	r.Header.Set("X-Shopify-Hmac-Sha256", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("mint webhook %d: %d %s", orderID, w.Code, w.Body.String())
	}
	raw, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	var dump struct {
		Orders map[string][]string `json:"orders"`
	}
	if err := json.Unmarshal(raw, &dump); err != nil {
		t.Fatal(err)
	}
	keys := dump.Orders[fmt.Sprintf("%d", orderID)]
	if len(keys) != 1 {
		t.Fatalf("expected 1 key for order %d, got %v", orderID, keys)
	}
	return keys[0]
}

func TestOptionA1CreditRatesMatrix(t *testing.T) {
	r := OptionA1CreditRates{}
	for _, m := range []string{"flux.2-klein-4b", "klein"} {
		for _, s := range []string{"1024x1024", "1344x768", "768x1344"} {
			got, ok := r.Rate(m, s)
			if !ok || got != 1 {
				t.Fatalf("Rate(%q,%q) = (%d,%v), want (1,true)", m, s, got, ok)
			}
		}
	}
	for _, tc := range [][2]string{
		{"schnell", "1024x1024"},
		{"flux.1-schnell", "1024x1024"},
		{"FLUX.2-klein-4B", "1024x1024"},
		{"flux.2-klein-4b", "512x512"},
		{"klein", "2048x2048"},
		{"", "1024x1024"},
	} {
		if got, ok := r.Rate(tc[0], tc[1]); ok || got != 0 {
			t.Fatalf("Rate(%q,%q) = (%d,%v), want (0,false)", tc[0], tc[1], got, ok)
		}
	}
}

func TestRatesFromEnvFailClosedDefault(t *testing.T) {
	for _, mode := range []string{"", "pending", "  ", "option_b", "OPTION_A_1CREDIT"} {
		rt := RatesFromEnv(mode)
		if _, ok := rt.(PendingRates); !ok {
			t.Fatalf("RatesFromEnv(%q) = %T, want PendingRates", mode, rt)
		}
		if c, ok := rt.Rate("flux.2-klein-4b", "1024x1024"); ok || c != 0 {
			t.Fatalf("PendingRates for %q returned (%d,%v)", mode, c, ok)
		}
	}
	rt := RatesFromEnv(TariffModeOptionA1Credit)
	if _, ok := rt.(OptionA1CreditRates); !ok {
		t.Fatalf("RatesFromEnv(%q) = %T, want OptionA1CreditRates", TariffModeOptionA1Credit, rt)
	}
}

type optionAStubEngine struct {
	mu       sync.Mutex
	produced int
	err      error
}

func (e *optionAStubEngine) Generate(_ context.Context, _ Job) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.produced, e.err
}

func TestOptionAEndToEndSubReserveSettleRefundAndRejects(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "store.json")
	st, err := licensesrv.OpenStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)
	subKey := mintPlanIntoStore(t, st, storePath, 101, 41, licensesrv.Plan{Kind: "sub", Credits: 10, Days: 30}, now)
	useKey := mintPlanIntoStore(t, st, storePath, 102, 42, licensesrv.Plan{Kind: "use", Seconds: 36000}, now)

	jobsPath := filepath.Join(dir, "jobs.json")
	js, err := OpenPersistentJobStore(jobsPath)
	if err != nil {
		t.Fatal(err)
	}

	eng := &optionAStubEngine{produced: 2}
	g := &Gate{
		Ledger:    NewLicensesrvLedger(st),
		Rates:     RatesFromEnv(TariffModeOptionA1Credit),
		Admission: openAdmission{},
		Engine:    eng,
		JobStore:  js,
		Now:       func() time.Time { return now },
	}

	body := "{\"model\":\"flux.2-klein-4b\",\"prompt\":\"Boğaz köprüsü gün batımı\",\"size\":\"1344x768\",\"n\":2}"
	req := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+subKey)
	req.Header.Set("Idempotency-Key", "opt-a-klein-ok-0001")
	w := httptest.NewRecorder()
	g.ServeHTTP(w, req)
	g.Wait()
	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d body=%s", w.Code, w.Body.String())
	}
	loc := w.Header().Get("Location")
	if !strings.HasPrefix(loc, "/v1/image/jobs/") {
		t.Fatalf("missing Location header: %q", loc)
	}

	pollReq := httptest.NewRequest(http.MethodGet, loc, nil)
	pollReq.Header.Set("Authorization", "Bearer "+subKey)
	pw := httptest.NewRecorder()
	g.ServeHTTP(pw, pollReq)
	if pw.Code != http.StatusOK {
		t.Fatalf("poll expected 200, got %d body=%s", pw.Code, pw.Body.String())
	}
	var polled map[string]any
	if err := json.Unmarshal(pw.Body.Bytes(), &polled); err != nil {
		t.Fatal(err)
	}
	jobObj, _ := polled["job"].(map[string]any)
	if jobObj["status"] != "succeeded" {
		t.Fatalf("expected succeeded, got %v (full=%s)", jobObj["status"], pw.Body.String())
	}
	ent, ok := st.LookupEntitlement(subKey, now)
	if !ok || ent.Available != 8 {
		t.Fatalf("expected 8 credits left after 2 images, got %+v ok=%v", ent, ok)
	}

	eng.mu.Lock()
	eng.produced = 0
	eng.err = errors.New("cuda oom")
	eng.mu.Unlock()
	reqFail := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader("{\"model\":\"flux.2-klein-4b\",\"prompt\":\"test fail\",\"size\":\"768x1344\",\"n\":1}"))
	reqFail.Header.Set("Content-Type", "application/json")
	reqFail.Header.Set("Authorization", "Bearer "+subKey)
	reqFail.Header.Set("Idempotency-Key", "opt-a-klein-fail-0002")
	wf := httptest.NewRecorder()
	g.ServeHTTP(wf, reqFail)
	g.Wait()
	if wf.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for async failed job, got %d", wf.Code)
	}
	ent, _ = st.LookupEntitlement(subKey, now)
	if ent.Available != 8 {
		t.Fatalf("expected full refund (still 8 credits), got %d", ent.Available)
	}

	reqUse := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader(body))
	reqUse.Header.Set("Content-Type", "application/json")
	reqUse.Header.Set("Authorization", "Bearer "+useKey)
	reqUse.Header.Set("Idempotency-Key", "opt-a-use-reject-0003")
	wu := httptest.NewRecorder()
	g.ServeHTTP(wu, reqUse)
	if wu.Code != http.StatusForbidden {
		t.Fatalf("use plan expected 403, got %d", wu.Code)
	}

	for _, tc := range []struct {
		model string
		want  int
	}{
		{"schnell", http.StatusServiceUnavailable},
		{"flux.1-schnell", http.StatusBadRequest},
	} {
		rb := fmt.Sprintf("{\"model\":%q,\"prompt\":\"test\",\"size\":\"1024x1024\",\"n\":1}", tc.model)
		rs := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader(rb))
		rs.Header.Set("Content-Type", "application/json")
		rs.Header.Set("Authorization", "Bearer "+subKey)
		rs.Header.Set("Idempotency-Key", "opt-a-schnell-"+tc.model+"-0004")
		ws := httptest.NewRecorder()
		g.ServeHTTP(ws, rs)
		if ws.Code != tc.want {
			t.Fatalf("model %q expected %d, got %d body=%s", tc.model, tc.want, ws.Code, ws.Body.String())
		}
	}

	rawJobs, err := os.ReadFile(jobsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawJobs), subKey) || strings.Contains(string(rawJobs), "us1.") {
		t.Fatalf("jobs.json leaked raw bearer token")
	}

	eng.mu.Lock()
	eng.produced = 1
	eng.err = nil
	eng.mu.Unlock()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			rc := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader("{\"model\":\"flux.2-klein-4b\",\"prompt\":\"concurrent\",\"size\":\"1024x1024\",\"n\":1}"))
			rc.Header.Set("Content-Type", "application/json")
			rc.Header.Set("Authorization", "Bearer "+subKey)
			rc.Header.Set("Idempotency-Key", fmt.Sprintf("opt-a-race-key-000%d", idx))
			wc := httptest.NewRecorder()
			g.ServeHTTP(wc, rc)
		}(i)
	}
	wg.Wait()
	g.Wait()
	ent, _ = st.LookupEntitlement(subKey, now)
	if ent.Available != 4 {
		t.Fatalf("expected 4 credits left after 4 concurrent 1-credit jobs, got %d", ent.Available)
	}
}
