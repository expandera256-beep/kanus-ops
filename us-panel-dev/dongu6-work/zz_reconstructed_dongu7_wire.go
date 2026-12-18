// RECONSTRUCTED — NOT ORIGINAL (Döngü 7, 2026-12-18)
package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// dongu7GUIState holds per-server UI wiring state (checkpoints, hunks, cancel).
type dongu7GUIState struct {
	mu          sync.Mutex
	checkpoints *checkpointStore
	hunks       []HunkDiff
	inline      *InlineEditDiff
	cancel      *CancelScope
	mcp         *MCPClient
	conns       *ConnStore
	chatPath    string
	diffMode    DiffViewMode
	plan        *ModePlanDoc
	debug       *ModeDebugReport
	lastCredits float64
}

func (g *guiServer) d7() *dongu7GUIState {
	// lazily attach on guiServer via package-level map keyed by pointer
	return dongu7For(g)
}

var (
	dongu7Mu    sync.Mutex
	dongu7ByGUI = map[*guiServer]*dongu7GUIState{}
)

func dongu7For(g *guiServer) *dongu7GUIState {
	dongu7Mu.Lock()
	defer dongu7Mu.Unlock()
	st, ok := dongu7ByGUI[g]
	if !ok {
		st = &dongu7GUIState{
			mcp:      NewMCPClient(PolicyAlwaysAsk),
			diffMode: DiffUnified,
			cancel:   NewCancelScope(context.Background()),
		}
		dongu7ByGUI[g] = st
	}
	if st.conns == nil {
		path := ""
		if g != nil && g.s != nil && strings.TrimSpace(g.s.root) != "" {
			path = filepath.Join(g.s.root, ".uspanel-connections.json")
		}
		cs, err := newConnStore(path)
		if err != nil {
			cs, _ = newConnStore("")
		}
		st.conns = cs
	}
	return st
}

func (g *guiServer) ensureCheckpointStore() *checkpointStore {
	st := g.d7()
	st.mu.Lock()
	defer st.mu.Unlock()
	root := ""
	if g.s != nil {
		root = g.s.root
	}
	if st.checkpoints == nil || st.checkpoints.root != root {
		st.checkpoints = newCheckpointStore(root)
	}
	return st.checkpoints
}

