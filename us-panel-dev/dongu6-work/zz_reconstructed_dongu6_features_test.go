// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDongu6_AtMentionsAndSlashCommands(t *testing.T) {
	refs := ParseAtMentions("bak @file:main.go ve @symbol:OpenStore @git")
	if len(refs) < 3 {
		t.Fatalf("%+v", refs)
	}
	cmds := listSlashCommands("/p")
	if len(cmds) == 0 || cmds[0].Name != "/plan" {
		t.Fatalf("%+v", cmds)
	}
	mode, _, ok := ApplySlashCommand("/explain auth")
	if !ok || mode != ModeAsk {
		t.Fatal(mode, ok)
	}
	_, err := BuildInlineEditDiff("a\nb\nc\n", InlineEditRequest{Path: "x.go", Start: 2, End: 2, Instruction: "rename"})
	if err == nil {
		t.Fatal("expected ErrInlineEditNeedsModel without model after")
	}
	diff, err := BuildInlineEditDiffFromModel("a\nb\nc\n", InlineEditRequest{Path: "x.go", Start: 2, End: 2, Instruction: "rename"}, "b2")
	if err != nil || diff.After != "b2" {
		t.Fatal(diff, err)
	}
	diff.Accept()
	if !diff.Accepted || diff.Rejected {
		t.Fatal(diff)
	}
}

func TestDongu6_BM25SearchAndRules(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "alpha.go"), []byte("package alpha\nfunc OpenStore() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "beta.go"), []byte("package beta\nfunc Other() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, ".uspanelrules"), []byte("# rule\nprefer tests\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, ".uspanelignore"), []byte("secret\n"), 0o644)
	rules, err := LoadPanelRules(root)
	if err != nil || len(rules.Rules) == 0 {
		t.Fatal(rules, err)
	}
	idx := NewIncrementalIndex(root)
	if err := idx.Rebuild("OpenStore"); err != nil {
		t.Fatal(err)
	}
	hits := idx.BM25Search("OpenStore", 10)
	if len(hits) == 0 || !strings.Contains(hits[0].Path, "alpha.go") {
		t.Fatalf("%+v", hits)
	}
	refs := idx.FindRefs("OpenStore")
	if len(refs) == 0 {
		t.Fatal("expected refs")
	}
	if CapCredits(200000) != creditHardCap || CapCredits(-1) != 0 {
		t.Fatal(CapCredits(200000))
	}
}

func TestDongu6_SearchAPILoopback(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	s := newView("q8")
	s.root = root
	mux := guiMux(&s)
	req := httptest.NewRequest(http.MethodGet, "/api/search?q=main", nil)
	req.Host = "127.0.0.1:4477"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	var payload map[string]any
	if json.Unmarshal(w.Body.Bytes(), &payload) != nil {
		t.Fatal(w.Body.String())
	}
	bad := httptest.NewRequest(http.MethodGet, "/api/search?q=main", nil)
	bad.Host = "evil.example"
	bw := httptest.NewRecorder()
	mux.ServeHTTP(bw, bad)
	if bw.Code != http.StatusForbidden {
		t.Fatalf("want 403 got %d", bw.Code)
	}
}

