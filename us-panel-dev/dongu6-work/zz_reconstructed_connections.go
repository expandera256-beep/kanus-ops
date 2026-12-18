// RECONSTRUCTED — NOT ORIGINAL (Döngü commercial, 2026-12-18)
// HTTP MCP + app connection profiles: CRUD / select / probe.
// Adapted from published connection-profile intent; not original mcp_http.go.

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type ConnProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // mcp | app
	URL  string `json:"url"`
}

type ConnSettings struct {
	Profiles []ConnProfile `json:"profiles"`
	Selected string        `json:"selected"`
}

type ConnStore struct {
	mu       sync.Mutex
	settings ConnSettings
	tokens   map[string]string // session-only; never persisted
	filename string
}

func newConnStore(filename string) (*ConnStore, error) {
	c := &ConnStore{filename: filename, tokens: map[string]string{}}
	if filename == "" {
		return c, nil
	}
	body, err := os.ReadFile(filename)
	if err == nil {
		if len(body) > 65536 || json.Unmarshal(body, &c.settings) != nil {
			return nil, errors.New("Bağlantı ayarları geçersiz")
		}
		if err := validConnSettings(c.settings); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return c, nil
}

func connProfileURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(raw, "\r\n") {
		return nil, errors.New("Bağlantı URL'si geçersiz; anahtarı URL içine yazmayın")
	}
	ip := net.ParseIP(u.Hostname())
	local := strings.EqualFold(u.Hostname(), "localhost") || ip != nil && ip.IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return nil, errors.New("HTTPS veya yalnız yerel HTTP bağlantısı gerekli")
	}
	return u, nil
}

func validConnSettings(v ConnSettings) error {
	if len(v.Profiles) > 20 {
		return errors.New("En fazla 20 bağlantı profili")
	}
	seen := map[string]bool{}
	for _, p := range v.Profiles {
		if p.ID == "" || len(p.ID) > 64 || strings.Contains(p.ID, "/") || len(p.Name) == 0 || len(p.Name) > 128 || (p.Kind != "mcp" && p.Kind != "app") || seen[p.ID] {
			return errors.New("Bağlantı kimliği, adı veya türü geçersiz")
		}
		if _, err := connProfileURL(p.URL); err != nil {
			return err
		}
		seen[p.ID] = true
	}
	if v.Selected != "" && !seen[v.Selected] {
		return errors.New("Seçili bağlantı bulunamadı")
	}
	return nil
}

func (c *ConnStore) View() ConnSettings {
	c.mu.Lock()
	defer c.mu.Unlock()
	return ConnSettings{Profiles: append([]ConnProfile{}, c.settings.Profiles...), Selected: c.settings.Selected}
}

func (c *ConnStore) Save(v ConnSettings, tokens map[string]string) error {
	if err := validConnSettings(v); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	public := ConnSettings{Profiles: append([]ConnProfile{}, v.Profiles...), Selected: v.Selected}
	if c.filename != "" {
		body, _ := json.MarshalIndent(public, "", "  ")
		if len(body) > 65536 {
			return errors.New("Bağlantı ayarları boyut sınırını aştı")
		}
		dir := filepath.Dir(c.filename)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return errors.New("Ayar klasörü oluşturulamadı")
		}
		tmp, err := os.CreateTemp(dir, ".connections-*")
		if err != nil {
			return errors.New("Ayar dosyası açılamadı")
		}
		name := tmp.Name()
		defer os.Remove(name)
		if _, err = tmp.Write(body); err != nil {
			_ = tmp.Close()
			return errors.New("Bağlantılar kaydedilemedi")
		}
		_ = tmp.Sync()
		if err := tmp.Close(); err != nil || os.Rename(name, c.filename) != nil {
			return errors.New("Bağlantılar kaydedilemedi")
		}
	}
	retained := map[string]string{}
	for _, p := range v.Profiles {
		retained[p.ID] = c.tokens[p.ID]
	}
	for id, tok := range tokens {
		if retained[id] != "" || tok != "" {
			retained[id] = tok
		}
	}
	c.settings = public
	c.tokens = retained
	return nil
}

func (c *ConnStore) Select(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if id == "" {
		c.settings.Selected = ""
		return nil
	}
	for _, p := range c.settings.Profiles {
		if p.ID == id {
			c.settings.Selected = id
			return nil
		}
	}
	return errors.New("Seçili bağlantı bulunamadı")
}