// handleDongu7Act routes Döngü 7 ops. Returns true if handled (caller must not
// double-write JSON unless Content-Type already set for an error response).
func (g *guiServer) handleDongu7Act(w http.ResponseWriter, op, text, path string, n int) bool {
	st := g.d7()
	switch op {
	case "cancel-scope":
		st.mu.Lock()
		if st.cancel != nil {
			st.cancel.Cancel()
		}
		st.cancel = NewCancelScope(context.Background())
		st.mu.Unlock()
		if g.s != nil {
			g.s.longStop = true
			if g.s.modelCancel != nil {
				g.s.modelCancel()
			}
			if g.s.testCancel != nil {
				g.s.testCancel()
			}
			g.s.notice = "İptal: model / alt süreç / onarım durduruldu."
		}
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "cancel", Data: "scope"})
		}
		return true

	case "checkpoint-create":
		if g.mode != nil {
			if err := g.mode.AllowWrite("checkpoint-create"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		files := map[string]string{}
		if g.s != nil && strings.TrimSpace(g.s.openPath) != "" {
			files[g.s.openPath] = g.s.openText
		}
		cp, err := g.ensureCheckpointStore().Create(text, files)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		g.s.notice = "Checkpoint: " + cp.ID
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "checkpoint", Data: cp.ID})
		}
		return true

	case "checkpoint-restore":
		if g.mode != nil {
			if err := g.mode.AllowWrite("checkpoint-restore"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		cp, err := g.ensureCheckpointStore().Restore(text)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		if g.s != nil {
			g.s.notice = "Geri yüklendi: " + cp.ID
			if p, ok := firstCheckpointFile(cp); ok {
				g.s.openPath = p
				g.s.openText = cp.Files[p]
			}
		}
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "checkpoint", Data: "restore:" + cp.ID})
		}
		return true

	case "checkpoint-list":
		list, err := listCheckpoints(g.ensureCheckpointStore())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		raw, _ := json.Marshal(list)
		g.s.notice = "checkpoints:" + string(raw)
		return true

	case "hunk-accept", "hunk-reject":
		st.mu.Lock()
		for i := range st.hunks {
			if st.hunks[i].ID == text || st.hunks[i].Path == path {
				if op == "hunk-accept" {
					st.hunks[i].Accept()
				} else {
					st.hunks[i].Reject()
				}
			}
		}
		st.mu.Unlock()
		g.s.notice = op + " " + text
		return true

	case "hunk-apply":
		if g.mode != nil {
			if err := g.mode.AllowWrite("hunk-apply"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		st.mu.Lock()
		hunks := append([]HunkDiff(nil), st.hunks...)
		st.mu.Unlock()
		// Optional: parse new hunks from text blob
		if strings.TrimSpace(text) != "" {
			hunks = ParseSearchReplaceHunks(text)
			for i := range hunks {
				hunks[i].Accept()
			}
		}
		nApplied, err := ApplyAcceptedHunks(g.s.root, hunks)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		g.s.notice = "Hunk uygulandı: " + itoaDongu7(nApplied)
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "hunk", Data: g.s.notice})
		}
		return true

	case "diff-view":
		mode := DiffUnified
		if strings.Contains(strings.ToLower(text), "side") {
			mode = DiffSide
		}
		st.mu.Lock()
		st.diffMode = mode
		before, after := "", ""
		if st.inline != nil {
			before, after = st.inline.Before, st.inline.After
		}
		st.mu.Unlock()
		view := FormatDiffView(before, after, mode)
		g.s.notice = "diff-view:" + string(mode)
		g.s.openText = view
		return true

	case "inline-edit":
		// text = instruction; path = file; n = start line; Number end via path? use JSON in text when needed
		req := InlineEditRequest{Path: path, Start: n, End: n, Instruction: text}
		if strings.Contains(text, "\n") {
			// optional payload: first line instruction, rest ignored
			parts := strings.SplitN(text, "\n", 2)
			req.Instruction = parts[0]
		}
		src := ""
		if g.s != nil && g.s.openPath == path {
			src = g.s.openText
		} else if path != "" && g.s != nil {
			abs := filepath.Join(g.s.root, filepath.FromSlash(path))
			if insideRoot(g.s.root, abs) {
				if raw, err := os.ReadFile(abs); err == nil {
					src = string(raw)
				}
			}
		}
		// Model-bound replacement must come from US_INLINE_AFTER (tests) or fail closed.
		modelAfter := strings.TrimSpace(os.Getenv("US_INLINE_AFTER"))
		diff, err := BuildInlineEditDiffFromModel(src, req, modelAfter)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		st.mu.Lock()
		st.inline = &diff
		st.mu.Unlock()
		g.s.notice = "Ctrl+K diff hazır — kabul/reddet"
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "inline", Data: diff})
		}
		return true

	case "inline-accept":
		if g.mode != nil {
			if err := g.mode.AllowWrite("inline-accept"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		st.mu.Lock()
		diff := st.inline
		st.mu.Unlock()
		if diff == nil {
			http.Error(w, "satır içi diff yok", http.StatusConflict)
			return true
		}
		diff.Accept()
		if err := applyInlineEditAtomic(g, *diff); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		g.s.notice = "Ctrl+K kabul edildi"
		return true

	case "inline-reject":
		st.mu.Lock()
		if st.inline != nil {
			st.inline.Reject()
			st.inline = nil
		}
		st.mu.Unlock()
		g.s.notice = "Ctrl+K reddedildi"
		return true

	case "at-complete":
		intel, _ := BuildProjectIntelMap(g.s.root, text)
		sugs := AutocompleteAt(g.s.root, text, intel)
		raw, _ := json.Marshal(sugs)
		g.s.notice = "at:" + string(raw)
		return true

	case "context-pack":
		refs := ParseAtMentions(text)
		packed, files, tokens, err := PackRelevantContext(g.s.root, text, 4096)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		extra := ResolveAtContext(g.s.root, refs)
		g.s.notice = "ctx files=" + strings.Join(files, ",") + " tokens≈" + itoaDongu7(tokens)
		_ = packed
		_ = extra
		st.mu.Lock()
		st.lastCredits = EstimateCreditFromTokens(tokens)
		st.mu.Unlock()
		return true

	case "conn-list":
		view := st.conns.View()
		raw, _ := json.Marshal(view)
		g.s.notice = "conn:" + string(raw)
		return true

	case "conn-save":
		var v ConnSettings
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			http.Error(w, "Bağlantı JSON geçersiz", http.StatusBadRequest)
			return true
		}
		if err := st.conns.Save(v, nil); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		g.s.notice = "Bağlantılar kaydedildi."
		return true

	case "conn-select":
		if err := st.conns.Select(text); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		g.s.notice = "Bağlantı seçildi: " + text
		return true

	case "conn-probe":
		out, err := st.conns.Probe(context.Background(), text)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		raw, _ := json.Marshal(out)
		g.s.notice = "probe:" + string(raw)
		return true

	case "mcp-list":
		names := st.mcp.Discover()
		if len(names) == 0 {
			// try load default config
			cfg := filepath.Join(g.s.root, ".uspanel-mcp.json")
			_ = st.mcp.LoadConfig(cfg)
			names = st.mcp.Discover()
		}
		raw, _ := json.Marshal(names)
		g.s.notice = "mcp:" + string(raw)
		return true

	case "mcp-call":
		if g.mode != nil && g.mode.Mode() == ModeAsk {
			http.Error(w, "Ask modu: MCP yazma çağrıları engellendi", http.StatusForbidden)
			return true
		}
		// text = server/tool; path unused; require prior Allow via text "allow:tool"
		if strings.HasPrefix(text, "allow:") {
			st.mcp.Allow(strings.TrimPrefix(text, "allow:"))
			g.s.notice = "MCP onay: " + text
			return true
		}
		parts := strings.SplitN(text, "/", 2)
		if len(parts) != 2 {
			http.Error(w, "mcp-call biçimi: server/tool", http.StatusBadRequest)
			return true
		}
		out, err := st.mcp.CallStdioJSONRPC(context.Background(), parts[0], "tools/call", map[string]any{"name": parts[1]})
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		g.s.notice = truncateRunes(string(out), 400)
		return true

	case "git-status":
		gs, err := GitPanelStatus(context.Background(), g.s.root)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		raw, _ := json.Marshal(gs)
		g.s.notice = "git-status:" + string(raw)
		g.s.repoLine = gs.Branch + " dirty=" + itoaDongu7(len(gs.Dirty))
		return true

	case "git-diff":
		diff, err := GitDiffPreview(context.Background(), g.s.root)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		g.s.review = diff
		g.s.notice = "git diff hazır"
		return true

	case "git-commit":
		if g.mode != nil {
			if err := g.mode.AllowWrite("git-commit"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		confirm := strings.HasPrefix(strings.ToLower(path), "confirm")
		msg := text
		if msg == "" {
			gs, _ := GitPanelStatus(context.Background(), g.s.root)
			stat, _ := GitDiffPreview(context.Background(), g.s.root)
			msg = SuggestCommitMessage(gs, stat)
		}
		if err := GitStageCommit(context.Background(), g.s.root, msg, confirm); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		g.s.notice = "Commit: " + msg
		return true

	case "chat-save":
		if err := saveProjectChat(g.s); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		g.s.notice = "Sohbet kaydedildi"
		return true

	case "chat-load":
		if err := loadProjectChat(g.s); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		g.s.notice = "Sohbet yüklendi"
		return true

	case "chat-new":
		if g.s != nil {
			g.s.ensureChats()
			id := g.s.freshChatID()
			g.s.chats = append(g.s.chats, chatThread{ID: id, Title: "Yeni sohbet"})
			g.s.chatID = id
			g.s.chat = nil
			g.s.notice = "Yeni sohbet: " + id
		}
		return true

	case "checkers":
		warns := DetectCheckers()
		raw, _ := json.Marshal(warns)
		g.s.notice = "checkers:" + string(raw)
		return true

	case "test-detect":
		name, args, warn := DetectTestRunner(g.s.root)
		g.s.notice = "runner:" + name + " " + strings.Join(args, " ")
		if warn != "" {
			g.s.notice += " | " + warn
		}
		return true

	case "debug-analyze":
		files := []string{}
		if path != "" {
			files = append(files, path)
		}
		rep := AnalyzeDebugSymptom(text, files)
		rep.Symptom = "[yedek·model yok] " + rep.Symptom
		st.mu.Lock()
		st.debug = &rep
		st.mu.Unlock()
		raw, _ := json.Marshal(rep)
		g.s.notice = "debug:" + string(raw)
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "debug", Data: rep})
		}
		return true

	case "agent-plan":
		plan, err := BuildPlanFromTaskStructured(g.s.root, text)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		st.mu.Lock()
		st.plan = &plan
		st.mu.Unlock()
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "plan", Data: plan})
		}
		raw, _ := json.Marshal(plan)
		g.s.notice = "plan:" + string(raw)
		return true

	default:
		return false
	}
}

