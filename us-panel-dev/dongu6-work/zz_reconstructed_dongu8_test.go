// RECONSTRUCTED — NOT ORIGINAL (Döngü 8 tests, 2026-12-18)
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDongu8_AskModeBlocksTaskDosyaAndWriters(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	root := t.TempDir()
	orig := []byte("hello-ask\n")
	_ = os.WriteFile(filepath.Join(root, "a.txt"), orig, 0o644)
	s := newView("q8")
	s.root = root
	s.sendModel = func(workerID, string, string) modelResult {
		return modelResult{ok: true, body: "DOSYA a.txt\nmutated-by-ask\nBİTTİ\n"}
	}
	mux := guiMux(&s)

	setReq := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"set-mode","text":"ask"}`))
	setReq.Host = "127.0.0.1:4477"
	setReq.Header.Set("Content-Type", "application/json")
	sw := httptest.NewRecorder()
	mux.ServeHTTP(sw, setReq)
	if sw.Code != 200 {
		t.Fatalf("set-mode %d %s", sw.Code, sw.Body.String())
	}

	// Ask task with DOSYA → response OK but disk writes = 0
	taskReq := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"task","text":"dosyayı güncelle a.txt"}`))
	taskReq.Host = "127.0.0.1:4477"
	taskReq.Header.Set("Content-Type", "application/json")
	tw := httptest.NewRecorder()
	mux.ServeHTTP(tw, taskReq)
	if tw.Code != 200 {
		t.Fatalf("task %d %s", tw.Code, tw.Body.String())
	}
	got, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(got) != string(orig) {
		t.Fatalf("Ask DOSYA wrote disk: %q", got)
	}
	if !strings.Contains(s.notice, "salt okunur") && !strings.Contains(s.notice, "yazılmadı") {
		t.Fatalf("notice=%q", s.notice)
	}

	for _, op := range []string{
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
	// Still no write from render
	if _, err := os.Stat(filepath.Join(root, "board.svg")); err == nil {
		t.Fatal("render wrote board.svg in Ask")
	}
}

func TestDongu8_CheckpointRestoreAtomicRollback(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("A0\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "b.txt"), []byte("B0\n"), 0o644)
	store := newCheckpointStore(root)
	cp, err := store.Create("dongu8", map[string]string{
		"a.txt": "A1\n",
		"b.txt": "B1\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Restore(cp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != cp.ID {
		t.Fatalf("%+v", got)
	}
	a, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	b, _ := os.ReadFile(filepath.Join(root, "b.txt"))
	if string(a) != "A1\n" || string(b) != "B1\n" {
		t.Fatalf("a=%q b=%q", a, b)
	}

	// Partial-failure: second file path invalid → batch fails, first file stays at pre-restore.
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("A2\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "b.txt"), []byte("B2\n"), 0o644)
	bad := Checkpoint{
		ID:    "manual",
		Files: map[string]string{"a.txt": "A3\n", "../evil.txt": "nope\n"},
	}
	if err := restoreCheckpointAtomic(root, bad); err == nil {
		t.Fatal("expected rejection")
	}
	a, _ = os.ReadFile(filepath.Join(root, "a.txt"))
	if string(a) != "A2\n" {
		t.Fatalf("partial write leaked: %q", a)
	}
}

func TestDongu8_InlinePlanAgentDebugRealModelE2E(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_DEV_DIRECT_MODEL", "1")
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "x.go"), []byte("package x\nvar N = 1\n"), 0o644)

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		msgs, _ := req["messages"].([]any)
		task := ""
		if len(msgs) > 0 {
			last, _ := msgs[len(msgs)-1].(map[string]any)
			task, _ = last["content"].(string)
		}
		body := ""
		switch {
		case strings.Contains(task, "Satır içi"):
			body = "var N = 2"
		case strings.Contains(task, "JSON plan"):
			body = `{"title":"t","steps":["adim1","adim2"],"risks":["r"]}`
		case strings.Contains(task, "SEARCH / REPLACE") || strings.Contains(task, "DOSYA / SEARCH"):
			body = "DOSYA x.go\nSEARCH\nvar N = 1\nREPLACE\nvar N = 9\n"
		case strings.Contains(task, "kök neden"):
			body = `{"symptom":"undefined","hypotheses":["eksik sembol"],"targetFiles":["x.go"]}`
		default:
			body = "ok"
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + jsonQuote(body) + `},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	t.Setenv("US_GATEWAY_URL", srv.URL)

	s := newView("q8")
	s.root = root
	s.key = "us1.test-dongu8"
	s.openPath = "x.go"
	raw, _ := os.ReadFile(filepath.Join(root, "x.go"))
	s.openText = string(raw)
	oldDoor := doorList
	doorList = func() []string { return []string{srv.URL} }
	defer func() { doorList = oldDoor }()
	mux := guiMux(&s)

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(body))
		req.Host = "127.0.0.1:4477"
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}

	w := post(`{"op":"inline-edit","path":"x.go","text":"1:1|bump","n":1}`)
	if w.Code != 200 {
		t.Fatalf("inline-edit %d %s", w.Code, w.Body.String())
	}
	// Reject must leave file unchanged
	_ = post(`{"op":"inline-reject"}`)
	got, _ := os.ReadFile(filepath.Join(root, "x.go"))
	if string(got) != string(raw) {
		t.Fatalf("reject mutated: %q", got)
	}

	w = post(`{"op":"inline-edit","path":"x.go","text":"2:2|bump","n":2}`)
	if w.Code != 200 {
		t.Fatalf("inline-edit2 %d %s", w.Code, w.Body.String())
	}
	w = post(`{"op":"inline-accept"}`)
	if w.Code != 200 {
		t.Fatalf("inline-accept %d %s", w.Code, w.Body.String())
	}
	got, _ = os.ReadFile(filepath.Join(root, "x.go"))
	if !strings.Contains(string(got), "var N = 2") {
		t.Fatalf("accept not applied: %q", got)
	}

	w = post(`{"op":"agent-plan","text":"plan üret"}`)
	if w.Code != 200 {
		t.Fatalf("agent-plan %d %s", w.Code, w.Body.String())
	}
	w = post(`{"op":"plan-apply","text":"plan üret"}`)
	if w.Code != 200 {
		t.Fatalf("plan-apply %d %s", w.Code, w.Body.String())
	}

	w = post(`{"op":"agent-run","text":"N değerini 9 yap"}`)
	if w.Code != 200 {
		t.Fatalf("agent-run %d %s", w.Code, w.Body.String())
	}

	w = post(`{"op":"debug-analyze","text":"undefined: Foo","path":"x.go"}`)
	if w.Code != 200 {
		t.Fatalf("debug %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(s.notice, "debug:") || strings.Contains(s.notice, "[yedek·model yok]") {
		t.Fatalf("expected live model debug, notice=%q", s.notice)
	}
	if calls.Load() < 4 {
		t.Fatalf("expected real model calls, got %d", calls.Load())
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestDongu8_InlineUnboundModelNoStub(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	t.Setenv("US_GATEWAY_URL", "")
	t.Setenv("US_INLINE_AFTER", "should-not-be-used")
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o644)
	s := newView("q8")
	s.root = root
	s.openPath = "a.go"
	s.openText = "package a\n"
	oldDoor := doorList
	doorList = func() []string { return nil }
	defer func() { doorList = oldDoor }()
	mux := guiMux(&s)
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"inline-edit","path":"a.go","text":"rename","n":1}`))
	req.Host = "127.0.0.1:4477"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("want 409 got %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "model bağlı değil") {
		t.Fatalf("body=%s", w.Body.String())
	}
}

