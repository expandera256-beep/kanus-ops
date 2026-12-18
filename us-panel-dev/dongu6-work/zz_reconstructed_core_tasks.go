// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var errUncertainModelCall = errors.New("önceki model çağrısı belirsiz durumda kesildi; onay olmadan tekrarlanmaz")

type taskRecord struct {
	ID         string `json:"id"`
	PromptHash string `json:"prompt_hash"`
	Status     string `json:"status"`
	Note       string `json:"note,omitempty"`
	Created    string `json:"created"`
	Updated    string `json:"updated"`
}

func taskHistoryDir(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("geçersiz kök")
	}
	dir := filepath.Join(root, taskDir)
	st, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		if err = os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
			return "", err
		}
		st, err = os.Lstat(dir)
	}
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("görev dizini geçersiz veya symlink")
	}
	if !insideRoot(root, dir) {
		return "", errors.New("görev dizini kök dışında")
	}
	return dir, nil
}

func newTaskID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("t%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func newTaskRecord(root, prompt string) (*taskRecord, error) {
	dir, err := taskHistoryDir(root)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	rec := &taskRecord{
		ID:         newTaskID(),
		PromptHash: hashContent([]byte(prompt)),
		Status:     "running",
		Created:    now,
		Updated:    now,
	}
	if err := writeTaskRecord(dir, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

func writeTaskRecord(dir string, rec *taskRecord) error {
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, "rec-"+rec.ID+".json")
	tmp, err := os.CreateTemp(dir, ".rec-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	_ = tmp.Chmod(0o600)
	_ = tmp.Close()
	return os.Rename(name, dst)
}

func updateTaskRecord(root string, rec *taskRecord, status, note string) error {
	if rec == nil {
		return errors.New("boş görev kaydı")
	}
	dir, err := taskHistoryDir(root)
	if err != nil {
		return err
	}
	rec.Status = status
	rec.Note = note
	rec.Updated = time.Now().UTC().Format(time.RFC3339Nano)
	return writeTaskRecord(dir, rec)
}

func listTaskRecords(root string) []*taskRecord {
	dir, err := taskHistoryDir(root)
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []*taskRecord
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "rec-") || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var rec taskRecord
		if json.Unmarshal(raw, &rec) == nil && rec.ID != "" {
			r := rec
			out = append(out, &r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created < out[j].Created })
	return out
}

func findTaskRecord(root, id string) *taskRecord {
	if id == "" || strings.ContainsAny(id, "/\\.") {
		return nil
	}
	dir, err := taskHistoryDir(root)
	if err != nil {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "rec-"+id+".json"))
	if err != nil {
		return nil
	}
	var rec taskRecord
	if json.Unmarshal(raw, &rec) != nil {
		return nil
	}
	return &rec
}

// Persistent repair loop state (crash recovery).
type pendingEdit struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Hash    string `json:"hash,omitempty"`
	Applied bool   `json:"applied,omitempty"`
}

type taskState struct {
	ID           string        `json:"id"`
	Root         string        `json:"root,omitempty"`
	Phase        string        `json:"phase"` // idle, model_in_flight, applying, done
	Result       repairResult  `json:"result"`
	PendingEdits []pendingEdit `json:"pending_edits,omitempty"`
	UpdatedAt    time.Time     `json:"updated_at"`
	MAC          string        `json:"mac,omitempty"`
}

func taskStateMACKey(root string) ([]byte, error) {
	p := strings.TrimSpace(os.Getenv("US_TASK_STATE_KEY_FILE"))
	if p == "" {
		dir, err := taskHistoryDir(root)
		if err != nil {
			return nil, err
		}
		p = filepath.Join(dir, ".state.key")
	}
	if raw, err := os.ReadFile(p); err == nil && len(raw) >= 16 {
		return raw, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, key, 0o600)
	return key, nil
}

func computeTaskStateMAC(key []byte, st *taskState) string {
	cp := *st
	cp.MAC = ""
	raw, _ := json.Marshal(cp)
	m := hmac.New(sha256.New, key)
	m.Write(raw)
	return hex.EncodeToString(m.Sum(nil))
}

func validTaskStateID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func taskStatePath(root, id string) (string, error) {
	if !validTaskStateID(id) {
		return "", errors.New("geçersiz görev kimliği")
	}
	dir, err := taskHistoryDir(root)
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "state-"+id+".json")
	if !insideRoot(root, p) {
		return "", errors.New("görev durumu kök dışında")
	}
	return p, nil
}

