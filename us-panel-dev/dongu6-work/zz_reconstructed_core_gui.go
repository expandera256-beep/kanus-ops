// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed gui.html
var guiPage []byte

const guiAddr = "127.0.0.1:4477"

var launchPanel = func(string) {}
var notifyUser = func(string) {}

type guiServer struct {
	mu           sync.Mutex
	s            *session
	term         panelTerminal
	owner        string
	queueRunning bool
	sse          *SSEHub // Döngü 6+: optional event fan-out
	mode         *ModeGuard
}

type guiRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Stance string `json:"stance"`
	Egress int    `json:"egress"`
	Calls  int    `json:"calls"`
}

type chatHead struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type guiPick struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

type guiStep struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Kind  string `json:"kind"`
}

type guiSnap struct {
	Worker     string        `json:"worker"`
	Selected   int           `json:"selected"`
	Summary    string        `json:"summary"`
	Rows       []guiRow      `json:"rows"`
	Root       string        `json:"root"`
	Browse     string        `json:"browse"`
	Picks      []guiPick     `json:"picks"`
	Steps      []guiStep     `json:"steps"`
	Notice     string        `json:"notice"`
	RunStatus  string        `json:"runStatus"`
	Ask        string        `json:"ask"`
	OpenPath   string        `json:"openPath"`
	OpenText   string        `json:"openText"`
	Hits       []string      `json:"hits"`
	Tracks     []trackItem   `json:"tracks"`
	Notes      []string      `json:"notes"`
	Review     string        `json:"review"`
	Rea        string        `json:"rea"`
	Attached   []string      `json:"attached"`
	Plugins    []pluginCard  `json:"plugins"`
	Repo       string        `json:"repo"`
	GitHub     string        `json:"github"`
	Visual     string        `json:"visual"`
	Journal    []journalItem `json:"journal"`
	Chats      []chatHead    `json:"chats"`
	ChatID     string        `json:"chatId"`
	Turns      []chatTurn    `json:"turns"`
	CallLine   string        `json:"callLine"`
	LoadLine   string        `json:"loadLine"`
	IdleLine   string        `json:"idleLine"`
	IdleLeft   int           `json:"idleLeft"`
	Allowance  string        `json:"allowance"`
	License    string        `json:"licenseNote"`
	Admin      bool          `json:"admin"`
	Terminal   terminalState `json:"terminal"`
	Testing       bool                `json:"testing"`
	TestReport    string              `json:"testReport"`
	Proposal      string              `json:"proposal"`
	ProposalFiles []guiProposalFile   `json:"proposalFiles,omitempty"`
	Files         []string            `json:"files"`
	TokenUsed     int                 `json:"tokenUsed"`
	TokenMax      int                 `json:"tokenMax"`
	Credit        float64             `json:"credit"`
	DiffText      string              `json:"diffText,omitempty"`
	GPUWarming    sessionWarmingState `json:"gpuWarming"`
	Tasks         []guiTaskItem       `json:"tasks,omitempty"`
	Commercial    commercialSnap      `json:"commercial"`
}

type guiProposalFile struct {
	Path    string `json:"path"`
	Existed bool   `json:"existed"`
	Old     string `json:"old"`
	New     string `json:"new"`
}

type guiTaskItem struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
}

var errPanelReady = errors.New("panel hazır")

func isLoopbackHostHeader(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return false
	}
	if bare, _, err := net.SplitHostPort(h); err == nil {
		h = bare
	}
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func serveGUI(s *session) error {
	if s.modelCh == nil {
		s.modelCh = make(chan modelResult, 4)
	}
	if s != nil {
		s.ensureAdminReady()
	}
	ln, err := net.Listen("tcp", guiAddr)
	if err != nil {
		return err
	}
	go func() { _ = http.Serve(ln, guiMux(s)) }()
	launchPanel("http://" + guiAddr + "/")
	select {}
}

