// RECONSTRUCTED — NOT ORIGINAL (Döngü 8, 2026-12-18)
package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrModelUnbound is returned when a real model client is required but unbound.
var ErrModelUnbound = errors.New("model bağlı değil")

// modelClientBound reports whether a gateway base and key are available for postDoor.
func modelClientBound(s *session) bool {
	if s == nil {
		return false
	}
	if len(doorList()) == 0 {
		return false
	}
	return strings.TrimSpace(s.modelKey()) != ""
}

// callModelCompletion runs a one-shot completion via the real gateway client.
// Unbound model → ErrModelUnbound (no stub reply).
func callModelCompletion(ctx context.Context, s *session, task, system string, maxTokens int) (string, error) {
	if s == nil {
		return "", ErrModelUnbound
	}
	if !modelClientBound(s) {
		return "", ErrModelUnbound
	}
	if ctx == nil {
		ctx = context.Background()
	}
	res := postDoorContext(ctx, s.worker, s.modelKey(), task, system, maxTokens, "", 0, nil, defaultContextLimits())
	if !res.ok {
		body := strings.TrimSpace(res.body)
		if body == "" {
			body = "model yanıt vermedi"
		}
		return "", errors.New(body)
	}
	return res.body, nil
}

// requestInlineEditFromModel builds Ctrl+K after-text via the real model client.
func requestInlineEditFromModel(ctx context.Context, s *session, src string, req InlineEditRequest) (InlineEditDiff, error) {
	lines := strings.Split(src, "\n")
	if req.Start < 1 {
		req.Start = 1
	}
	if req.End < req.Start {
		req.End = req.Start
	}
	if req.End > len(lines) {
		req.End = len(lines)
	}
	if req.Start > len(lines) {
		return InlineEditDiff{}, errors.New("Ctrl+K: satır aralığı geçersiz")
	}
	before := strings.Join(lines[req.Start-1:req.End], "\n")
	prompt := "Satır içi düzenleme. Dosya: " + req.Path +
		"\nSatırlar: " + itoaDongu7(req.Start) + ".." + itoaDongu7(req.End) +
		"\nTalimat: " + strings.TrimSpace(req.Instruction) +
		"\n\nSeçili metin:\n" + before +
		"\n\nYalnızca değiştirilmiş satırları döndür; açıklama veya fence yok."
	after, err := callModelCompletion(ctx, s, prompt, "Sen bir kod düzenleyicisisin. Yalnızca hedef satırların yeni halini yaz.", 1024)
	if err != nil {
		if errors.Is(err, ErrModelUnbound) {
			return InlineEditDiff{Path: req.Path, Start: req.Start, End: req.End, Before: before}, ErrInlineEditNeedsModel
		}
		return InlineEditDiff{Path: req.Path, Start: req.Start, End: req.End, Before: before}, err
	}
	return BuildInlineEditDiffFromModel(src, req, after)
}

// BuildPlanFromModel asks the real model for structured JSON steps.
// Unbound → ErrModelUnbound (no US_PLAN_JSON / fixed-4 stub).
func BuildPlanFromModel(ctx context.Context, s *session, root, task string) (ModePlanDoc, error) {
	task = strings.TrimSpace(task)
	if task == "" {
		return ModePlanDoc{}, errors.New("görev boş")
	}
	packed, files, _, err := PackRelevantContext(root, task, 2048)
	if err != nil {
		return ModePlanDoc{}, err
	}
	prompt := "Görev için JSON plan üret. Şema: {\"title\":\"...\",\"steps\":[\"...\"],\"risks\":[\"...\"]}.\nGörev: " +
		task + "\n\nBağlam özeti:\n" + truncateRunes(packed, 1500)
	body, err := callModelCompletion(ctx, s, prompt, "Yanıtın yalnızca geçerli JSON olsun.", 1024)
	if err != nil {
		return ModePlanDoc{}, err
	}
	doc, perr := parsePlanJSON(body)
	if perr != nil {
		return ModePlanDoc{}, perr
	}
	if len(doc.Steps) == 0 {
		return ModePlanDoc{}, errors.New("model plan adımı üretmedi")
	}
	doc.Files = files
	doc.Created = time.Now().UTC()
	doc.Ready = true
	if strings.TrimSpace(doc.Title) == "" {
		doc.Title = truncateRunes(task, 80)
	}
	return doc, nil
}

