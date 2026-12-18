// RECONSTRUCTED — NOT ORIGINAL (Panel-ext REA.tools integration, 2026-12-19)
// Official surface: https://rea.tools/tr/ — setup via `npx rea-agents@<pin> setup`,
// MCP stdio: `npx -y rea-agents@<pin> mcp` (no invented HTTP endpoints).
package main

import (
	"net/http"
	"os"
	"strings"
)

// REASetupHint returns offline-first setup guidance from official docs.
func REASetupHint() map[string]any {
	ver := reaAgentsVersion()
	offline := strings.TrimSpace(os.Getenv("US_REA_OFFLINE")) == "1"
	return map[string]any{
		"docs":     "https://rea.tools/tr/",
		"setup":    "npx rea-agents@" + ver + " setup",
		"doctor":   "npx -y rea-agents@" + ver + " doctor --json",
		"mcp":      []string{"npx", "-y", "rea-agents@" + ver, "mcp"},
		"cli":      []string{"inspect-artifact", "analyze-javascript-application", "inspect-pe-imports", "inspect-binary-layout", "doctor"},
		"offline":  offline || true, // UI always offers offline static path
		"note":     "Harici CDN yok. rea-agents yoksa çevrimdışı statik analiz kullanılır. Sahte başarı yok.",
		"registry": "io.github.morluto/rea",
	}
}

func (g *guiServer) handleREAExt(w http.ResponseWriter, st *panelExtState, op, text string) bool {
	switch op {
	case "rea-setup-hint":
		writeExtNotice(g, "rea-hint:"+marshalExt(REASetupHint()))
		return true

	case "rea-mcp-register":
		if g.mode != nil {
			if err := g.mode.AllowWrite("rea-mcp-register"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		// Load official REA MCP profile into the live MCP client (no remote call).
		if err := g.applyMCPProfile("rea"); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		// Persist profile selection under project .uspanel (no secrets).
		if g.s != nil && strings.TrimSpace(g.s.root) != "" {
			st.profiles.path = strings.TrimRight(g.s.root, "/\\") + "/.uspanel/mcp-profiles.json"
			_ = st.profiles.Save(nil, "rea")
		}
		writeExtNotice(g, "REA MCP profili kaydedildi (npx rea-agents@"+reaAgentsVersion()+" mcp). Offline UI hazır; doctor için rea-setup-hint.")
		_ = text
		return true
	}
	return false
}
