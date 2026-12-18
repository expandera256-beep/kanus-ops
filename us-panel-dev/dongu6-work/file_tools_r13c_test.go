package main

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func r13cWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func r13cLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
			t.Skip("Windows symlink privilege unavailable (1314)")
		}
		t.Fatalf("barrier: symlink: %v", err)
	}
}
func r13cSwap(t *testing.T, base, outside string) {
	t.Helper()
	if err := os.Rename(filepath.Join(base, "parent"), filepath.Join(base, "old")); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(5)) {
			t.Skip("Windows ancestor rename explicitly refused (5); escape NOT TESTED")
		}
		t.Fatalf("barrier: rename: %v", err)
	}
	r13cLink(t, filepath.Dir(outside), filepath.Join(base, "parent"))
	b, err := os.ReadFile(filepath.Join(base, "parent", "ws", "victim.txt"))
	if err != nil || string(b) != "r13cOutsideCanary729631" {
		t.Fatalf("barrier: ineffective ancestor swap: %q %v", b, err)
	}
}
func r13cTree(t *testing.T) (base, ws, out string) {
	t.Helper()
	base = t.TempDir()
	ws, out = filepath.Join(base, "parent", "ws"), filepath.Join(base, "out", "ws")
	for _, d := range []string{ws, out} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	r13cWrite(t, filepath.Join(ws, "victim.txt"), "inside")
	r13cWrite(t, filepath.Join(ws, "control.txt"), "r13cPositiveMarker")
	r13cWrite(t, filepath.Join(out, "victim.txt"), "r13cOutsideCanary729631")
	return
}

// Every refusal case also requires a positive content hit on the SAME pin.
// Generic errors / an inoperative search must not become a security PASS.
func TestR13cFindConfinement(t *testing.T) {
	for _, kind := range []string{"inside-control", "leaf-symlink", "leaf-hardlink", "leaf-swap", "ancestor-swap"} {
		t.Run(kind, func(t *testing.T) {
			base, ws, out := r13cTree(t)
			s := &session{root: ws}
			h, _, err := s.pinnedRoot()
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			if kind == "leaf-swap" || kind == "ancestor-swap" {
				s.findInFolder("inside")
				if !strings.Contains(strings.Join(s.hits, "\n"), "inside") {
					t.Fatalf("initial positive control: %v", s.hits)
				}
			}
			switch kind {
			case "inside-control":
				r13cWrite(t, filepath.Join(ws, "victim.txt"), "r13cOutsideCanary729631")
			case "leaf-symlink":
				r13cLink(t, filepath.Join(out, "victim.txt"), filepath.Join(ws, "link.txt"))
			case "leaf-hardlink":
				if err := os.Link(filepath.Join(out, "victim.txt"), filepath.Join(ws, "link.txt")); err != nil {
					t.Fatalf("barrier: hardlink: %v", err)
				}
			case "leaf-swap":
				if err := os.Rename(filepath.Join(ws, "victim.txt"), filepath.Join(ws, "old.txt")); err != nil {
					t.Fatal(err)
				}
				r13cLink(t, filepath.Join(out, "victim.txt"), filepath.Join(ws, "victim.txt"))
			case "ancestor-swap":
				r13cSwap(t, base, out)
			}
			s.findInFolder("r13cOutsideCanary729631")
			found := strings.Contains(strings.Join(s.hits, "\n"), "r13cOutsideCanary729631")
			if kind == "inside-control" && !found {
				t.Fatalf("in-root content not found: %v", s.hits)
			}
			if kind != "inside-control" && found {
				t.Fatalf("outside canary returned: %v", s.hits)
			}
			for i := 0; i < 2; i++ {
				s.findInFolder("r13cPositiveMarker")
				if !strings.Contains(strings.Join(s.hits, "\n"), "r13cPositiveMarker") {
					t.Fatalf("same-pin positive control %d failed: %v", i, s.hits)
				}
			}
		})
	}
}

