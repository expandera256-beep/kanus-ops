// RECONSTRUCTED — NOT ORIGINAL (Panel-ext IDE detect/open + lite editor, 2026-12-19)
package main

import (
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// IDEInfo is a detected local IDE/editor binary (no install download — detect only).
type IDEInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Found   bool   `json:"found"`
	Note    string `json:"note,omitempty"`
}

func knownIDECandidates() []IDEInfo {
	cands := []IDEInfo{
		{ID: "cursor", Name: "Cursor", Command: "cursor"},
		{ID: "code", Name: "VS Code", Command: "code"},
		{ID: "codium", Name: "VSCodium", Command: "codium"},
		{ID: "goland", Name: "GoLand", Command: "goland"},
		{ID: "idea", Name: "IntelliJ IDEA", Command: "idea"},
		{ID: "nvim", Name: "Neovim", Command: "nvim"},
		{ID: "vim", Name: "Vim", Command: "vim"},
	}
	if runtime.GOOS == "windows" {
		cands = append(cands,
			IDEInfo{ID: "cursor", Name: "Cursor", Command: "cursor.cmd"},
			IDEInfo{ID: "code", Name: "VS Code", Command: "code.cmd"},
		)
	}
	return cands
}

func detectIDEs() []IDEInfo {
	seen := map[string]bool{}
	var out []IDEInfo
	for _, c := range knownIDECandidates() {
		if seen[c.ID] {
			continue
		}
		path, err := exec.LookPath(c.Command)
		info := c
		if err == nil {
			info.Found = true
			info.Command = path
			info.Note = "PATH"
			seen[c.ID] = true
			out = append(out, info)
		}
	}
	// Always list missing preferred IDs so UI can show install hints (no silent download).
	for _, c := range []IDEInfo{
		{ID: "cursor", Name: "Cursor", Command: "cursor", Note: "Kurulum: https://cursor.com — panel indirici yok"},
		{ID: "code", Name: "VS Code", Command: "code", Note: "Kurulum: resmi VS Code — panel indirici yok"},
	} {
		if !seen[c.ID] {
			out = append(out, c)
		}
	}
	return out
}

func openInIDE(ideID, root, rel string) error {
	root = strings.TrimSpace(root)
	if root == "" || refusedFolder(root) {
		return errString("ide: kök yok")
	}
	target := root
	if rel = filepath.ToSlash(filepath.Clean(strings.TrimSpace(rel))); rel != "" && rel != "." {
		if !validProposalPath(rel) {
			return errString("ide: geçersiz yol")
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if !insideRoot(root, abs) {
			return errString("ide: kök dışı")
		}
		target = abs
	}
	var bin string
	for _, d := range detectIDEs() {
		if d.ID == ideID && d.Found {
			bin = d.Command
			break
		}
	}
	if bin == "" {
		return errString("ide: kurulu değil — ide-detect ile bakın (panel otomatik indirmez)")
	}
	cmd := exec.Command(bin, target)
	cmd.Dir = root
	cmd.Env = safeExecEnv()
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return errString("ide: başlatılamadı")
	}
	// Detach — do not wait.
	go func() { _ = cmd.Wait() }()
	return nil
}

// IDE lite tabs (in-panel) — uses openPath/openText; Ask blocks save.
func (g *guiServer) ideTabOpen(rel string) error {
	rel = filepath.ToSlash(filepath.Clean(strings.TrimSpace(rel)))
	if !validProposalPath(rel) {
		return errString("ide: geçersiz yol")
	}
	if g.s == nil {
		return errString("ide: oturum yok")
	}
	g.s.readFile(rel)
	st := panelExtFor(g)
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, t := range st.ideTabs {
		if t.Path == rel {
			st.ideActive = rel
			return nil
		}
	}
	lang := strings.TrimPrefix(filepath.Ext(rel), ".")
	st.ideTabs = append(st.ideTabs, EditorTab{Path: rel, Text: g.s.openText, Language: lang})
	st.ideActive = rel
	return nil
}

func (g *guiServer) ideTabSave(rel, text string) error {
	if g.mode != nil {
		if err := g.mode.AllowWrite("ide-tab-save"); err != nil {
			return err
		}
	}
	rel = filepath.ToSlash(filepath.Clean(strings.TrimSpace(rel)))
	if !validProposalPath(rel) {
		return errString("ide: geçersiz yol")
	}
	if g.s != nil {
		g.s.saveFile(rel, text)
	}
	st := panelExtFor(g)
	st.mu.Lock()
	for i := range st.ideTabs {
		if st.ideTabs[i].Path == rel {
			st.ideTabs[i].Text = text
			st.ideTabs[i].Dirty = false
		}
	}
	st.mu.Unlock()
	return nil
}

func (g *guiServer) handleIDEExt(w http.ResponseWriter, st *panelExtState, op, text, path string) bool {
	root := ""
	if g.s != nil {
		root = g.s.root
	}
	switch op {
	case "ide-detect", "ide-status":
		writeExtNotice(g, "ide-detect:"+marshalExt(map[string]any{
			"ides":    detectIDEs(),
			"note":    "Kurulum kullanıcıya ait; panel paket indirmez (offline-first).",
			"os":      runtime.GOOS,
			"tabs":    st.ideTabsSafe(),
			"active":  st.ideActiveSafe(),
		}))
		return true

	case "ide-open":
		if g.mode != nil {
			// Launching an external process is allowed in Ask (read-only intent) for viewing.
			// No project mutation.
		}
		ideID := strings.TrimSpace(text)
		if ideID == "" {
			ideID = "cursor"
		}
		if err := openInIDE(ideID, root, path); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		writeExtNotice(g, "ide: açıldı "+ideID)
		return true

	case "ide-tab-open":
		rel := path
		if rel == "" {
			rel = text
		}
		if err := g.ideTabOpen(rel); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		writeExtNotice(g, "ide-tab:"+rel)
		return true

	case "ide-tab-save":
		rel := path
		if err := g.ideTabSave(rel, text); err != nil {
			code := http.StatusConflict
			if strings.Contains(err.Error(), "salt okunur") {
				code = http.StatusForbidden
			}
			http.Error(w, err.Error(), code)
			return true
		}
		writeExtNotice(g, "ide-tab-saved:"+rel)
		return true

	case "ide-tabs":
		writeExtNotice(g, "ide-tabs:"+marshalExt(map[string]any{
			"tabs":   st.ideTabsSafe(),
			"active": st.ideActiveSafe(),
		}))
		return true

	case "ide-setup-hint":
		writeExtNotice(g, "ide-setup:"+marshalExt(map[string]any{
			"steps": []string{
				"1) Cursor veya VS Code kurun (sistem PATH'e ekleyin)",
				"2) ide-detect ile doğrulayın",
				"3) ide-open ile proje klasörünü açın",
				"4) Panel içi sekmeler: ide-tab-open / ide-tab-save (Ask'te kayıt 403)",
			},
			"detected": detectIDEs(),
		}))
		return true
	}
	return false
}

func (st *panelExtState) ideTabsSafe() []EditorTab {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make([]EditorTab, len(st.ideTabs))
	copy(out, st.ideTabs)
	return out
}

func (st *panelExtState) ideActiveSafe() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.ideActive
}
