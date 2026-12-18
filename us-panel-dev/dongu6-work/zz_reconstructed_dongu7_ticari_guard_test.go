// RECONSTRUCTED — NOT ORIGINAL (Döngü 7 ticari guard, 2026-12-18)
package main

import (
	"os"
	"strings"
	"testing"
)

func TestOwnerBridgeNeverPaidProof(t *testing.T) {
	if ownerBridgeIsPaidCustomerProof {
		t.Fatal("owner unlimited must never equal paid customer proof")
	}
}

func TestCommercialDefaultsArePublicHTTPS(t *testing.T) {
	if !strings.HasPrefix(defaultCommercialGateway(), "https://") {
		t.Fatal(defaultCommercialGateway())
	}
	if defaultCommercialGateway() != productionAPIBase {
		t.Fatal(defaultCommercialGateway())
	}
	if productionShopifyHook != "https://api.kanus.org/webhooks/shopify/orders-paid" {
		t.Fatal(productionShopifyHook)
	}
	if productionShopFront != "https://shop.kanus.org" {
		t.Fatal(productionShopFront)
	}
}

func TestCommercialModelPinDoesNotInventSmallFallback(t *testing.T) {
	t.Setenv("US_MODEL_NAME", "")
	old := releaseChannel
	releaseChannel = "commercial"
	defer func() { releaseChannel = old }()
	got := selectedModel("a100")
	// Commercial/hook path pins tunnelModel (DeepSeek family). Do not silently
	// rewrite to flash/usta-q5 unless US_MODEL_NAME is explicitly set by ops.
	if got != tunnelModel {
		t.Fatalf("commercial selectedModel=%q want %q", got, tunnelModel)
	}
	if strings.Contains(strings.ToLower(got), "tiny") || strings.Contains(strings.ToLower(got), "mini") {
		t.Fatalf("unauthorized small-model downgrade: %q", got)
	}
}

func TestEmbeddedKeyFileIsEmptyUskeyStub(t *testing.T) {
	raw, err := os.ReadFile("embedded_key.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `embeddedKey = ""`) {
		t.Fatal("commercial builds must not ship a non-empty embedded API key stub")
	}
}
