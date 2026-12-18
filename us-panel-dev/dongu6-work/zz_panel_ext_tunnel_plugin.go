// RECONSTRUCTED — NOT ORIGINAL (Panel-ext tunnel plugins, 2026-12-19)
// Forward/reverse tunnel *plugin surface*. Commercial keeps localTunnel closed.
// No secrets in config; opt-in only; loopback-first.
package main

import (
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// TunnelPluginSpec describes a named tunnel plugin (no credentials).
type TunnelPluginSpec struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // forward | reverse
	Local     string `json:"local"`
	Remote    string `json:"remote"`
	Enabled   bool   `json:"enabled"`
	Note      string `json:"note,omitempty"`
}

type tunnelPluginRuntime struct {
	mu       sync.Mutex
	active   map[string]net.Listener
	lastErr  string
}

func newTunnelPluginRuntime() *tunnelPluginRuntime {
	return &tunnelPluginRuntime{active: map[string]net.Listener{}}
}

func defaultTunnelPlugins() []TunnelPluginSpec {
	return []TunnelPluginSpec{
		{
			ID:      "loopback-forward-8080",
			Kind:    "forward",
			Local:   "127.0.0.1:19180",
			Remote:  "127.0.0.1:8080",
			Enabled: false,
			Note:    "Yerel 19180 → 8080 (opt-in). Secret yok.",
		},
		{
			ID:      "loopback-reverse-preview",
			Kind:    "reverse",
			Local:   "127.0.0.1:19181",
			Remote:  "127.0.0.1:4477",
			Enabled: false,
			Note:    "Önizleme paneli için reverse iskelet (opt-in).",
		},
	}
}

// tunnelPluginsAllowed reports whether the plugin surface may start listeners.
// Commercial / go-hook: localTunnel stays closed — plugins refuse start.
// Dev: requires AgentSettings.TunnelPluginsOptIn or US_TUNNEL_PLUGINS=1.
func tunnelPluginsAllowed(settings AgentSettings) (bool, string) {
	if commercialRequired() || hookLicenseMode() {
		return false, "ticari/hook: localTunnel ve tünel eklentileri kapalı"
	}
	if strings.TrimSpace(os.Getenv("US_TUNNEL_PLUGINS")) == "1" {
		return true, "US_TUNNEL_PLUGINS=1"
	}
	if settings.TunnelPluginsOptIn {
		return true, "agent-settings.tunnelPluginsOptIn"
	}
	return false, "opt-in yok (US_TUNNEL_PLUGINS=1 veya ayarlardan açın)"
}

func validateTunnelEndpoint(addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return errString("tunnel: adres boş")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return errString("tunnel: host:port gerekli")
	}
	if port == "" {
		return errString("tunnel: port yok")
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		// Only loopback for plugin surface — no secret-bearing remote relays.
		return errString("tunnel: yalnız loopback (127.0.0.1/::1)")
	}
	// Refuse the commercial local-tunnel gateway port surface as a plugin target
	// when it would impersonate us-local-tunnel.
	if addr == tunnelAddress || strings.HasPrefix(addr, "127.0.0.1:1923") {
		return errString("tunnel: localTunnel adresi eklenti ile açılamaz")
	}
	return nil
}

func (rt *tunnelPluginRuntime) stopAll() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for id, ln := range rt.active {
		_ = ln.Close()
		delete(rt.active, id)
	}
}

func (rt *tunnelPluginRuntime) stop(id string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if ln, ok := rt.active[id]; ok {
		_ = ln.Close()
		delete(rt.active, id)
	}
}

func (rt *tunnelPluginRuntime) status() map[string]any {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	ids := make([]string, 0, len(rt.active))
	for id := range rt.active {
		ids = append(ids, id)
	}
	return map[string]any{
		"active":  ids,
		"lastErr": rt.lastErr,
	}
}

