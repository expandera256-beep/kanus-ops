// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	completionWait    = 45 * time.Minute
	initialWireBudget = 3200
	promptWireBudget  = 4500
	outputLimitError  = "model yanıt uzunluk sınırına takıldı"
	programSystem     = "Sen bir yazılım geliştirme motorusun. Her dosyayı satır başında DOSYA relative/path ile ver; markdown fence, ```html veya <!-- FILE --> kullanma. Eksik/yarım çıktı üretme. Site işlerinde index.html + CSS/JS dosyalarını DOSYA bloklarıyla yaz ve BİTTİ de."
	readPhaseSystem   = "Yalnızca incelemen gereken mevcut dosyaları read_file veya OKU <yol> ile iste. Başka açıklama yazma."
)

func randomRequestID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%032x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func thoughtOnly(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		return true
	}
	return strings.HasPrefix(t, "<think>") && strings.HasSuffix(t, "</think>")
}

func expandFences(body string) string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") {
			continue
		}
		out = append(out, normalizeFileMarkerLine(line))
	}
	return strings.Join(out, "\n")
}

// normalizeFileMarkerLine maps common model FILE markers onto DOSYA <path>.
func normalizeFileMarkerLine(line string) string {
	trim := strings.TrimSpace(line)
	if trim == "" {
		return line
	}
	upper := strings.ToUpper(trim)
	if strings.HasPrefix(upper, "DOSYA ") || strings.HasPrefix(upper, "DOSYA:") {
		return line
	}
	if path := extractFileMarkerPath(trim); path != "" {
		return "DOSYA " + path
	}
	return line
}

func extractFileMarkerPath(trim string) string {
	upper := strings.ToUpper(trim)
	if strings.HasPrefix(trim, "<!--") && strings.HasSuffix(trim, "-->") {
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trim, "<!--"), "-->"))
		return extractFileMarkerPath(inner)
	}
	for _, prefix := range []string{"FILE ", "FILE:", "# FILE ", "# FILE:"} {
		if strings.HasPrefix(upper, strings.ToUpper(prefix)) {
			rest := strings.TrimSpace(trim[len(prefix):])
			if rest != "" && !strings.ContainsAny(rest, "<>") && !strings.Contains(rest, " ") {
				return rest
			}
			// allow paths with folders: index.html, css/site.css
			if rest != "" && !strings.ContainsAny(rest, "<>") && len(strings.Fields(rest)) == 1 {
				return rest
			}
		}
	}
	return ""
}

func replyHasFileBlocks(body string) bool {
	expanded := expandFences(body)
	return strings.Contains(expanded, "DOSYA ") || strings.Contains(expanded, "DOSYA:")
}

func readCompletion(raw string) (string, string, string) {
	var parsed struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return "", "", "model yanıtı okunamadı"
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", "", parsed.Error.Message
	}
	if len(parsed.Choices) == 0 {
		return "", "", "model yanıtı okunamadı"
	}
	ch := parsed.Choices[0]
	if ch.FinishReason == "length" {
		return ch.Message.Content, ch.Message.ReasoningContent, outputLimitError
	}
	return ch.Message.Content, ch.Message.ReasoningContent, ""
}

func readModelStream(r *bufio.Reader, onChunk func(int)) (string, string, string) {
	return readModelStreamPolicy(r, onChunk, false)
}

