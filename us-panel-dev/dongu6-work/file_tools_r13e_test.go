package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const r13eOutside = "r13eOutsideCanary93847"
const r13eInside = "r13eInsideOriginal93847"

func r13eWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func r13eRead(t *testing.T, path string) string {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func r13eRoots(t *testing.T) (string, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "parent", "ws")
	outside := filepath.Join(base, "outside", "ws")
	r13eWrite(t, filepath.Join(root, "victim.txt"), r13eInside)
	r13eWrite(t, filepath.Join(outside, "victim.txt"), r13eOutside)
	return root, outside
}
func r13ePin(t *testing.T, root string) *rootHandle {
	t.Helper()
	h, e := pinRoot(root)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { h.Close() })
	return h
}
func r13eSwap(t *testing.T, root, outside string) string {
	t.Helper()
	parent := filepath.Dir(root)
	moved := parent + "-original"
	if e := os.Rename(parent, moved); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(filepath.Dir(outside), parent); e != nil {
		t.Fatal(e)
	}
	return filepath.Join(moved, "ws")
}
func r13eLink(t *testing.T, root, outside, mode string) {
	t.Helper()
	p := filepath.Join(root, "victim.txt")
	if e := os.Remove(p); e != nil {
		t.Fatal(e)
	}
	var e error
	if mode == "hardlink" {
		e = os.Link(filepath.Join(outside, "victim.txt"), p)
	} else {
		e = os.Symlink(filepath.Join(outside, "victim.txt"), p)
	}
	if e != nil {
		t.Fatal(e)
	}
}
func r13eLinkDenied(t *testing.T, e error, mode string) {
	t.Helper()
	if e == nil {
		t.Fatal("link target accepted")
	}
	if mode == "hardlink" {
		if !strings.Contains(e.Error(), "hard link") && !strings.Contains(e.Error(), "bağlant") {
			t.Fatalf("unrelated error: %v", e)
		}
	} else if !errors.Is(e, errFileToolEscape) && !strings.Contains(e.Error(), "normal dosya değil veya hard link") && e.Error() != "dosya incelenemiyor" && e.Error() != "dosya okunamıyor veya 8 MiB sınırını aşıyor" {
		t.Fatalf("unrelated error: %v", e)
	}
}

func TestR13EWriterAncestor(t *testing.T) {
	root, outside := r13eRoots(t)
	h := r13ePin(t, root)
	moved := r13eSwap(t, root, outside)
	if e := writeModelFileAt(h, root, "victim.txt", []byte("new")); e != nil {
		t.Fatal(e)
	}
	if got := r13eRead(t, filepath.Join(outside, "victim.txt")); got != r13eOutside {
		t.Fatalf("outside write: %q", got)
	}
	if got := r13eRead(t, filepath.Join(moved, "victim.txt")); got != "new" {
		t.Fatalf("inside write lost: %q", got)
	}
}

func TestR13EWriterLinks(t *testing.T) {
	for _, mode := range []string{"symlink", "hardlink"} {
		t.Run(mode, func(t *testing.T) {
			root, outside := r13eRoots(t)
			h := r13ePin(t, root)
			r13eLink(t, root, outside, mode)
			r13eLinkDenied(t, writeModelFileAt(h, root, "victim.txt", []byte("new")), mode)
			if r13eRead(t, filepath.Join(outside, "victim.txt")) != r13eOutside {
				t.Fatal("outside changed")
			}
		})
	}
}

