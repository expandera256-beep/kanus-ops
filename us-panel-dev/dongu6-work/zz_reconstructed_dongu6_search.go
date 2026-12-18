// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)

package main

import (
	"bufio"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"
)

const (
	searchMaxHits      = 50
	searchMaxFileBytes = 8 << 20
	creditHardCap      = 100000
)

// PanelRules loads .uspanelrules (+ .cursorrules compat) and .uspanelignore.
type PanelRules struct {
	Rules   []string `json:"rules"`
	Ignore  []string `json:"ignore"`
	Memory  string   `json:"memory,omitempty"`
	Sources []string `json:"sources"`
}

func LoadPanelRules(root string) (PanelRules, error) {
	out := PanelRules{}
	for _, name := range []string{".uspanelrules", ".cursorrules"} {
		p := filepath.Join(root, name)
		if !insideRoot(root, p) {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if int64(len(raw)) > searchMaxFileBytes {
			continue
		}
		out.Sources = append(out.Sources, name)
		sc := bufio.NewScanner(strings.NewReader(string(raw)))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			out.Rules = append(out.Rules, line)
		}
	}
	ign := filepath.Join(root, ".uspanelignore")
	if insideRoot(root, ign) {
		if raw, err := os.ReadFile(ign); err == nil && int64(len(raw)) <= searchMaxFileBytes {
			out.Sources = append(out.Sources, ".uspanelignore")
			sc := bufio.NewScanner(strings.NewReader(string(raw)))
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				out.Ignore = append(out.Ignore, line)
			}
		}
	}
	mem := filepath.Join(root, ".uspanel", "architecture.md")
	if insideRoot(root, mem) {
		if raw, err := os.ReadFile(mem); err == nil && int64(len(raw)) <= 256<<10 {
			out.Memory = string(raw)
			out.Sources = append(out.Sources, ".uspanel/architecture.md")
		}
	}
	return out, nil
}

func ignoredByRules(rel string, ignore []string) bool {
	low := filepath.ToSlash(strings.ToLower(rel))
	base := strings.ToLower(filepath.Base(rel))
	for _, pat := range ignore {
		p := strings.ToLower(strings.TrimSpace(pat))
		if p == "" {
			continue
		}
		if strings.Contains(low, p) || base == p || strings.HasSuffix(low, "/"+p) {
			return true
		}
	}
	return false
}

// SearchHit is one BM25/hybrid search result.
type SearchHit struct {
	Path     string  `json:"path"`
	Language string  `json:"language"`
	Score    float64 `json:"score"`
	Snippet  string  `json:"snippet,omitempty"`
	Symbol   string  `json:"symbol,omitempty"`
	Line     int     `json:"line,omitempty"`
}

// IncrementalIndex is a process-local multi-lang symbol/content index.
type IncrementalIndex struct {
	mu    sync.RWMutex
	root  string
	intel ProjectIntelMap
	docs  map[string][]string // path -> tokens
	df    map[string]int
	nDocs int
}

func NewIncrementalIndex(root string) *IncrementalIndex {
	return &IncrementalIndex{root: root, docs: map[string][]string{}, df: map[string]int{}}
}

func tokenizeSearch(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
	}) {
		if len([]rune(w)) >= 2 {
			out = append(out, w)
		}
	}
	return out
}

func (idx *IncrementalIndex) Rebuild(queryHint string) error {
	intel, err := BuildProjectIntelMap(idx.root, queryHint)
	if err != nil {
		return err
	}
	rules, _ := LoadPanelRules(idx.root)
	docs := map[string][]string{}
	df := map[string]int{}
	for _, f := range intel.Files {
		if ignoredByRules(f.Path, rules.Ignore) || codeIntelSecretName(f.Path) {
			continue
		}
		var bag []string
		bag = append(bag, tokenizeSearch(f.Path)...)
		for _, sym := range f.Symbols {
			bag = append(bag, tokenizeSearch(sym.Name)...)
			bag = append(bag, tokenizeSearch(sym.Signature)...)
		}
		seen := map[string]bool{}
		var uniq []string
		for _, t := range bag {
			if !seen[t] {
				seen[t] = true
				uniq = append(uniq, t)
				df[t]++
			}
		}
		docs[f.Path] = uniq
	}
	idx.mu.Lock()
	idx.intel = intel
	idx.docs = docs
	idx.df = df
	idx.nDocs = len(docs)
	idx.mu.Unlock()
	return nil
}

