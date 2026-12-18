// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// checkpointIDPattern rejects path traversal and malformed restore IDs.
var checkpointIDPattern = regexp.MustCompile(`^[0-9TZ]+-[0-9a-f]{12}$`)

func validCheckpointID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return false
	}
	return checkpointIDPattern.MatchString(id)
}

const checkpointDir = ".uspanel-checkpoints"

// EditorTab is one multi-tab editor buffer (offline).
type EditorTab struct {
	Path     string `json:"path"`
	Text     string `json:"text"`
	Dirty    bool   `json:"dirty"`
	Language string `json:"language"`
}

// HunkDiff is a SEARCH/REPLACE hunk with file- and hunk-level accept/reject.
type HunkDiff struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Search   string `json:"search"`
	Replace  string `json:"replace"`
	Accepted bool   `json:"accepted"`
	Rejected bool   `json:"rejected"`
}

// DiffViewMode is Unified or SideBySide.
type DiffViewMode string

const (
	DiffUnified DiffViewMode = "unified"
	DiffSide    DiffViewMode = "side-by-side"
)

// Checkpoint stores file snapshots before an AI apply.
type Checkpoint struct {
	ID        string            `json:"id"`
	Created   time.Time         `json:"created"`
	Files     map[string]string `json:"files"` // rel path -> content
	Note      string            `json:"note,omitempty"`
}

type checkpointStore struct {
	mu   sync.Mutex
	root string
}

func newCheckpointStore(root string) *checkpointStore {
	return &checkpointStore{root: root}
}

func (c *checkpointStore) dir() string {
	return filepath.Join(c.root, checkpointDir)
}

func (c *checkpointStore) Create(note string, files map[string]string) (Checkpoint, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(c.dir(), 0o700); err != nil {
		return Checkpoint{}, err
	}
	id := time.Now().UTC().Format("20060102T150405") + "-" + shortHash(note+time.Now().String())
	cp := Checkpoint{ID: id, Created: time.Now().UTC(), Files: files, Note: note}
	raw, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return Checkpoint{}, err
	}
	path := filepath.Join(c.dir(), id+".json")
	if !insideRoot(c.root, path) {
		return Checkpoint{}, errors.New("checkpoint kök dışı")
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return Checkpoint{}, err
	}
	return cp, nil
}

func (c *checkpointStore) Restore(id string) (Checkpoint, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !validCheckpointID(id) {
		return Checkpoint{}, errors.New("checkpoint kimliği geçersiz veya yol geçişi reddedildi")
	}
	path := filepath.Join(c.dir(), id+".json")
	if !insideRoot(c.root, path) {
		return Checkpoint{}, errors.New("checkpoint kök dışı")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Checkpoint{}, err
	}
	var cp Checkpoint
	if err := json.Unmarshal(raw, &cp); err != nil {
		return Checkpoint{}, err
	}
	for rel, body := range cp.Files {
		abs := filepath.Join(c.root, filepath.FromSlash(rel))
		if !insideRoot(c.root, abs) {
			return Checkpoint{}, errors.New("geri yükleme kök dışı: " + rel)
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return Checkpoint{}, err
		}
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			return Checkpoint{}, err
		}
	}
	return cp, nil
}

func shortHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

// ParseSearchReplaceHunks extracts DOSYA / SEARCH / REPLACE style hunks.
func ParseSearchReplaceHunks(blob string) []HunkDiff {
	var out []HunkDiff
	lines := strings.Split(blob, "\n")
	var path, search, replace string
	phase := ""
	flush := func() {
		if path == "" || (search == "" && replace == "") {
			return
		}
		id := shortHash(path + "\n" + search + "\n" + replace)
		out = append(out, HunkDiff{ID: id, Path: path, Search: strings.TrimRight(search, "\n"), Replace: strings.TrimRight(replace, "\n")})
		path, search, replace, phase = "", "", "", ""
	}
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "DOSYA ") || strings.HasPrefix(strings.ToUpper(trim), "FILE "):
			flush()
			path = strings.TrimSpace(strings.Fields(trim)[len(strings.Fields(trim))-1])
			phase = ""
		case trim == "SEARCH" || trim == "<<<<<<< SEARCH":
			phase = "search"
			search = ""
		case trim == "REPLACE" || trim == ">>>>>>> REPLACE" || trim == "=======":
			if phase == "search" && (trim == "=======" || trim == "REPLACE" || trim == ">>>>>>> REPLACE") {
				phase = "replace"
				replace = ""
				continue
			}
			phase = "replace"
			replace = ""
		default:
			switch phase {
			case "search":
				if search != "" {
					search += "\n"
				}
				search += line
			case "replace":
				if replace != "" {
					replace += "\n"
				}
				replace += line
			}
		}
	}
	flush()
	return out
}

func (h *HunkDiff) Accept() { h.Accepted = true; h.Rejected = false }
func (h *HunkDiff) Reject() { h.Rejected = true; h.Accepted = false }

// ApplyAcceptedHunks applies only accepted hunks via atomic applyProposalBatch.
// SEARCH must match exactly once (0 or >1 → fail closed, no writes).
func ApplyAcceptedHunks(root string, hunks []HunkDiff) (applied int, err error) {
	var files []proposedFile
	for i := range hunks {
		h := &hunks[i]
		if !h.Accepted || h.Rejected {
			continue
		}
		rel := filepath.ToSlash(filepath.Clean(h.Path))
		if !validProposalPath(rel) {
			return 0, errors.New("kök dışı veya geçersiz yol: " + h.Path)
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if !insideRoot(root, abs) {
			return 0, errors.New("kök dışı: " + h.Path)
		}
		raw, err := os.ReadFile(abs)
		if err != nil {
			return 0, err
		}
		body := string(raw)
		n := strings.Count(body, h.Search)
		if n != 1 {
			return 0, errors.New("SEARCH tam 1 kez eşleşmeli (0 veya >1 reddedilir): " + h.Path)
		}
		next := strings.Replace(body, h.Search, h.Replace, 1)
		files = append(files, proposedFile{
			Path:    rel,
			Existed: true,
			Old:     body,
			New:     next,
			OldHash: hashContent(raw),
		})
	}
	if len(files) == 0 {
		return 0, nil
	}
	if _, err := applyProposalBatch(root, files, writeModelFileAt); err != nil {
		return 0, err
	}
	return len(files), nil
}

// LightHighlight returns a trivial offline token list for line display (no CDN).
func LightHighlight(src, lang string) []string {
	lines := strings.Split(src, "\n")
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = line // renderer uses textContent; tokens stay plain
		_ = lang
	}
	return out
}

// FormatDiffView builds unified or side-by-side text (plain, XSS-safe).
func FormatDiffView(before, after string, mode DiffViewMode) string {
	if mode == DiffSide {
		bl := strings.Split(before, "\n")
		al := strings.Split(after, "\n")
		n := len(bl)
		if len(al) > n {
			n = len(al)
		}
		var b strings.Builder
		for i := 0; i < n; i++ {
			left, right := "", ""
			if i < len(bl) {
				left = bl[i]
			}
			if i < len(al) {
				right = al[i]
			}
			b.WriteString(left)
			b.WriteString(" | ")
			b.WriteString(right)
			b.WriteByte('\n')
		}
		return b.String()
	}
	var b strings.Builder
	for _, line := range strings.Split(before, "\n") {
		b.WriteString("- ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	for _, line := range strings.Split(after, "\n") {
		b.WriteString("+ ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}