func readModelStreamPolicy(r *bufio.Reader, onChunk func(int), requireDone bool) (string, string, string) {
	var content strings.Builder
	var thought strings.Builder
	sawDone := false
	sawStop := false
	sawLength := false
	for {
		line, err := r.ReadString('\n')
		if len(line) > 0 {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "data:") {
				data := strings.TrimSpace(strings.TrimPrefix(trim, "data:"))
				if data == "[DONE]" {
					sawDone = true
					break
				}
				var ev struct {
					Error *struct {
						Message string `json:"message"`
					} `json:"error"`
					Choices []struct {
						FinishReason string `json:"finish_reason"`
						Delta        struct {
							Content          string `json:"content"`
							ReasoningContent string `json:"reasoning_content"`
						} `json:"delta"`
					} `json:"choices"`
				}
				if json.Unmarshal([]byte(data), &ev) == nil {
					if ev.Error != nil && ev.Error.Message != "" {
						return "", thought.String(), ev.Error.Message
					}
					if len(ev.Choices) > 0 {
						c := ev.Choices[0]
						if c.Delta.Content != "" && !sawStop {
							content.WriteString(c.Delta.Content)
							if onChunk != nil {
								onChunk(content.Len())
							}
						}
						if c.Delta.ReasoningContent != "" {
							thought.WriteString(c.Delta.ReasoningContent)
						}
						switch c.FinishReason {
						case "length":
							sawLength = true
						case "stop":
							sawStop = true
						}
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return "", thought.String(), "akış kesildi"
		}
	}
	if sawLength {
		return content.String(), thought.String(), outputLimitError
	}
	if requireDone && !sawDone {
		return "", thought.String(), "akış [DONE] ile tamamlanmadı"
	}
	if !sawDone && !sawStop {
		return "", thought.String(), "akış tamamlanmadı"
	}
	return content.String(), thought.String(), ""
}

func postCompletion(base string, worker workerID, key, task, system string, maxTokens int) modelResult {
	return postCompletionContext(context.Background(), base, worker, key, task, system, maxTokens, "", 0, nil, defaultContextLimits())
}

func postCompletionContext(ctx context.Context, base string, worker workerID, key, task, system string, maxTokens int, _ string, _ int, onLive func(int), limits contextLimits) modelResult {
	started := time.Now()
	limitBytes := limits.promptBytes
	if limitBytes <= 0 {
		limitBytes = promptWireBudget
	}
	if len(task)+len(system) > limitBytes {
		return modelResult{body: "İstek bağlam bütçesini aşıyor.", elapsed: time.Since(started)}
	}
	if err := validateGateway(base); err != nil {
		return modelResult{body: err.Error(), elapsed: time.Since(started)}
	}
	useStream := true
	// Direct SSH tunnel to ds-a100 drops mid-SSE often; non-stream is more reliable.
	if strings.TrimSpace(os.Getenv("US_DEV_DIRECT_MODEL")) == "1" {
		useStream = false
	}
	// Do not invent a client-side output cap. maxTokens<=0 omits max_tokens so
	// the server can apply model-default continuation (matches .12 / site policy).
	// Positive budgets (e.g. read-phase 512, repair 2048) remain explicit.
	payload := map[string]any{
		"model":  selectedModel(worker),
		"stream": useStream,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": task},
		},
	}
	if maxTokens > 0 {
		payload["max_tokens"] = maxTokens
	}
	if enabled, ok := ctx.Value(modelActionsJSONKey{}).(bool); ok && enabled {
		payload["response_format"] = map[string]string{"type": "json_object"}
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return modelResult{body: "İstek oluşturulamadı.", elapsed: time.Since(started)}
	}
	reqID := randomRequestID()
	endpoint := strings.TrimRight(base, "/")
	if !strings.HasSuffix(endpoint, "/v1/chat/completions") {
		endpoint += "/v1/chat/completions"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return modelResult{body: "İstek hazırlanamadı.", elapsed: time.Since(started)}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-US-Request-ID", reqID)
	if strings.TrimSpace(key) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(key))
	}
	client := &http.Client{
		Timeout: completionWait,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return modelResult{body: "İstek iptal edildi.", elapsed: time.Since(started)}
		}
		// If the server accepted the connection and closed without a response (EOF),
		// the request outcome is uncertain and must NOT be automatically retried.
		if errors.Is(err, io.EOF) || strings.Contains(err.Error(), "EOF") || strings.Contains(strings.ToLower(err.Error()), "connection reset") {
			return modelResult{body: "İstek gönderildi ancak yanıt belirsiz; otomatik tekrar yapılmadı.", elapsed: time.Since(started)}
		}
		return modelResult{body: "Sunucuya ulaşılamadı.", elapsed: time.Since(started)}
	}
	defer resp.Body.Close()
	metered := resp.Header.Get("X-US-Metered") == "1"
	respReqID := strings.TrimSpace(resp.Header.Get("X-US-Request-ID"))
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return modelResult{
			ok:      false,
			body:    "Sunucu yönlendirmesi güvenlik nedeniyle reddedildi.",
			status:  resp.StatusCode,
			metered: metered,
			reqID:   respReqID,
			elapsed: time.Since(started),
		}
	}
	if resp.StatusCode != http.StatusOK {
		retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After"))
		if warmMsg, warming := gpuWarmingMessage(resp); warming {
			return modelResult{
				ok:         false,
				body:       warmMsg,
				status:     resp.StatusCode,
				metered:    metered,
				reqID:      respReqID,
				elapsed:    time.Since(started),
				warming:    true,
				retryAfter: retryAfter,
			}
		}
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		clean := strings.TrimSpace(redactLine(string(msg)))
		if clean == "" {
			switch resp.StatusCode {
			case http.StatusTooManyRequests:
				clean = "Çok fazla istek (429)."
			case http.StatusServiceUnavailable:
				clean = "Sunucu geçici olarak meşgul (503)."
			}
		}
		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && retryAfter != "" && !strings.Contains(clean, retryAfter) {
			clean = strings.TrimSpace(clean + " Yaklaşık " + retryAfter + " sn sonra tekrar deneyin.")
		}
		return modelResult{
			ok:         false,
			body:       clean,
			status:     resp.StatusCode,
			metered:    metered,
			reqID:      respReqID,
			elapsed:    time.Since(started),
			retryAfter: retryAfter,
		}
	}
	if metered && respReqID != "" && respReqID != reqID {
		return modelResult{body: "İstek kimliği uyuşmadı.", status: resp.StatusCode, metered: true, elapsed: time.Since(started)}
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") {
		rawStream, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return modelResult{body: "Akış okunamadı.", elapsed: time.Since(started)}
		}
		if metered && !strings.Contains(string(rawStream), "data: [DONE]") {
			return modelResult{body: "Ölçümlü akış [DONE] ile kapanmadı.", metered: true, elapsed: time.Since(started)}
		}
		content, thought, serr := readModelStreamPolicy(bufio.NewReader(bytes.NewReader(rawStream)), onLive, metered)
		if serr == outputLimitError {
			return modelResult{ok: false, limited: true, partial: content, thought: thought, body: outputLimitError, metered: metered, reqID: reqID, elapsed: time.Since(started)}
		}
		if serr != "" {
			return modelResult{ok: false, body: serr, thought: thought, metered: metered, reqID: reqID, elapsed: time.Since(started)}
		}
		return modelResult{ok: true, raw: content, body: content, thought: thought, status: 200, metered: metered, reqID: reqID, elapsed: time.Since(started)}
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return modelResult{body: "Yanıt okunamadı.", elapsed: time.Since(started)}
	}
	content, thought, cerr := readCompletion(string(bodyBytes))
	if cerr == outputLimitError {
		return modelResult{ok: false, limited: true, partial: content, thought: thought, body: outputLimitError, metered: metered, reqID: reqID, elapsed: time.Since(started)}
	}
	if cerr != "" {
		return modelResult{ok: false, body: cerr, thought: thought, metered: metered, reqID: reqID, elapsed: time.Since(started)}
	}
	return modelResult{ok: true, raw: content, body: content, thought: thought, status: 200, metered: metered, reqID: reqID, elapsed: time.Since(started)}
}