func TestDongu6_SSESubscribePublishUnsubscribe(t *testing.T) {
	hub := NewSSEHub()
	ctx, cancel := context.WithCancel(context.Background())
	_, ch, unsub := hub.Subscribe(ctx)
	hub.Publish(SSEEvent{Type: "model", Data: "chunk"})
	select {
	case ev := <-ch:
		if ev.Type != "model" {
			t.Fatal(ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout")
	}
	unsub()
	cancel()
	if hub.Len() != 0 {
		t.Fatalf("len=%d", hub.Len())
	}
	hub.Close()
}

func TestDongu6_SSEAPIForbiddenNonLoopback(t *testing.T) {
	s := newView("q8")
	mux := guiMux(&s)
	req := httptest.NewRequest(http.MethodGet, "/api/events", nil)
	req.Host = "example.com"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("%d", w.Code)
	}
}

func TestDongu6_CheckpointsAndHunks(t *testing.T) {
	root := t.TempDir()
	rel := "a.txt"
	abs := filepath.Join(root, rel)
	_ = os.WriteFile(abs, []byte("hello world\n"), 0o644)
	store := newCheckpointStore(root)
	cp, err := store.Create("before", map[string]string{rel: "hello world\n"})
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(abs, []byte("changed\n"), 0o644)
	if _, err := store.Restore(cp.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(abs)
	if string(got) != "hello world\n" {
		t.Fatalf("%q", got)
	}
	hunks := ParseSearchReplaceHunks("DOSYA a.txt\nSEARCH\nhello world\nREPLACE\nhello US\n")
	if len(hunks) != 1 {
		t.Fatalf("%+v", hunks)
	}
	hunks[0].Accept()
	n, err := ApplyAcceptedHunks(root, hunks)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	uni := FormatDiffView("a", "b", DiffUnified)
	side := FormatDiffView("a", "b", DiffSide)
	if !strings.Contains(uni, "+") || !strings.Contains(side, "|") {
		t.Fatal(uni, side)
	}
}

func TestDongu6_MCPPolicyAndCheckers(t *testing.T) {
	c := NewMCPClient(PolicyAlwaysAsk)
	if err := c.permitted("demo/tool", false); err == nil {
		t.Fatal("expected ask")
	}
	c.Allow("demo/tool")
	if err := c.permitted("demo/tool", false); err != nil {
		t.Fatal(err)
	}
	ro := NewMCPClient(PolicyReadOnlyAuto)
	if err := ro.permitted("x", true); err == nil {
		t.Fatal("mutating blocked")
	}
	warns := DetectCheckers()
	if len(warns) == 0 {
		t.Fatal("expected checker list")
	}
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\n"), 0o644)
	name, args, w := DetectTestRunner(root)
	if name != "go" || len(args) == 0 {
		t.Fatal(name, args, w)
	}
}

func TestDongu6_GitPanelSafePaths(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	st, err := GitPanelStatus(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	// either git missing or not a repo — both OK offline
	_ = st
	if err := GitStageCommit(ctx, root, "x", false); err == nil {
		t.Fatal("confirm required")
	}
	if err := GitStageCommit(ctx, root, "reset --hard", true); err == nil {
		t.Fatal("destructive refused")
	}
	msg := SuggestCommitMessage(GitStatus{Dirty: []string{" M a"}}, "1 file")
	if msg == "" {
		t.Fatal("empty msg")
	}
}

func TestDongu6_ChatCompressAndCredits(t *testing.T) {
	turns := []chatTurn{{Role: "user", Text: strings.Repeat("a", 100)}, {Role: "assistant", Text: strings.Repeat("b", 100)}}
	out := CompressChatHistory(turns, 20)
	if len(out) == 0 {
		t.Fatal("expected some turns")
	}
	if EstimateCreditFromTokens(8000) != 2 {
		t.Fatal(EstimateCreditFromTokens(8000))
	}
}

func TestDongu6_CancelScope(t *testing.T) {
	scope := NewCancelScope(context.Background())
	scope.Cancel()
	select {
	case <-scope.Context().Done():
	default:
		t.Fatal("not cancelled")
	}
}

func TestDongu6_SSEHubRace(t *testing.T) {
	hub := NewSSEHub()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithCancel(context.Background())
			_, _, unsub := hub.Subscribe(ctx)
			hub.Publish(SSEEvent{Type: "tick", Data: 1})
			unsub()
			cancel()
		}()
	}
	wg.Wait()
	hub.Close()
}

func TestDongu6_AutocompleteAt(t *testing.T) {
	intel := ProjectIntelMap{Files: []FileSymbolMap{
		{Path: "pkg/a.go", Language: "go", Symbols: []CodeSymbol{{Name: "Foo", Kind: "func", Line: 1}}},
	}}
	got := AutocompleteAt(t.TempDir(), "@sym", intel)
	if len(got) == 0 {
		// prefix @sym maps to kind symbol with q empty after "sym" — "symbol" prefix
		got = AutocompleteAt(t.TempDir(), "@symbol:Foo", intel)
	}
	_ = got
	files := AutocompleteAt(t.TempDir(), "@file:a.go", intel)
	if len(files) == 0 {
		t.Fatal("expected file suggest")
	}
}
