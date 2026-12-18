// RECONSTRUCTED — NOT ORIGINAL (Demir t123u onaylı Döngü 4B, 2026-12-18)

package main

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
	"testing"
	"time"

	"kiyas/imagegate"
	"kiyas/licensesrv"
)

type hookOpenAdmission struct{}

func (hookOpenAdmission) Admit(string) imagegate.Decision { return imagegate.Decision{Accept: true} }

type hookStubEngine struct {
	produced int
	err      error
}

func (e hookStubEngine) Generate(_ context.Context, _ imagegate.Job) (int, error) {
	return e.produced, e.err
}

func mintHookTestKey(t *testing.T, st *licensesrv.Store, storePath string, orderID, productID int64, plan licensesrv.Plan, now time.Time) string {
	t.Helper()
	h := &licensesrv.Handler{
		Store: st,
		Cfg: licensesrv.Config{
			WebhookSecret: "hook-whsec",
			LicenseSecret: "hook-licsec",
			Plans:         map[int64]licensesrv.Plan{productID: plan},
			Now:           func() time.Time { return now },
		},
	}
	body := fmt.Sprintf("{\"id\":%d,\"email\":\"buyer%d@example.test\",\"financial_status\":\"paid\",\"line_items\":[{\"id\":1,\"product_id\":%d,\"quantity\":1}]}", orderID, orderID, productID)
	mac := hmac.New(sha256.New, []byte("hook-whsec"))
	mac.Write([]byte(body))
	r := httptest.NewRequest(http.MethodPost, "/webhooks/shopify/orders-paid", strings.NewReader(body))
	r.Header.Set("X-Shopify-Topic", "orders/paid")
	r.Header.Set("X-Shopify-Webhook-Id", fmt.Sprintf("wh-hook-%d", orderID))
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

func TestHookImageRouteDefaultPending503AndOptionAIntegration(t *testing.T) {
	t.Setenv("US_GPU_WAKE_DISABLE", "1")
	dir := t.TempDir()
	storePath := filepath.Join(dir, "store.json")
	st, err := licensesrv.OpenStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Now().UTC()
	subKey := mintHookTestKey(t, st, storePath, 201, 51, licensesrv.Plan{Kind: "sub", Credits: 5, Days: 30}, now)
	useKey := mintHookTestKey(t, st, storePath, 202, 52, licensesrv.Plan{Kind: "use", Seconds: 18000}, now)

	t.Setenv("US_IMAGE_TARIFF_MODE", "")
	muxPending := newMux(licensesrv.Config{}, st)
	req1 := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader("{\"model\":\"flux.2-klein-4b\",\"prompt\":\"test\",\"size\":\"1024x1024\",\"n\":1}"))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("Authorization", "Bearer "+subKey)
	req1.Header.Set("Idempotency-Key", "hook-pending-key-0001")
	w1 := httptest.NewRecorder()
	muxPending.ServeHTTP(w1, req1)
	if w1.Code != http.StatusServiceUnavailable || !strings.Contains(w1.Body.String(), "tariff_pending") {
		t.Fatalf("default pending expected 503 tariff_pending, got %d body=%s", w1.Code, w1.Body.String())
	}

	jobsPath := filepath.Join(dir, "image-jobs.json")
	t.Setenv("US_IMAGE_TARIFF_MODE", imagegate.TariffModeOptionA1Credit)
	t.Setenv("US_IMAGE_JOBS_PATH", jobsPath)
	muxClosed := newMux(licensesrv.Config{}, st)
	req2 := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader("{\"model\":\"flux.2-klein-4b\",\"prompt\":\"test\",\"size\":\"1024x1024\",\"n\":1}"))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Authorization", "Bearer "+subKey)
	req2.Header.Set("Idempotency-Key", "hook-closed-key-0002")
	w2 := httptest.NewRecorder()
	muxClosed.ServeHTTP(w2, req2)
	if w2.Code != http.StatusServiceUnavailable || !strings.Contains(w2.Body.String(), "engine_unavailable") {
		t.Fatalf("closed admission expected 503 engine_unavailable, got %d body=%s", w2.Code, w2.Body.String())
	}

	ig := newImageGate(st)
	ig.Admission = hookOpenAdmission{}
	ig.Engine = hookStubEngine{produced: 1}
	muxOpen := newMuxWithImageGate(licensesrv.Config{}, st, ig)

	req3 := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader("{\"model\":\"flux.2-klein-4b\",\"prompt\":\"İstanbul\",\"size\":\"1024x1024\",\"n\":1}"))
	req3.Header.Set("Content-Type", "application/json")
	req3.Header.Set("Authorization", "Bearer "+subKey)
	req3.Header.Set("Idempotency-Key", "hook-opt-a-ok-0003")
	w3 := httptest.NewRecorder()
	muxOpen.ServeHTTP(w3, req3)
	ig.Wait()
	if w3.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d body=%s", w3.Code, w3.Body.String())
	}
	loc := w3.Header().Get("Location")
	if !strings.HasPrefix(loc, "/v1/image/jobs/") {
		t.Fatalf("expected Location /v1/image/jobs/..., got %q", loc)
	}
	reqPoll := httptest.NewRequest(http.MethodGet, loc, nil)
	reqPoll.Header.Set("Authorization", "Bearer "+subKey)
	wp := httptest.NewRecorder()
	muxOpen.ServeHTTP(wp, reqPoll)
	if wp.Code != http.StatusOK {
		t.Fatalf("poll expected 200, got %d body=%s", wp.Code, wp.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(wp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	jobObj, _ := body["job"].(map[string]any)
	if jobObj["status"] != "succeeded" {
		t.Fatalf("expected succeeded, got %v (full=%s)", jobObj["status"], wp.Body.String())
	}
	ent, ok := st.LookupEntitlement(subKey, time.Now().UTC())
	if !ok || ent.Available != 4 {
		t.Fatalf("expected 4 credits left, got %+v ok=%v", ent, ok)
	}
	raw, err := os.ReadFile(jobsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), subKey) || strings.Contains(string(raw), "us1.") {
		t.Fatalf("jobs file leaked raw bearer token")
	}

	ig.Engine = hookStubEngine{produced: 0, err: errors.New("backend error")}
	req4 := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader("{\"model\":\"flux.2-klein-4b\",\"prompt\":\"fail\",\"size\":\"1344x768\",\"n\":1}"))
	req4.Header.Set("Content-Type", "application/json")
	req4.Header.Set("Authorization", "Bearer "+subKey)
	req4.Header.Set("Idempotency-Key", "hook-opt-a-fail-0004")
	w4 := httptest.NewRecorder()
	muxOpen.ServeHTTP(w4, req4)
	ig.Wait()
	if w4.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", w4.Code)
	}
	ent, _ = st.LookupEntitlement(subKey, time.Now().UTC())
	if ent.Available != 4 {
		t.Fatalf("expected refund back to 4 credits, got %d", ent.Available)
	}

	reqUse := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader("{\"model\":\"flux.2-klein-4b\",\"prompt\":\"use\",\"size\":\"1024x1024\",\"n\":1}"))
	reqUse.Header.Set("Content-Type", "application/json")
	reqUse.Header.Set("Authorization", "Bearer "+useKey)
	reqUse.Header.Set("Idempotency-Key", "hook-opt-a-use-0005")
	wu := httptest.NewRecorder()
	muxOpen.ServeHTTP(wu, reqUse)
	if wu.Code != http.StatusForbidden {
		t.Fatalf("use plan expected 403, got %d", wu.Code)
	}

	reqSch := httptest.NewRequest(http.MethodPost, "/v1/image", strings.NewReader("{\"model\":\"schnell\",\"prompt\":\"sch\",\"size\":\"1024x1024\",\"n\":1}"))
	reqSch.Header.Set("Content-Type", "application/json")
	reqSch.Header.Set("Authorization", "Bearer "+subKey)
	reqSch.Header.Set("Idempotency-Key", "hook-opt-a-sch-0006")
	ws := httptest.NewRecorder()
	muxOpen.ServeHTTP(ws, reqSch)
	if ws.Code != http.StatusServiceUnavailable {
		t.Fatalf("schnell expected 503, got %d", ws.Code)
	}
}
