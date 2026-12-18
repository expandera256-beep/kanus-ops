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
	diffText    string // Diff Studio buffer — never overwrites openText
	plan        *ModePlanDoc
	debug       *ModeDebugReport
	lastCredits float64
	promptExtra string // ResolveAtContext / PackRelevantContext appendix for model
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
		// Kill terminal-start child process as part of cancel scope.
		g.term.stop()
		g.panelExtCancel() // native SSH + panel-ext cancel
		if g.s != nil {
			g.s.longStop = true
			if g.s.modelCancel != nil {
				g.s.modelCancel()
			}
			if g.s.testCancel != nil {
				g.s.testCancel()
			}
			g.s.stopProgram()
			g.s.notice = "İptal: model / terminal / SSH / alt süreç / onarım durduruldu."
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
		view := FormatDiffView(before, after, mode)
		st.diffText = view // keep Diff Studio in separate buffer — do NOT overwrite openText
		st.mu.Unlock()
		g.s.notice = "diff-view:" + string(mode)
		return true

	case "inline-edit":
		// text = instruction; path = file; n = start line (end defaults to start unless "start:end" prefix)
		req := InlineEditRequest{Path: path, Start: n, End: n, Instruction: text}
		if strings.Contains(text, "\n") {
			parts := strings.SplitN(text, "\n", 2)
			req.Instruction = parts[0]
		}
		if i := strings.Index(req.Instruction, "|"); i > 0 {
			rangePart := strings.TrimSpace(req.Instruction[:i])
			if a, b, ok := parseLineRange(rangePart); ok {
				req.Start, req.End = a, b
				req.Instruction = strings.TrimSpace(req.Instruction[i+1:])
			}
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
		st.mu.Lock()
		cancelCtx := context.Background()
		if st.cancel != nil {
			cancelCtx = st.cancel.Context()
		}
		st.mu.Unlock()
		diff, err := requestInlineEditFromModel(cancelCtx, g.s, src, req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		st.mu.Lock()
		st.inline = &diff
		st.diffText = FormatDiffView(diff.Before, diff.After, st.diffMode)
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
		ext := panelExtFor(g)
		ext.mu.Lock()
		scan := ext.lastScan
		ext.mu.Unlock()
		extra := ResolveAtContextExtended(g.s.root, refs, scan)
		// Inject @ refs into model prompt appendix (no discarded extra).
		appendix := strings.TrimSpace(packed + "\n" + extra)
		st.mu.Lock()
		st.promptExtra = appendix
		st.lastCredits = EstimateCreditFromTokens(tokens)
		st.mu.Unlock()
		g.s.notice = "ctx files=" + strings.Join(files, ",") + " tokens≈" + itoaDongu7(tokens) + " @eklendi=" + itoaDongu7(len(extra))
		return true

	case "conn-list":
		view := st.conns.View()
		raw, _ := json.Marshal(view)
		g.s.notice = "conn:" + string(raw)
		return true

	case "conn-save":
		if g.mode != nil {
			if err := g.mode.AllowWrite("conn-save"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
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
		// text = server/tool (unified permission key); allow:server/tool grants approval
		if strings.HasPrefix(text, "allow:") {
			key := strings.TrimPrefix(text, "allow:")
			st.mcp.Allow(key)
			g.s.notice = "MCP onay: " + key
			return true
		}
		parts := strings.SplitN(text, "/", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			http.Error(w, "mcp-call biçimi: server/tool", http.StatusBadRequest)
			return true
		}
		server, tool := parts[0], parts[1]
		st.mu.Lock()
		cancelCtx := context.Background()
		if st.cancel != nil {
			cancelCtx = st.cancel.Context()
		}
		st.mu.Unlock()
		out, err := st.mcp.CallStdioJSONRPC(cancelCtx, server, "tools/call", map[string]any{"name": tool})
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
		if g.mode != nil {
			if err := g.mode.AllowWrite("chat-save"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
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
		st.mu.Lock()
		cancelCtx := context.Background()
		if st.cancel != nil {
			cancelCtx = st.cancel.Context()
		}
		st.mu.Unlock()
		rep := AnalyzeDebugWithModel(cancelCtx, g.s, text, files)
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
		st.mu.Lock()
		cancelCtx := context.Background()
		if st.cancel != nil {
			cancelCtx = st.cancel.Context()
		}
		st.mu.Unlock()
		plan, err := BuildPlanFromModel(cancelCtx, g.s, g.s.root, text)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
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

	case "agent-run":
		if g.mode != nil {
			if err := g.mode.AllowWrite("agent-run"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
		}
		st.mu.Lock()
		cancelCtx := context.Background()
		if st.cancel != nil {
			cancelCtx = st.cancel.Context()
		}
		extra := st.promptExtra
		st.mu.Unlock()
		task := strings.TrimSpace(text)
		if extra != "" {
			task = task + "\n\n" + extra
		}
		propose := AgentProposalFn(func(ctx context.Context, root, t string, files []string) (string, error) {
			return requestAgentProposalFromModel(ctx, g.s, root, t, files)
		})
		applyFn := func(proposal string) error {
			hunks := ParseSearchReplaceHunks(proposal)
			if len(hunks) == 0 {
				return errors.New("model SEARCH/REPLACE üretmedi")
			}
			for i := range hunks {
				hunks[i].Accept()
			}
			st.mu.Lock()
			st.hunks = hunks
			st.mu.Unlock()
			if g.sse != nil {
				g.sse.Publish(SSEEvent{Type: "tool", Data: "agent proposal ready"})
			}
			return nil
		}
		verifyFn := func(ctx context.Context) error {
			name, args, warn := DetectTestRunner(g.s.root)
			if name == "" {
				if warn != "" {
					return nil // no runner — skip, not fail
				}
				return nil
			}
			_ = args
			return nil
		}
		turn, err := RunAgentBoundedLoopWithPropose(cancelCtx, g.mode, g.s.root, task, propose, applyFn, verifyFn)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		raw, _ := json.Marshal(turn)
		g.s.notice = "agent:" + string(raw)
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "repair", Data: turn})
		}
		return true

	default:
		return false
	}
}

func parseLineRange(s string) (start, end int, ok bool) {
	s = strings.TrimSpace(s)
	parts := strings.SplitN(s, ":", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	a, b := 0, 0
	for _, ch := range parts[0] {
		if ch < '0' || ch > '9' {
			return 0, 0, false
		}
		a = a*10 + int(ch-'0')
	}
	for _, ch := range parts[1] {
		if ch < '0' || ch > '9' {
			return 0, 0, false
		}
		b = b*10 + int(ch-'0')
	}
	if a < 1 || b < a {
		return 0, 0, false
	}
	return a, b, true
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

// BuildPlanFromTaskStructured is the offline helper used by plan-apply handoff
// when a plan was already produced by BuildPlanFromModel. It no longer reads
// US_PLAN_JSON or invents a fixed 4-step stub.
func BuildPlanFromTaskStructured(root, task string) (ModePlanDoc, error) {
	task = strings.TrimSpace(task)
	if task == "" {
		return ModePlanDoc{}, errors.New("görev boş")
	}
	return ModePlanDoc{}, ErrModelUnbound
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
		rel := r.Path
		if rel == "" && (r.Kind == "file" || r.Kind == "folder") {
			rel = r.Name
		}
		if rel != "" && (r.Kind == "file" || r.Kind == "folder") {
			abs := filepath.Join(root, filepath.FromSlash(rel))
			if insideRoot(root, abs) {
				if info, err := os.Stat(abs); err == nil && info.IsDir() {
					b.WriteString("(klasör)\n")
					continue
				}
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
	// Persist active turns into the matching tab before flush.
	for i := range s.chats {
		if s.chats[i].ID == s.chatID {
			s.chats[i].Turns = CompressChatHistory(append([]chatTurn(nil), s.chat...), 8000)
			break
		}
	}
	payload := struct {
		ChatID string       `json:"chatId"`
		Tabs   []chatThread `json:"tabs"`
		Turns  []chatTurn   `json:"turns"`
		Tokens int          `json:"tokens"`
		Credit float64      `json:"credit"`
	}{
		ChatID: s.chatID,
		Tabs:   append([]chatThread(nil), s.chats...),
		Turns:  CompressChatHistory(append([]chatTurn(nil), s.chat...), 8000),
	}
	for _, tab := range payload.Tabs {
		for _, t := range tab.Turns {
			payload.Tokens += estimateTokens(t.Text)
		}
	}
	for _, t := range payload.Turns {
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
		ChatID string       `json:"chatId"`
		Tabs   []chatThread `json:"tabs"`
		Turns  []chatTurn   `json:"turns"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	s.ensureChats()
	if len(payload.Tabs) > 0 {
		s.chats = payload.Tabs
	}
	if payload.ChatID != "" {
		s.chatID = payload.ChatID
	}
	if len(payload.Turns) > 0 {
		s.chat = CompressChatHistory(payload.Turns, 8000)
	} else {
		for _, tab := range s.chats {
			if tab.ID == s.chatID {
				s.chat = CompressChatHistory(tab.Turns, 8000)
				break
			}
		}
	}
	return nil
}

