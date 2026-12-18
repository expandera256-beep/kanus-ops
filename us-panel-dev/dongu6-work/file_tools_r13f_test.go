package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fTree(t *testing.T) (string, string, *rootHandle) {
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
func fPut(t *testing.T, p, s string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
}
func fGet(t *testing.T, p string) string {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func fSwap(t *testing.T, r, o string) string {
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
func TestR13FWriters(t *testing.T) {
	for _, name := range []string{"model", "atomic"} {
		t.Run(name, func(t *testing.T) {
			r, o, h := fTree(t)
			fPut(t, filepath.Join(r, "victim.txt"), "inside")
			fPut(t, filepath.Join(o, "victim.txt"), "OUTSIDE")
			if e := fWriter(name, h, r, "victim.txt", []byte("positive")); e != nil {
				t.Fatal(e)
			}
			if fGet(t, filepath.Join(r, "victim.txt")) != "positive" {
				t.Fatal("positive control failed")
			}
			m := fSwap(t, r, o)
			if e := fWriter(name, h, r, "victim.txt", []byte("fixed")); e != nil {
				t.Fatal(e)
			}
			if fGet(t, filepath.Join(o, "victim.txt")) != "OUTSIDE" {
				t.Fatal("ESCAPE: outside writer sentinel changed")
			}
			if fGet(t, filepath.Join(m, "victim.txt")) != "fixed" {
				t.Fatal("pinned writer lost positive control")
			}
		})
	}
}
func TestR13FListing(t *testing.T) {
	for _, sub := range []string{".", "sub"} {
		t.Run(sub, func(t *testing.T) {
			r, o, h := fTree(t)
			fPut(t, filepath.Join(r, "sub", "inside.txt"), "in")
			fPut(t, filepath.Join(o, "sub", "OUTSIDENAME93847.txt"), "out")
			env := &modelActionEnvelope{Operations: []modelOperation{{Op: "list_files", Path: sub, Limit: 80}}}
			_, raw, e := readActionChunksBoundedAt(h, r, env, 16000, 0)
			if e != nil || !strings.Contains(raw, "inside.txt") {
				t.Fatalf("positive control %s %v", raw, e)
			}
			fSwap(t, r, o)
			_, raw, e = readActionChunksBoundedAt(h, r, env, 16000, 0)
			if e != nil {
				t.Fatal(e)
			}
			if strings.Contains(raw, "OUTSIDENAME93847") || !strings.Contains(raw, "inside.txt") {
				t.Fatalf("ESCAPE: listing name confinement %s", raw)
			}
		})
	}
}
func TestR13FPending(t *testing.T) {
	for _, op := range []string{"save", "load", "remove"} {
		t.Run(op, func(t *testing.T) {
			r, o, h := fTree(t)
			p := &fileProposal{Root: r, Files: []proposedFile{{Path: "inside.txt", New: "inside"}}}
			if e := saveProposalAt(h, p); e != nil {
				t.Fatal(e)
			}
			if q := loadProposalAt(h, r); q == nil || q.Files[0].Path != "inside.txt" {
				t.Fatal("positive save/load")
			}
			if e := removeProposalAt(h, r); e != nil {
				t.Fatal(e)
			}
			if loadProposalAt(h, r) != nil {
				t.Fatal("positive remove")
			}
			if e := saveProposalAt(h, p); e != nil {
				t.Fatal(e)
			}
			sentinel := `{"Root":` + "\"" + r + "\"" + `,"Files":[{"Path":"OUTSIDE.txt","New":"OUTSIDE"}]}`
			fPut(t, filepath.Join(o, proposalDir, "pending.json"), sentinel)
			m := fSwap(t, r, o)
			switch op {
			case "save":
				p.Files[0].New = "updated"
				if e := saveProposalAt(h, p); e != nil {
					t.Fatal(e)
				}
				if !strings.Contains(fGet(t, filepath.Join(m, proposalDir, "pending.json")), "updated") {
					t.Error("pinned save positive missing")
				}
			case "load":
				q := loadProposalAt(h, r)
				if q == nil || q.Files[0].Path != "inside.txt" {
					t.Errorf("ESCAPE: outside pending loaded: %+v", q)
				}
			case "remove":
				if e := removeProposalAt(h, r); e != nil {
					t.Fatal(e)
				}
				if _, e := os.Stat(filepath.Join(m, proposalDir, "pending.json")); !os.IsNotExist(e) {
					t.Error("pinned remove positive missing")
				}
			}
			if fGet(t, filepath.Join(o, proposalDir, "pending.json")) != sentinel {
				t.Fatal("ESCAPE: outside pending changed")
			}
		})
	}
}
func TestR13FSource(t *testing.T) {
	for _, op := range []string{"snapshot", "range"} {
		for _, attack := range []string{"swap", "hardlink"} {
			t.Run(op+"/"+attack, func(t *testing.T) {
				r, o, h := fTree(t)
				fPut(t, filepath.Join(r, "source.txt"), "INSIDE\n")
				fPut(t, filepath.Join(o, "source.txt"), "OUTSIDE-SOURCE\n")
				read := func() (string, error) {
					if op == "snapshot" {
						b, _, e := fSnapshot(h, r, "source.txt")
						return string(b), e
					}
					c, e := readSourceRangeAt(h, r, sourceRangeRequest{Path: "source.txt"}, 4096)
					return c.Content, e
				}
				b, e := read()
				if e != nil || b != "INSIDE\n" {
					t.Fatalf("positive %q %v", b, e)
				}
				if attack == "swap" {
					fSwap(t, r, o)
				} else {
					if e := os.Remove(filepath.Join(r, "source.txt")); e != nil {
						t.Fatal(e)
					}
					if e := os.Link(filepath.Join(o, "source.txt"), filepath.Join(r, "source.txt")); e != nil {
						t.Fatal(e)
					}
				}
				b, e = read()
				if strings.Contains(b, "OUTSIDE-SOURCE") {
					t.Fatal("ESCAPE: outside source in snapshot")
				}
				if attack == "swap" && (e != nil || b != "INSIDE\n") {
					t.Fatalf("pinned positive %q %v", b, e)
				}
				if attack == "hardlink" && e == nil {
					t.Fatal("hardlink not rejected")
				}
				if fGet(t, filepath.Join(o, "source.txt")) != "OUTSIDE-SOURCE\n" {
					t.Fatal("outside source changed")
				}
			})
		}
	}
}
func TestR13FProductionGuard(t *testing.T) {
	files := []string{"proposal.go", "proposal_batch.go", "desk.go", "model_actions.go", "source_range.go", "run.go", "project_test_runner.go", "file_tools.go", "change_history.go", "repair_loop.go"}
	for _, p := range files {
		p = fSourcePath(p)
		f, e := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				if x.Name.Name == "writeModelFile" || x.Name.Name == "atomicWriteFile" || x.Name.Name == "sourceSnapshot" {
					t.Errorf("remaining production wrapper %s %s", p, x.Name.Name)
				}
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok && (id.Name == "writeModelFile" || id.Name == "atomicWriteFile" || id.Name == "sourceSnapshot") {
					t.Errorf("production call %s %s", p, id.Name)
				}
			}
			return true
		})
	}
}
func TestR13FManifestCallers(t *testing.T) {
	for _, kind := range []string{"go", "node"} {
		t.Run(kind, func(t *testing.T) {
			r, o, h := fTree(t)
			fPut(t, filepath.Join(r, "go.mod"), "module inside\n")
			fPut(t, filepath.Join(r, "main.go"), "package main\nfunc main(){}\n")
			fPut(t, filepath.Join(r, "package.json"), `{"scripts":{"test":"echo inside"}}`)
			fPut(t, filepath.Join(o, "package.json"), `{"scripts":{}}`)
			check := func() {
				if kind == "go" {
					if !fLaunch(h, r) {
						t.Fatal("pinned Go manifests not selected")
					}
				} else {
					reason := fNode(h, r)
					if reason != "" {
						t.Fatalf("pinned node script not selected: %s", reason)
					}
				}
			}
			check()
			fSwap(t, r, o)
			check()
			if fGet(t, filepath.Join(o, "package.json")) != `{"scripts":{}}` {
				t.Fatal("outside manifest changed")
			}
		})
	}
}
func TestR13FPathRefusals(t *testing.T) {
	r, o, h := fTree(t)
	fPut(t, filepath.Join(r, "sub", "inside.txt"), "inside")
	fPut(t, filepath.Join(o, "outside.txt"), "OUTSIDE")
	if e := os.Symlink(o, filepath.Join(r, "link")); e != nil {
		t.Fatal(e)
	}
	for _, rel := range []string{"../outside", "/tmp", "sub/../sub", "link", "sub/inside.txt"} {
		env := &modelActionEnvelope{Operations: []modelOperation{{Op: "list_files", Path: rel}}}
		if _, _, e := readActionChunksBoundedAt(h, r, env, 16000, 0); e == nil {
			t.Errorf("invalid list accepted: %s", rel)
		}
	}
	env := &modelActionEnvelope{Operations: []modelOperation{{Op: "list_files", Path: "sub"}}}
	_, raw, e := readActionChunksBoundedAt(h, r, env, 16000, 0)
	if e != nil || !strings.Contains(raw, "inside.txt") {
		t.Fatalf("positive listing %s %v", raw, e)
	}
	if fGet(t, filepath.Join(o, "outside.txt")) != "OUTSIDE" {
		t.Fatal("sentinel changed")
	}
}
func TestR13FPendingLinks(t *testing.T) {
	for _, kind := range []string{"parent-symlink", "leaf-symlink", "leaf-hardlink"} {
		t.Run(kind, func(t *testing.T) {
			r, o, h := fTree(t)
			p := &fileProposal{Root: r, Files: []proposedFile{{Path: "inside.txt", New: "inside"}}}
			if e := saveProposalAt(h, p); e != nil {
				t.Fatal(e)
			}
			if loadProposalAt(h, r) == nil {
				t.Fatal("positive pending missing")
			}
			sentinel := `{"Root":"` + r + `","Files":[{"Path":"OUTSIDE.txt"}]}`
			outside := filepath.Join(o, proposalDir, "pending.json")
			fPut(t, outside, sentinel)
			if kind == "parent-symlink" {
				if e := os.Rename(filepath.Join(r, proposalDir), filepath.Join(r, "original-pending")); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink(filepath.Join(o, proposalDir), filepath.Join(r, proposalDir)); e != nil {
					t.Fatal(e)
				}
			} else {
				if e := os.Remove(filepath.Join(r, proposalDir, "pending.json")); e != nil {
					t.Fatal(e)
				}
				var e error
				if kind == "leaf-symlink" {
					e = os.Symlink(outside, filepath.Join(r, proposalDir, "pending.json"))
				} else {
					e = os.Link(outside, filepath.Join(r, proposalDir, "pending.json"))
				}
				if e != nil {
					t.Fatal(e)
				}
			}
			if q := loadProposalAt(h, r); q != nil {
				t.Fatalf("outside pending loaded: %+v", q)
			}
			_ = saveProposalAt(h, p)
			_ = removeProposalAt(h, r)
			if fGet(t, outside) != sentinel {
				t.Fatal("outside pending changed")
			}
			if kind == "parent-symlink" {
				if e := os.Remove(filepath.Join(r, proposalDir)); e != nil {
					t.Fatal(e)
				}
			}
			if kind != "parent-symlink" {
				_ = os.Remove(filepath.Join(r, proposalDir, "pending.json"))
			}
			if e := saveProposalAt(h, p); e != nil {
				t.Fatal(e)
			}
			if q := loadProposalAt(h, r); q == nil || q.Files[0].Path != "inside.txt" {
				t.Fatal("same-pin positive control lost")
			}
		})
	}
}

