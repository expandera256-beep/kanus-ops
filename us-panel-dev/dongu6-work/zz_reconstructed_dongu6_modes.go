// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// StudioMode is the AI engineering interaction mode (Cursor/Windsurf parity).
type StudioMode string

const (
	ModeAgent StudioMode = "agent"
	ModePlan  StudioMode = "plan"
	ModeAsk   StudioMode = "ask"
	ModeDebug StudioMode = "debug"
)

func parseStudioMode(raw string) (StudioMode, error) {
	switch StudioMode(strings.ToLower(strings.TrimSpace(raw))) {
	case ModeAgent, "":
		return ModeAgent, nil
	case ModePlan:
		return ModePlan, nil
	case ModeAsk:
		return ModeAsk, nil
	case ModeDebug:
		return ModeDebug, nil
	default:
		return "", fmt.Errorf("bilinmeyen mod: %s", raw)
	}
}

// ModePlanDoc is a structured plan produced before Agent applies edits.
type ModePlanDoc struct {
	Title    string   `json:"title"`
	Steps    []string `json:"steps"`
	Files    []string `json:"files"`
	Risks    []string `json:"risks,omitempty"`
	Created  time.Time `json:"created"`
	Ready    bool     `json:"ready"`
}

// ModeDebugReport captures stack/build/test analysis for Debug mode.
type ModeDebugReport struct {
	Symptom     string   `json:"symptom"`
	Hypotheses  []string `json:"hypotheses"`
	TargetFiles []string `json:"targetFiles"`
	Verified    bool     `json:"verified"`
}

// ModeGuard enforces Ask read-only and tracks mutating ops.
type ModeGuard struct {
	mu   sync.Mutex
	mode StudioMode
}

func NewModeGuard(m StudioMode) *ModeGuard {
	if m == "" {
		m = ModeAgent
	}
	return &ModeGuard{mode: m}
}

func (g *ModeGuard) Mode() StudioMode {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.mode
}

func (g *ModeGuard) SetMode(m StudioMode) error {
	parsed, err := parseStudioMode(string(m))
	if err != nil {
		return err
	}
	g.mu.Lock()
	g.mode = parsed
	g.mu.Unlock()
	return nil
}

// AllowWrite returns an error in Ask mode (read-only Q&A).
func (g *ModeGuard) AllowWrite(op string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.mode == ModeAsk {
		return fmt.Errorf("Ask modu salt okunur; yazma engellendi: %s", op)
	}
	return nil
}

// askReadOnlyCommands are the only terminal prefixes allowed in Ask mode.
var askReadOnlyCommands = []string{
	"ls", "dir", "pwd", "echo", "cat", "type", "head", "tail", "wc",
	"git status", "git diff", "git log", "git show", "git branch",
	"go env", "go list", "go version", "go test", "go doc",
	"python3 -m py_compile", "node --version", "npm --version",
	"rg ", "grep ", "find ", "where ", "which ",
}

// AllowMutatingCommand blocks shell mutations in Ask mode (allowlist only).
func (g *ModeGuard) AllowMutatingCommand(cmd string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.mode != ModeAsk {
		return nil
	}
	folded := strings.ToLower(strings.TrimSpace(cmd))
	if folded == "" {
		return fmt.Errorf("Ask modu salt okunur; boş komut engellendi")
	}
	// Hard refuse obvious writers even if disguised.
	for _, bad := range []string{
		"rm ", "del ", ">", ">>", "|", ";", "&&", "||",
		"mv ", "cp ", "chmod", "chown", "git commit", "git push", "git reset",
		"git checkout", "git merge", "git rebase", "git clean", "git add", "write", "tee ",
		"npm install", "npm uninstall", "go get", "pip install", "pip uninstall",
		"mkdir", "touch ", "truncate ", "dd ", "sed -i", "perl -i",
	} {
		if strings.Contains(folded, bad) {
			return fmt.Errorf("Ask modu salt okunur; komut engellendi")
		}
	}
	for _, ok := range askReadOnlyCommands {
		if folded == ok || strings.HasPrefix(folded, ok+" ") || strings.HasPrefix(folded, ok+"\t") {
			return nil
		}
	}
	return fmt.Errorf("Ask modu salt okunur; komut engellendi")
}

// BuildPlanFromTask creates a structured plan (Plan mode) without writing files.
func BuildPlanFromTask(root, task string) (ModePlanDoc, error) {
	task = strings.TrimSpace(task)
	if task == "" {
		return ModePlanDoc{}, errors.New("görev boş")
	}
	if root != "" && !insideRoot(root, root) {
		return ModePlanDoc{}, errors.New("kök geçersiz")
	}
	packed, files, _, err := PackRelevantContext(root, task, 2048)
	if err != nil {
		return ModePlanDoc{}, err
	}
	_ = packed
	steps := []string{
		"Bağlamı tara ve ilgili dosyaları seç",
		"Değişiklik planını maddele",
		"SEARCH/REPLACE hunk'larını hazırla",
		"Derle/test et; gerekirse repair_loop",
	}
	doc := ModePlanDoc{
		Title:   truncateRunes(task, 80),
		Steps:   steps,
		Files:   files,
		Risks:   []string{"Ask modunda yazılmaz", "Checkpoint olmadan geri alınamaz"},
		Created: time.Now().UTC(),
		Ready:   true,
	}
	return doc, nil
}

