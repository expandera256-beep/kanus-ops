// RECONSTRUCTED — NOT ORIGINAL (Panel-ext agent settings, 2026-12-19)
// Persists non-secret prefs under UserConfigDir/us — never into the git tree.
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// AgentSettings is the durable agent preference document (no secrets).
type AgentSettings struct {
	Version            int    `json:"version"`
	Mode               string `json:"mode"`               // agent|plan|ask|debug
	ModelHint          string `json:"modelHint"`          // display / preferred id — not a key
	ContextBudget      int    `json:"contextBudget"`      // tokens hint for packs
	ShowCredits        bool   `json:"showCredits"`
	MCPPolicy          string `json:"mcpPolicy"`          // always-ask|read-only-auto|allowlist
	TunnelPluginsOptIn bool   `json:"tunnelPluginsOptIn"` // requires non-commercial + opt-in
	BrowserHome        string `json:"browserHome"`        // path:index.html or loopback URL
	Locale             string `json:"locale"`             // tr|en
	// Advanced (ileri seviye ayarlar)
	PreferredIDE       string `json:"preferredIDE"`       // cursor|code|…
	TabSize            int    `json:"tabSize"`
	FontSize           int    `json:"fontSize"`
	WordWrap           bool   `json:"wordWrap"`
	LineNumbers        bool   `json:"lineNumbers"`
	AutoSave           bool   `json:"autoSave"`
	AutoCheckpoint     bool   `json:"autoCheckpoint"`
	CompactUI          bool   `json:"compactUI"`
	DiffDefault        string `json:"diffDefault"` // unified|side-by-side
	ConfirmMutations   bool   `json:"confirmMutations"`
	ExplorerMaxEntries int    `json:"explorerMaxEntries"`
	SoftWrapChat       bool   `json:"softWrapChat"`
	ShowTokenMeter     bool   `json:"showTokenMeter"`
}

func defaultAgentSettings() AgentSettings {
	return AgentSettings{
		Version:            2,
		Mode:               string(ModeAgent),
		ModelHint:          "",
		ContextBudget:      4096,
		ShowCredits:        true,
		MCPPolicy:          string(PolicyAlwaysAsk),
		Locale:             "tr",
		PreferredIDE:       "cursor",
		TabSize:            4,
		FontSize:           13,
		WordWrap:           true,
		LineNumbers:        true,
		AutoSave:           false,
		AutoCheckpoint:     true,
		CompactUI:          true,
		DiffDefault:        string(DiffUnified),
		ConfirmMutations:   true,
		ExplorerMaxEntries: explorerMaxEntries,
		SoftWrapChat:       true,
		ShowTokenMeter:     true,
	}
}

func agentSettingsPath() string {
	return filepath.Join(persistentAdminDir(), "agent-settings.json")
}

func loadAgentSettings() (AgentSettings, error) {
	path := agentSettingsPath()
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return defaultAgentSettings(), nil
		}
		return defaultAgentSettings(), err
	}
	var s AgentSettings
	if err := json.Unmarshal(raw, &s); err != nil {
		return defaultAgentSettings(), err
	}
	if s.Version == 0 {
		s.Version = 2
	}
	s = sanitizeAgentSettings(s)
	return s, nil
}