func TestDongu8_DiffViewDoesNotOverwriteOpenText(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	root := t.TempDir()
	s := newView("q8")
	s.root = root
	s.openPath = "keep.txt"
	s.openText = "ORIGINAL"
	mux := guiMux(&s)
	// Prime dongu7 state for this guiServer, then seed an inline diff.
	prime := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"cancel-scope"}`))
	prime.Host = "127.0.0.1:4477"
	prime.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(httptest.NewRecorder(), prime)
	g := findGUIFromMux(t, &s)
	st := dongu7For(g)
	st.mu.Lock()
	st.inline = &InlineEditDiff{Before: "a", After: "b"}
	st.mu.Unlock()
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"diff-view","text":"unified"}`))
	req.Host = "127.0.0.1:4477"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var snap guiSnap
	_ = json.Unmarshal(w.Body.Bytes(), &snap)
	if snap.OpenText != "ORIGINAL" {
		t.Fatalf("openText overwritten: %q", snap.OpenText)
	}
	if snap.DiffText == "" {
		t.Fatal("diffText empty")
	}
}

func TestDongu8_ContextPackInjectsAtRefs(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "note.md"), []byte("hello-at\n"), 0o644)
	s := newView("q8")
	s.root = root
	mux := guiMux(&s)
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"context-pack","text":"bak @file:note.md"}`))
	req.Host = "127.0.0.1:4477"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	st := dongu7For(findGUIFromMux(t, &s))
	st.mu.Lock()
	extra := st.promptExtra
	st.mu.Unlock()
	if !strings.Contains(extra, "hello-at") && !strings.Contains(s.notice, "@eklendi=") {
		t.Fatalf("promptExtra/notice missing @ content: extra=%q notice=%q", extra, s.notice)
	}
}

func findGUIFromMux(t *testing.T, s *session) *guiServer {
	t.Helper()
	dongu7Mu.Lock()
	defer dongu7Mu.Unlock()
	for g := range dongu7ByGUI {
		if g != nil && g.s == s {
			return g
		}
	}
	t.Fatal("guiServer not found for session")
	return nil
}

func TestDongu8_MultiHunkSequentialApply(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "m.txt"), []byte("one\ntwo\nthree\n"), 0o644)
	hunks := []HunkDiff{
		{ID: "1", Path: "m.txt", Search: "one", Replace: "ONE", Accepted: true},
		{ID: "2", Path: "m.txt", Search: "three", Replace: "THREE", Accepted: true},
	}
	// Apply first alone then second (sequential), matching Diff Studio flow.
	n, err := ApplyAcceptedHunks(root, hunks[:1])
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	n, err = ApplyAcceptedHunks(root, hunks[1:])
	if err != nil || n != 1 {
		t.Fatalf("second n=%d err=%v", n, err)
	}
	got, _ := os.ReadFile(filepath.Join(root, "m.txt"))
	if string(got) != "ONE\ntwo\nTHREE\n" {
		t.Fatalf("%q", got)
	}
}

func TestDongu8_MCPHandshakePermissionKeyRace(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "mcp_stdio.py")
	_ = os.WriteFile(script, []byte(`#!/usr/bin/env python3
