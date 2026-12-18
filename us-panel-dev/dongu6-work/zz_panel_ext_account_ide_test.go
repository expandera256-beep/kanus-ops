// RECONSTRUCTED — NOT ORIGINAL (Panel-ext account/IDE/advanced settings tests, 2026-12-19)
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPanelExt_AccountStatusAndPasswordChange(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("US_ADMIN_DIR", dir)
	t.Setenv("US_GATEWAY_URL", "")
	root := t.TempDir()
	s := newView("pe-acc")
	s.root = root
	mux := guiMux(&s)

	email, pass, _, err := EnsurePersistentAdmin(root)
	if err != nil {
		t.Fatal(err)
	}
	loginBody, _ := json.Marshal(map[string]any{
		"op": "account-login", "text": email, "password": pass,
	})
	lw := panelExtPost(t, mux, string(loginBody))
	if lw.Code != 200 {
		t.Fatalf("login %d %s", lw.Code, lw.Body.String())
	}

	st := panelExtPost(t, mux, `{"op":"account-status"}`)
	if st.Code != 200 {
		t.Fatalf("status %d", st.Code)
	}
	var snap map[string]any
	_ = json.Unmarshal(st.Body.Bytes(), &snap)
	notice, _ := snap["notice"].(string)
	if !strings.Contains(notice, "account-status:") {
		t.Fatalf("notice=%q", notice)
	}

	newPass := "new-password-12345"
	pwPayload, _ := json.Marshal(map[string]string{
		"email": email, "oldPassword": pass, "newPassword": newPass,
	})
	pwReq, _ := json.Marshal(map[string]any{"op": "account-change-password", "text": string(pwPayload)})
	pw := panelExtPost(t, mux, string(pwReq))
	if pw.Code != 200 {
		t.Fatalf("change-password %d %s", pw.Code, pw.Body.String())
	}

	// Commercial blocks password change
	prev := releaseChannel
	releaseChannel = "commercial"
	defer func() { releaseChannel = prev }()
	pw2 := panelExtPost(t, mux, string(pwReq))
	if pw2.Code != http.StatusForbidden {
		t.Fatalf("commercial pw want 403 got %d", pw2.Code)
	}
}

func TestPanelExt_IDEDetectAndAskBlocksTabSave(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644)
	s := newView("pe-ide")
	s.root = root
	mux := guiMux(&s)

	d := panelExtPost(t, mux, `{"op":"ide-detect"}`)
	if d.Code != 200 {
		t.Fatalf("detect %d %s", d.Code, d.Body.String())
	}
	hint := panelExtPost(t, mux, `{"op":"ide-setup-hint"}`)
	if hint.Code != 200 {
		t.Fatalf("setup %d", hint.Code)
	}

	tab := panelExtPost(t, mux, `{"op":"ide-tab-open","path":"main.go"}`)
	if tab.Code != 200 {
		t.Fatalf("tab-open %d %s", tab.Code, tab.Body.String())
	}
	panelExtPost(t, mux, `{"op":"set-mode","text":"ask"}`)
	save := panelExtPost(t, mux, `{"op":"ide-tab-save","path":"main.go","text":"package x\n"}`)
	if save.Code != http.StatusForbidden {
		t.Fatalf("Ask tab-save want 403 got %d %s", save.Code, save.Body.String())
	}
}

func TestPanelExt_AdvancedSettingsPersist(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("US_ADMIN_DIR", dir)
	t.Setenv("US_GATEWAY_URL", "")
	s := newView("pe-adv")
	s.root = t.TempDir()
	mux := guiMux(&s)

	payload := map[string]any{
		"version": 2, "mode": "plan", "modelHint": "deepseek", "contextBudget": 8192,
		"mcpPolicy": "always-ask", "showCredits": true, "preferredIDE": "code",
		"tabSize": 2, "fontSize": 14, "wordWrap": true, "lineNumbers": true,
		"autoCheckpoint": true, "compactUI": true, "diffDefault": "side-by-side",
		"confirmMutations": true, "showTokenMeter": false,
	}
	raw, _ := json.Marshal(payload)
	body, _ := json.Marshal(map[string]any{"op": "agent-settings-save", "text": string(raw)})
	w := panelExtPost(t, mux, string(body))
	if w.Code != 200 {
		t.Fatalf("save %d %s", w.Code, w.Body.String())
	}
	loaded, err := loadAgentSettings()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version != 2 || loaded.PreferredIDE != "code" || loaded.TabSize != 2 || loaded.DiffDefault != "side-by-side" {
		t.Fatalf("loaded=%+v", loaded)
	}
	if loaded.ShowTokenMeter {
		t.Fatal("showTokenMeter should be false")
	}
}
