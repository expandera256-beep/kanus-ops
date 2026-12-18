package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const r13dCanary = "r13dOutsideCanary67103"

func r13dWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func r13dRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func r13dPin(t *testing.T, root string) *rootHandle {
	t.Helper()
	h, err := pinRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	return h
}
func r13dSwap(t *testing.T, root, outside string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("native Windows ancestor-swap NOT TESTED")
	}
	parent := filepath.Dir(root)
	moved := parent + "-pinned"
	if err := os.Rename(parent, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), parent); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(moved, filepath.Base(root))
}
func r13dFile(path, old, new string, existed bool) proposedFile {
	return proposedFile{Path: path, Old: old, New: new, Existed: existed, OldHash: hashContent([]byte(old))}
}

// Success on the attacker-controlled OldHash is a concrete outside-read oracle.
// Rejection must have the access-rejection diagnostic, not an arbitrary error.
func TestR13DVersionLinksAndSwap(t *testing.T) {
	for _, mode := range []string{"inside", "symlink", "hardlink", "leaf-swap", "ancestor-swap"} {
		t.Run(mode, func(t *testing.T) {
			root, outside := r13dRoot(t), r13dRoot(t)
			r13dWrite(t, filepath.Join(root, "a.txt"), "inside")
			r13dWrite(t, filepath.Join(outside, "a.txt"), r13dCanary)
			h := r13dPin(t, root)
			old := "inside"
			switch mode {
			case "symlink", "leaf-swap":
				if err := os.Remove(filepath.Join(root, "a.txt")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(outside, "a.txt"), filepath.Join(root, "a.txt")); err != nil {
					t.Fatal(err)
				}
				old = r13dCanary
			case "hardlink":
				if err := os.Remove(filepath.Join(root, "a.txt")); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(filepath.Join(outside, "a.txt"), filepath.Join(root, "a.txt")); err != nil {
					t.Fatal(err)
				}
				old = r13dCanary
			case "ancestor-swap":
				r13dSwap(t, root, outside)
			}
			_, err := checkProposalVersionAt(h, root, r13dFile("a.txt", old, "new", true))
			if mode == "inside" || mode == "ancestor-swap" {
				if err != nil {
					t.Fatalf("pinned positive control: %v", err)
				}
			} else {
				if err == nil {
					t.Fatal("outside hash accepted")
				}
				if !strings.Contains(err.Error(), "dosya erişilemiyor") {
					t.Fatalf("unexpected error is not a security pass: %v", err)
				}
				r13dLinkError(t, err, mode == "hardlink")
			}
		})
	}
}

func TestR13DVersionNewAndSize(t *testing.T) {
	root := r13dRoot(t)
	h := r13dPin(t, root)
	f := r13dFile("new.txt", "", "new", false)
	if _, err := checkProposalVersionAt(h, root, f); err != nil {
		t.Fatal(err)
	}
	r13dWrite(t, filepath.Join(root, "new.txt"), "exists")
	if _, err := checkProposalVersionAt(h, root, f); err == nil {
		t.Fatal("existing new file accepted")
	}
	r13dWrite(t, filepath.Join(root, "large.txt"), strings.Repeat("x", maxBackupBytes+1))
	f = r13dFile("large.txt", "x", "new", true)
	if _, err := checkProposalVersionAt(h, root, f); err == nil || !strings.Contains(err.Error(), "dosya erişilemiyor") {
		t.Fatalf("size: %v", err)
	}
}

// The injected writer retains the apply pin across the ancestor swap.
func TestR13DReadbackAndRollbackAncestor(t *testing.T) {
	for _, rollback := range []bool{false, true} {
		t.Run(map[bool]string{false: "readback", true: "rollback"}[rollback], func(t *testing.T) {
			root, outside := r13dRoot(t), r13dRoot(t)
			r13dWrite(t, filepath.Join(root, "a.txt"), "old")
			outsideBody := r13dCanary
			if rollback {
				outsideBody = "new"
			}
			r13dWrite(t, filepath.Join(outside, "a.txt"), outsideBody)
			r13dWrite(t, filepath.Join(outside, transactionDir, "active.json"), r13dCanary)
			moved := ""
			_, err := applyProposalBatch(root, []proposedFile{r13dFile("a.txt", "old", "new", true)}, func(h *rootHandle, root, rel string, b []byte) error {
				moved = r13dSwap(t, root, outside)
				if err := writeModelFileAt(h, root, rel, b); err != nil {
					return err
				}
				if rollback {
					return errors.New("injected write failure")
				}
				return nil
			})
			if moved == "" {
				t.Fatalf("writer not reached: %v", err)
			}
			if rollback {
				if err == nil || !strings.Contains(err.Error(), "önceki yazımlar geri alındı") {
					t.Fatalf("rollback incomplete: %v", err)
				}
				if got := r13dRead(t, filepath.Join(moved, "a.txt")); got != "old" {
					t.Fatalf("inside not restored: %q", got)
				}
			} else {
				if err != nil {
					t.Fatalf("readback must use inside pin: %v", err)
				}
				if got := r13dRead(t, filepath.Join(moved, "a.txt")); got != "new" {
					t.Fatalf("inside write lost: %q", got)
				}
			}
			if got := r13dRead(t, filepath.Join(outside, "a.txt")); got != outsideBody {
				t.Fatalf("outside target changed: %q", got)
			}
			if got := r13dRead(t, filepath.Join(outside, transactionDir, "active.json")); got != r13dCanary {
				t.Fatal("outside journal changed")
			}
			if _, e := os.Lstat(filepath.Join(moved, transactionDir, "active.json")); !os.IsNotExist(e) {
				t.Fatalf("inside journal not removed: %v", e)
			}
		})
	}
}

