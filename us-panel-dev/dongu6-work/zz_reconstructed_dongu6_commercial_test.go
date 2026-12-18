// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ ticari UX testleri, 2026-12-18)
package main

import (
	"strings"
	"testing"
	"time"
)

func TestDongu6_CommercialSnapFailClosed(t *testing.T) {
	old := releaseChannel
	releaseChannel = "commercial"
	t.Cleanup(func() { releaseChannel = old })
	t.Setenv("US_GATEWAY_URL", "")
	oldGW := embeddedGatewayURL
	embeddedGatewayURL = "https://api.example-kanus.test"
	t.Cleanup(func() { embeddedGatewayURL = oldGW })

	s := newView("a100")
	s.root = t.TempDir()
	snap := s.buildCommercialSnap(time.Now())
	if !snap.Required || snap.SessionReady {
		t.Fatalf("snap=%+v", snap)
	}
	if !strings.Contains(snap.NextStepTR, "Giriş") && !strings.Contains(snap.NextStepTR, "giriş") {
		t.Fatalf("next=%q", snap.NextStepTR)
	}
	if s.commercialFriendlyNotice() == "" {
		t.Fatal("expected friendly notice")
	}
	if commercialAccountOpsAllowed() != true {
		t.Fatal("https gateway should allow account ops")
	}
}

func TestDongu6_CommercialBlocksAccountWithoutHTTPS(t *testing.T) {
	old := releaseChannel
	releaseChannel = "commercial"
	t.Cleanup(func() { releaseChannel = old })
	t.Setenv("US_GATEWAY_URL", tunnelURL)
	if commercialAccountOpsAllowed() {
		t.Fatal("loopback must not allow commercial account ops")
	}
	s := newView("a100")
	s.root = t.TempDir()
	s.handleAccountOp("account-login", "a@b.com", "long-password-123", "")
	if !strings.Contains(s.notice, "HTTPS") && !strings.Contains(s.notice, "kapı") {
		t.Fatalf("notice=%q", s.notice)
	}
}

func TestDongu6_CommercialPageMarks(t *testing.T) {
	old := releaseChannel
	releaseChannel = "commercial"
	t.Cleanup(func() { releaseChannel = old })
	page := renderGUIPage([]byte(`<details id="settings-panel" class="section-card"></details>
<form id="licenseform" class="row"></form>
<section id="onboarding-dev"></section>
<section id="onboarding-commercial" hidden></section>`))
	out := string(page)
	if !strings.Contains(out, `id="settings-panel" open`) {
		t.Fatal("settings should open in commercial")
	}
	if !strings.Contains(out, `licenseform" class="row" hidden`) {
		t.Fatal("license form should hide")
	}
	if !strings.Contains(out, `id="onboarding-dev" hidden`) {
		t.Fatal("dev onboarding hidden")
	}
	if strings.Contains(out, `id="onboarding-commercial" hidden`) {
		t.Fatal("commercial onboarding should be visible")
	}
}
