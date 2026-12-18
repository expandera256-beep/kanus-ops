// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ToolPolicy governs automated tool execution.
type ToolPolicy string

const (
	PolicyAlwaysAsk   ToolPolicy = "always-ask"
	PolicyReadOnlyAuto ToolPolicy = "read-only-auto"
	PolicyAllowlist   ToolPolicy = "allowlist"
)

// CheckerWarning is an explicit missing-toolchain notice (never silent nil).
type CheckerWarning struct {
	Name    string `json:"name"`
	Missing bool   `json:"missing"`
	Detail  string `json:"detail"`
}

func DetectCheckers() []CheckerWarning {
	var out []CheckerWarning
	for _, name := range []string{"go", "python3", "node", "rustc"} {
		_, err := exec.LookPath(name)
		if err != nil {
			out = append(out, CheckerWarning{Name: name, Missing: true, Detail: name + " bulunamadı; test/onarım atlanabilir"})
		} else {
			out = append(out, CheckerWarning{Name: name, Missing: false, Detail: name + " hazır"})
		}
	}
	return out
}

// DetectTestRunner picks go/node/python/rust test command for a root.
func DetectTestRunner(root string) (name string, args []string, warning string) {
	checks := map[string]bool{}
	for _, c := range DetectCheckers() {
		checks[c.Name] = !c.Missing
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
		if !checks["go"] {
			return "", nil, "go bulunamadı"
		}
		return "go", []string{"test", "./..."}, ""
	}
	if _, err := os.Stat(filepath.Join(root, "package.json")); err == nil {
		if !checks["node"] {
			return "", nil, "node bulunamadı"
		}
		return "npm", []string{"test", "--silent"}, ""
	}
	if _, err := os.Stat(filepath.Join(root, "pyproject.toml")); err == nil || fileExists(filepath.Join(root, "pytest.ini")) {
		if !checks["python3"] {
			return "", nil, "python3 bulunamadı"
		}
		return "python3", []string{"-m", "pytest", "-q"}, ""
	}
	if _, err := os.Stat(filepath.Join(root, "Cargo.toml")); err == nil {
		if !checks["rustc"] {
			return "", nil, "rustc/cargo bulunamadı"
		}
		return "cargo", []string{"test"}, ""
	}
	return "", nil, "test koşucusu algılanamadı"
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// MCPServerConfig is a local stdio or HTTP MCP endpoint (no secrets in logs).
type MCPServerConfig struct {
	Name    string            `json:"name"`
	Transport string          `json:"transport"` // stdio|http
	Command []string          `json:"command,omitempty"`
	URL     string            `json:"url,omitempty"`
	Env     map[string]string `json:"env,omitempty"` // values never logged
}

type MCPClient struct {
	mu       sync.Mutex
	configs  []MCPServerConfig
	policy   ToolPolicy
	allow    map[string]bool
	timeout  time.Duration
	maxBytes int64
}

func NewMCPClient(policy ToolPolicy) *MCPClient {
	return &MCPClient{
		policy:   policy,
		allow:    map[string]bool{},
		timeout:  15 * time.Second,
		maxBytes: 256 << 10,
	}
}

func (c *MCPClient) LoadConfig(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg struct {
		Servers []MCPServerConfig `json:"servers"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	c.mu.Lock()
	c.configs = cfg.Servers
	c.mu.Unlock()
	return nil
}

func (c *MCPClient) Discover() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	names := make([]string, 0, len(c.configs))
	for _, s := range c.configs {
		names = append(names, s.Name)
	}
	return names
}

func (c *MCPClient) Allow(tool string) {
	c.mu.Lock()
	c.allow[tool] = true
	c.mu.Unlock()
}

func (c *MCPClient) permitted(tool string, mutating bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch c.policy {
	case PolicyAlwaysAsk:
		if !c.allow[tool] {
			return errors.New("MCP: onay gerekli (" + tool + ")")
		}
	case PolicyReadOnlyAuto:
		if mutating && !c.allow[tool] {
			return errors.New("MCP: salt okunur politika; yazma engellendi")
		}
	case PolicyAllowlist:
		if !c.allow[tool] {
			return errors.New("MCP: allowlist dışı")
		}
	}
	return nil
}

// CallStdioJSONRPC runs initialize / tools/list / tools/call over stdio JSON-RPC
// with policy, timeout, and output size caps. Env secrets are never logged.
func (c *MCPClient) CallStdioJSONRPC(ctx context.Context, server, method string, params map[string]any) ([]byte, error) {
	if err := c.permitted(server+"/"+method, method == "tools/call"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	var cfg *MCPServerConfig
	for i := range c.configs {
		if c.configs[i].Name == server {
			cfg = &c.configs[i]
			break
		}
	}
	timeout := c.timeout
	maxBytes := c.maxBytes
	c.mu.Unlock()
	if cfg == nil || cfg.Transport != "stdio" || len(cfg.Command) == 0 {
		return nil, errors.New("MCP stdio sunucu yok")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.Command[0], cfg.Command[1:]...)
	// Env values intentionally not copied into error strings.
	if len(cfg.Env) > 0 {
		env := os.Environ()
		for k, v := range cfg.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, errors.New("MCP stdin açılamadı")
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, errors.New("MCP süreç başlatılamadı")
	}
	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	}
	enc := json.NewEncoder(stdin)
	_ = enc.Encode(req)
	_ = stdin.Close()
	waitErr := cmd.Wait()
	raw := stdout.Bytes()
	if int64(len(raw)) > maxBytes {
		return nil, errors.New("MCP yanıt çok büyük")
	}
	if waitErr != nil && len(raw) == 0 {
		return nil, errors.New("MCP stdio çağrısı başarısız")
	}
	return raw, nil
}

// CallHTTP performs a permissioned MCP-like HTTP call with timeout and size cap.
// Secrets in Env are never included in the returned error or body echo.
func (c *MCPClient) CallHTTP(ctx context.Context, server, path string, mutating bool, body []byte) ([]byte, error) {
	if err := c.permitted(server+"/"+path, mutating); err != nil {
		return nil, err
	}
	c.mu.Lock()
	var cfg *MCPServerConfig
	for i := range c.configs {
		if c.configs[i].Name == server {
			cfg = &c.configs[i]
			break
		}
	}
	timeout := c.timeout
	maxBytes := c.maxBytes
	c.mu.Unlock()
	if cfg == nil || cfg.Transport != "http" || cfg.URL == "" {
		return nil, errors.New("MCP sunucu yok veya http değil")
	}
	if err := validateGateway(cfg.URL); err != nil && !strings.HasPrefix(cfg.URL, "http://127.0.0.1") && !strings.HasPrefix(cfg.URL, "http://localhost") {
		return nil, errors.New("MCP URL reddedildi")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(cfg.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("MCP istek kurulamadı")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("MCP çağrısı başarısız")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, errors.New("MCP yanıt okunamadı")
	}
	if int64(len(raw)) > maxBytes {
		return nil, errors.New("MCP yanıt çok büyük")
	}
	return raw, nil
}

// GitStatus is a safe read of git status (porcelain).
type GitStatus struct {
	Branch  string   `json:"branch"`
	Dirty   []string `json:"dirty"`
	Clean   bool     `json:"clean"`
	Warning string   `json:"warning,omitempty"`
}

func GitPanelStatus(ctx context.Context, root string) (GitStatus, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return GitStatus{Warning: "git bulunamadı"}, nil
	}
	out, err := runGit(ctx, root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return GitStatus{Warning: "git depo değil"}, nil
	}
	st := GitStatus{Branch: strings.TrimSpace(out)}
	porcelain, err := runGit(ctx, root, "status", "--porcelain")
	if err != nil {
		return st, err
	}
	sc := bufio.NewScanner(strings.NewReader(porcelain))
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) != "" {
			st.Dirty = append(st.Dirty, line)
		}
	}
	st.Clean = len(st.Dirty) == 0
	return st, nil
}

func GitDiffPreview(ctx context.Context, root string) (string, error) {
	return runGit(ctx, root, "diff", "--stat")
}

func SuggestCommitMessage(status GitStatus, diffStat string) string {
	n := len(status.Dirty)
	if n == 0 {
		return "chore: empty working tree"
	}
	return "chore: update " + strings.TrimSpace(strings.ReplaceAll(diffStat, "\n", " "))
}

// GitStageCommit stages and commits only after explicit confirm for the message.
// Destructive ops (reset --hard, push --force) are refused here.
func GitStageCommit(ctx context.Context, root, message string, confirm bool) error {
	if !confirm {
		return errors.New("commit için açık onay gerekli")
	}
	msg := strings.TrimSpace(message)
	if msg == "" || strings.ContainsAny(msg, "\x00") {
		return errors.New("commit mesajı geçersiz")
	}
	low := strings.ToLower(msg)
	if strings.Contains(low, "--force") || strings.Contains(low, "reset --hard") {
		return errors.New("yıkıcı git ifadesi reddedildi")
	}
	if _, err := runGit(ctx, root, "add", "-A"); err != nil {
		return err
	}
	_, err := runGit(ctx, root, "commit", "-m", msg)
	return err
}

func runGit(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		return buf.String(), err
	}
	return buf.String(), nil
}

// PolicyAllowsAutoRead reports whether read-only auto policy may run without ask.
func PolicyAllowsAutoRead(p ToolPolicy) bool {
	return p == PolicyReadOnlyAuto || p == PolicyAllowlist
}