func firstCheckpointFile(cp Checkpoint) (string, bool) {
	for k := range cp.Files {
		return k, true
	}
	return "", false
}

func listCheckpoints(c *checkpointStore) ([]string, error) {
	if c == nil || c.root == "" {
		return nil, errors.New("kök yok")
	}
	entries, err := os.ReadDir(c.dir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasSuffix(name, ".json") {
			id := strings.TrimSuffix(name, ".json")
			if validCheckpointID(id) {
				ids = append(ids, id)
			}
		}
	}
	return ids, nil
}

func applyInlineEditAtomic(g *guiServer, diff InlineEditDiff) error {
	if g.s == nil || g.s.root == "" {
		return errors.New("kök yok")
	}
	rel := filepath.ToSlash(filepath.Clean(diff.Path))
	if !validProposalPath(rel) {
		return errors.New("geçersiz yol")
	}
	abs := filepath.Join(g.s.root, filepath.FromSlash(rel))
	raw, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	lines := strings.Split(string(raw), "\n")
	if diff.Start < 1 || diff.End > len(lines) || diff.Start > diff.End {
		return errors.New("satır aralığı geçersiz")
	}
	before := strings.Join(lines[diff.Start-1:diff.End], "\n")
	if before != diff.Before {
		return errors.New("dosya değişmiş; Ctrl+K iptal")
	}
	newLines := append([]string{}, lines[:diff.Start-1]...)
	newLines = append(newLines, strings.Split(diff.After, "\n")...)
	newLines = append(newLines, lines[diff.End:]...)
	next := strings.Join(newLines, "\n")
	_, err = g.ensureCheckpointStore().Create("ctrl-k:"+rel, map[string]string{rel: string(raw)})
	if err != nil {
		return err
	}
	_, err = applyProposalBatch(g.s.root, []proposedFile{{
		Path:    rel,
		Existed: true,
		Old:     string(raw),
		New:     next,
		OldHash: hashContent(raw),
	}}, writeModelFileAt)
	if err != nil {
		return err
	}
	g.s.openPath = rel
	g.s.openText = next
	return nil
}