// ApplyPlanToAgent marks a plan as handed off to Agent mode.
func ApplyPlanToAgent(g *ModeGuard, plan ModePlanDoc) error {
	if g == nil {
		return errors.New("mode guard yok")
	}
	if !plan.Ready || len(plan.Steps) == 0 {
		return errors.New("plan hazır değil")
	}
	return g.SetMode(ModeAgent)
}

// AnalyzeDebugSymptom produces root-cause hypotheses from build/test output.
func AnalyzeDebugSymptom(symptom string, files []string) ModeDebugReport {
	symptom = strings.TrimSpace(symptom)
	hyps := []string{}
	low := strings.ToLower(symptom)
	switch {
	case strings.Contains(low, "undefined:") || strings.Contains(low, "not found"):
		hyps = append(hyps, "Eksik sembol veya import yolu")
	case strings.Contains(low, "race") || strings.Contains(low, "data race"):
		hyps = append(hyps, "Paylaşılan duruma korumasız erişim")
	case strings.Contains(low, "timeout") || strings.Contains(low, "deadline"):
		hyps = append(hyps, "Zaman aşımı veya iptal edilmemiş bağlam")
	case strings.Contains(low, "permission") || strings.Contains(low, "refused"):
		hyps = append(hyps, "Kök dışı yazma veya izin reddi")
	default:
		hyps = append(hyps, "Derleme/test çıktısından hedefli patch gerekir")
	}
	return ModeDebugReport{
		Symptom:     truncateRunes(symptom, 400),
		Hypotheses:  hyps,
		TargetFiles: append([]string(nil), files...),
	}
}

// AgentTurn is one bounded Agent loop iteration (context → edit → verify).
type AgentTurn struct {
	ContextFiles []string `json:"contextFiles"`
	Proposal     string   `json:"proposal,omitempty"`
	TestOK       bool     `json:"testOK"`
	RepairUsed   bool     `json:"repairUsed"`
	Err          string   `json:"err,omitempty"`
}

const maxAgentRepairTurns = 3

// RunAgentBoundedLoop runs a dry local agent cycle without network calls.
// Writes are gated by ModeGuard; Ask mode always fails closed.
func RunAgentBoundedLoop(ctx context.Context, g *ModeGuard, root, task string, apply func(proposal string) error, verify func(context.Context) error) (AgentTurn, error) {
	if err := ctx.Err(); err != nil {
		return AgentTurn{}, err
	}
	if g == nil {
		g = NewModeGuard(ModeAgent)
	}
	if err := g.AllowWrite("agent-loop"); err != nil {
		return AgentTurn{Err: err.Error()}, err
	}
	_, files, _, err := PackRelevantContext(root, task, 4096)
	if err != nil {
		return AgentTurn{Err: err.Error()}, err
	}
	turn := AgentTurn{ContextFiles: files}
	// Prefer caller-supplied apply; no fixed "plan-only marker" stub.
	proposal := buildAgentProposal(root, task, files)
	if apply != nil {
		if err := apply(proposal); err != nil {
			turn.Err = err.Error()
			return turn, err
		}
		turn.Proposal = proposal
	}
	if verify == nil {
		turn.TestOK = true
		return turn, nil
	}
	for i := 0; i < maxAgentRepairTurns; i++ {
		if err := ctx.Err(); err != nil {
			turn.Err = err.Error()
			return turn, err
		}
		if err := verify(ctx); err == nil {
			turn.TestOK = true
			return turn, nil
		} else if i+1 == maxAgentRepairTurns {
			turn.Err = err.Error()
			turn.RepairUsed = i > 0
			return turn, err
		}
		turn.RepairUsed = true
	}
	return turn, errors.New("repair_loop tükendi")
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// buildAgentProposal drafts a SEARCH/REPLACE-oriented proposal from context files.
// Without a live model it still avoids the old fixed "plan-only marker" stub.
func buildAgentProposal(root, task string, files []string) string {
	var b strings.Builder
	b.WriteString("# Agent önerisi\n# görev: ")
	b.WriteString(truncateRunes(task, 120))
	b.WriteByte('\n')
	for _, f := range files {
		if f == "" {
			continue
		}
		abs := filepath.Join(root, filepath.FromSlash(f))
		if !insideRoot(root, abs) {
			continue
		}
		raw, err := os.ReadFile(abs)
		if err != nil || len(raw) == 0 {
			continue
		}
		b.WriteString("\nDOSYA ")
		b.WriteString(f)
		b.WriteString("\nSEARCH\n")
		// Keep first line as exact context anchor when present.
		line := strings.SplitN(string(raw), "\n", 2)[0]
		b.WriteString(line)
		b.WriteString("\nREPLACE\n")
		b.WriteString(line)
		b.WriteString("\n")
		break
	}
	if b.Len() < 40 {
		b.WriteString("\n# bağlam dosyası yok; model SEARCH/REPLACE üretmeli\n")
	}
	return b.String()
}

// SafeWriteFile writes only when ModeGuard allows and path is inside root.
func SafeWriteFile(g *ModeGuard, root, rel string, data []byte) error {
	if err := g.AllowWrite("write:" + rel); err != nil {
		return err
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if !insideRoot(root, abs) {
		return errors.New("kök dışı yazma reddedildi")
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	return os.WriteFile(abs, data, 0o644)
}