func parsePlanJSON(raw string) (ModePlanDoc, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ModePlanDoc{}, errors.New("boş plan")
	}
	// Tolerate optional markdown fence.
	if i := strings.Index(raw, "{"); i >= 0 {
		if j := strings.LastIndex(raw, "}"); j > i {
			raw = raw[i : j+1]
		}
	}
	var doc ModePlanDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return ModePlanDoc{}, errors.New("plan JSON geçersiz")
	}
	return doc, nil
}

// AnalyzeDebugWithModel prefers a live model root-cause; unbound → labeled fallback.
func AnalyzeDebugWithModel(ctx context.Context, s *session, symptom string, files []string) ModeDebugReport {
	prompt := "Son test/derleme hatası için kök neden ve hedefli yama öner.\nBelirti:\n" +
		symptom + "\nDosyalar: " + strings.Join(files, ", ") +
		"\nJSON: {\"symptom\":\"...\",\"hypotheses\":[\"...\"],\"targetFiles\":[\"...\"]}"
	body, err := callModelCompletion(ctx, s, prompt, "Kısa JSON döndür.", 1024)
	if err != nil {
		rep := AnalyzeDebugSymptom(symptom, files)
		rep.Symptom = "[yedek·model yok] " + rep.Symptom
		return rep
	}
	var doc ModeDebugReport
	raw := strings.TrimSpace(body)
	if i := strings.Index(raw, "{"); i >= 0 {
		if j := strings.LastIndex(raw, "}"); j > i {
			raw = raw[i : j+1]
		}
	}
	if json.Unmarshal([]byte(raw), &doc) != nil || len(doc.Hypotheses) == 0 {
		rep := AnalyzeDebugSymptom(symptom, files)
		rep.Symptom = "[yedek·model yok] " + rep.Symptom
		return rep
	}
	if strings.TrimSpace(doc.Symptom) == "" {
		doc.Symptom = truncateRunes(symptom, 400)
	}
	if len(doc.TargetFiles) == 0 {
		doc.TargetFiles = append([]string(nil), files...)
	}
	return doc
}

// requestAgentProposalFromModel asks the model for SEARCH/REPLACE (no fixed stub).
func requestAgentProposalFromModel(ctx context.Context, s *session, root, task string, files []string) (string, error) {
	var b strings.Builder
	b.WriteString("Görev: ")
	b.WriteString(task)
	b.WriteString("\nİlgili dosyalar:\n")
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
		b.WriteString("\n--- ")
		b.WriteString(f)
		b.WriteString(" ---\n")
		b.WriteString(truncateRunes(string(raw), 4000))
		b.WriteByte('\n')
	}
	b.WriteString("\nDOSYA / SEARCH / REPLACE blokları üret. Açıklama yazma.")
	return callModelCompletion(ctx, s, b.String(), "Agent yama üreticisi", 2048)
}

// mcpPermissionKey unifies approval keys as server/tool.
func mcpPermissionKey(server, tool string) string {
	server = strings.TrimSpace(server)
	tool = strings.TrimSpace(tool)
	if server == "" {
		return tool
	}
	if tool == "" {
		return server
	}
	return server + "/" + tool
}

// restoreCheckpointAtomic restores files via applyProposalBatch (all-or-nothing).
func restoreCheckpointAtomic(root string, cp Checkpoint) error {
	if strings.TrimSpace(root) == "" {
		return errors.New("kök yok")
	}
	var files []proposedFile
	for rel, body := range cp.Files {
		rel = filepath.ToSlash(filepath.Clean(rel))
		if !validProposalPath(rel) {
			return errors.New("geçersiz yol: " + rel)
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if !insideRoot(root, abs) {
			return errors.New("geri yükleme kök dışı: " + rel)
		}
		raw, err := os.ReadFile(abs)
		existed := err == nil
		item := proposedFile{Path: rel, New: body, Existed: existed}
		if existed {
			item.Old = string(raw)
			item.OldHash = hashContent(raw)
		}
		files = append(files, item)
	}
	if len(files) == 0 {
		return nil
	}
	_, err := applyProposalBatch(root, files, writeModelFileAt)
	return err
}