func TestR13DRollbackDeleteAncestor(t *testing.T) {
	root, outside := r13dRoot(t), r13dRoot(t)
	r13dWrite(t, filepath.Join(outside, "new.txt"), "new")
	moved := ""
	_, err := applyProposalBatch(root, []proposedFile{r13dFile("new.txt", "", "new", false)}, func(h *rootHandle, root, rel string, b []byte) error {
		moved = r13dSwap(t, root, outside)
		if err := writeModelFileAt(h, root, rel, b); err != nil {
			return err
		}
		return errors.New("injected")
	})
	if moved == "" || err == nil || !strings.Contains(err.Error(), "önceki yazımlar geri alındı") {
		t.Fatalf("rollback: %v", err)
	}
	if _, e := os.Lstat(filepath.Join(moved, "new.txt")); !os.IsNotExist(e) {
		t.Fatalf("inside new file not removed: %v", e)
	}
	if got := r13dRead(t, filepath.Join(outside, "new.txt")); got != "new" {
		t.Fatal("outside deleted/changed")
	}
}

func TestR13DRecoveryPinned(t *testing.T) {
	for _, mode := range []string{"inside", "ancestor-swap", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			root, outside := r13dRoot(t), r13dRoot(t)
			h := r13dPin(t, root)
			items := []proposalBatchItem{{file: r13dFile("a.txt", "old", "new", true)}, {file: r13dFile("b.txt", "", "new", false)}}
			if err := beginTransactionAt(h, root, items); err != nil {
				t.Fatal(err)
			}
			r13dWrite(t, filepath.Join(root, "a.txt"), "new")
			r13dWrite(t, filepath.Join(root, "b.txt"), "new")
			r13dWrite(t, filepath.Join(outside, "a.txt"), "new")
			r13dWrite(t, filepath.Join(outside, "b.txt"), "new")
			// A valid copied journal would let ambient recovery overwrite/delete outside.
			r13dWrite(t, filepath.Join(outside, transactionDir, "active.json"), r13dRead(t, transactionPath(root)))
			actual := root
			if mode == "ancestor-swap" {
				actual = r13dSwap(t, root, outside)
			}
			if mode == "symlink" {
				if err := os.Remove(filepath.Join(root, "a.txt")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(outside, "a.txt"), filepath.Join(root, "a.txt")); err != nil {
					t.Fatal(err)
				}
			}
			err := recoverProposalBatchAt(h, root)
			if mode == "symlink" {
				if err == nil || !strings.Contains(err.Error(), "dosya dışarıdan değişmiş: a.txt") {
					t.Fatalf("unexpected error: %v", err)
				}
				r13dLinkError(t, err, false)
				if !pendingTransactionAt(h, root) {
					t.Fatal("conflict journal removed")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if got := r13dRead(t, filepath.Join(actual, "a.txt")); got != "old" {
					t.Fatalf("inside restore failed: %q", got)
				}
				if _, e := os.Lstat(filepath.Join(actual, "b.txt")); !os.IsNotExist(e) {
					t.Fatalf("inside delete failed: %v", e)
				}
				if pendingTransactionAt(h, root) {
					t.Fatal("inside journal retained")
				}
			}
			for _, name := range []string{"a.txt", "b.txt"} {
				if got := r13dRead(t, filepath.Join(outside, name)); got != "new" {
					t.Fatalf("outside changed: %s %q", name, got)
				}
			}
			if _, e := os.Stat(filepath.Join(outside, transactionDir, "active.json")); e != nil {
				t.Fatalf("outside journal deleted: %v", e)
			}
		})
	}
}