// Documents why a fresh pinRoot after ancestor-swap is unsuitable for an existing pin.
// The production recordChange wrapper was removed; this control recreates that pattern.
func TestR13cHistoryWrapperRepins(t *testing.T) {
	base, ws, out := r13cTree(t)
	ft, err := newFileTools(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer ft.Close()
	r13cSwap(t, base, out)
	record, err := r13gFreshPinRecordChange(ws, "victim.txt", []byte("next"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	var rec changeRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	if string(rec.Old) != "r13cOutsideCanary729631" {
		t.Fatalf("wrapper did not demonstrate re-pin: %q", rec.Old)
	}
	if _, err := os.Stat(filepath.Join(out, changeHistoryDir)); err != nil {
		t.Fatalf("wrapper history absent outside: %v", err)
	}
}
func TestR13cHistorySameWritePin(t *testing.T) {
	base, ws, out := r13cTree(t)
	ft, err := newFileTools(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer ft.Close()
	pin := ft.root
	r13cSwap(t, base, out)
	record, err := recordChangeAt(ft.root, ft.Root, "victim.txt", []byte("next"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.IsAbs(record) {
		t.Fatal("history cleanup name must be relative")
	}
	if err := ft.Write("victim.txt", []byte("next")); err != nil {
		t.Fatal(err)
	}
	if ft.root != pin {
		t.Fatal("write pin changed")
	}
	b, ok, err := readPinned(pin, ws, record, maxBackupBytes*2)
	if err != nil || !ok {
		t.Fatalf("history read: %v %v", ok, err)
	}
	var rec changeRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	if string(rec.Old) != "inside" {
		t.Fatalf("wrong snapshot: %q", rec.Old)
	}
	b, err = os.ReadFile(filepath.Join(base, "old", "ws", "victim.txt"))
	if err != nil || string(b) != "next" {
		t.Fatalf("pinned write: %q %v", b, err)
	}
	b, err = os.ReadFile(filepath.Join(out, "victim.txt"))
	if err != nil || string(b) != "r13cOutsideCanary729631" {
		t.Fatalf("outside changed: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(out, changeHistoryDir)); !os.IsNotExist(err) {
		t.Fatalf("outside history: %v", err)
	}
	if err := deleteBeneathAt(pin, record); err != nil {
		t.Fatal(err)
	}
}

// Structural guard ties the runtime At test to the actual repair call site.
func TestR13cRepairHistoryCallUsesWritePin(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "repair_loop.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		id, ok := c.Fun.(*ast.Ident)
		if !ok {
			return true
		}
		if id.Name == "recordChange" {
			t.Error("repair re-pins through recordChange")
		}
		if id.Name != "recordChangeAt" {
			return true
		}
		calls++
		for i, want := range []string{"root", "Root"} {
			if len(c.Args) <= i {
				t.Fatal("missing pin argument")
			}
			sel, ok := c.Args[i].(*ast.SelectorExpr)
			if !ok {
				t.Fatal("not a fileTools pin selector")
			}
			recv, ok := sel.X.(*ast.Ident)
			if !ok || recv.Name != "ft" || sel.Sel.Name != want {
				t.Fatalf("argument %d must use ft.%s", i, want)
			}
		}
		return true
	})
	if calls != 1 {
		t.Fatalf("recordChangeAt calls: %d, want 1", calls)
	}
}

func TestR13cFindAncestorListingPinned(t *testing.T) {
	base, ws, out := r13cTree(t)
	r13cWrite(t, filepath.Join(out, "r13cOutsideName.txt"), "outside")
	s := &session{root: ws}
	h, _, err := s.pinnedRoot()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	r13cSwap(t, base, out)
	s.findInFolder("r13cOutsideName")
	if strings.Contains(strings.Join(s.hits, "\n"), "r13cOutsideName") {
		t.Fatalf("enumerated outside tree: %v", s.hits)
	}
	s.findInFolder("r13cPositiveMarker")
	if !strings.Contains(strings.Join(s.hits, "\n"), "r13cPositiveMarker") {
		t.Fatalf("pinned content unavailable: %v", s.hits)
	}
}

func TestR13cProposalHistoryPinCallSites(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "proposal_batch.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	// r13d added a checkProposalVersion entry and rollback/journal cleanup.
	// Scope this guard to the actual apply entry; every cleanup must still use h.
	var apply ast.Node
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == "applyProposalBatch" {
			apply = fn
		}
	}
	if apply == nil {
		t.Fatal("apply entry missing")
	}
	pins, records, cleanups := 0, 0, 0
	ast.Inspect(apply, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := c.Fun.(*ast.Ident); ok {
			switch id.Name {
			case "pinRoot":
				pins++
			case "recordChange":
				t.Error("proposal re-pins history")
			case "recordChangeAt", "deleteBeneathAt":
				if len(c.Args) == 0 {
					t.Fatal("missing pin")
				}
				h, ok := c.Args[0].(*ast.Ident)
				if !ok || h.Name != "h" {
					t.Fatal("proposal must reuse h")
				}
				if id.Name == "recordChangeAt" {
					records++
				} else {
					cleanups++
				}
			}
		}
		if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Remove" && len(c.Args) > 0 {
			if arg, ok := c.Args[0].(*ast.SelectorExpr); ok && arg.Sel.Name == "record" {
				t.Error("history cleanup uses ambient path")
			}
		}
		return true
	})
	if pins != 1 || records != 1 || cleanups != 4 {
		t.Fatalf("pin/record/cleanup calls = %d/%d/%d", pins, records, cleanups)
	}
}

type r13cTransport func(*http.Request) (*http.Response, error)

func (f r13cTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Exercise the real askFix request builder with an in-memory transport only.
func TestR13cAskFixPinnedListing(t *testing.T) {
	base, ws, out := r13cTree(t)
	r13cWrite(t, filepath.Join(ws, "insideOnly.go"), "package main // r13cRepairInsideMarker")
	r13cWrite(t, filepath.Join(out, "outsideOnly.go"), "package main // r13cRepairOutsideMarker")
	ft, err := newFileTools(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer ft.Close()
	r13cSwap(t, base, out)
	calls := 0
	l := &repairLoop{Endpoint: "http://r13c.invalid", Client: &http.Client{Transport: r13cTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		b, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "r13cRepairInsideMarker") {
			t.Errorf("pinned Go file missing from prompt: %s", b)
		}
		if strings.Contains(string(b), "r13cRepairOutsideMarker") || strings.Contains(string(b), "outsideOnly.go") {
			t.Errorf("outside tree in prompt: %s", b)
		}
		body := `{"choices":[{"message":{"content":"{\"files\":[{\"path\":\"insideOnly.go\",\"content\":\"package main\"}]}"}}]}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	for i := 0; i < 2; i++ {
		if _, err := l.askFix(context.Background(), ft, repairStep{}); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("mock transport calls %d", calls)
	}
}