func postDoor(worker workerID, key, task, system string, maxTokens int) modelResult {
	return postDoorContext(context.Background(), worker, key, task, system, maxTokens, "", 0, nil, defaultContextLimits())
}

func postDoorContext(ctx context.Context, worker workerID, key, task, system string, maxTokens int, extra string, n int, onLive func(int), limits contextLimits) modelResult {
	bases := doorList()
	if len(bases) == 0 {
		return modelResult{body: "Aktif sunucu adresi yok."}
	}
	// Legacy direct tunnel dispatch is disabled by default unless explicitly opted in.
	if !hookLicenseMode() && bases[0] == tunnelURL && strings.TrimSpace(os.Getenv("US_DEV_DIRECT_MODEL")) != "1" {
		return modelResult{body: "Doğrudan yerel model çağrısı kapalı (US_DEV_DIRECT_MODEL=1 gerekir)."}
	}
	return postCompletionContext(ctx, bases[0], worker, key, task, system, maxTokens, extra, n, onLive, limits)
}

func (s *session) watchProgram(worker workerID, key, wire string, round int) modelResult {
	ctx := s.modelCtx
	if ctx == nil {
		ctx = context.Background()
	}
	sys := programSystem
	maxTok := 2048
	if round == -1 {
		sys = readPhaseSystem
		maxTok = 512
	} else if wantsSite(wire) || wantsSocialCasino(wire) || strings.Contains(foldText(wire), "cikti kurali") {
		// Multi-file HTML/CSS/JS sites need more headroom than a single patch.
		maxTok = 8192
	}
	return postDoorContext(ctx, worker, key, wire, sys, maxTok, "", round, s.noteLive, defaultContextLimits())
}

