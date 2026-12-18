// RECONSTRUCTED — NOT ORIGINAL (Panel-ext browser/explorer/settings/tunnel tests, 2026-12-19)
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPanelExt_BrowserAllowlistAndRejectRemote(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "ok.html"), []byte("<p>hi</p>"), 0o644)
	s := newView("pe-br")
	s.root = root
	mux := guiMux(&s)

	w := panelExtPost(t, mux, `{"op":"browser-allowlist"}`)
	if w.Code != 200 {
		t.Fatalf("allowlist %d", w.Code)
	}
	bad := panelExtPost(t, mux, `{"op":"browser-open","text":"https://evil.example/"}`)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("remote want 400 got %d %s", bad.Code, bad.Body.String())
	}
	ok := panelExtPost(t, mux, `{"op":"browser-open","text":"path:ok.html"}`)
	if ok.Code != 200 {
		t.Fatalf("local preview %d %s", ok.Code, ok.Body.String())
	}
	var snap map[string]any
	_ = json.Unmarshal(ok.Body.Bytes(), &snap)
	notice, _ := snap["notice"].(string)
	if !strings.HasPrefix(notice, "browser-url:/view?path=") {
		t.Fatalf("notice=%q", notice)
	}
}

func TestPanelExt_ExplorerAskBlocksMkdir(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644)
	s := newView("pe-fs")
	s.root = root
	mux := guiMux(&s)

	list := panelExtPost(t, mux, `{"op":"fs-list"}`)
	if list.Code != 200 {
		t.Fatalf("fs-list %d %s", list.Code, list.Body.String())
	}
	panelExtPost(t, mux, `{"op":"set-mode","text":"ask"}`)
	mk := panelExtPost(t, mux, `{"op":"fs-mkdir","path":"blocked-dir"}`)
	if mk.Code != http.StatusForbidden {
		t.Fatalf("Ask mkdir want 403 got %d %s", mk.Code, mk.Body.String())
	}
	wr := panelExtPost(t, mux, `{"op":"fs-write","path":"a.txt","text":"nope"}`)
	if wr.Code != http.StatusForbidden {
		t.Fatalf("Ask fs-write want 403 got %d", wr.Code)
	}
	// Read still OK
	op := panelExtPost(t, mux, `{"op":"fs-open","path":"a.txt"}`)
	if op.Code != 200 {
		t.Fatalf("fs-open read %d", op.Code)
	}
}

func TestPanelExt_AgentSettingsPersistNoSecrets(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("US_ADMIN_DIR", dir)
	t.Setenv("US_GATEWAY_URL", "")
	s := newView("pe-set")
	s.root = t.TempDir()
	mux := guiMux(&s)

	body := `{"op":"agent-settings-save","text":"{\"version\":1,\"mode\":\"ask\",\"modelHint\":\"sk-secret-should-strip\",\"contextBudget\":2048,\"mcpPolicy\":\"always-ask\",\"showCredits\":true,\"tunnelPluginsOptIn\":false}"}`
	w := panelExtPost(t, mux, body)
	if w.Code != 200 {
		t.Fatalf("save %d %s", w.Code, w.Body.String())
	}
	loaded, err := loadAgentSettings()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Mode != "ask" {
		t.Fatalf("mode=%q", loaded.Mode)
	}
	if loaded.ModelHint != "" {
		t.Fatalf("secret-like modelHint leaked: %q", loaded.ModelHint)
	}
	path := agentSettingsPath()
	if !strings.HasPrefix(path, dir) {
		t.Fatalf("settings not under US_ADMIN_DIR: %s", path)
	}
	if strings.Contains(path, s.root) {
		t.Fatal("settings must not live in project tree")
	}
}

func TestPanelExt_TunnelCommercialClosedAndOptIn(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	t.Setenv("US_TUNNEL_PLUGINS", "")
	s := newView("pe-tun")
	s.root = t.TempDir()
	mux := guiMux(&s)

	list := panelExtPost(t, mux, `{"op":"tunnel-plugin-list"}`)
	if list.Code != 200 {
		t.Fatalf("list %d", list.Code)
	}
	start := panelExtPost(t, mux, `{"op":"tunnel-plugin-start","text":"loopback-forward-8080"}`)
	if start.Code != http.StatusForbidden {
		t.Fatalf("without opt-in want 403 got %d %s", start.Code, start.Body.String())
	}

	// Commercial must refuse even with env opt-in.
	prev := releaseChannel
	releaseChannel = "commercial"
	defer func() { releaseChannel = prev }()
	t.Setenv("US_TUNNEL_PLUGINS", "1")
	start2 := panelExtPost(t, mux, `{"op":"tunnel-plugin-start","text":"loopback-forward-8080"}`)
	if start2.Code != http.StatusForbidden {
		t.Fatalf("commercial want 403 got %d %s", start2.Code, start2.Body.String())
	}
}

func TestPanelExt_ValidateBrowserURLLoopback(t *testing.T) {
	u, err := ValidateBrowserURL("http://127.0.0.1:4477/", "")
	if err != nil || !strings.Contains(u, "127.0.0.1") {
		t.Fatalf("u=%q err=%v", u, err)
	}
	if _, err := ValidateBrowserURL("http://example.com/", ""); err == nil {
		t.Fatal("expected reject")
	}
}
