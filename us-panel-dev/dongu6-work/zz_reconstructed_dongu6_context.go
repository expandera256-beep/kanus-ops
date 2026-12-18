// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)

package main

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// ContextRef is an @-mention resolved against the workspace.
type ContextRef struct {
	Kind string `json:"kind"` // file|folder|symbol|git|terminal|errors|docs
	Name string `json:"name"`
	Path string `json:"path,omitempty"`
}

// SlashCommand is a composer slash action.
type SlashCommand struct {
	Name string `json:"name"`
	Hint string `json:"hint"`
}

var knownSlashCommands = []SlashCommand{
	{Name: "/plan", Hint: "Plan moduna geç ve yapılandırılmış plan üret"},
	{Name: "/fix", Hint: "Dosyaları düzelt / onar"},
	{Name: "/test", Hint: "Testleri çalıştır"},
	{Name: "/review", Hint: "Değişiklikleri incele"},
	{Name: "/explain", Hint: "Ask: açıkla (yazma yok)"},
	{Name: "/refactor", Hint: "Yeniden düzenle"},
	{Name: "/commit", Hint: "Güvenli commit mesajı öner"},
}

func listSlashCommands(prefix string) []SlashCommand {
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	if prefix == "" {
		prefix = "/"
	}
	var out []SlashCommand
	for _, c := range knownSlashCommands {
		if strings.HasPrefix(c.Name, prefix) {
			out = append(out, c)
		}
	}
	return out
}

// ParseAtMentions extracts @file @folder @symbol @git @terminal @errors @docs tokens.
func ParseAtMentions(text string) []ContextRef {
	var out []ContextRef
	seen := map[string]bool{}
	for _, tok := range strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == ';'
	}) {
		if !strings.HasPrefix(tok, "@") || len(tok) < 2 {
			continue
		}
		body := strings.Trim(tok[1:], ".,:)")
		kind, name := "file", body
		if i := strings.IndexByte(body, ':'); i > 0 {
			kind = strings.ToLower(body[:i])
			name = body[i+1:]
		} else if i := strings.IndexByte(body, '/'); i > 0 {
			kind = strings.ToLower(body[:i])
			name = body[i+1:]
		} else {
			switch strings.ToLower(body) {
			case "git", "terminal", "errors", "docs":
				kind, name = strings.ToLower(body), ""
			case "file", "folder", "symbol":
				kind, name = strings.ToLower(body), ""
			}
		}
		switch kind {
		case "file", "folder", "symbol", "git", "terminal", "errors", "docs":
		default:
			kind = "file"
			name = body
		}
		key := kind + ":" + name
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ContextRef{Kind: kind, Name: name})
	}
	return out
}

// AutocompleteAtSuggests bounded offline suggestions for an @ query prefix.
func AutocompleteAt(root, prefix string, intel ProjectIntelMap) []ContextRef {
	prefix = strings.TrimPrefix(strings.TrimSpace(prefix), "@")
	low := strings.ToLower(prefix)
	kind := "file"
	q := low
	for _, k := range []string{"file", "folder", "symbol", "git", "terminal", "errors", "docs"} {
		if strings.HasPrefix(low, k) {
			kind = k
			rest := strings.TrimPrefix(low, k)
			rest = strings.TrimPrefix(rest, ":")
			rest = strings.TrimPrefix(rest, "/")
			q = rest
			break
		}
	}
	var out []ContextRef
	switch kind {
	case "git", "terminal", "errors", "docs":
		out = append(out, ContextRef{Kind: kind, Name: kind})
	case "folder":
		seen := map[string]bool{}
		for _, f := range intel.Files {
			dir := filepath.ToSlash(filepath.Dir(f.Path))
			if dir == "." || seen[dir] {
				continue
			}
			if q == "" || strings.Contains(strings.ToLower(dir), q) {
				seen[dir] = true
				out = append(out, ContextRef{Kind: "folder", Name: dir, Path: dir})
			}
		}
	case "symbol":
		for _, f := range intel.Files {
			for _, sym := range f.Symbols {
				if q == "" || strings.Contains(strings.ToLower(sym.Name), q) {
					out = append(out, ContextRef{Kind: "symbol", Name: sym.Name, Path: f.Path})
					if len(out) >= 40 {
						return out
					}
				}
			}
		}
	default: // file
		for _, f := range intel.Files {
			if q == "" || strings.Contains(strings.ToLower(f.Path), q) {
				out = append(out, ContextRef{Kind: "file", Name: f.Path, Path: f.Path})
				if len(out) >= 40 {
					break
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > 40 {
		out = out[:40]
	}
	_ = root
	return out
}

// InlineEditRequest is a Ctrl+K style scoped edit.
type InlineEditRequest struct {
	Path    string `json:"path"`
	Start   int    `json:"start"` // 1-based line
	End     int    `json:"end"`
	Instruction string `json:"instruction"`
}

// InlineEditDiff is accept/reject-able replacement text for a line range.
type InlineEditDiff struct {
	Path     string `json:"path"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Before   string `json:"before"`
	After    string `json:"after"`
	Accepted bool   `json:"accepted"`
	Rejected bool   `json:"rejected"`
}

// ErrInlineEditNeedsModel is returned when Ctrl+K has no model-provided after text.
// Fake "// ctrl-k:" stub diffs are intentionally not produced.
var ErrInlineEditNeedsModel = errors.New("Ctrl+K: model bağlı değil; sahte diff üretilmez")

// BuildInlineEditDiff extracts the selected line range. Without modelAfter it
// returns ErrInlineEditNeedsModel (no stub diff).
func BuildInlineEditDiff(src string, req InlineEditRequest) (InlineEditDiff, error) {
	return BuildInlineEditDiffFromModel(src, req, "")
}

// BuildInlineEditDiffFromModel builds an accept/rejectable Ctrl+K diff from a
// model-provided replacement. Empty modelAfter → explicit error (no stub).
func BuildInlineEditDiffFromModel(src string, req InlineEditRequest, modelAfter string) (InlineEditDiff, error) {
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
	after := strings.TrimRight(modelAfter, "\n")
	if strings.TrimSpace(after) == "" {
		return InlineEditDiff{Path: req.Path, Start: req.Start, End: req.End, Before: before}, ErrInlineEditNeedsModel
	}
	return InlineEditDiff{
		Path:   req.Path,
		Start:  req.Start,
		End:    req.End,
		Before: before,
		After:  after,
	}, nil
}

func (d *InlineEditDiff) Accept() {
	d.Accepted = true
	d.Rejected = false
}

func (d *InlineEditDiff) Reject() {
	d.Rejected = true
	d.Accepted = false
}

// ApplySlashCommand maps a slash command to a StudioMode and optional task rewrite.
func ApplySlashCommand(raw string) (mode StudioMode, task string, ok bool) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "/") {
		return "", raw, false
	}
	parts := strings.SplitN(raw, " ", 2)
	cmd := strings.ToLower(parts[0])
	rest := ""
	if len(parts) == 2 {
		rest = strings.TrimSpace(parts[1])
	}
	switch cmd {
	case "/plan":
		return ModePlan, rest, true
	case "/explain":
		return ModeAsk, rest, true
	case "/fix", "/refactor":
		return ModeAgent, rest, true
	case "/test", "/review":
		return ModeDebug, rest, true
	case "/commit":
		return ModeAsk, rest, true
	default:
		return "", raw, false
	}
}
