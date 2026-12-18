// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ ticari istemci nihai, 2026-12-18)
//
// This package hardens the *desktop commercial client*. Live SMTP, Shopify
// webhooks, and production DNS remain server-side (Demir-gated). The client
// fail-closes without a verified HTTPS account session.
package main

import (
	"strings"
	"time"
)

// commercialSnap is exposed to the GUI for status / onboarding.
type commercialSnap struct {
	Channel                string `json:"channel"`       // development | commercial
	Authority              string `json:"authority"`     // accounts | go-hook
	Required               bool   `json:"required"`
	SessionReady           bool   `json:"sessionReady"`
	PaidCustomerReady      bool   `json:"paidCustomerReady"`
	OwnerBridgeIsPaidProof bool   `json:"ownerBridgeIsPaidProof"` // always false
	GatewayOK              bool   `json:"gatewayOK"`
	Gateway                string `json:"gateway"`
	LicenseURL             string `json:"licenseURL"`
	ShopFront              string `json:"shopFront"`
	HintTR                 string `json:"hintTR"`
	HintEN                 string `json:"hintEN"`
	NextStepTR             string `json:"nextStepTR"`
	NextStepEN             string `json:"nextStepEN"`
	PlansTR                string `json:"plansTR"`
}

func (s *session) buildCommercialSnap(now time.Time) commercialSnap {
	gw := strings.TrimRight(activeGateway(), "/")
	ready := s.commercialSessionReady()
	gwOK := gw != "" && validateGateway(gw) == nil && strings.HasPrefix(gw, "https://") && !isLoopbackGateway(gw)
	snap := commercialSnap{
		Channel:                releaseChannel,
		Authority:              releaseAuthority,
		Required:               commercialRequired() || s.commercialOn(),
		SessionReady:           ready,
		PaidCustomerReady:      s.paidCustomerSessionReady(),
		OwnerBridgeIsPaidProof: ownerBridgeIsPaidCustomerProof,
		GatewayOK:              gwOK,
		Gateway:                gw,
		LicenseURL:             activeLicenseURL(),
		ShopFront:              productionShopFront,
		PlansTR:                pricingSummary(),
	}
	switch {
	case hookLicenseMode():
		snap.HintTR = "Bu sürüm Go lisans anahtarı (us1.*) kullanır; hesap formu kapalıdır."
		snap.HintEN = "This build uses Go license keys (us1.*); account form is closed."
		snap.NextStepTR = "us1.* anahtarını kaydedin."
		snap.NextStepEN = "Save your us1.* license key."
	case commercialRequired() && !ready:
		snap.HintTR = "Ticari sürüm: model ve kredi yalnız doğrulanmış HTTPS hesap oturumu ile açılır."
		snap.HintEN = "Commercial build: model/credits require a verified HTTPS account session."
		if !gwOK {
			snap.NextStepTR = "Ağ ayarından HTTPS kapı adresini girin, sonra e-posta ile giriş yapın."
			snap.NextStepEN = "Set the HTTPS gateway, then sign in with email."
		} else {
			snap.NextStepTR = "E-posta ve parola ile giriş yapın; ardından görev yazın."
			snap.NextStepEN = "Sign in with email and password, then send a task."
		}
	case ready:
		snap.HintTR = "Hesap oturumu hazır. Krediler sunucuda düşülür; 503 Warming’de kredi düşülmez."
		snap.HintEN = "Account session ready. Credits settle on the server; 503 Warming does not charge."
		snap.NextStepTR = "Proje klasörünü açıp Agent/Plan/Ask ile göreve başlayın."
		snap.NextStepEN = "Open a project folder and start with Agent/Plan/Ask."
	default:
		snap.HintTR = "Geliştirme stüdyosu: yerel admin veya lisans ile çalışabilirsiniz."
		snap.HintEN = "Development studio: local admin or license is enough."
		snap.NextStepTR = "1) Proje aç · 2) Giriş / lisans · 3) Görev yaz (Ctrl+Enter)."
		snap.NextStepEN = "1) Open project · 2) Sign in / license · 3) Send task (Ctrl+Enter)."
	}
	_ = now
	if block := s.licenseBlock(now); block != "" && snap.Required && !ready {
		snap.HintTR = block
	}
	return snap
}

func (s *session) commercialFriendlyNotice() string {
	if !commercialRequired() || hookLicenseMode() {
		return ""
	}
	if s.commercialSessionReady() {
		return ""
	}
	gw := strings.TrimRight(activeGateway(), "/")
	if gw == "" || validateGateway(gw) != nil || isLoopbackGateway(gw) {
		return "Ticari sürüm: önce HTTPS kapı, sonra hesap girişi gerekli."
	}
	return "Ticari sürüm: hesap girişi yapılmadı — model çağrıları kapalı."
}

// commercialAccountOpsAllowed: commercial desktop uses remote HTTPS accounts only.
func commercialAccountOpsAllowed() bool {
	if hookLicenseMode() {
		return false
	}
	if !commercialRequired() {
		return true
	}
	gw := strings.TrimRight(activeGateway(), "/")
	return gw != "" && validateGateway(gw) == nil && strings.HasPrefix(gw, "https://") && !isLoopbackGateway(gw)
}
