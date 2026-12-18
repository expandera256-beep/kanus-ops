// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ REA entegrasyonu, 2026-12-18)

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// resolveREATarget picks path from explicit rel, attached files, or open browse.
func (s *session) resolveREATarget(rel string) string {
	rel = strings.TrimSpace(rel)
	if rel != "" && rel != "." {
		return rel
	}
	if len(s.attached) > 0 {
		return s.attached[0]
	}
	if s.openPath != "" {
		return s.openPath
	}
	return ""
}

// offlineREAFile produces a bounded static report without external tools.
func offlineREAFile(path, command string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "Dosya okunamadı."
	}
	if int64(len(raw)) > 2<<20 {
		raw = raw[:2<<20]
	}
	name := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(path))
	var b strings.Builder
	b.WriteString("# REA (çevrimdışı statik)\n\n")
	b.WriteString(fmt.Sprintf("- Dosya: `%s`\n- Boyut: %d B\n- Komut: %s\n\n", name, len(raw), command))
	switch {
	case ext == ".js" || ext == ".mjs" || ext == ".cjs" || command == "js" || command == "javascript" || command == "analyze-javascript-application":
		b.WriteString(offlineAnalyzeJS(string(raw)))
	case ext == ".html" || ext == ".htm":
		b.WriteString(offlineAnalyzeHTML(string(raw)))
	case ext == ".css":
		b.WriteString(offlineAnalyzeCSS(string(raw)))
	case ext == ".go":
		b.WriteString(offlineAnalyzeGo(string(raw)))
	case ext == ".exe" || ext == ".dll" || command == "pe" || command == "inspect-pe-imports":
		b.WriteString(offlineAnalyzePE(raw))
	default:
		b.WriteString(offlineAnalyzeGeneric(string(raw)))
	}
	b.WriteString("\n\n_Not: Harici rea-agents yoksa veya US_REA_OFFLINE=1 iken çevrimdışı analiz kullanılır. Gövde modele gitmez._\n")
	return trimRunes(b.String(), 6000)
}

func offlineREAWorkspace(root string) string {
	var files []string
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			if codeIntelSkippedDir(info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if codeIntelSecretName(rel) {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		switch ext {
		case ".js", ".mjs", ".html", ".css", ".go", ".ts", ".tsx":
			files = append(files, filepath.ToSlash(rel))
		}
		if len(files) >= 40 {
			return fmt.Errorf("done")
		}
		return nil
	})
	var b strings.Builder
	b.WriteString("# REA çalışma alanı özeti (çevrimdışı)\n\n")
	b.WriteString(fmt.Sprintf("- Kök: `%s`\n- Aday dosya: %d\n\n", filepath.Base(root), len(files)))
	for _, f := range files {
		b.WriteString("- ")
		b.WriteString(f)
		b.WriteByte('\n')
	}
	b.WriteString("\nİpucu: bir dosya seçip **Tersten incele** veya `rea js dosya.js` yazın.\n")
	return b.String()
}

func offlineAnalyzeJS(src string) string {
	funcs, calls, urls := 0, 0, 0
	for _, line := range strings.Split(src, "\n") {
		l := strings.TrimSpace(line)
		if strings.Contains(l, "function ") || strings.Contains(l, "=>") {
			funcs++
		}
		if strings.Contains(l, "fetch(") || strings.Contains(l, "XMLHttpRequest") || strings.Contains(l, "axios") {
			calls++
		}
		if strings.Contains(l, "http://") || strings.Contains(l, "https://") {
			urls++
		}
	}
	return fmt.Sprintf("## JavaScript\n- function/arrow: ~%d\n- ağ çağrısı izi: ~%d\n- URL dizgesi: ~%d\n- eval/Function: %v\n",
		funcs, calls, urls, strings.Contains(src, "eval(") || strings.Contains(src, "Function("))
}

func offlineAnalyzeHTML(src string) string {
	scripts := strings.Count(src, "<script")
	ext := strings.Count(strings.ToLower(src), "src=\"http")
	forms := strings.Count(strings.ToLower(src), "<form")
	return fmt.Sprintf("## HTML\n- script etiketleri: %d\n- harici http src: %d\n- form: %d\n- title: %s\n",
		scripts, ext, forms, extractHTMLTitle(src))
}

func extractHTMLTitle(src string) string {
	low := strings.ToLower(src)
	i := strings.Index(low, "<title>")
	j := strings.Index(low, "</title>")
	if i < 0 || j <= i {
		return "(yok)"
	}
	return strings.TrimSpace(src[i+7 : j])
}

func offlineAnalyzeCSS(src string) string {
	rules := strings.Count(src, "{")
	return fmt.Sprintf("## CSS\n- kural bloğu ~%d\n- url(): %d\n- @import: %d\n", rules, strings.Count(src, "url("), strings.Count(src, "@import"))
}

func offlineAnalyzeGo(src string) string {
	pkgs, funcs := 0, 0
	for _, line := range strings.Split(src, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "package ") {
			pkgs++
		}
		if strings.HasPrefix(t, "func ") {
			funcs++
		}
	}
	return fmt.Sprintf("## Go\n- package satırı: %d\n- func: ~%d\n- unsafe: %v\n", pkgs, funcs, strings.Contains(src, "unsafe."))
}

func offlineAnalyzePE(raw []byte) string {
	if len(raw) < 2 || raw[0] != 'M' || raw[1] != 'Z' {
		return "## PE\n- MZ imzası yok (muhtemelen PE değil).\n"
	}
	return fmt.Sprintf("## PE\n- MZ imzası var\n- boyut: %d B\n- (çevrimdışı: import tablosu ayrıştırılmadı)\n", len(raw))
}

func offlineAnalyzeGeneric(src string) string {
	letters := 0
	for _, r := range src {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return fmt.Sprintf("## Genel\n- rune: %d\n- satır: %d\n- basılabilir oran yüksek: %v\n",
		len([]rune(src)), strings.Count(src, "\n")+1, letters > len(src)/4)
}