func saveTaskState(st *taskState) error {
	if st == nil {
		return errors.New("boş durum")
	}
	p, err := taskStatePath(st.Root, st.ID)
	if err != nil {
		return err
	}
	st.UpdatedAt = time.Now().UTC()
	if key, kerr := taskStateMACKey(st.Root); kerr == nil {
		st.MAC = computeTaskStateMAC(key, st)
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(p)
	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	_ = tmp.Chmod(0o600)
	_ = tmp.Sync()
	_ = tmp.Close()
	return os.Rename(name, p)
}

func loadTaskState(root, id string) (*taskState, error) {
	p, err := taskStatePath(root, id)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var st taskState
	if err := json.Unmarshal(raw, &st); err != nil {
		backup := fmt.Sprintf("%s.corrupt-%d", p, time.Now().UnixNano())
		_ = os.Rename(p, backup)
		return nil, errors.New("bozuk görev durumu korundu")
	}
	if key, kerr := taskStateMACKey(root); kerr == nil {
		want := computeTaskStateMAC(key, &st)
		if st.MAC == "" || !hmac.Equal([]byte(st.MAC), []byte(want)) {
			backup := fmt.Sprintf("%s.tampered-%d", p, time.Now().UnixNano())
			_ = os.Rename(p, backup)
			return nil, errors.New("görev durumu imzası doğrulanamadı")
		}
	}
	return &st, nil
}

func runPersistentRepair(ctx context.Context, loop *repairLoop, id string, allowUncertainReplay bool) (repairResult, error) {
	if loop == nil {
		return repairResult{}, errors.New("onarım döngüsü boş")
	}
	st, err := loadTaskState(loop.Root, id)
	if err != nil {
		return repairResult{}, err
	}
	if st != nil {
		if st.Root == "" {
			st.Root = loop.Root
		}
		if st.Phase == "done" {
			return st.Result, nil
		}
		if st.Phase == "model_in_flight" && !allowUncertainReplay {
			return st.Result, errUncertainModelCall
		}
		if st.Phase == "applying" && len(st.PendingEdits) > 0 {
			var pending []repairEdit
			for _, pe := range st.PendingEdits {
				if !pe.Applied {
					pending = append(pending, repairEdit{Path: pe.Path, Content: pe.Content})
				}
			}
			if len(pending) > 0 {
				if loop.Approve == nil || !loop.Approve(st.Result.Iterations, pending) {
					st.Result.Status = "rejected"
					st.Phase = "done"
					st.PendingEdits = nil
					_ = saveTaskState(st)
					return st.Result, nil
				}
			}
			h, err := pinRoot(loop.Root)
			if err != nil {
				return st.Result, err
			}
			for i := range st.PendingEdits {
				pe := &st.PendingEdits[i]
				if pe.Applied {
					continue
				}
				// Skip if file already matches desired content (idempotent resume after crash)
				if cur, exists, rerr := readPinned(h, loop.Root, pe.Path, 1<<20); rerr == nil && exists && string(cur) == pe.Content {
					pe.Applied = true
					continue
				}
				if _, err := recordChangeAt(h, loop.Root, pe.Path, []byte(pe.Content)); err != nil {
					h.Close()
					return st.Result, err
				}
				if err := writeModelFileAt(h, loop.Root, pe.Path, []byte(pe.Content)); err != nil {
					h.Close()
					return st.Result, err
				}
				pe.Applied = true
			}
			h.Close()
			st.PendingEdits = nil
			st.Phase = "idle"
			_ = saveTaskState(st)
			loop.resume = &st.Result
		}
	} else {
		st = &taskState{ID: id, Root: loop.Root, Phase: "idle"}
	}

	loop.hooks = &repairHooks{
		beforeModel: func(r *repairResult) error {
			st.Phase = "model_in_flight"
			st.Result = *r
			return saveTaskState(st)
		},
		beforeApply: func(r *repairResult, edits []repairEdit) error {
			st.Phase = "applying"
			st.Result = *r
			st.PendingEdits = make([]pendingEdit, len(edits))
			for i, e := range edits {
				st.PendingEdits[i] = pendingEdit{Path: e.Path, Content: e.Content}
			}
			return saveTaskState(st)
		},
	}
	loop.Checkpoint = func(r *repairResult) error {
		st.Result = *r
		st.Phase = "idle"
		st.PendingEdits = nil
		return saveTaskState(st)
	}

	resPtr, runErr := loop.Run(ctx)
	var res repairResult
	if resPtr != nil {
		res = *resPtr
	}
	st.Result = res
	st.Phase = "done"
	st.PendingEdits = nil
	_ = saveTaskState(st)
	return res, runErr
}