func guiMux(s *session) http.Handler {
	g := &guiServer{s: s, owner: newQueueOwner(), sse: NewSSEHub(), mode: NewModeGuard(ModeAgent)}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(renderGUIPage(guiPage))
	})
	if s != nil && strings.TrimSpace(s.root) != "" {
		s.recoverInterruptedTransaction()
	}
	mux.HandleFunc("/api/state", g.state)
	mux.HandleFunc("/api/act", g.act)
	mux.HandleFunc("/api/project-map", g.projectMap)
	mux.HandleFunc("/api/search", g.searchAPI)
	mux.HandleFunc("/api/rules", g.rulesAPI)
	mux.HandleFunc("/api/events", g.eventsAPI)
	mux.HandleFunc("/view", g.viewFile)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHostHeader(r.Host) {
			http.Error(w, "Yalnızca yerel bağlantı kabul edilir.", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func (g *guiServer) state(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "yöntem yok", http.StatusMethodNotAllowed)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	unlock := g.s.hold()
	defer unlock()
	g.s.drainIO()
	writeJSON(w, g.snapshot())
}

func (g *guiServer) act(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "yöntem yok", http.StatusMethodNotAllowed)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "http" || !strings.EqualFold(u.Host, r.Host) {
			http.Error(w, "Kaynak doğrulanamadı.", http.StatusForbidden)
			return
		}
	}
	var body struct {
		Op       string `json:"op"`
		Text     string `json:"text"`
		Path     string `json:"path"`
		Password string `json:"password"`
		Number   int    `json:"n"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 24<<20)).Decode(&body) != nil {
		http.Error(w, "İstek okunamadı veya çok büyük.", http.StatusBadRequest)
		return
	}
	g.mu.Lock()
	unlock := g.s.hold()
	defer func() {
		unlock()
		g.mu.Unlock()
	}()
	g.s.drainIO()

	if (g.s.calling || g.s.testing) && (body.Op == "goto" || body.Op == "worker" || body.Op == "save" || body.Op == "task" || body.Op == "gateway") {
		http.Error(w, "İşlem sürerken çalışma alanı değiştirilemez.", http.StatusConflict)
		return
	}

	switch body.Op {
	case "model-stop":
		g.s.longStop = true
		if g.s.modelCancel != nil {
			g.s.modelCancel()
		}
		g.s.notice = "İşlem durduruldu."
	case "tests-stop":
		if g.s.testCancel != nil {
			g.s.testCancel()
		}
		g.s.notice = "Test iptal edildi."
	case "set-mode":
		if g.mode == nil {
			g.mode = NewModeGuard(ModeAgent)
		}
		if err := g.mode.SetMode(StudioMode(body.Text)); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		g.s.notice = "Mod: " + string(g.mode.Mode())
	case "plan-apply":
		if g.mode == nil {
			g.mode = NewModeGuard(ModePlan)
		}
		st := g.d7()
		st.mu.Lock()
		planPtr := st.plan
		st.mu.Unlock()
		var plan ModePlanDoc
		if planPtr != nil && planPtr.Ready && len(planPtr.Steps) > 0 {
			plan = *planPtr
		} else {
			http.Error(w, "önce gerçek modelden plan üret (agent-plan); sabit stub yok", http.StatusConflict)
			return
		}
		if err := ApplyPlanToAgent(g.mode, plan); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		g.s.notice = "Plan Agent moduna aktarıldı (" + itoaDongu7(len(plan.Steps)) + " adım)."
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "plan", Data: plan})
		}
	case "inline-accept", "inline-reject":
		if handled := g.handleDongu7Act(w, body.Op, body.Text, body.Path, body.Number); handled {
			if w.Header().Get("Content-Type") == "" {
				writeJSON(w, g.snapshot())
			}
			return
		}
		g.s.notice = body.Op
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "inline", Data: body.Op})
		}
	case "account-login", "account-register", "account-redeem", "account-logout", "account-balance", "account-credits", "account-requests", "account-workers":
		if hookLicenseMode() {
			http.Error(w, "Bu sürümde Python hesap işlemleri kapalıdır.", http.StatusConflict)
			return
		}
		email := body.Text
		pass := body.Password
		if pass == "" {
			pass = body.Path // legacy: some clients put password in path
		}
		lic := ""
		if body.Op == "account-redeem" || body.Op == "account-register" {
			lic = strings.TrimSpace(body.Path)
			if body.Op == "account-register" && body.Password != "" {
				lic = "" // path is not license when password field is used
			}
		}
		g.s.handleAccountOp(body.Op, email, pass, lic)
	case "admin-bootstrap":
		if hookLicenseMode() {
			http.Error(w, "Bu sürümde Python hesap işlemleri kapalıdır.", http.StatusConflict)
			return
		}
		email := body.Text
		pass := body.Password
		gotEmail, gotPass, err := BootstrapLocalAdmin(g.s.root, email, pass)
		if err != nil {
			g.s.notice = err.Error()
			break
		}
		msg := "Kalıcı admin oluşturuldu: " + gotEmail + " (tüm sürümler · UserConfigDir/us)"
		if gotPass != "" {
			note, syncErr := SyncAdminOnline(gotEmail, gotPass)
			if syncErr != nil {
				msg += "; online: " + syncErr.Error()
			} else {
				msg += "; " + note
			}
		}
		g.s.notice = msg
		g.s.noteLog("hesap", msg)
	case "task":
		if g.mode != nil && g.mode.Mode() == ModeAsk {
			// Ask: read-only Q&A path — still allow chat text, block write ops elsewhere.
			g.s.notice = "Ask modu: salt okunur yanıt"
			g.s.askReadOnly = true
		} else {
			g.s.askReadOnly = false
		}
		if mode, rest, ok := ApplySlashCommand(strings.TrimSpace(body.Text)); ok {
			if g.mode == nil {
				g.mode = NewModeGuard(mode)
			} else {
				_ = g.mode.SetMode(mode)
			}
			if g.mode.Mode() == ModeAsk {
				g.s.askReadOnly = true
			}
			if rest != "" {
				body.Text = rest
			}
		}
		// Inject ResolveAtContext / PackRelevantContext appendix into the model prompt.
		if st := g.d7(); st != nil {
			st.mu.Lock()
			extra := st.promptExtra
			st.mu.Unlock()
			if extra != "" {
				body.Text = strings.TrimSpace(body.Text) + "\n\n" + extra
			}
		}
		g.s.noteLog("istem", "kullanıcı: "+body.Text)
		if reaPrompt(body.Text) {
			root := g.s.root
			rel := g.s.resolveREATarget(body.Path)
			unlock()
			g.mu.Unlock()
			note := runREA(root, rel, body.Text)
			g.mu.Lock()
			unlock = g.s.hold()
			g.s.keepREA(note)
			if g.sse != nil {
				g.sse.Publish(SSEEvent{Type: "rea", Data: truncateRunes(note, 240)})
			}
			break
		}
		if wantsTrialSite(body.Text) {
			if g.mode != nil {
				if err := g.mode.AllowWrite("trial-site"); err != nil {
					http.Error(w, err.Error(), http.StatusForbidden)
					return
				}
			}
			domain := trialDomainFromTask(body.Text)
			msg := g.s.buildTrialSite(domain)
			if g.sse != nil {
				g.sse.Publish(SSEEvent{Type: "trial", Data: msg})
			}
			break
		}
		text := body.Text
		if len(g.s.attached) > 0 {
			text = strings.TrimSpace(text + "\nek: " + strings.Join(g.s.attached, ", "))
		}
		g.s.draft = text
		g.s.cursor = len([]rune(text))
		unlock()
		g.mu.Unlock()
		g.s.submit()
		g.s.finishFlow()
		g.mu.Lock()
		unlock = g.s.hold()
	case "rea":
		root := g.s.root
		rel := g.s.resolveREATarget(body.Path)
		cmd := body.Text
		if strings.TrimSpace(cmd) == "" {
			cmd = "rea inspect-artifact"
		}
		unlock()
		g.mu.Unlock()
		note := runREA(root, rel, cmd)
		g.mu.Lock()
		unlock = g.s.hold()
		g.s.keepREA(note)
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "rea", Data: truncateRunes(note, 240)})
		}
	case "trial-build":
		if g.mode != nil {
			if err := g.mode.AllowWrite("trial-build"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
		domain := body.Text
		if strings.TrimSpace(domain) == "" {
			domain = "turkdini.com"
		}
		msg := g.s.buildTrialSite(domain)
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "trial", Data: msg})
		}
	case "goto":
		g.s.enterPlace(body.Text, false)
	case "worker":
		g.s.retarget(workerID(body.Text))
	case "save":
		if g.mode != nil {
			if err := g.mode.AllowWrite("save"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
		g.s.saveFile(body.Path, body.Text)
	case "read":
		g.s.readFile(body.Path)
	case "attach":
		g.s.attach(body.Path)
	case "plugin":
		g.s.addPlugin(body.Text)
	case "skill":
		g.s.notice = g.s.runSkill(body.Text)
	case "repo":
		g.s.repoLine = repoStatus(g.s.root)
	case "github":
		g.s.hubLine = githubStatus(g.s.root)
	case "render":
		if g.mode != nil {
			if err := g.mode.AllowWrite("render"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
		if viewURL, ok := visualPath(body.Path); ok {
			if _, err := os.Stat(filepath.Join(g.s.root, filepath.FromSlash(body.Path))); os.IsNotExist(err) {
				svg := boardSVG(filepath.Base(g.s.root), g.s.tracks)
				g.s.saveFile(body.Path, svg)
			}
			g.s.visual = viewURL
		}
	case "auto":
		g.s.repoLine = repoStatus(g.s.root)
		g.s.hubLine = githubStatus(g.s.root)
		g.s.review = g.s.reviewNow()
		g.s.visual = "/view?engine=tuval"
		g.s.notice = "Otomatik inceleme tamamlandı."
	case "run":
		if g.mode != nil {
			if err := g.mode.AllowWrite("run"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
		msg := g.s.startProgram(g.s.root, "")
		g.s.runStatus = msg
		if g.s.runStarted {
			g.s.noteLog("işlem", "Program çalıştırıldı: "+msg)
		} else {
			g.s.noteLog("işlem", "Program başlatılamadı: "+msg)
		}
	case "terminal-start":
		if g.mode != nil {
			if err := g.mode.AllowMutatingCommand(body.Text); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
		if err := g.term.start(g.s.root, body.Text, 30*time.Second); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	case "terminal-stop":
		g.term.stop()
	case "project-tests", "test-run":
		if g.mode != nil {
			if err := g.mode.AllowWrite("project-tests"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
		if g.s.testing {
			http.Error(w, "Test zaten sürüyor.", http.StatusConflict)
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		g.s.testing = true
		g.s.testCancel = cancel
		root := g.s.root
		rec, _ := newTaskRecord(root, "project-tests")
		unlock()
		g.mu.Unlock()
		rep := runProjectTestsWithContext(ctx, root, 2*time.Minute)
		cancelled := ctx.Err() != nil
		cancel()
		g.mu.Lock()
		unlock = g.s.hold()
		g.s.testing = false
		g.s.testCancel = nil
		if cancelled {
			g.s.testReport = "Test iptal edildi."
			if rec != nil {
				_ = updateTaskRecord(root, rec, "cancelled", "kullanıcı iptal etti")
			}
		} else {
			g.s.testReport = rep
			if rec != nil {
				_ = updateTaskRecord(root, rec, "completed", "test tamamlandı")
			}
		}
	case "proposal-apply":
		if g.mode != nil {
			if err := g.mode.AllowWrite("proposal-apply"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
		g.s.applyProposal()
	case "proposal-reject":
		g.s.proposal = nil
		if h, abs, err := g.s.pinnedRoot(); err == nil {
			_ = removeProposalAt(h, abs)
		}
		g.s.notice = "Öneri reddedildi."
		g.s.noteLog("öneri", g.s.notice)
	case "undo":
		if g.mode != nil {
			if err := g.mode.AllowWrite("undo"); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
		restored, uerr := g.s.undoLast()
		if uerr != nil {
			g.s.notice = "Geri alınamadı: " + uerr.Error()
		} else {
			g.s.notice = "Geri alındı: " + restored
			g.s.noteLog("geri-al", g.s.notice)
		}
	case "checkpoint-create", "checkpoint-restore", "checkpoint-list",
		"hunk-apply", "hunk-accept", "hunk-reject", "diff-view",
		"inline-edit", "at-complete", "context-pack",
		"mcp-list", "mcp-call", "conn-list", "conn-save", "conn-select", "conn-probe",
		"git-status", "git-diff", "git-commit",
		"chat-save", "chat-load", "chat-new", "checkers", "test-detect",
		"debug-analyze", "agent-plan", "agent-run", "cancel-scope",
		"cli-run", "cli-help",
		"ssh-connect", "ssh-run", "ssh-close", "ssh-status",
		"mcp-profile-list", "mcp-profile-load", "mcp-profile-save", "mcp-tools", "mcp-allow",
		"project-scan", "context-pack-full",
		"rea-setup-hint", "rea-mcp-register",
		"browser-allowlist", "browser-open", "browser-nav", "browser-status",
		"fs-list", "fs-open", "fs-mkdir", "fs-write",
		"agent-settings-get", "agent-settings-save",
		"tunnel-plugin-list", "tunnel-plugin-status", "tunnel-plugin-start", "tunnel-plugin-stop",
		"account-status", "account-profile", "account-change-password", "account-remember-email",
		"ide-detect", "ide-status", "ide-open", "ide-tab-open", "ide-tab-save", "ide-tabs", "ide-setup-hint":
		if handled := g.handlePanelExtAct(w, body.Op, body.Text, body.Path, body.Number); handled {
			if w.Header().Get("Content-Type") == "" {
				writeJSON(w, g.snapshot())
			}
			return
		}
		if handled := g.handleDongu7Act(w, body.Op, body.Text, body.Path, body.Number); handled {
			if w.Header().Get("Content-Type") == "" {
				writeJSON(w, g.snapshot())
			}
			return
		}
	case "license":
		g.s.notice = g.s.acceptLicense(body.Text, time.Now())
	}
	writeJSON(w, g.snapshot())
}

func (g *guiServer) snapshot() guiSnap {
	s := g.s
	v := s.view()
	rows := make([]guiRow, 0, len(v.rows))
	for _, row := range v.rows {
		rows = append(rows, guiRow{ID: string(row.ID), Name: row.Name, Stance: row.Stance, Egress: row.EgressBytes, Calls: row.ModelCalls})
	}
	picks := make([]guiPick, 0, len(s.picks))
	for _, item := range s.picks {
		picks = append(picks, guiPick{Kind: item.kind, Label: item.label})
	}
	steps := make([]guiStep, 0, len(s.flow))
	for _, item := range s.flow {
		steps = append(steps, guiStep{Title: item.title, Body: item.body, Kind: item.kind})
	}
	ask := ""
	if s.ask != nil {
		ask = s.ask.question
	}
	callLine, loadLine, idleLine, idleLeft := s.lifeLines(time.Now())
	s.ensureChats()
	heads := make([]chatHead, 0, len(s.chats))
	for _, item := range s.chats {
		heads = append(heads, chatHead{ID: item.ID, Title: item.Title})
	}
	propText := ""
	var propFiles []guiProposalFile
	if s.proposal != nil {
		propText = proposalPreview(s.proposal)
		for _, f := range s.proposal.Files {
			propFiles = append(propFiles, guiProposalFile{
				Path:    f.Path,
				Existed: f.Existed,
				Old:     f.Old,
				New:     f.New,
			})
		}
	}
	var fileList []string
	if strings.TrimSpace(s.root) != "" && !refusedFolder(s.root) {
		fileList = relevantProjectPaths(s.root, "")
	}
	tokUsed := 0
	for _, t := range s.chat {
		tokUsed += estimateTokens(t.Text)
	}
	tokUsed += estimateTokens(s.openText) + estimateTokens(propText)
	tokMax := defaultContextLimits().promptBytes / 4
	if tokMax <= 0 {
		tokMax = promptWireBudget / 4
	}
	d7 := g.d7()
	d7.mu.Lock()
	diffText := d7.diffText
	creditEst := d7.lastCredits
	d7.mu.Unlock()
	if creditEst <= 0 {
		creditEst = EstimateCreditFromTokens(tokUsed)
	}
	var taskItems []guiTaskItem
	if strings.TrimSpace(s.root) != "" && !refusedFolder(s.root) {
		for _, rec := range listTaskRecords(s.root) {
				taskItems = append(taskItems, guiTaskItem{
					ID:      rec.ID,
					Kind:    "task",
					Status:  rec.Status,
					Summary: rec.Note,
				})
			if len(taskItems) >= 20 {
				break
			}
		}
	}
	return guiSnap{
		Worker:     string(s.worker),
		Selected:   s.selected,
		Summary:    v.summary,
		Rows:       rows,
		Root:       s.root,
		Browse:     s.browse,
		Picks:      picks,
		Steps:      steps,
		Notice:     s.notice,
		RunStatus:  s.runStatus,
		Ask:        ask,
		OpenPath:   s.openPath,
		OpenText:   s.openText,
		Hits:       s.hits,
		Tracks:     s.tracks,
		Notes:      s.notes,
		Review:     s.review,
		Rea:        s.reaNote,
		Attached:   s.attached,
		Plugins:    s.pluginView(),
		Repo:       s.repoLine,
		GitHub:     s.hubLine,
		Visual:     s.visual,
		Journal:    s.journal,
		Chats:      heads,
		ChatID:     s.chatID,
		Turns:      append([]chatTurn(nil), s.chat...),
		CallLine:   callLine,
		LoadLine:   loadLine,
		IdleLine:   idleLine,
		IdleLeft:   idleLeft,
		Allowance:  s.allowanceLine(time.Now()),
		License:    s.licenseNote,
		Admin:      s.isAdmin(),
		Terminal:   g.term.snapshot(),
		Testing:       s.testing,
		TestReport:    s.testReport,
		Proposal:      propText,
		ProposalFiles: propFiles,
		Files:         fileList,
		TokenUsed:     tokUsed,
		TokenMax:      tokMax,
		Credit:        creditEst,
		DiffText:      diffText,
		GPUWarming:    getSessionWarming(s),
		Tasks:         taskItems,
		Commercial:    s.buildCommercialSnap(time.Now()),
	}
}

func headlessRequested(args []string) bool {
	for _, a := range args {
		if a == "--headless" || a == "-headless" || a == "--panel" {
			return true
		}
	}
	return false
}

func headlessOutput() (io.Writer, func(), error) {
	return os.Stdout, func() {}, nil
}

func runHeadless(args []string, w io.Writer) int {
	_, _ = w.Write([]byte("US Panel headless hazır\n"))
	return 0
}

func (g *guiServer) viewFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "yöntem yok", http.StatusMethodNotAllowed)
		return
	}
	g.mu.Lock()
	unlock := g.s.hold()
	engine := r.URL.Query().Get("engine")
	relParam := r.URL.Query().Get("path")
	root := g.s.root
	tracks := append([]trackItem(nil), g.s.tracks...)
	unlock()
	g.mu.Unlock()

	if engine == "tuval" {
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		_, _ = w.Write([]byte(boardSVG(filepath.Base(root), tracks)))
		return
	}
	if _, ok := visualPath(relParam); !ok {
		http.Error(w, "görsel yolu geçersiz", http.StatusBadRequest)
		return
	}
	rel := filepath.ToSlash(filepath.Clean(relParam))
	h, err := pinRoot(root)
	if err != nil {
		http.Error(w, "kök açılamadı", http.StatusInternalServerError)
		return
	}
	defer h.Close()
	data, exists, err := readPinned(h, root, rel, 2<<20)
	if err != nil || !exists {
		http.NotFound(w, r)
		return
	}
	low := strings.ToLower(rel)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; sandbox")
	switch {
	case strings.HasSuffix(low, ".svg"):
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	case strings.HasSuffix(low, ".html"), strings.HasSuffix(low, ".htm"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// Sandboxed preview: no scripts from preview HTML (XSS harden).
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; script-src 'none'; sandbox")
	case strings.HasSuffix(low, ".png"):
		w.Header().Set("Content-Type", "image/png")
	case strings.HasSuffix(low, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	_, _ = w.Write(data)
}

func (g *guiServer) projectMap(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "yöntem yok", http.StatusMethodNotAllowed)
		return
	}
	g.mu.Lock()
	unlock := g.s.hold()
	root := g.s.root
	unlock()
	g.mu.Unlock()

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	intel, err := BuildProjectIntelMap(root, q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, intel)
}
