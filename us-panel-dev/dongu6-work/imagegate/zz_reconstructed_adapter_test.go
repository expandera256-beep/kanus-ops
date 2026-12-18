// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package imagegate

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kiyas/licensesrv"
)

func mintTestLicense(t *testing.T, plan licensesrv.Plan, now time.Time) (*licensesrv.Store, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "licenses.json")
	st, err := licensesrv.OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	h := &licensesrv.Handler{
		Store: st,
		Cfg: licensesrv.Config{
			WebhookSecret: "test-whsec",
			LicenseSecret: "test-licsec",
			Plans:         map[int64]licensesrv.Plan{42: plan},
			Now:           func() time.Time { return now },
		},
	}
	body := `{"id":901,"email":"buyer@example.test","financial_status":"paid","line_items":[{"id":1,"product_id":42,"quantity":1}]}`
	mac := hmac.New(sha256.New, []byte("test-whsec"))
	mac.Write([]byte(body))
	r := httptest.NewRequest("POST", "/webhooks/shopify/orders-paid", strings.NewReader(body))
	r.Header.Set("X-Shopify-Topic", "orders/paid")
	r.Header.Set("X-Shopify-Webhook-Id", "wh-img-mint")
	r.Header.Set("X-Shopify-Hmac-Sha256", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("mint webhook: %d %s", w.Code, w.Body.String())
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var dump struct {
		Orders map[string][]string `json:"orders"`
	}
	if err := json.Unmarshal(raw, &dump); err != nil || len(dump.Orders["901"]) != 1 {
		t.Fatalf("extract key: %v %+v", err, dump.Orders)
	}
	return st, dump.Orders["901"][0]
}

type testFixedRate int

func (r testFixedRate) Rate(string, string) (int, bool) { return int(r), true }

type testAllowAdm struct{}

func (testAllowAdm) Admit(string) Decision { return Decision{Accept: true} }

type testFuncEngine func(context.Context, Job) (int, error)

func (f testFuncEngine) Generate(ctx context.Context, j Job) (int, error) { return f(ctx, j) }

func postImg(g *Gate, key, idem, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/v1/image", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Idempotency-Key", idem)
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	return w
}

func TestLicensesrvLedgerPendingTariffFailClosed(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st, key := mintTestLicense(t, licensesrv.Plan{Kind: "sub", Days: 30, Credits: 100}, now)
	g := &Gate{
		Ledger:    NewLicensesrvLedger(st),
		Rates:     PendingRates{},
		Admission: testAllowAdm{},
		Engine:    testFuncEngine(func(context.Context, Job) (int, error) { return 1, nil }),
		Now:       func() time.Time { return now },
	}
	w := postImg(g, key, "idem-pending-tariff-0001", `{"model":"klein","prompt":"test","size":"1024x1024","n":1}`)
	if w.Code != 503 || !strings.Contains(w.Body.String(), `"tariff_pending"`) {
		t.Fatalf("want 503 tariff_pending, got %d %s", w.Code, w.Body.String())
	}
	cs, _ := st.CreditStatus(key, now)
	if cs.Remaining != 100 || cs.Reserved != 0 {
		t.Fatalf("credits touched on pending tariff: %+v", cs)
	}
}

func TestLicensesrvLedgerUsePlanRejected403(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st, key := mintTestLicense(t, licensesrv.Plan{Kind: "use", Days: 30, Seconds: 3600}, now)
	g := &Gate{
		Ledger:    NewLicensesrvLedger(st),
		Rates:     testFixedRate(10),
		Admission: testAllowAdm{},
		Engine:    testFuncEngine(func(context.Context, Job) (int, error) { return 1, nil }),
		Now:       func() time.Time { return now },
	}
	w := postImg(g, key, "idem-use-plan-reject-001", `{"model":"klein","prompt":"test","size":"1024x1024","n":1}`)
	if w.Code != 403 || !strings.Contains(w.Body.String(), `"plan_kind_not_supported"`) {
		t.Fatalf("want 403 plan_kind_not_supported, got %d %s", w.Code, w.Body.String())
	}
}

