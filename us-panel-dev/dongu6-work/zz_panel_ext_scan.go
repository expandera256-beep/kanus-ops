// RECONSTRUCTED — NOT ORIGINAL (Panel-ext full-project scan / @ context, 2026-12-19)
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// orchestrationBudgetTokens is the selective context ceiling for full-scan packs
// (300k orchestration budget — pack only what is relevant).
const orchestrationBudgetTokens = 300_000

// FullProjectScan is a bounded index of the project root for @ completions.
type FullProjectScan struct {
	Root         string   `json:"root"`
	FileCount    int      `json:"fileCount"`
	SymbolCount  int      `json:"symbolCount"`
	Folders      []string `json:"folders"`
	GitDirty     []string `json:"gitDirty,omitempty"`
	ErrorsHint   []string `json:"errorsHint,omitempty"`
	Truncated    bool     `json:"truncated"`
	ElapsedMs    int64    `json:"elapsedMs"`
	IntelSummary string   `json:"intelSummary,omitempty"`
}

func runFullProjectScan(root string) (FullProjectScan, error) {
	intel, err := BuildProjectIntelMap(root, "")
	if err != nil {
		return FullProjectScan{}, err
	}
	folders := map[string]bool{}
	for _, f := range intel.Files {
		dir := filepath.ToSlash(filepath.Dir(f.Path))
		if dir != "." && dir != "" {
			folders[dir] = true
		}
	}
	folderList := make([]string, 0, len(folders))
	for d := range folders {
		folderList = append(folderList, d)
	}
	scan := FullProjectScan{
		Root:        intel.Root,
		FileCount:   intel.FileCount,
		SymbolCount: intel.SymbolCount,
		Folders:     folderList,
		Truncated:   intel.Truncated,
		ElapsedMs:   intel.ElapsedMs,
	}
	if gs, gerr := GitPanelStatus(context.Background(), root); gerr == nil {
		scan.GitDirty = gs.Dirty
	}
	scan.ErrorsHint = collectErrorHints(root)
	scan.IntelSummary = "files=" + itoaDongu7(scan.FileCount) + " symbols=" + itoaDongu7(scan.SymbolCount)
	return scan, nil
}

// collectErrorHints finds common diagnostic files offline (no network).
func collectErrorHints(root string) []string {
	var hints []string
	candidates := []string{
		"go.test.json", "test-results.xml", ".uspanel/last-test.txt",
		"eslint-report.json", "tsc-errors.txt",
	}
	for _, c := range candidates {
		p := filepath.Join(root, filepath.FromSlash(c))
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Size() < 1<<20 {
			hints = append(hints, c)
		}
	}
	return hints
}

// ExpandAtKinds documents extended @ kinds for completions.
func ExpandAtKinds() []string {
	return []string{"file", "folder", "symbol", "git", "errors", "docs", "terminal"}
}

// ResolveAtContextExtended enriches ResolveAtContext with @git / @errors / @symbol.
func ResolveAtContextExtended(root string, refs []ContextRef, scan *FullProjectScan) string {
	base := ResolveAtContext(root, refs)
	var b strings.Builder
	b.WriteString(base)
	for _, r := range refs {
		switch r.Kind {
		case "git":
			gs, err := GitPanelStatus(context.Background(), root)
			if err == nil {
				raw, _ := json.Marshal(gs)
				b.WriteString("@git\n")
				b.Write(raw)
				b.WriteByte('\n')
			}
		case "errors":
			b.WriteString("@errors\n")
			if scan != nil && len(scan.ErrorsHint) > 0 {
				for _, h := range scan.ErrorsHint {
					b.WriteString(h)
					b.WriteByte('\n')
					abs := filepath.Join(root, filepath.FromSlash(h))
					if raw, err := os.ReadFile(abs); err == nil && len(raw) < 16<<10 {
						b.Write(raw)
						b.WriteByte('\n')
					}
				}
			} else {
				b.WriteString("(tanı dosyası yok)\n")
			}
		case "symbol":
			if r.Name == "" {
				continue
			}
			intel, err := BuildProjectIntelMap(root, r.Name)
			if err != nil {
				continue
			}
			b.WriteString("@symbol:")
			b.WriteString(r.Name)
			b.WriteByte('\n')
			for _, f := range intel.Files {
				for _, sym := range f.Symbols {
					if strings.EqualFold(sym.Name, r.Name) || strings.Contains(strings.ToLower(sym.Name), strings.ToLower(r.Name)) {
						b.WriteString(f.Path)
						b.WriteString(" L")
						b.WriteString(itoaDongu7(sym.Line))
						b.WriteString(" ")
						b.WriteString(sym.Kind)
						b.WriteString(" ")
						b.WriteString(sym.Name)
						b.WriteByte('\n')
					}
				}
			}
		}
	}
	return b.String()
}

func (g *guiServer) handleScanExt(w http.ResponseWriter, st *panelExtState, op, text string, n int) bool {
	root := ""
	if g.s != nil {
		root = g.s.root
	}
	switch op {
	case "project-scan":
		scan, err := runFullProjectScan(root)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		st.mu.Lock()
		st.lastScan = &scan
		st.mu.Unlock()
		writeExtNotice(g, "project-scan:"+marshalExt(scan))
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "tool", Data: "project-scan"})
		}
		return true

	case "context-pack-full":
		budget := n
		if budget <= 0 {
			budget = orchestrationBudgetTokens
		}
		if budget > orchestrationBudgetTokens {
			budget = orchestrationBudgetTokens
		}
		packed, files, tokens, err := PackRelevantContext(root, text, budget)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		refs := ParseAtMentions(text)
		st.mu.Lock()
		scan := st.lastScan
		st.mu.Unlock()
		extra := ResolveAtContextExtended(root, refs, scan)
		appendix := strings.TrimSpace(packed + "\n" + extra)
		d7 := g.d7()
		d7.mu.Lock()
		d7.promptExtra = appendix
		d7.lastCredits = EstimateCreditFromTokens(tokens)
		d7.mu.Unlock()
		writeExtNotice(g, "ctx-full files="+strings.Join(files, ",")+" tokens≈"+itoaDongu7(tokens)+" budget="+itoaDongu7(budget))
		return true
	}
	return false
}
