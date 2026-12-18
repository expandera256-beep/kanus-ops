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

// panelExtState holds CLI/SSH/MCP-profile/scan/browser/explorer/settings/tunnel state.
type panelExtState struct {
	mu          sync.Mutex
	ssh         *nativeSSHSession
	profiles    *mcpProfileStore
	lastScan    *FullProjectScan
	browserURL  string
	explorerCwd string
	settings    AgentSettings
	tunnels     *tunnelPluginRuntime
	ideTabs     []EditorTab
	ideActive   string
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
	case "browser-allowlist", "browser-open", "browser-nav", "browser-status":
		return g.handleBrowserExt(w, st, op, text, path)
	case "fs-list", "fs-open", "fs-mkdir", "fs-write":
		return g.handleExplorerExt(w, st, op, text, path)
	case "agent-settings-get", "agent-settings-save":
		return g.handleSettingsExt(w, st, op, text)
	case "tunnel-plugin-list", "tunnel-plugin-status", "tunnel-plugin-start", "tunnel-plugin-stop":
		return g.handleTunnelPluginExt(w, st, op, text)
	case "account-status", "account-profile", "account-change-password", "account-remember-email":
		return g.handleAccountExt(w, st, op, text, path)
	case "ide-detect", "ide-status", "ide-open", "ide-tab-open", "ide-tab-save", "ide-tabs", "ide-setup-hint":
		return g.handleIDEExt(w, st, op, text, path)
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
	if st.tunnels != nil {
		st.tunnels.stopAll()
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
