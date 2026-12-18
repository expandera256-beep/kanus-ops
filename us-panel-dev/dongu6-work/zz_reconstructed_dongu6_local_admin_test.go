// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ kalıcı/online admin testleri, 2026-12-18)
package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDongu6_BootstrapLocalAdminAndLogin(t *testing.T) {
	prev := localBcryptCost
	localBcryptCost = 4
	t.Cleanup(func() { localBcryptCost = prev })
	t.Setenv("US_ADMIN_DIR", t.TempDir())

	root := t.TempDir()
	email, pass, err := BootstrapLocalAdmin(root, "admin@kanus.local", "")
	if err != nil || email != "admin@kanus.local" || len(pass) < 12 {
		t.Fatalf("bootstrap: email=%q passLen=%d err=%v", email, len(pass), err)
	}
	if _, _, err := BootstrapLocalAdmin(root, "other@kanus.local", "AnotherPass99!"); err == nil {
		t.Fatal("second admin should fail")
	}
	role, tok, err := loginLocalAccount(root, email, pass)
	if err != nil || role != "admin" || !strings.HasPrefix(tok, "usa1.") {
		t.Fatalf("login: role=%q tok=%q err=%v", role, tok, err)
	}
	if _, _, err := loginLocalAccount(root, email, "wrong-password!!"); err == nil {
		t.Fatal("bad password accepted")
	}
	// Default: no plaintext credential artifact.
	creds := localAdminCredentialsPath()
	if _, err := os.Stat(creds); err == nil {
		t.Fatal("plaintext creds file must not exist without US_ADMIN_PLAINTEXT_CREDS=1")
	}
}

func TestDongu6_PersistentAdminSurvivesRootChange(t *testing.T) {
	prev := localBcryptCost
	localBcryptCost = 4
	t.Cleanup(func() { localBcryptCost = prev })
	adminDir := t.TempDir()
	t.Setenv("US_ADMIN_DIR", adminDir)

	root1 := t.TempDir()
	email, pass, created, err := EnsurePersistentAdmin(root1)
	if err != nil || !created || email == "" || pass == "" {
		t.Fatalf("ensure1: %q %q created=%v err=%v", email, pass, created, err)
	}
	root2 := t.TempDir()
	email2, pass2, created2, err := EnsurePersistentAdmin(root2)
	if err != nil || created2 || email2 != email || pass2 != "" {
		t.Fatalf("ensure2 should reuse: email=%q pass=%q created=%v err=%v", email2, pass2, created2, err)
	}
	role, _, err := loginLocalAccount(root2, email, pass)
	if err != nil || role != "admin" {
		t.Fatalf("cross-root login: %v role=%s", err, role)
	}
	if !strings.HasPrefix(localAccountsPath(""), adminDir) {
		t.Fatalf("store not under admin dir: %s", localAccountsPath(""))
	}
}

func TestDongu6_FirstRegisterIsAdminViaAct(t *testing.T) {
	prev := localBcryptCost
	localBcryptCost = 4
	t.Cleanup(func() { localBcryptCost = prev })
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	t.Setenv("US_REQUIRE_COMMERCIAL", "")

	root := t.TempDir()
	s := newView("q8")
	s.root = root
	mux := guiMux(&s)

	body := `{"op":"account-register","text":"demir@kanus.local","password":"DemirAdminPass1!"}`
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(body))
	req.Host = "127.0.0.1:4477"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("register %d %s", w.Code, w.Body.String())
	}
	var snap map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &snap)
	notice, _ := snap["notice"].(string)
	if !strings.Contains(notice, "Hesap açıldı") || !strings.Contains(notice, "admin") {
		t.Fatalf("notice=%q", notice)
	}

	loginBody := `{"op":"account-login","text":"demir@kanus.local","password":"DemirAdminPass1!"}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(loginBody))
	req2.Host = "127.0.0.1:4477"
	req2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, req2)
	if w2.Code != 200 {
		t.Fatalf("login %d %s", w2.Code, w2.Body.String())
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &snap)
	if snap["admin"] != true {
		t.Fatalf("expected admin=true snap=%v", snap)
	}
	store := filepath.Join(os.Getenv("US_ADMIN_DIR"), localAdminFileName)
	if _, err := os.Stat(store); err != nil {
		t.Fatal(err)
	}
}

func TestDongu6_OnlineSyncSkippedOnLoopback(t *testing.T) {
	t.Setenv("US_ADMIN_ONLINE_SYNC", "1")
	t.Setenv("US_GATEWAY_URL", "http://127.0.0.1:1923")
	note, err := SyncAdminOnline("admin@kanus.local", "SomeLongPass12!")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "offline") && !strings.Contains(note, "loopback") {
		t.Fatalf("note=%q", note)
	}
}

func TestDongu6_HookStillBlocksAccountOps(t *testing.T) {
	useHookRelease(t, "https://api-test.kanus.org")
	s := newView("a100")
	s.root = t.TempDir()
	mux := guiMux(&s)
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"account-register","text":"x@y.z","password":"long-password-123"}`))
	req.Host = "127.0.0.1:8788"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("want 409 got %d", w.Code)
	}
}