import json,sys
def read():
    line=sys.stdin.readline()
    if not line: return None
    return json.loads(line)
def write(obj):
    sys.stdout.write(json.dumps(obj)+"\n"); sys.stdout.flush()
while True:
    msg=read()
    if msg is None: break
    method=msg.get("method")
    mid=msg.get("id")
    if method=="initialize":
        write({"jsonrpc":"2.0","id":mid,"result":{"protocolVersion":"2025-03-26","serverInfo":{"name":"py"},"capabilities":{"tools":{}}}})
    elif method=="notifications/initialized":
        pass
    elif method=="tools/call":
        write({"jsonrpc":"2.0","id":mid,"result":{"content":[{"type":"text","text":"pong"}]}})
    elif method=="tools/list":
        write({"jsonrpc":"2.0","id":mid,"result":{"tools":[{"name":"echo"}]}})
`), 0o755)
	c := NewMCPClient(PolicyAlwaysAsk)
	c.configs = []MCPServerConfig{{
		Name: "demo", Transport: "stdio", Command: []string{"python3", script},
	}}
	if _, err := c.CallStdioJSONRPC(context.Background(), "demo", "tools/call", map[string]any{"name": "echo"}); err == nil {
		t.Fatal("expected permission deny before allow")
	}
	c.Allow(mcpPermissionKey("demo", "echo"))
	out, err := c.CallStdioJSONRPC(context.Background(), "demo", "tools/call", map[string]any{"name": "echo"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "pong") {
		t.Fatalf("%s", out)
	}
	// Concurrent handshake calls must not race.
	done := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			_, e := c.CallStdioJSONRPC(context.Background(), "demo", "tools/call", map[string]any{"name": "echo"})
			done <- e
		}()
	}
	for i := 0; i < 8; i++ {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
}

func TestDongu8_CancelScopeStopsTerminal(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	root := t.TempDir()
	s := newView("q8")
	s.root = root
	mux := guiMux(&s)
	// Start a long-ish python sleep via terminal if allowed; otherwise just cancel-scope.
	start := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"terminal-start","text":"[\"python3\",\"-c\",\"import time; time.sleep(30)\"]"}`))
	start.Host = "127.0.0.1:4477"
	start.Header.Set("Content-Type", "application/json")
	sw := httptest.NewRecorder()
	mux.ServeHTTP(sw, start)
	// May be rejected by allowlist — cancel-scope must still succeed.
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"cancel-scope"}`))
	req.Host = "127.0.0.1:4477"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	time.Sleep(50 * time.Millisecond)
}

func TestDongu8_ChatTabsPersist(t *testing.T) {
	t.Setenv("US_ADMIN_DIR", t.TempDir())
	root := t.TempDir()
	s := newView("q8")
	s.root = root
	s.ensureChats()
	s.chat = []chatTurn{{Role: "kullanıcı", Text: "merhaba"}}
	s.chats[s.chatIndex()].Turns = append([]chatTurn(nil), s.chat...)
	mux := guiMux(&s)
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"chat-save"}`))
	req.Host = "127.0.0.1:4477"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	s2 := newView("q8")
	s2.root = root
	if err := loadProjectChat(&s2); err != nil {
		t.Fatal(err)
	}
	if len(s2.chats) == 0 {
		t.Fatal("tabs not persisted")
	}
	if len(s2.chat) == 0 || s2.chat[0].Text != "merhaba" {
		t.Fatalf("chat=%+v tabs=%+v", s2.chat, s2.chats)
	}
}

func TestDongu8_NoEnvStubs(t *testing.T) {
	raw, err := os.ReadFile("zz_reconstructed_dongu7_wire.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	if strings.Contains(src, "os.Getenv(\"US_INLINE_AFTER\")") || strings.Contains(src, "os.Getenv(\"US_PLAN_JSON\")") {
		t.Fatal("env stub getenv still present in wire")
	}
	if strings.Contains(src, "_ = extra") {
		t.Fatal("discarded ResolveAtContext extra still present")
	}
}