func fSourcePath(p string) string {
	if _, e := os.Stat(p + ".source"); e == nil {
		return p + ".source"
	}
	return p
}
func TestR13FPinCallSiteGuard(t *testing.T) {
	targets := map[string]map[string]int{
		"proposal.go":            {"saveProposal": 1, "loadProposal": 1, "removeProposal": 1, "saveProposalAt": 0, "loadProposalAt": 0, "removeProposalAt": 0},
		"source_range.go":        {"readSourceRange": 1, "readSourceRangeAt": 0, "patchFromEvidence": 1, "patchFromEvidenceAt": 0, "sourceSnapshotAt": 0},
		"model_actions.go":       {"readActionChunksBounded": 1, "readActionChunksBoundedAt": 0},
		"run.go":                 {"launchFromGo": 1, "launchFromGoAt": 0},
		"project_test_runner.go": {"runProjectTestsWithContext": 1, "nodeTestCommand": 1, "nodeTestCommandAt": 0},
		"desk.go":                {"workspacePageBeneathAt": 0},
	}
	for path, names := range targets {
		f, e := parser.ParseFile(token.NewFileSet(), fSourcePath(path), nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		seen := map[string]bool{}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			want, ok := names[fn.Name.Name]
			if !ok {
				continue
			}
			seen[fn.Name.Name] = true
			pins := 0
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if id, ok := c.Fun.(*ast.Ident); ok {
					if id.Name == "pinRoot" {
						pins++
					}
					if want == 0 && (id.Name == "workspacePage" || id.Name == "readSourceRange" || id.Name == "readActionChunksBounded" || id.Name == "nodeTestCommand") {
						t.Errorf("%s repin call %s", fn.Name.Name, id.Name)
					}
					if strings.HasSuffix(id.Name, "At") && id.Name != "openDirBeneathAt" && len(c.Args) > 0 && want == 0 {
						arg, ok := c.Args[0].(*ast.Ident)
						if !ok || arg.Name != "h" {
							t.Errorf("%s does not pass h to %s", fn.Name.Name, id.Name)
						}
					}
				}
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == "os" && want == 0 {
						switch sel.Sel.Name {
						case "Lstat", "Open", "OpenFile", "ReadFile", "WriteFile", "Mkdir", "MkdirAll", "CreateTemp", "Rename", "Remove":
							t.Errorf("ambient IO in %s: %s", fn.Name.Name, sel.Sel.Name)
						}
					}
				}
				return true
			})
			if pins != want {
				t.Errorf("%s pin count %d want %d", fn.Name.Name, pins, want)
			}
		}
		for name := range names {
			if !seen[name] {
				t.Errorf("missing pinned entry %s", name)
			}
		}
	}
}
