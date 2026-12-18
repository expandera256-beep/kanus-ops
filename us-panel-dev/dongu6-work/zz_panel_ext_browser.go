// RECONSTRUCTED — NOT ORIGINAL (Panel-ext built-in browser/preview, 2026-12-19)
package main

import (
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
)

// BrowserAllowlist documents safe targets for the in-panel preview.
// No arbitrary remote browse; offline-first; GUI must set iframe.src (no innerHTML).
type BrowserAllowlist struct {
	Schemes []string `json:"schemes"`
	Hosts   []string `json:"hosts"`
	Exts    []string `json:"exts"`
	Local   string   `json:"localPreview"` // /view?path=
	Note    string   `json:"note"`
}

func defaultBrowserAllowlist() BrowserAllowlist {
	return BrowserAllowlist{
		Schemes: []string{"http", "https"},
		Hosts:   []string{"127.0.0.1", "localhost", "::1"},
		Exts:    []string{".html", ".htm", ".svg", ".png", ".txt", ".md", ".css"},
		Local:   "/view?path=",
		Note:    "Yalnız loopback veya proje /view önizlemesi. XSS: iframe.src; HTML injection yok.",
	}
}

// ValidateBrowserURL returns a safe absolute URL for iframe.src, or error.
func ValidateBrowserURL(raw, root string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errString("browser: URL boş")
	}
	// Local project preview shorthand: path:foo.html or file:foo.html
	if strings.HasPrefix(raw, "path:") || strings.HasPrefix(raw, "file:") {
		rel := strings.TrimPrefix(strings.TrimPrefix(raw, "path:"), "file:")
		rel = filepath.ToSlash(filepath.Clean(strings.TrimSpace(rel)))
		if !browserExtOK(rel) || !validProposalPath(rel) {
			return "", errString("browser: yerel önizleme uzantısı/yolu reddedildi")
		}
		if root != "" {
			abs := filepath.Join(root, filepath.FromSlash(rel))
			if !insideRoot(root, abs) {
				return "", errString("browser: kök dışı yol")
			}
		}
		return "/view?path=" + url.QueryEscape(rel), nil
	}
	if strings.HasPrefix(raw, "/view?") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", errString("browser: /view geçersiz")
		}
		rel := filepath.ToSlash(filepath.Clean(u.Query().Get("path")))
		if !browserExtOK(rel) || !validProposalPath(rel) {
			return "", errString("browser: /view path reddedildi")
		}
		return "/view?path=" + url.QueryEscape(rel), nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil {
		return "", errString("browser: URL geçersiz")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errString("browser: yalnız http(s)")
	}
	host := strings.ToLower(u.Hostname())
	if !browserHostOK(host) {
		return "", errString("browser: host allowlist dışı (loopback)")
	}
	// Normalize to loopback form without credentials.
	port := u.Port()
	addr := host
	if port != "" {
		addr = net.JoinHostPort(host, port)
	}
	out := scheme + "://" + addr + u.RequestURI()
	if u.RequestURI() == "" {
		out = scheme + "://" + addr + "/"
	}
	return out, nil
}

func browserExtOK(rel string) bool {
	ext := strings.ToLower(filepath.Ext(rel))
	switch ext {
	case ".html", ".htm", ".svg", ".png", ".txt", ".md", ".css":
		return true
	default:
		return false
	}
}

func browserHostOK(host string) bool {
	switch host {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (g *guiServer) handleBrowserExt(w http.ResponseWriter, st *panelExtState, op, text, path string) bool {
	switch op {
	case "browser-allowlist":
		writeExtNotice(g, "browser-allowlist:"+marshalExt(defaultBrowserAllowlist()))
		return true
	case "browser-open", "browser-nav":
		root := ""
		if g.s != nil {
			root = g.s.root
		}
		target := text
		if target == "" && path != "" {
			target = "path:" + path
		}
		safe, err := ValidateBrowserURL(target, root)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		st.mu.Lock()
		st.browserURL = safe
		st.mu.Unlock()
		writeExtNotice(g, "browser-url:"+safe)
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "tool", Data: "browser-open"})
		}
		return true
	case "browser-status":
		st.mu.Lock()
		u := st.browserURL
		st.mu.Unlock()
		writeExtNotice(g, "browser-status:"+marshalExt(map[string]any{
			"url":       u,
			"allowlist": defaultBrowserAllowlist(),
		}))
		return true
	}
	return false
}
