// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"kiyas/licensesrv"
)

func TestSteering_ShopDomainEnvEnforcedInHookConfig(t *testing.T) {
	t.Setenv("SHOPIFY_SHOP_DOMAIN", "us-panel-official.myshopify.com")
	store, err := licensesrv.OpenStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cfg := licensesrv.Config{
		WebhookSecret: "shopify-test-secret-32-bytes-min!!",
		LicenseSecret: "test-secret-32-bytes-minimum-val!!",
		ShopDomain:    shopDomainFromEnv(),
		Plans:         nil,
	}
	mux := newMux(cfg, store)
	req := httptest.NewRequest(http.MethodPost, "/shopify/orders-paid", bytes.NewBufferString("{}"))
	req.Header.Set("X-Shopify-Shop-Domain", "evil-shop.myshopify.com")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("mismatched X-Shopify-Shop-Domain must be rejected, got 200")
	}
}