func isPlaceholderPath(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if strings.ContainsAny(low, "<>") {
		return true
	}
	for _, bad := range []string{"tam/yol/", "path/to/", "your/path/", "ornek/yol/", "örnek/yol/"} {
		if strings.HasPrefix(low, bad) || strings.Contains(low, "/"+bad) {
			return true
		}
	}
	return false
}

func replyTarget(root, raw string) (string, string, bool) {
	name := strings.TrimSpace(strings.Trim(raw, "\"'\x60"))
	name = strings.ReplaceAll(name, `\`, "/")
	name = strings.TrimPrefix(name, "./")
	if isPlaceholderPath(name) || !validProposalPath(name) {
		return "", "", false
	}
	full := filepath.Join(root, filepath.FromSlash(name))
	if !insideRoot(root, full) {
		return "", "", false
	}
	return full, name, true
}

func fileMutationRequest(task string) bool {
	folded := foldText(task)
	for _, kw := range []string{
		"olustur", "duzelt", "duzenle", "degistir", "guncelle", "ekle", "sil", "onar",
		"implement", "create", "fix", "edit", "refactor", "patch", "update", "write file",
		"yeni proje", "dosyasini", "dosya yaz", "dosyayi", "tamamla",
	} {
		if strings.Contains(folded, kw) {
			return true
		}
	}
	return false
}

func projectRepairRequest(task string) bool {
	folded := foldText(task)
	if strings.Contains(folded, "yeni proje") || strings.Contains(folded, "proje olustur") || strings.Contains(folded, "create new project") {
		return false
	}
	for _, kw := range []string{
		"projeyi tamamla", "altyapiyi tamamla", "mevcut proje", "eksikleri onar",
		"hatasini duzelt", "hatayi duzelt", "uygulamayi duzelt", "projeyi onar",
		"onar", "bug", "fix", "hata duzelt", "duzelt",
	} {
		if strings.Contains(folded, kw) {
			return true
		}
	}
	return false
}

type parsedReplyFile struct {
	rel  string
	body string
}

func parseReplyFiles(root, reply string) ([]parsedReplyFile, []string) {
	var files []parsedReplyFile
	var blocked []string
	var curName string
	var curLines []string
	flush := func() {
		if curName == "" {
			return
		}
		_, rel, ok := replyTarget(root, curName)
		if !ok {
			blocked = append(blocked, curName)
		} else {
			body := strings.Join(curLines, "\n")
			if body != "" && !strings.HasSuffix(body, "\n") {
				body += "\n"
			}
			files = append(files, parsedReplyFile{rel: rel, body: body})
		}
		curName = ""
		curLines = nil
	}
	for _, line := range strings.Split(strings.ReplaceAll(expandFences(reply), "\r\n", "\n"), "\n") {
		trim := strings.TrimSpace(line)
		if isJobMark(trim) {
			flush()
			break
		}
		if name, ok := strings.CutPrefix(trim, "DOSYA "); ok {
			flush()
			curName = strings.TrimSpace(name)
			continue
		}
		if name, ok := strings.CutPrefix(trim, "DOSYA:"); ok {
			flush()
			curName = strings.TrimSpace(name)
			continue
		}
		if curName != "" {
			curLines = append(curLines, line)
		}
	}
	flush()
	return files, blocked
}

func applyReplyFiles(root, reply string) string {
	note, _ := applyReplyFilesCheckedVersioned(root, reply, nil, nil)
	return note
}

func applyReplyFilesChecked(root, reply string, allowed map[string]bool) (string, []string) {
	return applyReplyFilesCheckedVersioned(root, reply, allowed, nil)
}

// applyReplyFilesCheckedVersioned writes parsed DOSYA blocks atomically inside
// root via pinRoot + recordChangeAt + writeModelFileAt. Returns (note, blocked).
// If allowed != nil, any existing file not in allowed with complete=true is
// rejected (atomic batch: if any target is blocked, nothing is written).
func applyReplyFilesCheckedVersioned(root, reply string, allowed map[string]bool, hashes map[string]string) (string, []string) {
	h, err := pinRoot(root)
	if err != nil {
		return "", nil
	}
	defer h.Close()

	files, blocked := parseReplyFiles(root, reply)
	if len(files) == 0 {
		return "", blocked
	}
	// Pre-validate every file and build proposedFile items for atomic applyProposalBatch.
	proposed := make([]proposedFile, 0, len(files))
	seen := map[string]bool{}
	for _, f := range files {
		if proposalHasReadDirective(f.body) || !validProposalPath(f.rel) || seen[strings.ToLower(f.rel)] {
			blocked = append(blocked, f.rel)
			continue
		}
		seen[strings.ToLower(f.rel)] = true
		existing, exists, rerr := readPinned(h, root, f.rel, 4<<20)
		if rerr != nil {
			blocked = append(blocked, f.rel)
			continue
		}
		if exists && allowed != nil {
			if !allowed[f.rel] {
				blocked = append(blocked, f.rel)
				continue
			}
			if hashes != nil {
				if want, ok := hashes[f.rel]; ok && hashContent(existing) != want {
					blocked = append(blocked, f.rel)
					continue
				}
			}
		}
		item := proposedFile{Path: f.rel, New: f.body, Existed: exists}
		if exists {
			item.Old = string(existing)
			item.OldHash = hashContent(existing)
		}
		proposed = append(proposed, item)
	}
	if len(blocked) > 0 || len(proposed) == 0 {
		return "", blocked
	}
	// Close our preflight handle before applyProposalBatch acquires its own pinned handle.
	_ = h.Close()
	batchNote, berr := applyProposalBatch(root, proposed, writeModelFileAt)
	if berr != nil {
		for _, pf := range proposed {
			blocked = append(blocked, pf.Path)
		}
		return "", blocked
	}
	_ = batchNote
	written := make([]string, 0, len(proposed))
	for _, pf := range proposed {
		written = append(written, pf.Path)
	}
	return "Yazıldı: " + strings.Join(written, ", "), nil
}

func (s *session) noteLive(chars int) {
	s.liveChars = chars
	s.lastBeat = time.Now()
}

func (s *session) finishReply(task, reading, body string) {
	s.modelQuestion = task
	s.modelAnswer = body
	s.notice = body
	s.project = projectRun{
		Task:       task,
		Root:       s.root,
		Reading:    reading,
		OrderTitle: "yanıt",
		OrderBody:  body,
		OK:         true,
	}
	s.ran = true
	s.flow = []event{{title: "yanıt", body: body, kind: "ok"}}
	s.shown = 1
	s.flowing = false
	s.recordChatTurn(task, body)
}

func (s *session) recordChatTurn(user, assistant string) {
	s.ensureChats()
	s.noteChat("kullanıcı", user)
	s.noteChat("model", assistant)
}

func (s *session) advanceFlow(now time.Time) {
	if !s.flowing {
		return
	}
	if s.shown < len(s.flow) && now.Sub(s.flowAt) >= 120*time.Millisecond {
		s.shown++
		s.flowAt = now
	}
	if s.shown >= len(s.flow) {
		s.flowing = false
	}
}

func (s *session) finishFlow() {
	s.shown = len(s.flow)
	s.flowing = false
}

func (s *session) drainIO() {
	if s.modelCh != nil {
		for {
			select {
			case res := <-s.modelCh:
				s.applyModel(res)
			default:
				goto doneModel
			}
		}
	}
doneModel:
	if s.procDone != nil {
		for {
			select {
			case note := <-s.procDone:
				s.applyProgram(note)
			default:
				return
			}
		}
	}
}


func (s *session) askModel(task string, in intent) {
	if why := s.licenseBlock(time.Now()); why != "" {
		s.finishReply(task, "Lisans kontrolü", why)
		return
	}
	s.calling = true
	s.callStart = time.Now()
	s.longStop = false
	defer func() {
		s.calling = false
		s.callStop = time.Now()
	}()

	isRepair := projectRepairRequest(task)
	isMutation := fileMutationRequest(task) || isRepair
	var taskRec *taskRecord
	if isMutation && s.root != "" {
		taskRec, _ = newTaskRecord(s.root, task)
		if taskRec != nil {
			s.lastTaskID = taskRec.ID
		}
	}
	failTask := func(reason string) {
		if taskRec != nil {
			_ = updateTaskRecord(s.root, taskRec, "failed", reason)
		}
	}

	key := s.modelKey()
	send := func(wire string, round int) modelResult {
		if s.sendModel != nil {
			return s.sendModel(s.worker, key, wire)
		}
		return s.watchProgram(s.worker, key, wire, round)
	}

	limits := defaultContextLimits()
	if n := configuredContextLimit(); n > 0 {
		limits = limitsForContext(n)
	}
	allowed := map[string]bool{}
	hashes := map[string]string{}
	var readList []string
	wire := boundedChatWire(task, s.root, taskNeedsPaths(task), limits.initialBytes)
	if wantsSite(task) || wantsSocialCasino(task) {
		wire += "\nÇIKTI KURALI: Her dosya için satır başında DOSYA relative/path yaz (ör. DOSYA index.html). Markdown fence veya <!-- FILE --> kullanma. Sosyal kasino ise yalnızca sanal jeton; gerçek para/ödeme yok. Sayfada 'US deneme sitesi ayakta' metni olsun. Bitince BİTTİ yaz."
	}
	s.noteLog("istem", task+" — İş modele gitti.")
	var last modelResult
	explicitTargets := extractExplicitTargets(s.root, task)
	askedReadOnce := false

	for round := 0; round < 6; round++ {
		if s.longStop {
			failTask("iptal edildi")
			s.finishReply(task, "İptal", "İşlem kullanıcı tarafından durduruldu; dosyalar uygulanmadı.")
			return
		}
		s.liveChars = 0
		res := send(wire, round)
		if res.limited {
			if isRepair && len(allowed) > 0 {
				res = s.retrySingleRepairWithLimit(wire, allowed, send, limits.promptBytes)
			} else {
				res = s.continueLimitedResponse(wire, res, send)
			}
		}
		last = res
		if !res.ok {
			failTask(res.body)
			s.finishReply(task, "Model hatası", res.body)
			return
		}

		reads := okuPaths(res.body)
		if env, isAct, aerr := parseModelActions(res.body); isAct && aerr == nil {
			for _, op := range env.Operations {
				if op.Op == "read_file" && op.Path != "" {
					reads = append(reads, op.Path)
				}
			}
		}
		hasDosya := replyHasFileBlocks(res.body)
		if len(reads) > 0 && !hasDosya {
			for _, rel := range reads {
				if len(wire) > limits.promptBytes/2 && strings.Contains(wire, "\n\nÇALIŞMA ALANI DOSYALARI") {
					if idx := strings.Index(wire, "\n\nÇALIŞMA ALANI DOSYALARI"); idx > 0 {
						wire = wire[:idx]
					}
				}
				budget := limits.promptBytes - len(wire) - 128
				if budget < 64 {
					budget = 64
				}
				txt, ok, complete := s.localTextWithLimit(rel, budget)
				if !ok {
					continue
				}
				readList = append(readList, rel)
				entry := "\nOKU " + rel + "\n" + txt
				if !complete {
					entry += "\n[Bağlam sınırında kesildi]"
				}
				if len(wire)+len(entry) > limits.promptBytes {
					avail := limits.promptBytes - len(wire) - 64
					if avail < 0 {
						avail = 0
					}
					clipped, _ := clipUTF8(txt, avail)
					complete = false
					entry = "\nOKU " + rel + "\n" + clipped + "\n[Bağlam sınırında kesildi]"
				}
				allowed[rel] = complete
				if complete {
					hashes[rel] = hashContent([]byte(txt))
				}
				wire += entry
			}
			continue
		}

		if hasDosya {
			if isRepair && len(readList) == 0 {
				if !askedReadOnce {
					askedReadOnce = true
					wire += "\nÖnce değiştireceğin dosyaları OKU <yol> ile oku."
					continue
				}
				failTask("dosyaları okunamadı")
				s.noteLog("işlem", "Proje dosyaları okunamadı; değişiklik uygulanmadı.")
				s.noteJobSummary(task, nil, nil, "dosyaları okunamadı; değişiklik uygulanmadı")
				s.finishReply(task, "Uygulanmadı", "Proje dosyaları okunamadı; değişiklik uygulanmadı.")
				return
			}
			if len(explicitTargets) == 1 {
				parsed, _ := parseReplyFiles(s.root, res.body)
				for _, f := range parsed {
					if f.rel != explicitTargets[0] {
						s.proposal = nil
						failTask("istenmeyen hedef: " + f.rel)
						s.finishReply(task, "Kapsam koruması", "İstenmeyen dosya hedefi reddedildi: "+f.rel)
						return
					}
				}
			}
			if s.askReadOnly {
				// Ask: parse/show DOSYA but never write (disk writes = 0).
				failTask("ask salt okunur")
				s.noteLog("işlem", "Ask modu: DOSYA yazımı engellendi")
				s.finishReply(task, "Ask salt okunur", "Ask modu salt okunur; DOSYA blokları diske yazılmadı.\n\n"+res.body)
				return
			}
			if s.reviewBeforeApply {
				prop, err := prepareProposalWithEvidence(s.root, res.body, allowed, hashes, nil)
				if err != nil {
					failTask(err.Error())
					s.finishReply(task, "Öneri reddedildi", err.Error())
					return
				}
				if taskRec != nil {
					prop.TaskID = taskRec.ID
					_ = updateTaskRecord(s.root, taskRec, "awaiting_review", "onay bekliyor")
				}
				s.proposal = prop
				_ = saveProposal(prop)
				s.finishReply(task, "Öneri hazır", proposalPreview(prop))
				return
			}
			note, blocked := applyReplyFilesCheckedVersioned(s.root, res.body, allowed, hashes)
			if len(blocked) > 0 || note == "" {
				msg := "tam okunmamış dosya: " + strings.Join(blocked, ", ")
				failTask(msg)
				s.noteLog("işlem", msg)
				s.noteJobSummary(task, readList, nil, msg)
				s.finishReply(task, "Uygulanmadı", msg)
				return
			}
			if taskRec != nil {
				_ = updateTaskRecord(s.root, taskRec, "completed", note)
			}
			s.noteLog("işlem", note+". Gövde kayda geçmedi.")
			var writtenNotes []string
			for _, part := range strings.Split(strings.TrimPrefix(note, "Yazıldı: "), ",") {
				if p := strings.TrimSpace(part); p != "" {
					writtenNotes = append(writtenNotes, "Model dosyaya yazdı: "+p)
				}
			}
			s.noteJobSummary(task, readList, writtenNotes, "tamam")
			if wantsSite(task) || wantsSocialCasino(task) {
				if url, err := s.serveSite(s.root); err == nil {
					if err2 := pageUp(url); err2 == nil {
						note = note + " · Site ayakta: " + url
					} else {
						note = note + " · Yayın: " + url + " (doğrulama: " + err2.Error() + ")"
					}
				}
			}
			s.finishReply(task, "Uygulandı", note)
			return
		}

		if isRepair && len(readList) == 0 && !askedReadOnce {
			askedReadOnce = true
			wire += "\nÖnce değiştireceğin dosyaları OKU <yol> ile oku."
			continue
		}
		if (wantsSite(task) || wantsSocialCasino(task)) && !hasDosya && round < 5 {
			wire += "\nÖnceki yanıt dosya yazmadı. Şimdi yalnızca DOSYA yol satırlarıyla index.html, styles.css ve app.js ver; markdown kullanma; BİTTİ ile bitir."
			continue
		}
		if isRepair {
			failTask("dosya önerisi üretilmedi")
		} else if taskRec != nil {
			_ = updateTaskRecord(s.root, taskRec, "completed", "yanıt verildi")
		}
		s.finishReply(task, "Model yanıtı", res.body)
		return
	}
	failTask("tur sınırı aşıldı")
	s.finishReply(task, "Tur sınırı", last.body)
}

func (s *session) submit() {
	task := strings.TrimSpace(s.draft)
	if task == "" {
		return
	}
	s.draft = ""
	s.askModel(task, intent{})
}


type sessionWarmingState struct {
	Message    string `json:"message"`
	RetryAfter string `json:"retryAfter,omitempty"`
	Active     bool   `json:"active"`
}

var (
	sessionWarmingMu sync.Mutex
	sessionWarming   = map[*session]sessionWarmingState{}
)

func setSessionWarming(s *session, st sessionWarmingState) {
	sessionWarmingMu.Lock()
	if st.Active {
		sessionWarming[s] = st
	} else {
		delete(sessionWarming, s)
	}
	sessionWarmingMu.Unlock()
}

func getSessionWarming(s *session) sessionWarmingState {
	sessionWarmingMu.Lock()
	defer sessionWarmingMu.Unlock()
	return sessionWarming[s]
}

func (s *session) applyModel(res modelResult) {
	s.calling = false
	s.callStop = time.Now()
	if res.warming {
		setSessionWarming(s, sessionWarmingState{
			Message:    res.body,
			RetryAfter: res.retryAfter,
			Active:     true,
		})
	} else {
		setSessionWarming(s, sessionWarmingState{})
	}
	if !res.ok {
		s.finishReply("", "Model hatası", res.body)
		return
	}
	s.finishReply("", "Model yanıtı", res.body)
}

func extractExplicitTargets(root, task string) []string {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, tok := range strings.Fields(task) {
		cand := strings.Trim(tok, ".,:;!?\"'()[]{}")
		if cand == "" || !strings.Contains(cand, ".") || strings.HasPrefix(cand, "http") {
			continue
		}
		rel := filepath.ToSlash(filepath.Clean(cand))
		if strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "..") || seen[rel] {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(rel))
		if !insideRoot(root, full) {
			continue
		}
		if _, err := os.Stat(full); err == nil {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	return out
}