func TestR13DJournalExclusiveAndPinned(t *testing.T) {
	for _, swap := range []bool{false, true} {
		t.Run(map[bool]string{false: "inside", true: "ancestor-swap"}[swap], func(t *testing.T) {
			root, outside := r13dRoot(t), r13dRoot(t)
			h := r13dPin(t, root)
			actual := root
			if swap {
				actual = r13dSwap(t, root, outside)
			}
			items := []proposalBatchItem{{file: r13dFile("a.txt", "", "new", false)}}
			if err := beginTransactionAt(h, root, items); err != nil {
				t.Fatal(err)
			}
			before := r13dRead(t, filepath.Join(actual, transactionDir, "active.json"))
			if !pendingTransactionAt(h, root) {
				t.Fatal("pending false")
			}
			if err := beginTransactionAt(h, root, items); err == nil {
				t.Fatal("exclusive guard lost")
			}
			if got := r13dRead(t, filepath.Join(actual, transactionDir, "active.json")); got != before {
				t.Fatal("journal overwritten")
			}
			if swap {
				if _, e := os.Stat(filepath.Join(outside, transactionDir, "active.json")); !os.IsNotExist(e) {
					t.Fatalf("journal created outside: %v", e)
				}
			}
		})
	}
	root, outside := r13dRoot(t), r13dRoot(t)
	h := r13dPin(t, root)
	if err := os.Symlink(outside, filepath.Join(root, transactionDir)); err != nil {
		t.Fatal(err)
	}
	if err := beginTransactionAt(h, root, []proposalBatchItem{{file: r13dFile("a.txt", "", "new", false)}}); err == nil {
		t.Fatal("journal symlink accepted")
	}
	if !pendingTransactionAt(h, root) {
		t.Fatal("unexpected error must conservatively block")
	}
}

// These tests are listing confinement, not content-read tests.
func TestR13DWorkspaceListingPinned(t *testing.T) {
	for _, mode := range []string{"inside", "ancestor-swap", "leaf-symlink"} {
		t.Run(mode, func(t *testing.T) {
			root, outside := r13dRoot(t), r13dRoot(t)
			r13dWrite(t, filepath.Join(root, "inside.txt"), "in")
			r13dWrite(t, filepath.Join(outside, r13dCanary+".txt"), "out")
			h := r13dPin(t, root)
			if mode == "ancestor-swap" {
				r13dSwap(t, root, outside)
			}
			if mode == "leaf-symlink" {
				if err := os.Symlink(filepath.Join(outside, r13dCanary+".txt"), filepath.Join(root, "outside-link.txt")); err != nil {
					t.Fatal(err)
				}
			}
			page, more, err := workspacePageAt(h, root, 0, 20)
			if err != nil || more {
				t.Fatalf("page: %v %v", err, more)
			}
			names := workspaceNamesAt(h, root)
			for name, got := range map[string][]string{"page": page, "names": names} {
				t.Run(name, func(t *testing.T) {
					if strings.Join(got, ",") != "inside.txt" {
						t.Fatalf("listing escaped or positive name lost: %q", got)
					}
				})
			}
		})
	}
}

func TestR13DWorkspaceBoundsAndDepth(t *testing.T) {
	root := r13dRoot(t)
	r13dWrite(t, filepath.Join(root, "a.txt"), "a")
	r13dWrite(t, filepath.Join(root, "b", "c.txt"), "c")
	r13dWrite(t, filepath.Join(root, ".git", "hidden"), "h")
	h := r13gPin(t, root)
	page, more, err := workspacePageAt(h, root, 1, 1)
	if err != nil || !more || strings.Join(page, ",") != "b/" {
		t.Fatalf("page bounds: %q %v %v", page, more, err)
	}
	if _, _, err := workspacePageAt(h, root, -1, 2); err == nil {
		t.Fatal("negative offset")
	}
	outside := r13dRoot(t)
	link := filepath.Join(r13dRoot(t), "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := pinRoot(link); err == nil {
		t.Fatal("symlink root must not pin")
	}
	deep := filepath.Join(root, "d1", "d2", "d3", "d4", "d5", "d6", "d7", "x.txt")
	r13dWrite(t, deep, "x")
	if got := strings.Join(workspaceNamesAt(h, root), ","); strings.Contains(got, "d7") || strings.Contains(got, ".git") {
		t.Fatalf("depth/skip changed: %s", got)
	}
}

