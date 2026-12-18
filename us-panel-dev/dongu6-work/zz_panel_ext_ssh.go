// RECONSTRUCTED — NOT ORIGINAL (Panel-ext native SSH, 2026-12-19)
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// SSHConnectRequest is the JSON body for ssh-connect (secrets never written to git).
type SSHConnectRequest struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	User       string `json:"user"`
	Password   string `json:"password,omitempty"` // in-memory only
	KeyPath    string `json:"keyPath,omitempty"`  // absolute path to private key
	Passphrase string `json:"passphrase,omitempty"`
}

type nativeSSHSession struct {
	mu     sync.Mutex
	client *ssh.Client
	host   string
	user   string
}

func (s *nativeSSHSession) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		_ = s.client.Close()
		s.client = nil
	}
}

func (s *nativeSSHSession) Connected() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.client != nil
}

func (s *nativeSSHSession) Run(ctx context.Context, cmd string, maxBytes int) (string, error) {
	if s == nil {
		return "", errors.New("ssh: oturum yok")
	}
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()
	if client == nil {
		return "", errors.New("ssh: bağlı değil")
	}
	sess, err := client.NewSession()
	if err != nil {
		return "", errors.New("ssh: oturum açılamadı")
	}
	defer sess.Close()
	var buf bytes.Buffer
	sess.Stdout = &buf
	sess.Stderr = &buf
	done := make(chan error, 1)
	go func() { done <- sess.Run(cmd) }()
	select {
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		return buf.String(), ctx.Err()
	case err := <-done:
		out := buf.String()
		if maxBytes > 0 && len(out) > maxBytes {
			out = out[:maxBytes]
		}
		return out, err
	}
}

func buildSSHAuth(req SSHConnectRequest) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if pw := strings.TrimSpace(req.Password); pw != "" {
		methods = append(methods, ssh.Password(pw))
	}
	if kp := strings.TrimSpace(req.KeyPath); kp != "" {
		if !filepath.IsAbs(kp) {
			return nil, errors.New("ssh: keyPath mutlak yol olmalı (sırlar git'e yazılmaz)")
		}
		// Refuse writing keys into project trees — read only from absolute path.
		raw, err := os.ReadFile(kp)
		if err != nil {
			return nil, errors.New("ssh: anahtar okunamadı")
		}
		var signer ssh.Signer
		pass := []byte(strings.TrimSpace(req.Passphrase))
		if len(pass) > 0 {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(raw, pass)
		} else {
			signer, err = ssh.ParsePrivateKey(raw)
		}
		if err != nil {
			return nil, errors.New("ssh: anahtar ayrıştırılamadı")
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if len(methods) == 0 {
		return nil, errors.New("ssh: password veya keyPath gerekli")
	}
	return methods, nil
}

func openNativeSSH(ctx context.Context, req SSHConnectRequest) (*nativeSSHSession, error) {
	host := strings.TrimSpace(req.Host)
	user := strings.TrimSpace(req.User)
	if host == "" || user == "" {
		return nil, errors.New("ssh: host ve user gerekli")
	}
	port := req.Port
	if port <= 0 {
		port = 22
	}
	auth, err := buildSSHAuth(req)
	if err != nil {
		return nil, err
	}
	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            auth,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // single-user local panel; host keys not persisted
		Timeout:         20 * time.Second,
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	dialer := net.Dialer{Timeout: 20 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, errors.New("ssh: bağlantı başarısız")
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, errors.New("ssh: el sıkışma başarısız")
	}
	client := ssh.NewClient(c, chans, reqs)
	return &nativeSSHSession{client: client, host: host, user: user}, nil
}

func (g *guiServer) handleSSHExt(w http.ResponseWriter, st *panelExtState, op, text, path string) bool {
	switch op {
	case "ssh-status":
		st.mu.Lock()
		sess := st.ssh
		st.mu.Unlock()
		info := map[string]any{"connected": false}
		if sess != nil && sess.Connected() {
			info["connected"] = true
			info["host"] = sess.host
			info["user"] = sess.user
		}
		writeExtNotice(g, "ssh-status:"+marshalExt(info))
		return true

	case "ssh-close":
		st.mu.Lock()
		if st.ssh != nil {
			st.ssh.Close()
			st.ssh = nil
		}
		st.mu.Unlock()
		writeExtNotice(g, "ssh: kapatıldı")
		return true

	case "ssh-connect":
		if g.mode != nil {
			if err := g.mode.AllowWrite("ssh-connect"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		var req SSHConnectRequest
		if err := json.Unmarshal([]byte(text), &req); err != nil {
			http.Error(w, "ssh-connect JSON geçersiz", http.StatusBadRequest)
			return true
		}
		// Never persist password/key material to disk from this path.
		ctx := panelExtCancelCtx(g)
		sess, err := openNativeSSH(ctx, req)
		// Zero sensitive fields after use.
		req.Password = ""
		req.Passphrase = ""
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		st.mu.Lock()
		if st.ssh != nil {
			st.ssh.Close()
		}
		st.ssh = sess
		st.mu.Unlock()
		writeExtNotice(g, "ssh: bağlandı "+sess.user+"@"+sess.host)
		_ = path
		return true

	case "ssh-run":
		cmd := strings.TrimSpace(text)
		if cmd == "" {
			http.Error(w, "ssh-run: komut boş", http.StatusBadRequest)
			return true
		}
		if g.mode != nil {
			if err := g.mode.AllowMutatingCommand(cmd); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		st.mu.Lock()
		sess := st.ssh
		st.mu.Unlock()
		if sess == nil || !sess.Connected() {
			http.Error(w, "ssh: bağlı değil", http.StatusConflict)
			return true
		}
		ctx := panelExtCancelCtx(g)
		out, err := sess.Run(ctx, cmd, 64<<10)
		notice := "ssh-run ok"
		if err != nil {
			notice = "ssh-run hata: " + err.Error()
		}
		if out != "" {
			notice += "\n" + truncateRunes(out, 4000)
		}
		writeExtNotice(g, notice)
		return true
	}
	return false
}
