package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gTree(t *testing.T) (string, string, *rootHandle) {
	t.Helper()
	b := t.TempDir()
	r := filepath.Join(b, "ancestor", "root")
	o := filepath.Join(b, "outside", "root")
	for _, p := range []string{r, o} {
		if e := os.MkdirAll(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	h, e := pinRoot(r)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { h.Close() })
	return r, o, h
}

func gPut(t *testing.T, p, s string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
}

func gGet(t *testing.T, p string) string {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

func gSwap(t *testing.T, r, o string) string {
	t.Helper()
	a := filepath.Dir(r)
	m := a + "-moved"
	if e := os.Rename(a, m); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(filepath.Dir(o), a); e != nil {
		t.Fatal(e)
	}
	return filepath.Join(m, "root")
}

func gReadRecord(t *testing.T, h *rootHandle, root, name string) changeRecord {
	t.Helper()
	var b []byte
	var err error
	if filepath.IsAbs(name) {
		b, err = os.ReadFile(name)
	} else {
		var ok bool
		b, ok, err = readPinned(h, root, name, maxBackupBytes*2)
		if err == nil && !ok {
			err = io.EOF
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	var rec changeRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestR13GRecordChange(t *testing.T) {
	r, o, h := gTree(t)
	gPut(t, filepath.Join(r, "victim.txt"), "inside")
	gPut(t, filepath.Join(o, "victim.txt"), "OUTSIDE_SENTINEL")
	name, err := gRecord(h, r, "victim.txt", []byte("next"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gReadRecord(t, h, r, name).Old) != "inside" {
		t.Fatal("positive record snapshot missing")
	}
	m := gSwap(t, r, o)
	name, err = gRecord(h, r, "victim.txt", []byte("after"))
	if err != nil {
		t.Fatal(err)
	}
	rec := gReadRecord(t, h, r, name)
	if string(rec.Old) == "OUTSIDE_SENTINEL" {
		t.Fatal("ESCAPE: recordChange snapshot used outside content")
	}
	if string(rec.Old) != "inside" {
		t.Fatalf("pinned record positive lost: %q", rec.Old)
	}
	if _, err := os.Stat(filepath.Join(o, changeHistoryDir)); !os.IsNotExist(err) {
		t.Fatal("ESCAPE: history written outside")
	}
	if _, err := os.Stat(filepath.Join(m, changeHistoryDir)); err != nil {
		t.Fatalf("pinned history positive missing: %v", err)
	}
	if gGet(t, filepath.Join(o, "victim.txt")) != "OUTSIDE_SENTINEL" {
		t.Fatal("ESCAPE: outside victim changed")
	}
}

func TestR13GUndoLastChange(t *testing.T) {
	r, o, h := gTree(t)
	gPut(t, filepath.Join(r, "victim.txt"), "old")
	if _, err := gRecord(h, r, "victim.txt", []byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := gWrite(h, r, "victim.txt", []byte("new")); err != nil {
		t.Fatal(err)
	}
	got, err := gUndo(h, r)
	if err != nil || got != "victim.txt" || gGet(t, filepath.Join(r, "victim.txt")) != "old" {
		t.Fatalf("positive undo %q %v %q", got, err, gGet(t, filepath.Join(r, "victim.txt")))
	}
	if _, err := gRecord(h, r, "victim.txt", []byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := gWrite(h, r, "victim.txt", []byte("new")); err != nil {
		t.Fatal(err)
	}
	gPut(t, filepath.Join(o, "victim.txt"), "OUTSIDE_SENTINEL")
	m := gSwap(t, r, o)
	if _, err := gUndo(h, r); err != nil {
		t.Fatalf("pinned undo: %v", err)
	}
	if gGet(t, filepath.Join(m, "victim.txt")) != "old" {
		t.Fatalf("pinned undo positive lost: %q", gGet(t, filepath.Join(m, "victim.txt")))
	}
	if gGet(t, filepath.Join(o, "victim.txt")) != "OUTSIDE_SENTINEL" {
		t.Fatal("ESCAPE: outside victim changed by undo")
	}
}

func TestR13GListing(t *testing.T) {
	// Name confinement only; this is not a content-leak measurement.
	for _, kind := range []string{"page", "names"} {
		t.Run(kind, func(t *testing.T) {
			r, o, h := gTree(t)
			gPut(t, filepath.Join(r, "inside.txt"), "in")
			gPut(t, filepath.Join(o, "OUTSIDENAME93847.txt"), "out")
			listed := func() []string {
				if kind == "page" {
					page, _, err := gPage(h, r, 0, 20)
					if err != nil {
						t.Fatal(err)
					}
					return page
				}
				return gNames(h, r)
			}
			if !strings.Contains(strings.Join(listed(), ","), "inside.txt") {
				t.Fatal("positive listing missing")
			}
			gSwap(t, r, o)
			got := strings.Join(listed(), ",")
			if strings.Contains(got, "OUTSIDENAME93847") {
				t.Fatalf("ESCAPE: listing named outside entry: %s", got)
			}
			if !strings.Contains(got, "inside.txt") {
				t.Fatalf("pinned listing positive lost: %s", got)
			}
		})
	}
}

func TestR13GOpenBeneath(t *testing.T) {
	r, o, h := gTree(t)
	gPut(t, filepath.Join(r, "victim.txt"), "inside")
	gPut(t, filepath.Join(o, "victim.txt"), "OUTSIDE_SENTINEL")
	f, err := gOpen(h, r, "victim.txt")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(f)
	f.Close()
	if err != nil || string(b) != "inside" {
		t.Fatalf("positive open %q %v", b, err)
	}
	gSwap(t, r, o)
	f, err = gOpen(h, r, "victim.txt")
	if err != nil {
		t.Fatal(err)
	}
	b, err = io.ReadAll(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "OUTSIDE_SENTINEL") {
		t.Fatal("ESCAPE: openBeneath read outside content")
	}
	if string(b) != "inside" {
		t.Fatalf("pinned open positive lost: %q", b)
	}
	if gGet(t, filepath.Join(o, "victim.txt")) != "OUTSIDE_SENTINEL" {
		t.Fatal("outside sentinel changed")
	}
}

func TestR13GWriteBeneath(t *testing.T) {
	r, o, h := gTree(t)
	gPut(t, filepath.Join(r, "victim.txt"), "inside")
	gPut(t, filepath.Join(o, "victim.txt"), "OUTSIDE_SENTINEL")
	if err := gWrite(h, r, "victim.txt", []byte("positive")); err != nil {
		t.Fatal(err)
	}
	if gGet(t, filepath.Join(r, "victim.txt")) != "positive" {
		t.Fatal("positive write missing")
	}
	m := gSwap(t, r, o)
	if err := gWrite(h, r, "victim.txt", []byte("fixed")); err != nil {
		t.Fatal(err)
	}
	if gGet(t, filepath.Join(o, "victim.txt")) != "OUTSIDE_SENTINEL" {
		t.Fatal("ESCAPE: writeBeneath changed outside sentinel")
	}
	if gGet(t, filepath.Join(m, "victim.txt")) != "fixed" {
		t.Fatal("pinned write positive lost")
	}
}

func TestR13GDeleteBeneath(t *testing.T) {
	r, o, h := gTree(t)
	gPut(t, filepath.Join(r, "victim.txt"), "inside")
	gPut(t, filepath.Join(o, "victim.txt"), "OUTSIDE_SENTINEL")
	if err := gDelete(h, r, "victim.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r, "victim.txt")); !os.IsNotExist(err) {
		t.Fatal("positive delete missing")
	}
	gPut(t, filepath.Join(r, "victim.txt"), "inside")
	m := gSwap(t, r, o)
	if err := gDelete(h, r, "victim.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(o, "victim.txt")); err != nil {
		t.Fatal("ESCAPE: deleteBeneath removed outside sentinel")
	}
	if gGet(t, filepath.Join(o, "victim.txt")) != "OUTSIDE_SENTINEL" {
		t.Fatal("ESCAPE: outside sentinel changed")
	}
	if _, err := os.Stat(filepath.Join(m, "victim.txt")); !os.IsNotExist(err) {
		t.Fatal("pinned delete positive lost")
	}
}

func gSourcePath(p string) string {
	if _, e := os.Stat(p + ".source"); e == nil {
		return p + ".source"
	}
	return p
}

func TestR13GWrapperSymbolsRemoved(t *testing.T) {
	banned := map[string]bool{
		"recordChange": true, "undoLastChange": true,
		"workspacePage": true, "workspaceNames": true,
		"openBeneath": true, "writeBeneath": true, "deleteBeneath": true,
	}
	files := []string{
		"change_history.go", "desk.go", "file_open_unix.go", "file_open_windows.go",
		"file_tools.go", "proposal.go", "proposal_batch.go", "repair_loop.go",
		"model_actions.go", "source_range.go", "run.go", "project_test_runner.go",
		"transaction_recovery.go", "session_root.go",
	}
	for _, path := range files {
		src := gSourcePath(path)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), src, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if fn, ok := n.(*ast.FuncDecl); ok && banned[fn.Name.Name] {
				t.Errorf("%s still defines %s", path, fn.Name.Name)
			}
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && banned[id.Name] {
					t.Errorf("%s still calls %s", path, id.Name)
				}
			}
			return true
		})
	}
}
