// RECONSTRUCTED — NOT ORIGINAL (Panel-ext file explorer, 2026-12-19)
package main

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ExplorerEntry is one row in the project tree listing.
type ExplorerEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Dir   bool   `json:"dir"`
	Bytes int64  `json:"bytes,omitempty"`
}

// ExplorerListing is a bounded directory listing under the project root.
type ExplorerListing struct {
	Cwd     string           `json:"cwd"`
	Parent  string           `json:"parent,omitempty"`
	Entries []ExplorerEntry  `json:"entries"`
	Trunc   bool             `json:"truncated"`
}

const explorerMaxEntries = 400

func listExplorerDir(root, cwd string) (ExplorerListing, error) {
	root = strings.TrimSpace(root)
	if root == "" || refusedFolder(root) {
		return ExplorerListing{}, errString("explorer: kök yok/reddedildi")
	}
	cwd = filepath.ToSlash(filepath.Clean(strings.TrimSpace(cwd)))
	if cwd == "." || cwd == "/" {
		cwd = ""
	}
	if strings.HasPrefix(cwd, "..") || strings.Contains(cwd, "/../") {
		return ExplorerListing{}, errString("explorer: geçersiz cwd")
	}
	abs := root
	if cwd != "" {
		abs = filepath.Join(root, filepath.FromSlash(cwd))
	}
	if !insideRoot(root, abs) {
		return ExplorerListing{}, errString("explorer: kök dışı")
	}
	info, err := os.Lstat(abs)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ExplorerListing{}, errString("explorer: klasör değil")
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return ExplorerListing{}, errString("explorer: okunamadı")
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir() != entries[j].IsDir() {
			return entries[i].IsDir()
		}
		return entries[i].Name() < entries[j].Name()
	})
	out := ExplorerListing{Cwd: cwd}
	if cwd != "" {
		parent := filepath.ToSlash(filepath.Dir(cwd))
		if parent == "." {
			parent = ""
		}
		out.Parent = parent
	}
	for _, e := range entries {
		if len(out.Entries) >= explorerMaxEntries {
			out.Trunc = true
			break
		}
		name := e.Name()
		if e.Type()&os.ModeSymlink != 0 {
			continue
		}
		if codeIntelSkippedDir(name) || codeIntelSecretName(name) {
			continue
		}
		rel := name
		if cwd != "" {
			rel = cwd + "/" + name
		}
		ent := ExplorerEntry{Name: name, Path: filepath.ToSlash(rel), Dir: e.IsDir()}
		if !e.IsDir() {
			if fi, ferr := e.Info(); ferr == nil {
				ent.Bytes = fi.Size()
			}
		}
		out.Entries = append(out.Entries, ent)
	}
	return out, nil
}

func (g *guiServer) handleExplorerExt(w http.ResponseWriter, st *panelExtState, op, text, path string) bool {
	root := ""
	if g.s != nil {
		root = g.s.root
	}
	switch op {
	case "fs-list":
		cwd := text
		if cwd == "" {
			cwd = path
		}
		list, err := listExplorerDir(root, cwd)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		st.mu.Lock()
		st.explorerCwd = list.Cwd
		st.mu.Unlock()
		writeExtNotice(g, "fs-list:"+marshalExt(list))
		return true

	case "fs-open":
		rel := strings.TrimSpace(path)
		if rel == "" {
			rel = strings.TrimSpace(text)
		}
		rel = filepath.ToSlash(filepath.Clean(rel))
		if !validProposalPath(rel) {
			http.Error(w, "explorer: geçersiz yol", http.StatusBadRequest)
			return true
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if !insideRoot(root, abs) {
			http.Error(w, "explorer: kök dışı", http.StatusBadRequest)
			return true
		}
		info, err := os.Lstat(abs)
		if err != nil {
			http.Error(w, "explorer: yok", http.StatusNotFound)
			return true
		}
		if info.IsDir() {
			list, lerr := listExplorerDir(root, rel)
			if lerr != nil {
				http.Error(w, lerr.Error(), http.StatusBadRequest)
				return true
			}
			st.mu.Lock()
			st.explorerCwd = list.Cwd
			st.mu.Unlock()
			writeExtNotice(g, "fs-list:"+marshalExt(list))
			return true
		}
		// Read-only open — always allowed in Ask.
		if g.s != nil {
			g.s.readFile(rel)
		}
		writeExtNotice(g, "fs-open:"+rel)
		return true

	case "fs-mkdir":
		if g.mode != nil {
			if err := g.mode.AllowWrite("fs-mkdir"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		rel := filepath.ToSlash(filepath.Clean(strings.TrimSpace(path)))
		if rel == "" {
			rel = filepath.ToSlash(filepath.Clean(strings.TrimSpace(text)))
		}
		if !validProposalPath(rel) {
			http.Error(w, "explorer: geçersiz yol", http.StatusBadRequest)
			return true
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if !insideRoot(root, abs) {
			http.Error(w, "explorer: kök dışı", http.StatusBadRequest)
			return true
		}
		if err := os.MkdirAll(abs, 0o755); err != nil {
			http.Error(w, "explorer: mkdir başarısız", http.StatusConflict)
			return true
		}
		writeExtNotice(g, "fs-mkdir:"+rel)
		return true

	case "fs-write":
		if g.mode != nil {
			if err := g.mode.AllowWrite("fs-write"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		rel := filepath.ToSlash(filepath.Clean(strings.TrimSpace(path)))
		if !validProposalPath(rel) {
			http.Error(w, "explorer: geçersiz yol", http.StatusBadRequest)
			return true
		}
		if g.s != nil {
			g.s.saveFile(rel, text)
		}
		writeExtNotice(g, "fs-write:"+rel)
		return true
	}
	return false
}