// startForward listens on local and proxies TCP to remote (both loopback).
func (rt *tunnelPluginRuntime) startForward(id, local, remote string) error {
	if err := validateTunnelEndpoint(local); err != nil {
		return err
	}
	if err := validateTunnelEndpoint(remote); err != nil {
		return err
	}
	rt.mu.Lock()
	if _, ok := rt.active[id]; ok {
		rt.mu.Unlock()
		return errString("tunnel: zaten aktif")
	}
	rt.mu.Unlock()
	ln, err := net.Listen("tcp", local)
	if err != nil {
		return errString("tunnel: dinleme başarısız")
	}
	rt.mu.Lock()
	rt.active[id] = ln
	rt.lastErr = ""
	rt.mu.Unlock()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go proxyTunnelConn(c, remote)
		}
	}()
	return nil
}

func proxyTunnelConn(client net.Conn, remote string) {
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(2 * time.Minute))
	upstream, err := net.DialTimeout("tcp", remote, 10*time.Second)
	if err != nil {
		return
	}
	defer upstream.Close()
	_ = upstream.SetDeadline(time.Now().Add(2 * time.Minute))
	done := make(chan struct{}, 2)
	go func() { _, _ = netCopy(upstream, client); done <- struct{}{} }()
	go func() { _, _ = netCopy(client, upstream); done <- struct{}{} }()
	<-done
}

func netCopy(dst net.Conn, src net.Conn) (int64, error) {
	buf := make([]byte, 32<<10)
	var n int64
	for {
		nr, er := src.Read(buf)
		if nr > 0 {
			nw, ew := dst.Write(buf[:nr])
			n += int64(nw)
			if ew != nil {
				return n, ew
			}
		}
		if er != nil {
			return n, er
		}
	}
}

func (g *guiServer) handleTunnelPluginExt(w http.ResponseWriter, st *panelExtState, op, text string) bool {
	st.mu.Lock()
	if st.tunnels == nil {
		st.tunnels = newTunnelPluginRuntime()
	}
	settings := st.settings
	if settings.Version == 0 {
		if loaded, err := loadAgentSettings(); err == nil {
			settings = loaded
			st.settings = loaded
		}
	}
	rt := st.tunnels
	st.mu.Unlock()

	switch op {
	case "tunnel-plugin-list":
		ok, reason := tunnelPluginsAllowed(settings)
		writeExtNotice(g, "tunnel-plugins:"+marshalExt(map[string]any{
			"allowed":  ok,
			"reason":   reason,
			"plugins":  defaultTunnelPlugins(),
			"commercialLocalTunnel": "closed",
		}))
		return true

	case "tunnel-plugin-status":
		ok, reason := tunnelPluginsAllowed(settings)
		stMap := rt.status()
		stMap["allowed"] = ok
		stMap["reason"] = reason
		writeExtNotice(g, "tunnel-status:"+marshalExt(stMap))
		return true

	case "tunnel-plugin-stop":
		id := strings.TrimSpace(text)
		if id == "" || id == "*" {
			rt.stopAll()
			writeExtNotice(g, "tunnel: tümü durduruldu")
			return true
		}
		rt.stop(id)
		writeExtNotice(g, "tunnel: durduruldu "+id)
		return true

	case "tunnel-plugin-start":
		if g.mode != nil {
			if err := g.mode.AllowWrite("tunnel-plugin-start"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		ok, reason := tunnelPluginsAllowed(settings)
		if !ok {
			http.Error(w, "tunnel eklentileri kapalı: "+reason, http.StatusForbidden)
			return true
		}
		id := strings.TrimSpace(text)
		plugins := defaultTunnelPlugins()
		var spec *TunnelPluginSpec
		for i := range plugins {
			if plugins[i].ID == id {
				spec = &plugins[i]
				break
			}
		}
		if spec == nil {
			http.Error(w, "tunnel: bilinmeyen eklenti", http.StatusBadRequest)
			return true
		}
		if spec.Kind != "forward" {
			// Reverse skeleton: advertise only until a vetted reverse impl ships.
			http.Error(w, "tunnel: reverse eklenti iskelet; start henüz yok (dürüst fail)", http.StatusConflict)
			return true
		}
		if err := rt.startForward(spec.ID, spec.Local, spec.Remote); err != nil {
			rt.mu.Lock()
			rt.lastErr = err.Error()
			rt.mu.Unlock()
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		writeExtNotice(g, "tunnel: started "+spec.ID+" "+spec.Local+"→"+spec.Remote)
		return true
	}
	return false
}
