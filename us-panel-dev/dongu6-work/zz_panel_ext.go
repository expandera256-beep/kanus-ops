// RECONSTRUCTED — NOT ORIGINAL (Panel-ext: CLI / REA / MCP / SSH / full-scan, 2026-12-19)
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
)

// panelExtState holds CLI/SSH/MCP-profile/scan state for the panel extensions.
type panelExtState struct {
	mu       sync.Mutex
	ssh      *nativeSSHSession
	profiles *mcpProfileStore
	lastScan *FullProjectScan
}

var (
	panelExtMu    sync.Mutex
	panelExtByGUI = map[*guiServer]*panelExtState{}
)

func panelExtFor(g *guiServer) *panelExtState {
	panelExtMu.Lock()
	defer panelExtMu.Unlock()
	st, ok := panelExtByGUI[g]
	if !ok {
		st = &panelExtState{}
		panelExtByGUI[g] = st
	}
	if st.profiles == nil {
		path := ""
		if g != nil && g.s != nil && strings.TrimSpace(g.s.root) != "" {
			path = filepath.Join(g.s.root, ".uspanel", "mcp-profiles.json")
		}
		ps, err := loadMCPProfileStore(path)
		if err != nil {
			ps, _ = loadMCPProfileStore("")
		}
		st.profiles = ps
	}
	return st
}

// handlePanelExtAct routes panel-extension ops. Returns true if handled.
func (g *guiServer) handlePanelExtAct(w http.ResponseWriter, op, text, path string, n int) bool {
	st := panelExtFor(g)
	switch op {
	case "cli-run", "cli-help":
		return g.handleCLIExt(w, st, op, text)
	case "ssh-connect", "ssh-run", "ssh-close", "ssh-status":
		return g.handleSSHExt(w, st, op, text, path)
	case "mcp-profile-list", "mcp-profile-load", "mcp-profile-save", "mcp-tools", "mcp-allow":
		return g.handleMCPExt(w, st, op, text, path)
	case "project-scan", "context-pack-full":
		return g.handleScanExt(w, st, op, text, n)
	case "rea-setup-hint", "rea-mcp-register":
		return g.handleREAExt(w, st, op, text)
	default:
		return false
	}
}

func (g *guiServer) panelExtCancel() {
	st := panelExtFor(g)
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.ssh != nil {
		st.ssh.Close()
		st.ssh = nil
	}
}

func writeExtNotice(g *guiServer, notice string) {
	if g != nil && g.s != nil {
		g.s.notice = notice
	}
}

func marshalExt(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func panelExtCancelCtx(g *guiServer) context.Context {
	st := g.d7()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.cancel != nil {
		return st.cancel.Context()
	}
	return context.Background()
}
