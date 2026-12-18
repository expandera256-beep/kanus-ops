package main

import (
	"strings"
	"testing"
	"time"
)

func TestCommercialReleaseCannotBypassAccountWithLocalOrLegacyKeys(t *testing.T) {
	old := releaseChannel
	releaseChannel = "commercial"
	t.Cleanup(func() { releaseChannel = old })
	t.Setenv("US_REQUIRE_COMMERCIAL", "0")
	t.Setenv("US_KEY", "legacy-key")
	t.Setenv("US_GATEWAY_URL", tunnelURL)
	t.Setenv("US_MODEL_NAME", tunnelModel)
	s := newView("a100")
	s.key = localTunnelKey
	if s.modelKey() != "" || s.licenseBlock(time.Now()) == "" {
		t.Fatal("local bypass in commercial release")
	}
	t.Setenv("US_GATEWAY_URL", "https://gateway.example.com")
	s.key = strings.Repeat("s", 40)
	if s.modelKey() != "" {
		t.Fatal("raw token accepted before account login")
	}
	s.accountGateway = "https://gateway.example.com"
	if s.modelKey() != s.key || s.licenseBlock(time.Now()) != "" {
		t.Fatal("authenticated account rejected")
	}
	t.Setenv("US_GATEWAY_URL", "https://other.example.com")
	if s.modelKey() != "" || s.licenseBlock(time.Now()) == "" {
		t.Fatal("credential crossed gateway")
	}
}

func TestNewProjectCreationUsesFileActionProtocol(t *testing.T) {
	if projectRepairRequest("Yeni proje oluştur.\nEksik veya yanlış oturum için 401 döndür.") {
		t.Fatal("requirements mistaken for repair intent")
	}
	for _, task := range []string{"app.py dosyasını oluştur", "Yeni proje oluştur", "Implement project files", "app.py hatasını düzelt"} {
		if !fileMutationRequest(task) {
			t.Fatal(task)
		}
	}
	for _, task := range []string{"selam", "bir şiir yaz", "projenin amacı nedir"} {
		if fileMutationRequest(task) {
			t.Fatal(task)
		}
	}
}

func TestCommercialLocalAdminIsNotPaidCustomer(t *testing.T) {
	old := releaseChannel
	releaseChannel = "commercial"
	t.Cleanup(func() { releaseChannel = old })
	t.Setenv("US_GATEWAY_URL", "https://gateway.example.com")
	s := newView("a100")
	s.admin = true
	s.key = strings.Repeat("s", 40)
	s.accountGateway = "https://gateway.example.com"
	if s.isAdmin() {
		t.Fatal("commercial must not expose desktop admin")
	}
	if s.paidCustomerSessionReady() {
		t.Fatal("admin flag must not satisfy paid customer session")
	}
	if ownerBridgeIsPaidCustomerProof {
		t.Fatal("owner unlimited bridge must never count as paid proof")
	}
	s.admin = false
	if !s.paidCustomerSessionReady() || s.modelKey() != s.key {
		t.Fatal("verified HTTPS account should be paid-ready")
	}
	snap := s.buildCommercialSnap(time.Now())
	if snap.OwnerBridgeIsPaidProof || !snap.PaidCustomerReady {
		t.Fatalf("snap ownership/paid mismatch: %+v", snap)
	}
}

func TestCommercialGatewayUsesReleaseURLWithoutLegacyFallback(t *testing.T) {
	oldChannel, oldURL := releaseChannel, embeddedGatewayURL
	releaseChannel, embeddedGatewayURL = "commercial", "https://verified-gateway.example/"
	t.Cleanup(func() { releaseChannel, embeddedGatewayURL = oldChannel, oldURL })
	t.Setenv("US_GATEWAY_URL", "")
	if activeGateway() != "https://verified-gateway.example" || len(doorBases()) != 1 || doorBases()[0] != activeGateway() {
		t.Fatal("release gateway not selected exclusively")
	}
	embeddedGatewayURL = ""
	if activeGateway() != defaultCommercialGateway() || validateGateway(activeGateway()) != nil {
		t.Fatalf("commercial without embed should use production API default, got %q", activeGateway())
	}
	if activeGateway() == tunnelURL {
		t.Fatal("missing release URL fell back to legacy tunnel gateway")
	}
	t.Setenv("US_GATEWAY_URL", "https://configured.example")
	if activeGateway() != "https://configured.example" || len(doorBases()) != 1 {
		t.Fatal("explicit gateway ignored")
	}
}

func TestCommercialDefaultsPreferLiveAPIHost(t *testing.T) {
	oldChannel, oldGW, oldLic := releaseChannel, embeddedGatewayURL, embeddedLicenseURL
	releaseChannel, embeddedGatewayURL, embeddedLicenseURL = "commercial", "", ""
	t.Cleanup(func() {
		releaseChannel, embeddedGatewayURL, embeddedLicenseURL = oldChannel, oldGW, oldLic
	})
	t.Setenv("US_GATEWAY_URL", "")
	t.Setenv("US_LICENSE_URL", "")
	if activeGateway() != "https://api.kanus.org" || activeLicenseURL() != "https://api.kanus.org" {
		t.Fatalf("gateway=%q license=%q", activeGateway(), activeLicenseURL())
	}
	if productionShopifyHook == "" || !strings.HasPrefix(productionShopifyHook, "https://") {
		t.Fatal("shopify hook constant missing")
	}
	s := newView("a100")
	snap := s.buildCommercialSnap(time.Now())
	if snap.LicenseURL != "https://api.kanus.org" || snap.ShopFront != productionShopFront {
		t.Fatalf("snap endpoints: %+v", snap)
	}
}
