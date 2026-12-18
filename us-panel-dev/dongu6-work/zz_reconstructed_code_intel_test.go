// RECONSTRUCTED — NOT ORIGINAL (Döngü 5 geliştirme, 2026-12-18)

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCodeIntel_GoASTAndJSPythonSymbols(t *testing.T) {
	root := t.TempDir()
	goSrc := `package demo

import (
	"fmt"
	"strings"
)

type Engine struct {
	Name string
}

type Runner interface {
	Run() error
}

func NewEngine(name string) *Engine {
	return &Engine{Name: strings.TrimSpace(name)}
}

func (e *Engine) Start() string {
	return fmt.Sprintf("engine:%s", e.Name)
}
`
	jsSrc := `import { render } from './ui.js';

export class PanelController {
  mount() {}
}

export async function loadProjectMap(root) {
  return render(root);
}

export const VERSION = "5.0";
`
	pySrc := `import os
from pathlib import Path

class ContextPacker:
    def rank(self, query):
        return []

async def fetch_models(url):
    return url
`
	if err := os.WriteFile(filepath.Join(root, "engine.go"), []byte(goSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "panel.ts"), []byte(jsSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "packer.py"), []byte(pySrc), 0o600); err != nil {
		t.Fatal(err)
	}
	// Secret and binary files must be skipped.
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("API_KEY=should_not_appear\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "blob.bin"), []byte{0x7f, 'E', 'L', 'F', 0x00, 0x01}, 0o600); err != nil {
		t.Fatal(err)
	}

	intel, err := BuildProjectIntelMap(root, "")
	if err != nil {
		t.Fatalf("BuildProjectIntelMap error: %v", err)
	}
	if intel.FileCount != 3 {
		t.Fatalf("want 3 source files (skipping .env and binary), got %d: %+v", intel.FileCount, intel.Files)
	}

	byPath := map[string]FileSymbolMap{}
	for _, f := range intel.Files {
		byPath[f.Path] = f
	}
	goMap, ok := byPath["engine.go"]
	if !ok || goMap.Language != "go" {
		t.Fatalf("missing engine.go: %+v", byPath)
	}
	hasSym := func(f FileSymbolMap, kind, name string) bool {
		for _, s := range f.Symbols {
			if s.Kind == kind && s.Name == name && s.Line > 0 {
				return true
			}
		}
		return false
	}
	for _, want := range [][2]string{
		{"package", "demo"},
		{"import", "fmt"},
		{"struct", "Engine"},
		{"interface", "Runner"},
		{"func", "NewEngine"},
		{"method", "Start"},
	} {
		if !hasSym(goMap, want[0], want[1]) {
			t.Errorf("engine.go missing symbol %v; got %+v", want, goMap.Symbols)
		}
	}

	tsMap := byPath["panel.ts"]
	for _, want := range [][2]string{
		{"import", "./ui.js"},
		{"class", "PanelController"},
		{"export", "loadProjectMap"},
		{"export", "VERSION"},
	} {
		if !hasSym(tsMap, want[0], want[1]) {
			t.Errorf("panel.ts missing symbol %v; got %+v", want, tsMap.Symbols)
		}
	}

	pyMap := byPath["packer.py"]
	for _, want := range [][2]string{
		{"import", "os"},
		{"class", "ContextPacker"},
		{"def", "rank"},
		{"async_def", "fetch_models"},
	} {
		if !hasSym(pyMap, want[0], want[1]) {
			t.Errorf("packer.py missing symbol %v; got %+v", want, pyMap.Symbols)
		}
	}

	// Query filtering.
	filtered, err := BuildProjectIntelMap(root, "loadProjectMap")
	if err != nil {
		t.Fatal(err)
	}
	if filtered.FileCount != 1 || filtered.Files[0].Path != "panel.ts" {
		t.Fatalf("query filter mismatch: %+v", filtered)
	}
}

func TestCodeIntel_RejectsRefusedFolderAndSymlinks(t *testing.T) {
	if _, err := BuildProjectIntelMap("/", ""); err == nil {
		t.Fatal("root / must be refused")
	}
	if runtime.GOOS != "windows" {
		if _, err := BuildProjectIntelMap("/etc", ""); err == nil {
			t.Fatal("/etc must be refused")
		}
	}

	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "leak.go")
	if err := os.WriteFile(outsideFile, []byte("package leak\nfunc SecretFunc() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "safe.go"), []byte("package safe\nfunc SafeFunc() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(root, "escape.go")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	intel, err := BuildProjectIntelMap(root, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range intel.Files {
		if strings.Contains(f.Path, "escape") || strings.Contains(f.Path, "leak") {
			t.Fatalf("symlink file escaped into project map: %+v", f)
		}
	}
	if intel.FileCount != 1 || intel.Files[0].Path != "safe.go" {
		t.Fatalf("expected only safe.go, got %+v", intel.Files)
	}
}

func TestCodeIntel_PackRelevantContextRespectsBudgetAndUTF8(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "auth_özel.go"), []byte("package app\nfunc DoğrulaOturum() {}\nfunc ÇıkışYap() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		name := filepath.Join(root, "module_"+string(rune('a'+i))+".go")
		body := "package app\nfunc Helper" + string(rune('A'+i)) + "() {}\n"
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	packed1, paths1, used1, err := PackRelevantContext(root, "DoğrulaOturum auth", 80)
	if err != nil {
		t.Fatal(err)
	}
	if used1 > 80 {
		t.Fatalf("token budget exceeded: used=%d > 80", used1)
	}
	if !utf8.ValidString(packed1) {
		t.Fatal("packed context is not valid UTF-8")
	}
	if len(paths1) == 0 || paths1[0] != "auth_özel.go" {
		t.Fatalf("expected auth_özel.go ranked first, got %v", paths1)
	}

	// Determinism check.
	packed2, paths2, used2, err := PackRelevantContext(root, "DoğrulaOturum auth", 80)
	if err != nil {
		t.Fatal(err)
	}
	if packed1 != packed2 || used1 != used2 || strings.Join(paths1, ",") != strings.Join(paths2, ",") {
		t.Fatal("PackRelevantContext is not deterministic")
	}
}

func TestCodeIntel_GUIProjectMapEndpoint(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc HelloPanel() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newView("q8")
	s.setRoot(root)
	mux := guiMux(&s)

	// Loopback allowed
	req := httptest.NewRequest(http.MethodGet, "/api/project-map?q=HelloPanel", nil)
	req.Host = "127.0.0.1:4477"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var got ProjectIntelMap
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if got.FileCount != 1 || got.Files[0].Path != "main.go" {
		t.Fatalf("unexpected project map: %+v", got)
	}

	// Foreign Host rejected 403
	badReq := httptest.NewRequest(http.MethodGet, "/api/project-map", nil)
	badReq.Host = "evil.example"
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("foreign Host must be 403, got %d", badRec.Code)
	}
}