func itoaDongu7(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// BuildPlanFromTaskStructured prefers model-shaped steps when US_PLAN_JSON is set;
// otherwise builds from task keywords (not a fixed 4-step stub only).
func BuildPlanFromTaskStructured(root, task string) (ModePlanDoc, error) {
	if raw := strings.TrimSpace(os.Getenv("US_PLAN_JSON")); raw != "" {
		var doc ModePlanDoc
		if err := json.Unmarshal([]byte(raw), &doc); err == nil && len(doc.Steps) > 0 {
			doc.Ready = true
			if doc.Created.IsZero() {
				doc.Created = time.Now().UTC()
			}
			return doc, nil
		}
	}
	task = strings.TrimSpace(task)
	if task == "" {
		return ModePlanDoc{}, errors.New("görev boş")
	}
	_, files, _, err := PackRelevantContext(root, task, 2048)
	if err != nil {
		return ModePlanDoc{}, err
	}
	steps := derivePlanSteps(task)
	return ModePlanDoc{
		Title:   truncateRunes(task, 80),
		Steps:   steps,
		Files:   files,
		Risks:   []string{"Model yoksa yedek plan", "Checkpoint önerilir"},
		Created: time.Now().UTC(),
		Ready:   true,
	}, nil
}

func derivePlanSteps(task string) []string {
	low := strings.ToLower(task)
	var steps []string
	steps = append(steps, "Görevi parçala: "+truncateRunes(task, 60))
	if strings.Contains(low, "test") {
		steps = append(steps, "Mevcut testleri çalıştır ve başarısızları topla")
	}
	if strings.Contains(low, "ui") || strings.Contains(low, "gui") || strings.Contains(low, "arayüz") {
		steps = append(steps, "Arayüz/DOM bağlarını gözden geçir")
	}
	if strings.Contains(low, "güvenlik") || strings.Contains(low, "security") || strings.Contains(low, "ask") {
		steps = append(steps, "Salt-okunur / path traversal güvenlik kontrollerini doğrula")
	}
	steps = append(steps, "SEARCH/REPLACE yamalarını hazırla")
	steps = append(steps, "Derle/test et; gerekirse sınırlı onarım turu")
	return steps
}

// ResolveAtContext loads mentioned @ refs into a prompt appendix.
func ResolveAtContext(root string, refs []ContextRef) string {
	var b strings.Builder
	for _, r := range refs {
		b.WriteString("@")
		b.WriteString(r.Kind)
		if r.Name != "" {
			b.WriteString(":")
			b.WriteString(r.Name)
		}
		b.WriteByte('\n')
		if r.Path != "" && (r.Kind == "file" || r.Kind == "folder") {
			abs := filepath.Join(root, filepath.FromSlash(r.Path))
			if insideRoot(root, abs) {
				if raw, err := os.ReadFile(abs); err == nil && len(raw) < 32<<10 {
					b.Write(raw)
					b.WriteByte('\n')
				}
			}
		}
	}
	return b.String()
}

func chatHistoryPath(root string) string {
	return filepath.Join(root, ".uspanel", "chat-history.json")
}

func saveProjectChat(s *session) error {
	if s == nil || strings.TrimSpace(s.root) == "" {
		return errors.New("kök yok")
	}
	s.ensureChats()
	turns := CompressChatHistory(append([]chatTurn(nil), s.chat...), 8000)
	payload := struct {
		ChatID string     `json:"chatId"`
		Turns  []chatTurn `json:"turns"`
		Tokens int        `json:"tokens"`
		Credit float64    `json:"credit"`
	}{
		ChatID: s.chatID,
		Turns:  turns,
		Tokens: 0,
		Credit: EstimateCreditFromTokens(0),
	}
	for _, t := range turns {
		payload.Tokens += estimateTokens(t.Text)
	}
	payload.Credit = EstimateCreditFromTokens(payload.Tokens)
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	path := chatHistoryPath(s.root)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func loadProjectChat(s *session) error {
	if s == nil || strings.TrimSpace(s.root) == "" {
		return errors.New("kök yok")
	}
	raw, err := os.ReadFile(chatHistoryPath(s.root))
	if err != nil {
		return err
	}
	var payload struct {
		ChatID string     `json:"chatId"`
		Turns  []chatTurn `json:"turns"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	s.ensureChats()
	if payload.ChatID != "" {
		s.chatID = payload.ChatID
	}
	s.chat = CompressChatHistory(payload.Turns, 8000)
	return nil
}