func (idx *IncrementalIndex) BM25Search(query string, limit int) []SearchHit {
	if limit <= 0 || limit > searchMaxHits {
		limit = searchMaxHits
	}
	q := tokenizeSearch(query)
	if len(q) == 0 {
		return nil
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	type scored struct {
		path  string
		score float64
		sym   string
		line  int
		lang  string
	}
	var ranked []scored
	k1, b := 1.2, 0.75
	avgLen := 10.0
	if idx.nDocs > 0 {
		total := 0
		for _, toks := range idx.docs {
			total += len(toks)
		}
		avgLen = float64(total) / float64(idx.nDocs)
	}
	fileMeta := map[string]FileSymbolMap{}
	for _, f := range idx.intel.Files {
		fileMeta[f.Path] = f
	}
	for path, toks := range idx.docs {
		tf := map[string]int{}
		for _, t := range toks {
			tf[t]++
		}
		var score float64
		dl := float64(len(toks))
		for _, term := range q {
			f := float64(tf[term])
			if f == 0 {
				continue
			}
			n := float64(idx.df[term])
			idf := math.Log(1 + (float64(idx.nDocs)-n+0.5)/(n+0.5))
			score += idf * (f * (k1 + 1)) / (f + k1*(1-b+b*dl/avgLen))
		}
		if score <= 0 {
			continue
		}
		meta := fileMeta[path]
		symName := ""
		line := 0
		for _, sym := range meta.Symbols {
			for _, term := range q {
				if strings.EqualFold(sym.Name, term) {
					symName = sym.Name
					line = sym.Line
					score += 2
				}
			}
		}
		ranked = append(ranked, scored{path: path, score: score, sym: symName, line: line, lang: meta.Language})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].path < ranked[j].path
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	out := make([]SearchHit, 0, len(ranked))
	for _, r := range ranked {
		out = append(out, SearchHit{
			Path: r.path, Language: r.lang, Score: r.score, Symbol: r.sym, Line: r.line,
			Snippet: r.sym,
		})
	}
	return out
}

// FindRefs returns simple name references across the index (offline).
func (idx *IncrementalIndex) FindRefs(symbol string) []SearchHit {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return nil
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var out []SearchHit
	for _, f := range idx.intel.Files {
		for _, sym := range f.Symbols {
			if sym.Name == symbol || strings.Contains(sym.Signature, symbol) {
				out = append(out, SearchHit{Path: f.Path, Language: f.Language, Symbol: sym.Name, Line: sym.Line, Score: 1})
			}
		}
	}
	return out
}

func (g *guiServer) searchAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "yöntem yok", http.StatusMethodNotAllowed)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		http.Error(w, "q gerekli", http.StatusBadRequest)
		return
	}
	unlock := g.s.hold()
	root := g.s.root
	unlock()
	if strings.TrimSpace(root) == "" {
		http.Error(w, "kök yok", http.StatusConflict)
		return
	}
	idx := NewIncrementalIndex(root)
	if err := idx.Rebuild(q); err != nil {
		http.Error(w, "indeks", http.StatusInternalServerError)
		return
	}
	hits := idx.BM25Search(q, searchMaxHits)
	writeJSON(w, map[string]any{"query": q, "hits": hits, "count": len(hits)})
}

func (g *guiServer) rulesAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "yöntem yok", http.StatusMethodNotAllowed)
		return
	}
	unlock := g.s.hold()
	root := g.s.root
	unlock()
	rules, err := LoadPanelRules(root)
	if err != nil {
		http.Error(w, "rules", http.StatusInternalServerError)
		return
	}
	writeJSON(w, rules)
}

// CapCredits enforces the commercial 100000 remaining-credit ceiling.
func CapCredits(n int) int {
	if n < 0 {
		return 0
	}
	if n > creditHardCap {
		return creditHardCap
	}
	return n
}

// EncodeSearchDebug is a tiny helper for tests (no secrets).
func EncodeSearchDebug(hits []SearchHit) string {
	b, _ := json.Marshal(hits)
	return string(b)
}