func TestR13EPrepareReads(t *testing.T) {
	for _, branch := range []string{"text", "action", "patch"} {
		for _, mode := range []string{"inside", "symlink", "hardlink", "leaf-swap", "ancestor-swap"} {
			t.Run(branch+"/"+mode, func(t *testing.T) {
				root, outside := r13eRoots(t)
				h := r13ePin(t, root)
				want := r13eInside
				if mode == "ancestor-swap" {
					r13eSwap(t, root, outside)
				} else if mode != "inside" {
					r13eLink(t, root, outside, mode)
					want = r13eOutside
				}
				hash := hashContent([]byte(want))
				allowed := map[string]bool{"victim.txt": true}
				hashes := map[string]string{"victim.txt": hash}
				var p *fileProposal
				var e error
				if branch == "text" {
					p, e = prepareProposalWithEvidenceAt(h, root, "DOSYA victim.txt\nnew\n", allowed, hashes, nil)
				} else {
					body := "new"
					op := modelOperation{Op: "write_file", Path: "victim.txt", Content: &body, SHA256: hash}
					proof := map[string]patchEvidence{}
					if branch == "patch" {
						op.Op = "patch_file"
						op.Content = nil
						op.Before = &want
						op.After = &body
						proof["victim.txt"] = patchEvidence{SHA256: hash, Snippets: []string{want}}
					}
					p, e = prepareActionProposalAt(h, root, &modelActionEnvelope{Version: 1, Operations: []modelOperation{op}}, allowed, hashes, proof)
				}
				if mode == "inside" || mode == "ancestor-swap" {
					if e != nil {
						t.Fatal(e)
					}
					if p == nil || len(p.Files) != 1 || p.Files[0].Old != r13eInside || p.Files[0].OldHash != hashContent([]byte(r13eInside)) {
						t.Fatalf("inside snapshot lost or outside loaded: %+v", p)
					}
				} else {
					if e == nil {
						t.Fatalf("outside content accepted: %+v", p)
					}
					r13eLinkDenied(t, e, mode)
				}
			})
		}
	}
}

func TestR13EPrepareRules(t *testing.T) {
	root, _ := r13eRoots(t)
	for _, branch := range []string{"text", "action"} {
		t.Run(branch, func(t *testing.T) {
			var p *fileProposal
			var e error
			if branch == "text" {
				p, e = prepareProposal(root, "DOSYA new.txt\nnew", nil, nil)
			} else {
				body := "new"
				p, e = prepareActionProposal(root, &modelActionEnvelope{Operations: []modelOperation{{Op: "create_file", Path: "new.txt", Content: &body}}}, nil, nil, nil)
			}
			if e != nil || p == nil || p.Files[0].Existed {
				t.Fatalf("new file: %+v %v", p, e)
			}
		})
	}
	if _, e := prepareProposal(root, "DOSYA victim.txt\nnew", nil, nil); e == nil || !strings.Contains(e.Error(), "okunmadı") {
		t.Fatalf("missing hash: %v", e)
	}
	if _, e := prepareProposal(root, "DOSYA ../outside.txt\nnew", nil, nil); e == nil {
		t.Fatal("invalid relative path accepted")
	}
}

func TestR13EPrepareApplyAncestor(t *testing.T) {
	root, outside := r13eRoots(t)
	p, e := prepareProposal(root, "DOSYA victim.txt\nnew", map[string]bool{"victim.txt": true}, map[string]string{"victim.txt": hashContent([]byte(r13eInside))})
	if e != nil {
		t.Fatal(e)
	}
	moved := ""
	_, e = applyProposalBatch(root, p.Files, func(h *rootHandle, root, rel string, b []byte) error {
		moved = r13eSwap(t, root, outside)
		return writeModelFileAt(h, root, rel, b)
	})
	if moved == "" {
		t.Fatalf("writer not reached: %v", e)
	}
	if r13eRead(t, filepath.Join(outside, "victim.txt")) != r13eOutside {
		t.Fatal("outside modified by apply")
	}
	if e != nil {
		t.Fatal(e)
	}
	if r13eRead(t, filepath.Join(moved, "victim.txt")) != "new\n" {
		t.Fatal("inside not written")
	}
}

func TestR13EApplyWriterLinks(t *testing.T) {
	for _, mode := range []string{"symlink", "hardlink"} {
		t.Run(mode, func(t *testing.T) {
			root, outside := r13eRoots(t)
			f := proposedFile{Path: "victim.txt", Existed: true, Old: r13eInside, OldHash: hashContent([]byte(r13eInside)), New: "new"}
			reached := false
			_, e := applyProposalBatch(root, []proposedFile{f}, func(h *rootHandle, root, rel string, b []byte) error {
				reached = true
				r13eLink(t, root, outside, mode)
				return writeModelFileAt(h, root, rel, b)
			})
			if !reached {
				t.Fatalf("writer not reached: %v", e)
			}
			r13eLinkDenied(t, e, mode)
			if r13eRead(t, filepath.Join(outside, "victim.txt")) != r13eOutside {
				t.Fatal("outside changed")
			}
		})
	}
}

