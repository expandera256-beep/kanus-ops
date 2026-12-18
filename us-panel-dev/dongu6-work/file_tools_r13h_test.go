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

func hTree(t *testing.T) (string, string, *rootHandle) {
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

func hPut(t *testing.T, p, s string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
}

func hGet(t *testing.T, p string) string {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

func hSwap(t *testing.T, r, o string) string {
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

func hSourcePath(p string) string {
	if _, e := os.Stat(p + ".source"); e == nil {
		return p + ".source"
	}
	return p
}

func TestR13HLaunchManifestRead(t *testing.T) {
	r, o, h := hTree(t)
	hPut(t, filepath.Join(r, "Dockerfile"), "FROM scratch\nCMD [\"echo\",\"r13h-inside\"]\n")
	hPut(t, filepath.Join(o, "Dockerfile"), "FROM scratch\nCMD [\"echo\",\"r13h-outside\"]\n")
	hPut(t, filepath.Join(r, "package.json"), `{"scripts":{"start":"echo r13h-inside"}}`)
	hPut(t, filepath.Join(o, "package.json"), `{"scripts":{"start":"echo r13h-outside"}}`)

	for _, name := range []string{"Dockerfile", "package.json"} {
		body, err := hReadLaunch(h, r, filepath.Join(r, name))
		if err != nil || !strings.Contains(string(body), "r13h-inside") {
			t.Fatalf("positive %s: %q %v", name, body, err)
		}
	}

	moved := hSwap(t, r, o)
	ambDocker := hGet(t, filepath.Join(r, "Dockerfile"))
	if !strings.Contains(ambDocker, "r13h-outside") {
		t.Fatalf("ambient control failed: %q", ambDocker)
	}
	if !strings.Contains(hGet(t, filepath.Join(r, "package.json")), "r13h-outside") {
		t.Fatal("ambient package.json control failed")
	}

	for _, name := range []string{"Dockerfile", "package.json"} {
		body, err := hReadLaunch(h, r, filepath.Join(r, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(string(body), "r13h-outside") {
			t.Fatalf("ESCAPE: launch manifest read outside %s: %q", name, body)
		}
		if !strings.Contains(string(body), "r13h-inside") {
			t.Fatalf("pinned launch read positive lost %s: %q", name, body)
		}
	}
	if !strings.Contains(hGet(t, filepath.Join(o, "Dockerfile")), "r13h-outside") {
		t.Fatal("outside Dockerfile sentinel changed")
	}
	if !strings.Contains(hGet(t, filepath.Join(moved, "Dockerfile")), "r13h-inside") {
		t.Fatal("inside Dockerfile sentinel changed")
	}
}

func TestR13HNewFileToolsKeepsPin(t *testing.T) {
	r, o, _ := hTree(t)
	hPut(t, filepath.Join(r, "marker.txt"), "inside")
	hPut(t, filepath.Join(o, "marker.txt"), "OUTSIDE_SENTINEL")

	ft, err := newFileTools(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ft.Close() })
	got, err := ft.Read("marker.txt")
	if err != nil || string(got) != "inside" {
		t.Fatalf("positive read %q %v", got, err)
	}

	link := filepath.Join(t.TempDir(), "linkroot")
	if err := os.Symlink(o, link); err != nil {
		t.Fatal(err)
	}
	if _, err := newFileTools(link); err == nil {
		t.Fatal("symlink kök kabul edildi")
	}

	hSwap(t, r, o)
	if !strings.Contains(hGet(t, filepath.Join(r, "marker.txt")), "OUTSIDE_SENTINEL") {
		t.Fatal("ambient path control failed")
	}
	got, err = ft.Read("marker.txt")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "OUTSIDE_SENTINEL") {
		t.Fatalf("ESCAPE: newFileTools handle read outside: %q", got)
	}
	if string(got) != "inside" {
		t.Fatalf("pinned newFileTools positive lost: %q", got)
	}
}

func TestR13HAssignedIORemoved(t *testing.T) {
	type expect struct {
		pins        int
		banLstat    bool
		banReadFile bool
	}
	want := map[string]map[string]expect{
		"file_tools.go": {
			"newFileTools": {pins: 1, banLstat: true},
		},
		"run.go": {
			"readLaunchManifestAt": {pins: 0, banReadFile: true, banLstat: true},
			"launchFromDocker":     {pins: 1, banReadFile: true},
			"launchFromDockerAt":   {pins: 0, banReadFile: true},
			"launchFromPackage":    {pins: 1, banReadFile: true},
			"launchFromPackageAt":  {pins: 0, banReadFile: true},
		},
	}
	for path, names := range want {
		f, err := parser.ParseFile(token.NewFileSet(), hSourcePath(path), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			exp, ok := names[fn.Name.Name]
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
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "pinRoot" {
					pins++
				}
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
					pkg, ok := sel.X.(*ast.Ident)
					if !ok || pkg.Name != "os" {
						return true
					}
					if exp.banLstat && sel.Sel.Name == "Lstat" {
						t.Errorf("ambient os.Lstat in %s", fn.Name.Name)
					}
					if exp.banReadFile && sel.Sel.Name == "ReadFile" {
						t.Errorf("ambient os.ReadFile in %s", fn.Name.Name)
					}
				}
				return true
			})
			if pins != exp.pins {
				t.Errorf("%s pin count %d want %d", fn.Name.Name, pins, exp.pins)
			}
		}
		for name := range names {
			if !seen[name] {
				t.Errorf("missing %s in %s", name, path)
			}
		}
	}
}
