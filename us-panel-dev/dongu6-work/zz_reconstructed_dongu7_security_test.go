// RECONSTRUCTED — NOT ORIGINAL (Döngü 7 security tests, 2026-12-18)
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

func TestDongu7_AskModeReturns403ForMutatingOps(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello\n"), 0o644)
	s := newView("q8")
	s.root = root
	mux := guiMux(&s)

	setReq := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"set-mode","text":"ask"}`))
	setReq.Host = "127.0.0.1:4477"
	setReq.Header.Set("Content-Type", "application/json")
	sw := httptest.NewRecorder()
	mux.ServeHTTP(sw, setReq)
	if sw.Code != 200 {
		t.Fatalf("set-mode %d %s", sw.Code, sw.Body.String())
	}

	for _, op := range []string{
		`{"op":"proposal-apply"}`,
		`{"op":"undo"}`,
		`{"op":"run"}`,
		`{"op":"save","path":"a.txt","text":"x"}`,
		`{"op":"terminal-start","text":"rm -rf /tmp/x"}`,
		`{"op":"hunk-apply","text":"DOSYA a.txt\nSEARCH\nhello\nREPLACE\nx\n"}`,
		`{"op":"checkpoint-restore","text":"20260101T000000-abcdef012345"}`,
		`{"op":"render","path":"board.svg"}`,
		`{"op":"conn-save","text":"{\"profiles\":[],\"selected\":\"\"}"}`,
		`{"op":"chat-save"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(op))
		req.Host = "127.0.0.1:4477"
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("op %s want 403 got %d body=%s", op, w.Code, w.Body.String())
		}
	}
	got, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(got) != "hello\n" {
		t.Fatalf("Ask mutating ops wrote disk: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "board.svg")); err == nil {
		t.Fatal("Ask render wrote board.svg")
	}

	// Read-only terminal allowed in Ask.
	okTerm := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"terminal-start","text":"pwd"}`))
	okTerm.Host = "127.0.0.1:4477"
	okTerm.Header.Set("Content-Type", "application/json")
	ow := httptest.NewRecorder()
	mux.ServeHTTP(ow, okTerm)
	if ow.Code == http.StatusForbidden {
		t.Fatalf("pwd should be allowed in Ask: %s", ow.Body.String())
	}
}

func TestDongu7_CheckpointPathTraversalRejected(t *testing.T) {
	root := t.TempDir()
	store := newCheckpointStore(root)
	_, err := store.Restore("../etc/passwd")
	if err == nil {
		t.Fatal("expected rejection")
	}
	_, err = store.Restore("..\\windows\\system32")
	if err == nil {
		t.Fatal("expected rejection")
	}
	_, err = store.Restore("/tmp/evil")
	if err == nil {
		t.Fatal("expected rejection")
	}
	_, err = store.Restore("not-a-valid-id")
	if err == nil {
		t.Fatal("expected rejection")
	}
	// Valid pattern but missing file → not traversal; may be not-exist.
	_, err = store.Restore("20260101T000000-abcdef012345")
	if err == nil {
		t.Fatal("missing checkpoint should error")
	}
	if !strings.Contains(err.Error(), "geçersiz") && !os.IsNotExist(err) && !strings.Contains(err.Error(), "no such") && !strings.Contains(err.Error(), "cannot find") {
		// Accept either validation or file-not-found after validation passes.
		if !strings.Contains(strings.ToLower(err.Error()), "checkpoint") {
			t.Fatalf("unexpected err: %v", err)
		}
	}
}

func TestDongu7_HunkSearchMustMatchExactlyOnce(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("aa\naa\n"), 0o644)
	n, err := ApplyAcceptedHunks(root, []HunkDiff{{
		ID: "1", Path: "a.txt", Search: "aa", Replace: "bb", Accepted: true,
	}})
	if err == nil || n != 0 {
		t.Fatalf("want fail on >1 match, n=%d err=%v", n, err)
	}
	got, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(got) != "aa\naa\n" {
		t.Fatalf("file mutated: %q", got)
	}
	_ = os.WriteFile(filepath.Join(root, "b.txt"), []byte("only\n"), 0o644)
	n, err = ApplyAcceptedHunks(root, []HunkDiff{{
		ID: "2", Path: "b.txt", Search: "missing", Replace: "x", Accepted: true,
	}})
	if err == nil || n != 0 {
		t.Fatalf("want fail on 0 match, n=%d err=%v", n, err)
	}
}

func TestDongu7_AdminPlaintextOptInOnly(t *testing.T) {
	prev := localBcryptCost
	localBcryptCost = 4
	t.Cleanup(func() { localBcryptCost = prev })
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_ADMIN_PLAINTEXT_CREDS", "")
	root := t.TempDir()
	email, pass, err := BootstrapLocalAdmin(root, "admin@kanus.local", "")
	if err != nil || pass == "" {
		t.Fatal(err)
	}
	if _, err := os.Stat(localAdminCredentialsPath()); err == nil {
		t.Fatal("plaintext file written without opt-in")
	}
	t.Setenv("US_ADMIN_PLAINTEXT_CREDS", "1")
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	_, _, err = BootstrapLocalAdmin(t.TempDir(), "admin2@kanus.local", "LongPassword99!")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(localAdminCredentialsPath())
	if err != nil || !strings.Contains(string(raw), "WARNING=plaintext-opt-in") {
		t.Fatalf("opt-in creds missing: %v %s", err, email)
	}
}

func TestDongu7_SyncAdminOnlineDefaultClosed(t *testing.T) {
	t.Setenv("US_ADMIN_ONLINE_SYNC", "")
	t.Setenv("US_GATEWAY_URL", "https://example.invalid")
	note, err := SyncAdminOnline("admin@kanus.local", "SomeLongPass12!")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "kapalı") {
		t.Fatalf("note=%q", note)
	}
}

func TestDongu7_WireOpsReachAPI(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	s := newView("q8")
	s.root = root
	mux := guiMux(&s)

	ops := []string{
		`{"op":"checkers"}`,
		`{"op":"test-detect"}`,
		`{"op":"debug-analyze","text":"undefined: Foo","path":"main.go"}`,
		`{"op":"git-status"}`,
		`{"op":"at-complete","text":"@file:main"}`,
		`{"op":"chat-new"}`,
		`{"op":"chat-save"}`,
		`{"op":"cancel-scope"}`,
	}
	for _, body := range ops {
		req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(body))
		req.Host = "127.0.0.1:4477"
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s -> %d %s", body, w.Code, w.Body.String())
		}
		var snap map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &snap)
		if snap["notice"] == nil || snap["notice"] == "" {
			t.Fatalf("empty notice for %s", body)
		}
	}
	// agent-plan without bound model must fail closed (no US_PLAN_JSON stub).
	planReq := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"agent-plan","text":"güvenlik ask testi"}`))
	planReq.Host = "127.0.0.1:4477"
	planReq.Header.Set("Content-Type", "application/json")
	pw := httptest.NewRecorder()
	mux.ServeHTTP(pw, planReq)
	if pw.Code != http.StatusConflict {
		t.Fatalf("unbound agent-plan want 409 got %d %s", pw.Code, pw.Body.String())
	}
	if !strings.Contains(pw.Body.String(), "model bağlı değil") {
		t.Fatalf("body=%s", pw.Body.String())
	}
}
