// RECONSTRUCTED — NOT ORIGINAL (Panel-ext tests, 2026-12-19)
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

func panelExtPost(t *testing.T, mux http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(body))
	req.Host = "127.0.0.1:4477"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func TestPanelExt_CLIHelpAndAskBlocksMutation(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	s := newView("pe-cli")
	s.root = t.TempDir()
	mux := guiMux(&s)

	if w := panelExtPost(t, mux, `{"op":"set-mode","text":"ask"}`); w.Code != 200 {
		t.Fatalf("set-mode ask: %d %s", w.Code, w.Body.String())
	}

	hw := panelExtPost(t, mux, `{"op":"cli-help"}`)
	if hw.Code != 200 {
		t.Fatalf("cli-help: %d %s", hw.Code, hw.Body.String())
	}
	var snap map[string]any
	if err := json.Unmarshal(hw.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	notice, _ := snap["notice"].(string)
	if !strings.Contains(notice, "cli-help:") {
		t.Fatalf("expected cli-help notice, got %q", notice)
	}

	bw := panelExtPost(t, mux, `{"op":"cli-run","text":"rm -rf /tmp/x"}`)
	if bw.Code != http.StatusForbidden {
		t.Fatalf("Ask cli mutation want 403 got %d %s", bw.Code, bw.Body.String())
	}
}

func TestPanelExt_MCPProfilesAndREAHint(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	s := newView("pe-mcp")
	s.root = t.TempDir()
	mux := guiMux(&s)

	w := panelExtPost(t, mux, `{"op":"mcp-profile-list"}`)
	if w.Code != 200 {
		t.Fatalf("mcp-profile-list %d %s", w.Code, w.Body.String())
	}
	var snap map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &snap)
	notice, _ := snap["notice"].(string)
	if !strings.Contains(notice, `"rea"`) {
		t.Fatalf("expected rea profile, got %q", notice)
	}

	hw := panelExtPost(t, mux, `{"op":"rea-setup-hint"}`)
	_ = json.Unmarshal(hw.Body.Bytes(), &snap)
	notice, _ = snap["notice"].(string)
	if !strings.Contains(notice, "rea.tools") || !strings.Contains(notice, "rea-agents@") {
		t.Fatalf("rea hint missing official refs: %q", notice)
	}
	if strings.Contains(notice, "@latest") {
		t.Fatal("must not use @latest in pinned MCP command")
	}
}

func TestPanelExt_SSHStatusAndAskBlocksConnect(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	s := newView("pe-ssh")
	s.root = t.TempDir()
	mux := guiMux(&s)

	sw := panelExtPost(t, mux, `{"op":"ssh-status"}`)
	if sw.Code != 200 {
		t.Fatalf("ssh-status %d", sw.Code)
	}
	panelExtPost(t, mux, `{"op":"set-mode","text":"ask"}`)
	cw := panelExtPost(t, mux, `{"op":"ssh-connect","text":"{\"host\":\"127.0.0.1\",\"user\":\"x\",\"password\":\"y\"}"}`)
	if cw.Code != http.StatusForbidden {
		t.Fatalf("Ask ssh-connect want 403 got %d %s", cw.Code, cw.Body.String())
	}
}

func TestPanelExt_ProjectScanAndContextPackFull(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc Hello() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newView("pe-scan")
	s.root = root
	mux := guiMux(&s)

	gotoBody, _ := json.Marshal(map[string]any{"op": "goto", "text": root})
	gw := panelExtPost(t, mux, string(gotoBody))
	if gw.Code != 200 {
		t.Fatalf("goto %d %s", gw.Code, gw.Body.String())
	}

	sw := panelExtPost(t, mux, `{"op":"project-scan"}`)
	if sw.Code != 200 {
		t.Fatalf("project-scan %d %s", sw.Code, sw.Body.String())
	}
	var snap map[string]any
	_ = json.Unmarshal(sw.Body.Bytes(), &snap)
	notice, _ := snap["notice"].(string)
	if !strings.Contains(notice, "project-scan:") {
		t.Fatalf("scan notice: %q", notice)
	}

	pw := panelExtPost(t, mux, `{"op":"context-pack-full","text":"bak @file:main.go @symbol:Hello","n":2048}`)
	if pw.Code != 200 {
		t.Fatalf("context-pack-full %d %s", pw.Code, pw.Body.String())
	}
}

func TestPanelExt_NoStubMarkers(t *testing.T) {
	for _, name := range []string{
		"zz_panel_ext.go", "zz_panel_ext_cli.go", "zz_panel_ext_ssh.go",
		"zz_panel_ext_mcp.go", "zz_panel_ext_scan.go", "zz_panel_ext_rea.go",
	} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, bad := range []string{"US_INLINE_AFTER", "US_PLAN_JSON"} {
			if strings.Contains(src, bad) {
				t.Fatalf("%s must not reference %s", name, bad)
			}
		}
	}
}

func TestPanelExt_ExpandAtKinds(t *testing.T) {
	kinds := ExpandAtKinds()
	need := map[string]bool{"file": true, "folder": true, "symbol": true, "git": true, "errors": true}
	for _, k := range kinds {
		delete(need, k)
	}
	if len(need) > 0 {
		t.Fatalf("missing kinds: %v", need)
	}
}

func TestPanelExt_ParseCLIArgvJSON(t *testing.T) {
	argv, err := parseCLIArgv(`["go","test","./..."]`)
	if err != nil || len(argv) != 3 || argv[0] != "go" {
		t.Fatalf("argv=%v err=%v", argv, err)
	}
}

func TestPanelExt_REAAgentsPinNotLatest(t *testing.T) {
	t.Setenv("US_REA_AGENTS_VERSION", "")
	v := reaAgentsVersion()
	if v == "latest" || strings.Contains(v, "latest") {
		t.Fatal(v)
	}
	hint := REASetupHint()
	mcp, _ := hint["mcp"].([]string)
	joined := strings.Join(mcp, " ")
	if strings.Contains(joined, "@latest") {
		t.Fatalf("mcp cmd has @latest: %v", mcp)
	}
	if !strings.Contains(joined, "mcp") {
		t.Fatalf("official mcp subcommand missing: %v", mcp)
	}
}