func TestLicensesrvLedgerReserveSettlePartialAndIdempotentRefund(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st, key := mintTestLicense(t, licensesrv.Plan{Kind: "sub", Days: 30, Credits: 100}, now)
	led := NewLicensesrvLedger(st)

	g := &Gate{
		Ledger:    led,
		Rates:     testFixedRate(7),
		Admission: testAllowAdm{},
		Engine:    testFuncEngine(func(context.Context, Job) (int, error) { return 2, nil }),
		Now:       func() time.Time { return now },
	}
	w := postImg(g, key, "idem-full-success-000001", `{"model":"klein","prompt":"a","size":"1024x1024","n":2}`)
	if w.Code != 202 || !strings.HasPrefix(w.Header().Get("Location"), "/v1/image/jobs/img_") {
		t.Fatalf("accept: %d %s", w.Code, w.Body.String())
	}
	g.Wait()
	cs, _ := st.CreditStatus(key, now)
	if cs.Remaining != 86 || cs.Reserved != 0 {
		t.Fatalf("after full success: %+v", cs)
	}

	g.Engine = testFuncEngine(func(context.Context, Job) (int, error) { return 1, errors.New("out of memory") })
	w = postImg(g, key, "idem-partial-refund-0002", `{"model":"klein","prompt":"b","size":"1024x1024","n":3}`)
	if w.Code != 202 {
		t.Fatalf("partial accept: %d", w.Code)
	}
	g.Wait()
	cs, _ = st.CreditStatus(key, now)
	if cs.Remaining != 79 || cs.Reserved != 0 {
		t.Fatalf("after partial: %+v", cs)
	}

	g.Engine = testFuncEngine(func(context.Context, Job) (int, error) { return 0, errors.New("boom") })
	w = postImg(g, key, "idem-total-failure-00003", `{"model":"klein","prompt":"c","size":"1024x1024","n":2}`)
	if w.Code != 202 {
		t.Fatalf("fail accept: %d", w.Code)
	}
	g.Wait()
	cs, _ = st.CreditStatus(key, now)
	if cs.Remaining != 79 || cs.Reserved != 0 {
		t.Fatalf("after total failure: %+v", cs)
	}

	resvID, err := led.Reserve(key, 10, time.Minute, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := led.SettleAmount(key, resvID, 0, now); err != nil {
		t.Fatal("first refund", err)
	}
	if err := led.SettleAmount(key, resvID, 0, now); err != nil {
		t.Fatal("idempotent second refund", err)
	}
	cs, _ = st.CreditStatus(key, now)
	if cs.Remaining != 79 || cs.Reserved != 0 {
		t.Fatalf("after idempotent refund: %+v", cs)
	}
}

func TestPersistentJobStoreSurvivesRestart(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st, key := mintTestLicense(t, licensesrv.Plan{Kind: "sub", Days: 30, Credits: 50}, now)
	jobPath := filepath.Join(t.TempDir(), "jobs.json")
	js1, err := OpenPersistentJobStore(jobPath)
	if err != nil {
		t.Fatal(err)
	}
	g1 := &Gate{
		Ledger:    NewLicensesrvLedger(st),
		Rates:     testFixedRate(5),
		Admission: testAllowAdm{},
		Engine:    testFuncEngine(func(context.Context, Job) (int, error) { return 1, nil }),
		JobStore:  js1,
		Now:       func() time.Time { return now },
	}
	body := `{"model":"klein","prompt":"persist me","size":"1024x1024","n":1}`
	w := postImg(g1, key, "idem-persist-restart-001", body)
	if w.Code != 202 {
		t.Fatalf("post: %d %s", w.Code, w.Body.String())
	}
	loc := w.Header().Get("Location")
	g1.Wait()

	js2, err := OpenPersistentJobStore(jobPath)
	if err != nil {
		t.Fatal(err)
	}
	g2 := &Gate{
		Ledger:    NewLicensesrvLedger(st),
		Rates:     testFixedRate(5),
		Admission: testAllowAdm{},
		Engine:    testFuncEngine(func(context.Context, Job) (int, error) { t.Error("engine must not rerun on replay"); return 0, nil }),
		JobStore:  js2,
		Now:       func() time.Time { return now },
	}

	r := httptest.NewRequest("GET", loc, nil)
	r.Header.Set("Authorization", "Bearer "+key)
	pw := httptest.NewRecorder()
	g2.ServeHTTP(pw, r)
	if pw.Code != 200 || !strings.Contains(pw.Body.String(), `"status":"succeeded"`) {
		t.Fatalf("poll after restart: %d %s", pw.Code, pw.Body.String())
	}

	r2 := httptest.NewRequest("GET", loc, nil)
	r2.Header.Set("Authorization", "Bearer us1.other.key")
	pw2 := httptest.NewRecorder()
	g2.ServeHTTP(pw2, r2)
	if pw2.Code != 404 {
		t.Fatalf("foreign poll: %d", pw2.Code)
	}

	rw := postImg(g2, key, "idem-persist-restart-001", body)
	if rw.Code != 202 || rw.Header().Get("Location") != loc {
		t.Fatalf("replay after restart: %d %s", rw.Code, rw.Header().Get("Location"))
	}
	mw := postImg(g2, key, "idem-persist-restart-001", `{"model":"klein","prompt":"different","size":"1024x1024","n":1}`)
	if mw.Code != 409 {
		t.Fatalf("conflict after restart: %d", mw.Code)
	}
	cs, _ := st.CreditStatus(key, now)
	if cs.Remaining != 45 || cs.Reserved != 0 {
		t.Fatalf("balance changed on replay: %+v", cs)
	}
}