func sanitizeAgentSettings(s AgentSettings) AgentSettings {
	def := defaultAgentSettings()
	switch StudioMode(strings.ToLower(strings.TrimSpace(s.Mode))) {
	case ModeAgent, ModePlan, ModeAsk, ModeDebug:
		s.Mode = strings.ToLower(strings.TrimSpace(s.Mode))
	default:
		s.Mode = def.Mode
	}
	switch ToolPolicy(s.MCPPolicy) {
	case PolicyAlwaysAsk, PolicyReadOnlyAuto, PolicyAllowlist:
	default:
		s.MCPPolicy = def.MCPPolicy
	}
	if s.ContextBudget <= 0 || s.ContextBudget > orchestrationBudgetTokens {
		s.ContextBudget = def.ContextBudget
	}
	// Strip anything that looks like a secret.
	if looksLikeSecret(s.ModelHint) {
		s.ModelHint = ""
	}
	if looksLikeSecret(s.BrowserHome) {
		s.BrowserHome = ""
	}
	if s.Locale != "tr" && s.Locale != "en" {
		s.Locale = "tr"
	}
	ide := strings.ToLower(strings.TrimSpace(s.PreferredIDE))
	switch ide {
	case "cursor", "code", "codium", "goland", "idea", "nvim", "vim":
		s.PreferredIDE = ide
	default:
		s.PreferredIDE = def.PreferredIDE
	}
	if s.TabSize < 1 || s.TabSize > 8 {
		s.TabSize = def.TabSize
	}
	if s.FontSize < 10 || s.FontSize > 28 {
		s.FontSize = def.FontSize
	}
	switch DiffViewMode(s.DiffDefault) {
	case DiffUnified, DiffSide:
	default:
		s.DiffDefault = def.DiffDefault
	}
	if s.ExplorerMaxEntries < 40 || s.ExplorerMaxEntries > 2000 {
		s.ExplorerMaxEntries = def.ExplorerMaxEntries
	}
	s.Version = 2
	return s
}

func looksLikeSecret(v string) bool {
	low := strings.ToLower(strings.TrimSpace(v))
	if low == "" {
		return false
	}
	for _, needle := range []string{"sk-", "api_key", "apikey", "password", "secret", "token=", "bearer "} {
		if strings.Contains(low, needle) {
			return true
		}
	}
	return len(v) > 200
}

func saveAgentSettings(s AgentSettings) error {
	s = sanitizeAgentSettings(s)
	dir := persistentAdminDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(agentSettingsPath(), raw, 0o600)
}

func (g *guiServer) applyAgentSettings(s AgentSettings) {
	s = sanitizeAgentSettings(s)
	if g.mode != nil {
		_ = g.mode.SetMode(StudioMode(s.Mode))
	} else {
		g.mode = NewModeGuard(StudioMode(s.Mode))
	}
	d7 := g.d7()
	d7.mu.Lock()
	if d7.mcp == nil {
		d7.mcp = NewMCPClient(ToolPolicy(s.MCPPolicy))
	} else {
		d7.mcp.mu.Lock()
		d7.mcp.policy = ToolPolicy(s.MCPPolicy)
		d7.mcp.mu.Unlock()
	}
	d7.mu.Unlock()
	st := panelExtFor(g)
	st.mu.Lock()
	st.settings = s
	st.mu.Unlock()
}

func (g *guiServer) handleSettingsExt(w http.ResponseWriter, st *panelExtState, op, text string) bool {
	switch op {
	case "agent-settings-get":
		s, err := loadAgentSettings()
		if err != nil {
			s = defaultAgentSettings()
		}
		st.mu.Lock()
		st.settings = s
		st.mu.Unlock()
		writeExtNotice(g, "agent-settings:"+marshalExt(s))
		return true

	case "agent-settings-save":
		if g.mode != nil {
			// Saving prefs is allowed in Ask (non-mutating to project); still gate if mode forbids.
			// Prefs live outside the project tree — AllowWrite would block Ask unnecessarily.
			// Use explicit Ask-safe path: only refuse if text tries to embed secrets (sanitize).
		}
		var s AgentSettings
		if err := json.Unmarshal([]byte(text), &s); err != nil {
			http.Error(w, "agent-settings JSON geçersiz", http.StatusBadRequest)
			return true
		}
		s = sanitizeAgentSettings(s)
		if err := saveAgentSettings(s); err != nil {
			http.Error(w, "agent-settings kaydedilemedi", http.StatusConflict)
			return true
		}
		g.applyAgentSettings(s)
		writeExtNotice(g, "agent-settings kaydedildi (UserConfigDir/us; git'e yazılmaz)")
		return true
	}
	return false
}