func TestR13EReviewListing(t *testing.T) {
	root, outside := r13eRoots(t)
	if e := os.Remove(filepath.Join(root, "victim.txt")); e != nil {
		t.Fatal(e)
	}
	r13eWrite(t, filepath.Join(root, "inside-name.txt"), "x")
	r13eWrite(t, filepath.Join(outside, "outside-name-r13e.txt"), r13eOutside)
	s := session{root: root}
	h, _, e := s.pinnedRoot()
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	r13eSwap(t, root, outside)
	got := s.reviewNow()
	if got != "İnceleme geçti. inside-name.txt duruyor." {
		t.Fatalf("listing escaped or inside lost: %q", got)
	}
}

func TestR13ECallSiteGuard(t *testing.T) {
	for _, spec := range []struct{ file, fn string }{{"proposal.go", "applyProposal"}, {"proposal_batch.go", "applyProposalBatch"}, {"desk.go", "reviewNow"}, {"proposal.go", "prepareProposalWithEvidenceAt"}, {"model_actions.go", "prepareActionProposalAt"}} {
		f, e := parser.ParseFile(token.NewFileSet(), spec.file, nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		found, required := false, false
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Name.Name != spec.fn {
				continue
			}
			found = true
			ast.Inspect(fn, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == "os" && (sel.Sel.Name == "ReadFile" || sel.Sel.Name == "Lstat") {
						t.Errorf("%s ambient path IO", spec.fn)
					}
				}
				if id, ok := c.Fun.(*ast.Ident); ok {
					switch spec.fn {
					case "applyProposal":
						if id.Name == "applyProposalBatch" {
							arg, ok := c.Args[2].(*ast.Ident)
							required = ok && arg.Name == "writeModelFileAt"
						}
					case "applyProposalBatch":
						if id.Name == "write" {
							arg, ok := c.Args[0].(*ast.Ident)
							required = len(c.Args) == 4 && ok && arg.Name == "h"
						}
					case "reviewNow":
						if id.Name == "workspaceNames" {
							t.Error("review re-pins")
						}
						if id.Name == "workspaceNamesAt" {
							required = true
						}
					default:
						if id.Name == "readProposalFileAt" || id.Name == "readPinned" || id.Name == "sourceSnapshotAt" {
							required = true
						}
					}
				}
				return true
			})
		}
		if !found || !required {
			t.Errorf("%s pin-preserving call missing", spec.fn)
		}
	}
}

func TestR13EPrepareLimits(t *testing.T) {
	root, _ := r13eRoots(t)
	for _, mode := range []string{"large", "directory"} {
		t.Run(mode, func(t *testing.T) {
			rel := mode + ".txt"
			path := filepath.Join(root, rel)
			if mode == "large" {
				r13eWrite(t, path, strings.Repeat("x", maxBackupBytes+1))
			} else if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			_, err := prepareProposal(root, "DOSYA "+rel+"\nnew", map[string]bool{rel: true}, map[string]string{rel: hashContent(nil)})
			if err == nil {
				t.Fatal("nonregular or oversized snapshot accepted")
			}
			want := err.Error()
			if want != "dosya incelenemiyor" && want != "dosya değişti veya okunamadı" && want != "normal dosya değil veya birden çok bağlantılı (hard link)" {
				t.Fatalf("unexpected rejection: %v", err)
			}
		})
	}
}

func TestR13EReviewEmptyPinned(t *testing.T) {
	root, outside := r13eRoots(t)
	if err := os.Remove(filepath.Join(root, "victim.txt")); err != nil {
		t.Fatal(err)
	}
	s := session{root: root}
	h, _, err := s.pinnedRoot()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	r13eSwap(t, root, outside)
	if got := s.reviewNow(); got != "İnceleme kaldı. Klasör boş." {
		t.Fatalf("empty inside replaced with outside listing: %q", got)
	}
}
