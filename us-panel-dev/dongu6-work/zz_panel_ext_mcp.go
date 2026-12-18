// RECONSTRUCTED — NOT ORIGINAL (Panel-ext expanded MCP profiles, 2026-12-19)
package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// MCPProfile is a named set of MCP servers (stdio handshake preserved).
type MCPProfile struct {
	Name    string            `json:"name"`
	Servers []MCPServerConfig `json:"servers"`
}

type mcpProfileStore struct {
	mu       sync.Mutex
	path     string
	profiles []MCPProfile
	active   string
}

func defaultMCPProfiles() []MCPProfile {
	ver := reaAgentsVersion()
	return []MCPProfile{
		{
			Name: "rea",
			Servers: []MCPServerConfig{{
				Name:      "rea",
				Transport: "stdio",
				// Official REA MCP: npx -y rea-agents@<pin> mcp (rea.tools docs).
				Command: []string{"npx", "-y", "rea-agents@" + ver, "mcp"},
			}},
		},
		{
			Name: "filesystem-demo",
			Servers: []MCPServerConfig{{
				Name:      "demo",
				Transport: "stdio",
				Command:   []string{"echo", "mcp-demo"}, // placeholder; CallStdio still requires real server
			}},
		},
		{
			Name: "empty",
			Servers: []MCPServerConfig{},
		},
	}
}

func loadMCPProfileStore(path string) (*mcpProfileStore, error) {
	st := &mcpProfileStore{path: path, profiles: defaultMCPProfiles(), active: "rea"}
	if path == "" {
		return st, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return st, err
	}
	var payload struct {
		Active   string       `json:"active"`
		Profiles []MCPProfile `json:"profiles"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return st, err
	}
	if len(payload.Profiles) > 0 {
		st.profiles = payload.Profiles
	}
	if payload.Active != "" {
		st.active = payload.Active
	}
	return st, nil
}

func (s *mcpProfileStore) List() []MCPProfile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]MCPProfile, len(s.profiles))
	copy(out, s.profiles)
	return out
}

func (s *mcpProfileStore) Active() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

func (s *mcpProfileStore) Save(profiles []MCPProfile, active string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(profiles) > 0 {
		s.profiles = profiles
	}
	if active != "" {
		s.active = active
	}
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	payload := struct {
		Active   string       `json:"active"`
		Profiles []MCPProfile `json:"profiles"`
	}{Active: s.active, Profiles: s.profiles}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, raw, 0o600)
}

func (s *mcpProfileStore) Find(name string) (MCPProfile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.profiles {
		if p.Name == name {
			return p, true
		}
	}
	return MCPProfile{}, false
}

func (g *guiServer) applyMCPProfile(name string) error {
	st := panelExtFor(g)
	prof, ok := st.profiles.Find(name)
	if !ok {
		return errors.New("MCP profil yok: " + name)
	}
	d7 := g.d7()
	d7.mu.Lock()
	if d7.mcp == nil {
		d7.mcp = NewMCPClient(PolicyAlwaysAsk)
	}
	d7.mcp.mu.Lock()
	d7.mcp.configs = append([]MCPServerConfig(nil), prof.Servers...)
	d7.mcp.mu.Unlock()
	d7.mu.Unlock()
	st.profiles.mu.Lock()
	st.profiles.active = name
	st.profiles.mu.Unlock()
	return nil
}

func (g *guiServer) handleMCPExt(w http.ResponseWriter, st *panelExtState, op, text, path string) bool {
	switch op {
	case "mcp-profile-list":
		list := st.profiles.List()
		writeExtNotice(g, "mcp-profiles:"+marshalExt(map[string]any{
			"active":   st.profiles.Active(),
			"profiles": list,
		}))
		return true

	case "mcp-profile-load":
		name := strings.TrimSpace(text)
		if name == "" {
			name = st.profiles.Active()
		}
		if err := g.applyMCPProfile(name); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		writeExtNotice(g, "MCP profil yüklendi: "+name)
		return true

	case "mcp-profile-save":
		if g.mode != nil {
			if err := g.mode.AllowWrite("mcp-profile-save"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		var payload struct {
			Active   string       `json:"active"`
			Profiles []MCPProfile `json:"profiles"`
		}
		if err := json.Unmarshal([]byte(text), &payload); err != nil {
			http.Error(w, "mcp-profile-save JSON geçersiz", http.StatusBadRequest)
			return true
		}
		// Ensure store path follows current root.
		if g.s != nil && strings.TrimSpace(g.s.root) != "" {
			st.profiles.path = filepath.Join(g.s.root, ".uspanel", "mcp-profiles.json")
		}
		if err := st.profiles.Save(payload.Profiles, payload.Active); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		writeExtNotice(g, "MCP profilleri kaydedildi")
		return true

	case "mcp-allow":
		key := strings.TrimSpace(text)
		if key == "" {
			http.Error(w, "mcp-allow: server/tool gerekli", http.StatusBadRequest)
			return true
		}
		if !strings.Contains(key, "/") {
			http.Error(w, "mcp-allow biçimi: server/tool", http.StatusBadRequest)
			return true
		}
		g.d7().mcp.Allow(key)
		writeExtNotice(g, "MCP onay: "+key)
		return true

	case "mcp-tools":
		server := strings.TrimSpace(text)
		if server == "" {
			server = "rea"
		}
		d7 := g.d7()
		if len(d7.mcp.Discover()) == 0 {
			_ = g.applyMCPProfile(st.profiles.Active())
		}
		// tools/list is read-only discovery — still needs allow under AlwaysAsk.
		perm := mcpPermissionKey(server, "tools/list")
		d7.mcp.Allow(perm)
		ctx := panelExtCancelCtx(g)
		out, err := d7.mcp.CallStdioJSONRPC(ctx, server, "tools/list", map[string]any{})
		if err != nil {
			// Honest offline fallback: advertise known REA CLI families, not fake tools/call success.
			writeExtNotice(g, "mcp-tools hata: "+err.Error()+" | offline adaylar: inspect_artifact,analyze_javascript_application,binary_session,doctor")
			return true
		}
		writeExtNotice(g, "mcp-tools:"+truncateRunes(string(out), 4000))
		_ = path
		return true
	}
	return false
}