func TestR13DRegressionPinCallSites(t *testing.T) {
	for _, guard := range []struct{ file, fn, call string }{{"desk.go", "findInFolder", "walkPinned"}, {"repair_loop.go", "Run", "recordChangeAt"}, {"repair_loop.go", "askFix", "walkPinned"}, {"proposal_batch.go", "applyProposalBatch", "recordChangeAt"}} {
		f, err := parser.ParseFile(token.NewFileSet(), guard.file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Name.Name != guard.fn {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					if id, ok := c.Fun.(*ast.Ident); ok && id.Name == guard.call {
						found = true
					}
				}
				return true
			})
		}
		if !found {
			t.Fatalf("%s %s lost %s", guard.file, guard.fn, guard.call)
		}
	}
}

func TestR13DReadbackLeafLinks(t *testing.T) {
	for _, mode := range []string{"symlink", "hardlink", "leaf-swap"} {
		t.Run(mode, func(t *testing.T) {
			root, outside := r13dRoot(t), r13dRoot(t)
			r13dWrite(t, filepath.Join(root, "a.txt"), "old")
			r13dWrite(t, filepath.Join(outside, "a.txt"), "new")
			reached := false
			_, err := applyProposalBatch(root, []proposedFile{r13dFile("a.txt", "old", "new", true)}, func(h *rootHandle, root, rel string, b []byte) error {
				full := filepath.Join(root, rel)
				reached = true
				if err := writeModelFileAt(h, root, rel, b); err != nil {
					return err
				}
				if e := os.Remove(full); e != nil {
					t.Fatal(e)
				}
				if mode == "hardlink" {
					if e := os.Link(filepath.Join(outside, "a.txt"), full); e != nil {
						t.Fatal(e)
					}
				} else {
					if e := os.Symlink(filepath.Join(outside, "a.txt"), full); e != nil {
						t.Fatal(e)
					}
				}
				return nil
			})
			if !reached {
				t.Fatalf("writer not reached: %v", err)
			}
			if err == nil {
				t.Fatal("outside readback accepted")
			}
			if !strings.Contains(err.Error(), "geri alma tamamlanamadı") {
				t.Fatalf("unexpected error is not security pass: %v", err)
			}
			r13dLinkError(t, err, mode == "hardlink")
			if got := r13dRead(t, filepath.Join(outside, "a.txt")); got != "new" {
				t.Fatalf("outside changed: %q", got)
			}
			if !pendingTransaction(root) {
				t.Fatal("conflict journal lost")
			}
		})
	}
}

func r13dRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "ancestor", "root")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestR13DJournalRejectsLinks(t *testing.T) {
	for _, mode := range []string{"symlink", "hardlink"} {
		t.Run(mode, func(t *testing.T) {
			root, outside := r13dRoot(t), r13dRoot(t)
			items := []proposalBatchItem{{file: r13dFile("a.txt", "old", "new", true)}}
			if err := beginTransaction(outside, items); err != nil {
				t.Fatal(err)
			}
			// Match the serialized root label so an unsafe journal open can reach restore.
			data := strings.ReplaceAll(r13dRead(t, transactionPath(outside)), outside, root)
			r13dWrite(t, transactionPath(outside), data)
			r13dWrite(t, filepath.Join(root, "a.txt"), "new")
			if err := os.Mkdir(filepath.Join(root, transactionDir), 0700); err != nil {
				t.Fatal(err)
			}
			if mode == "symlink" {
				if err := os.Symlink(transactionPath(outside), transactionPath(root)); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.Link(transactionPath(outside), transactionPath(root)); err != nil {
					t.Fatal(err)
				}
			}
			err := recoverProposalBatch(root)
			if err == nil || !strings.Contains(err.Error(), "işlem kaydı okunamıyor") {
				t.Fatalf("outside journal accepted/unexpected error: %v", err)
			}
			r13dLinkError(t, err, mode == "hardlink")
			if got := r13dRead(t, filepath.Join(root, "a.txt")); got != "new" {
				t.Fatalf("untrusted journal restored inside file: %q", got)
			}
			if got := r13dRead(t, transactionPath(outside)); got != data {
				t.Fatal("outside journal changed")
			}
		})
	}
}

// A generic IO failure is not evidence of a rejected link. Require the backend
// escape sentinel or its explicit hard-link diagnostic, plus positive controls.
func r13dLinkError(t *testing.T, err error, hardlink bool) {
	t.Helper()
	if hardlink {
		if err == nil || !strings.Contains(err.Error(), "hard link") {
			t.Fatalf("not a hard-link rejection: %v", err)
		}
	} else {
		if !errors.Is(err, errFileToolEscape) {
			t.Fatalf("not a pinned escape rejection: %v", err)
		}
	}
}
