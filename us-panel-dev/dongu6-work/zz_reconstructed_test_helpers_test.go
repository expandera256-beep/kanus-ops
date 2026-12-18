// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)
// Test-only fixture helpers; no real secrets.

package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kiyas/licensesrv"
)

func guiPost(t *testing.T, url, body string) guiSnap {
	t.Helper()
	resp, err := http.Post(url, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("guiPost %s: status %d", url, resp.StatusCode)
	}
	var snap guiSnap
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	return snap
}

func gatewayCreditFixture(t *testing.T) (*httptest.Server, *licensesrv.Store, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "licenses.json")
	st, err := licensesrv.OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Now().UTC().Truncate(time.Second)
	h := &licensesrv.Handler{
		Store: st,
		Cfg: licensesrv.Config{
			WebhookSecret: "test-whsec",
			LicenseSecret: "test-licsec",
			Plans:         map[int64]licensesrv.Plan{42: {Kind: "sub", Days: 30, Prompts: 2, Credits: 2}},
			Now:           func() time.Time { return now },
		},
	}
	body := `{"id":777,"email":"u@example.test","financial_status":"paid","line_items":[{"id":1,"product_id":42,"quantity":1}]}`
	mac := hmac.New(sha256.New, []byte("test-whsec"))
	mac.Write([]byte(body))
	r := httptest.NewRequest("POST", "/webhooks/shopify/orders-paid", strings.NewReader(body))
	r.Header.Set("X-Shopify-Topic", "orders/paid")
	r.Header.Set("X-Shopify-Webhook-Id", "wh-gw-fix")
	r.Header.Set("X-Shopify-Hmac-Sha256", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("fixture mint: %d", w.Code)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var dump struct {
		Orders map[string][]string `json:"orders"`
	}
	if err := json.Unmarshal(raw, &dump); err != nil || len(dump.Orders["777"]) != 1 {
		t.Fatalf("fixture key: %v", err)
	}
	srv := httptest.NewServer(&licensesrv.CreditHandler{Store: st})
	t.Cleanup(srv.Close)
	return srv, st, dump.Orders["777"][0]
}

func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