func (c *ConnStore) Probe(parent context.Context, id string) (map[string]any, error) {
	c.mu.Lock()
	var profile ConnProfile
	for _, v := range c.settings.Profiles {
		if v.ID == id {
			profile = v
		}
	}
	token := c.tokens[id]
	c.mu.Unlock()
	if profile.ID == "" || profile.Kind != "mcp" {
		return nil, errors.New("HTTP MCP profili seçin")
	}
	if _, err := connProfileURL(profile.URL); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	transport := &http.Transport{
		DialContext:           checkedConnDial,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("MCP yönlendirmesi kabul edilmedi")
	}}
	session, protocol := "", ""
	rpc := func(method string, requestID int, params any) (json.RawMessage, error) {
		payload := map[string]any{"jsonrpc": "2.0", "method": method}
		if requestID > 0 {
			payload["id"] = requestID
		}
		if params != nil {
			payload["params"] = params
		}
		body, _ := json.Marshal(payload)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, profile.URL, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		if protocol != "" {
			req.Header.Set("MCP-Protocol-Version", protocol)
		}
		response, err := client.Do(req)
		if err != nil {
			return nil, errors.New("MCP bağlantısı kurulamadı")
		}
		defer response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return nil, fmt.Errorf("MCP sunucusu HTTP %d döndürdü", response.StatusCode)
		}
		if requestID == 0 {
			return nil, nil
		}
		if value := response.Header.Get("Mcp-Session-Id"); value != "" {
			if len(value) > 4096 {
				return nil, errors.New("MCP oturum başlığı geçersiz")
			}
			session = value
		}
		var data []byte
		if strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
			scanner := bufio.NewScanner(io.LimitReader(response.Body, (1<<20)+1))
			scanner.Buffer(make([]byte, 4096), 1<<20)
			var lines []string
			for scanner.Scan() {
				line := scanner.Text()
				if line == "" && len(lines) > 0 {
					data = []byte(strings.Join(lines, "\n"))
					break
				}
				if strings.HasPrefix(line, "data:") {
					lines = append(lines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
				}
			}
			if scanner.Err() != nil {
				return nil, errors.New("MCP akışı okunamadı")
			}
		} else {
			data, err = io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
			if err != nil {
				return nil, errors.New("MCP yanıtı okunamadı")
			}
		}
		var envelope struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if len(data) > 1<<20 || json.Unmarshal(data, &envelope) != nil || envelope.ID != requestID || len(envelope.Result) == 0 || (len(envelope.Error) > 0 && string(envelope.Error) != "null") {
			return nil, errors.New("MCP JSON-RPC yanıtı geçersiz")
		}
		return envelope.Result, nil
	}
	result, err := rpc("initialize", 1, map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "KAN.US", "version": "reconstructed"},
	})
	if err != nil {
		return nil, err
	}
	var initialized struct {
		Protocol string `json:"protocolVersion"`
		Server   struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
		Capabilities map[string]json.RawMessage `json:"capabilities"`
	}
	if json.Unmarshal(result, &initialized) != nil || len(initialized.Server.Name) > 128 {
		return nil, errors.New("MCP sunucusu tanıtılamadı")
	}
	allowed := map[string]bool{"2024-11-05": true, "2025-03-26": true, "2025-06-18": true, "2025-11-25": true}
	if !allowed[initialized.Protocol] {
		return nil, errors.New("MCP protokol sürümü desteklenmiyor")
	}
	protocol = initialized.Protocol
	if _, err = rpc("notifications/initialized", 0, nil); err != nil {
		return nil, err
	}
	count := 0
	if _, ok := initialized.Capabilities["tools"]; ok {
		value, err := rpc("tools/list", 2, nil)
		if err != nil {
			return nil, err
		}
		var tools struct {
			Tools []json.RawMessage `json:"tools"`
		}
		if json.Unmarshal(value, &tools) != nil {
			return nil, errors.New("MCP araç listesi geçersiz")
		}
		count = len(tools.Tools)
	}
	return map[string]any{"connected": true, "server": initialized.Server.Name, "protocol": protocol, "tools": count, "tool_execution": false}, nil
}

func checkedConnDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	local := strings.EqualFold(host, "localhost")
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		local = true
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("MCP sunucusu çözümlenemedi")
	}
	for _, value := range ips {
		ip := value.IP
		blocked := !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
		for _, cidr := range []string{"100.64.0.0/10", "198.18.0.0/15", "192.0.0.0/24"} {
			_, prefix, _ := net.ParseCIDR(cidr)
			blocked = blocked || prefix.Contains(ip)
		}
		if local && ip.IsLoopback() {
			blocked = false
		}
		if blocked {
			return nil, errors.New("Yerel olmayan özel ağ/metadata adresi kabul edilmedi")
		}
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	return d.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
}
