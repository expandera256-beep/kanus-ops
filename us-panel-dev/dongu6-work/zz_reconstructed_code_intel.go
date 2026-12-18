// RECONSTRUCTED — NOT ORIGINAL (Döngü 5 geliştirme, 2026-12-18)

package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	codeIntelMaxFiles     = 500
	codeIntelMaxFileBytes = 8 << 20 // 8 MiB hard bound
	codeIntelScanCapBytes = 1 << 20 // 1 MiB per-file AST/symbol parse bound
	codeIntelMaxSymbols   = 200
)

// CodeSymbol describes a single symbol extracted from source code.
type CodeSymbol struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Signature string `json:"signature,omitempty"`
	Line      int    `json:"line"`
}

// FileSymbolMap describes one source file and its extracted symbols.
type FileSymbolMap struct {
	Path     string       `json:"path"`
	Language string       `json:"language"`
	Bytes    int64        `json:"bytes"`
	Symbols  []CodeSymbol `json:"symbols"`
}

// ProjectIntelMap is the bounded AST/symbol index for a workspace root.
type ProjectIntelMap struct {
	Root        string          `json:"root"`
	FileCount   int             `json:"fileCount"`
	SymbolCount int             `json:"symbolCount"`
	Truncated   bool            `json:"truncated"`
	Files       []FileSymbolMap `json:"files"`
	ElapsedMs   int64           `json:"elapsedMs"`
}

func codeIntelSkippedDir(name string) bool {
	if skipTreeDir(name) {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(name))
	switch low {
	case ".git", ".hg", ".svn", "node_modules", "vendor", "dist", "build", "out", "target",
		"__pycache__", ".venv", "venv", ".idea", ".vscode", ".next", ".cache",
		changeHistoryDir, proposalDir, taskDir, transactionDir:
		return true
	}
	return strings.HasPrefix(low, ".")
}

func codeIntelSecretName(rel string) bool {
	low := strings.ToLower(rel)
	base := strings.ToLower(filepath.Base(rel))
	if strings.HasPrefix(base, ".env") {
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".jks", ".kdbx"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	for _, kw := range []string{"secret", "credential", "gizli", "id_rsa", "id_ed25519", ".aws"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func detectCodeLanguage(rel string) string {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".go":
		return "go"
	case ".js", ".mjs", ".cjs", ".jsx":
		return "js"
	case ".ts", ".mts", ".cts", ".tsx":
		return "ts"
	case ".py", ".pyw":
		return "python"
	case ".html", ".htm":
		return "html"
	case ".css":
		return "css"
	case ".json":
		return "json"
	case ".md":
		return "markdown"
	case ".yaml", ".yml":
		return "yaml"
	default:
		return "other"
	}
}

func looksBinary(b []byte) bool {
	n := len(b)
	if n > 8192 {
		n = 8192
	}
	return bytes.IndexByte(b[:n], 0) >= 0
}

func astExprString(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return "*" + astExprString(e.X)
	case *ast.SelectorExpr:
		return astExprString(e.X) + "." + e.Sel.Name
	case *ast.IndexExpr:
		return astExprString(e.X) + "[...]"
	case *ast.IndexListExpr:
		return astExprString(e.X) + "[...]"
	case *ast.ArrayType:
		return "[]" + astExprString(e.Elt)
	case *ast.MapType:
		return "map[" + astExprString(e.Key) + "]" + astExprString(e.Value)
	default:
		return ""
	}
}

// extractGoSymbols uses go/parser + go/ast for exact Go symbol extraction.
func extractGoSymbols(path string, src []byte) []CodeSymbol {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, 0)
	if err != nil || file == nil {
		return nil
	}
	var out []CodeSymbol
	add := func(sym CodeSymbol) {
		if len(out) < codeIntelMaxSymbols {
			out = append(out, sym)
		}
	}
	if file.Name != nil {
		add(CodeSymbol{
			Kind: "package",
			Name: file.Name.Name,
			Line: fset.Position(file.Name.Pos()).Line,
		})
	}
	for _, imp := range file.Imports {
		if imp.Path == nil {
			continue
		}
		name := strings.Trim(imp.Path.Value, `"`)
		add(CodeSymbol{
			Kind: "import",
			Name: name,
			Line: fset.Position(imp.Pos()).Line,
		})
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name == nil {
					continue
				}
				kind := "type"
				switch ts.Type.(type) {
				case *ast.StructType:
					kind = "struct"
				case *ast.InterfaceType:
					kind = "interface"
				}
				add(CodeSymbol{
					Kind: kind,
					Name: ts.Name.Name,
					Line: fset.Position(ts.Pos()).Line,
				})
			}
		case *ast.FuncDecl:
			if d.Name == nil {
				continue
			}
			line := fset.Position(d.Pos()).Line
			if d.Recv != nil && len(d.Recv.List) > 0 {
				recv := astExprString(d.Recv.List[0].Type)
				sig := fmt.Sprintf("(%s).%s", recv, d.Name.Name)
				add(CodeSymbol{
					Kind:      "method",
					Name:      d.Name.Name,
					Signature: sig,
					Line:      line,
				})
			} else {
				add(CodeSymbol{
					Kind:      "func",
					Name:      d.Name.Name,
					Signature: "func " + d.Name.Name,
					Line:      line,
				})
			}
		}
	}
	return out
}

func leadingIdent(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	for i, r := range s {
		if i == 0 {
			if !(unicode.IsLetter(r) || r == '_' || r == '$') {
				return ""
			}
		} else {
			if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$') {
				break
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

// extractJSSymbols performs a linear, ReDoS-free line scan for JS/TS symbols.
func extractJSSymbols(src []byte) []CodeSymbol {
	lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	var out []CodeSymbol
	add := func(sym CodeSymbol) {
		if len(out) < codeIntelMaxSymbols && sym.Name != "" {
			out = append(out, sym)
		}
	}
	for i, raw := range lines {
		lineNo := i + 1
		trim := strings.TrimSpace(raw)
		if trim == "" || strings.HasPrefix(trim, "//") || strings.HasPrefix(trim, "*") || strings.HasPrefix(trim, "/*") {
			continue
		}
		if strings.HasPrefix(trim, "import ") {
			if idx := strings.LastIndex(trim, " from "); idx > 0 {
				mod := strings.Trim(strings.TrimSpace(trim[idx+6:]), `'"; `)
				add(CodeSymbol{Kind: "import", Name: mod, Line: lineNo})
			}
			continue
		}
		exported := false
		rest := trim
		if strings.HasPrefix(rest, "export default ") {
			exported = true
			rest = strings.TrimSpace(strings.TrimPrefix(rest, "export default "))
		} else if strings.HasPrefix(rest, "export ") {
			exported = true
			rest = strings.TrimSpace(strings.TrimPrefix(rest, "export "))
		}
		if strings.HasPrefix(rest, "async function ") {
			name := leadingIdent(strings.TrimPrefix(rest, "async function "))
			kind := "func"
			if exported {
				kind = "export"
			}
			add(CodeSymbol{Kind: kind, Name: name, Signature: "async function " + name, Line: lineNo})
			continue
		}
		if strings.HasPrefix(rest, "function ") {
			name := leadingIdent(strings.TrimPrefix(rest, "function "))
			kind := "func"
			if exported {
				kind = "export"
			}
			add(CodeSymbol{Kind: kind, Name: name, Signature: "function " + name, Line: lineNo})
			continue
		}
		if strings.HasPrefix(rest, "class ") {
			name := leadingIdent(strings.TrimPrefix(rest, "class "))
			add(CodeSymbol{Kind: "class", Name: name, Line: lineNo})
			continue
		}
		if strings.HasPrefix(rest, "interface ") {
			name := leadingIdent(strings.TrimPrefix(rest, "interface "))
			add(CodeSymbol{Kind: "interface", Name: name, Line: lineNo})
			continue
		}
		if strings.HasPrefix(rest, "type ") {
			name := leadingIdent(strings.TrimPrefix(rest, "type "))
			add(CodeSymbol{Kind: "type", Name: name, Line: lineNo})
			continue
		}
		if exported {
			for _, kw := range []string{"const ", "let ", "var "} {
				if strings.HasPrefix(rest, kw) {
					name := leadingIdent(strings.TrimPrefix(rest, kw))
					if name != "" {
						add(CodeSymbol{Kind: "export", Name: name, Line: lineNo})
					}
					break
				}
			}
		}
	}
	return out
}

// extractPythonSymbols performs a linear, ReDoS-free line scan for Python symbols.
func extractPythonSymbols(src []byte) []CodeSymbol {
	lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	var out []CodeSymbol
	add := func(sym CodeSymbol) {
		if len(out) < codeIntelMaxSymbols && sym.Name != "" {
			out = append(out, sym)
		}
	}
	for i, raw := range lines {
		lineNo := i + 1
		trim := strings.TrimSpace(raw)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if strings.HasPrefix(trim, "class ") {
			name := leadingIdent(strings.TrimPrefix(trim, "class "))
			add(CodeSymbol{Kind: "class", Name: name, Line: lineNo})
			continue
		}
		if strings.HasPrefix(trim, "async def ") {
			name := leadingIdent(strings.TrimPrefix(trim, "async def "))
			add(CodeSymbol{Kind: "async_def", Name: name, Signature: "async def " + name, Line: lineNo})
			continue
		}
		if strings.HasPrefix(trim, "def ") {
			name := leadingIdent(strings.TrimPrefix(trim, "def "))
			add(CodeSymbol{Kind: "def", Name: name, Signature: "def " + name, Line: lineNo})
			continue
		}
		if strings.HasPrefix(trim, "import ") {
			mod := strings.Fields(strings.TrimPrefix(trim, "import "))
			if len(mod) > 0 {
				add(CodeSymbol{Kind: "import", Name: strings.TrimRight(mod[0], ","), Line: lineNo})
			}
			continue
		}
		if strings.HasPrefix(trim, "from ") && strings.Contains(trim, " import ") {
			parts := strings.SplitN(strings.TrimPrefix(trim, "from "), " import ", 2)
			mod := strings.TrimSpace(parts[0])
			if mod != "" {
				add(CodeSymbol{Kind: "import", Name: mod, Line: lineNo})
			}
		}
	}
	return out
}

func extractSymbolsForFile(rel, lang string, src []byte) []CodeSymbol {
	switch lang {
	case "go":
		return extractGoSymbols(rel, src)
	case "js", "ts":
		return extractJSSymbols(src)
	case "python":
		return extractPythonSymbols(src)
	default:
		return nil
	}
}

// BuildProjectIntelMap safely scans root via a pinned handle, refusing
// refusedFolder, symlinks, out-of-root paths, secret files, oversized (>8 MiB)
// and binary files. Optional query filters matching files/symbols.
func BuildProjectIntelMap(root string, query string) (ProjectIntelMap, error) {
	started := time.Now()
	root = strings.TrimSpace(root)
	if root == "" || refusedFolder(root) {
		return ProjectIntelMap{}, errors.New("çalışma klasörü reddedildi")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return ProjectIntelMap{}, err
	}
	if refusedFolder(absRoot) {
		return ProjectIntelMap{}, errors.New("çalışma klasörü reddedildi")
	}
	info, err := os.Lstat(absRoot)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ProjectIntelMap{}, errors.New("geçersiz çalışma klasörü")
	}
	h, err := pinRoot(absRoot)
	if err != nil {
		return ProjectIntelMap{}, err
	}
	defer h.Close()

	q := strings.ToLower(strings.TrimSpace(query))
	out := ProjectIntelMap{
		Root:  absRoot,
		Files: []FileSymbolMap{},
	}

	var relPaths []string
	var walk func(relDir string, curDepth int)
	walk = func(relDir string, curDepth int) {
		if curDepth > workspaceDepth || len(relPaths) >= codeIntelMaxFiles {
			if len(relPaths) >= codeIntelMaxFiles {
				out.Truncated = true
			}
			return
		}
		dirFull := absRoot
		if relDir != "" {
			dirFull = filepath.Join(absRoot, filepath.FromSlash(relDir))
		}
		if !insideRoot(absRoot, dirFull) {
			return
		}
		di, derr := os.Lstat(dirFull)
		if derr != nil || !di.IsDir() || di.Mode()&os.ModeSymlink != 0 {
			return
		}
		entries, rerr := os.ReadDir(dirFull)
		if rerr != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			if len(relPaths) >= codeIntelMaxFiles {
				out.Truncated = true
				return
			}
			name := e.Name()
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			childRel := name
			if relDir != "" {
				childRel = relDir + "/" + name
			}
			childFull := filepath.Join(absRoot, filepath.FromSlash(childRel))
			if !insideRoot(absRoot, childFull) {
				continue
			}
			if e.IsDir() {
				if codeIntelSkippedDir(name) {
					continue
				}
				walk(childRel, curDepth+1)
				continue
			}
			if codeIntelSkippedDir(name) || codeIntelSecretName(childRel) {
				continue
			}
			relPaths = append(relPaths, childRel)
		}
	}
	walk("", 0)

	for _, rel := range relPaths {
		f, oerr := openBeneathAt(h, absRoot, rel)
		if oerr != nil {
			continue
		}
		st, serr := f.Stat()
		if serr != nil || !st.Mode().IsRegular() || st.Size() > codeIntelMaxFileBytes {
			_ = f.Close()
			continue
		}
		readCap := int64(codeIntelScanCapBytes)
		if st.Size() < readCap {
			readCap = st.Size()
		}
		raw, rerr := io.ReadAll(io.LimitReader(f, readCap))
		_ = f.Close()
		if rerr != nil || looksBinary(raw) {
			continue
		}
		lang := detectCodeLanguage(rel)
		syms := extractSymbolsForFile(rel, lang, raw)
		if q != "" {
			pathMatch := strings.Contains(strings.ToLower(rel), q) || strings.Contains(lang, q)
			if !pathMatch {
				var matched []CodeSymbol
				for _, sym := range syms {
					if strings.Contains(strings.ToLower(sym.Name), q) ||
						strings.Contains(strings.ToLower(sym.Kind), q) ||
						strings.Contains(strings.ToLower(sym.Signature), q) {
						matched = append(matched, sym)
					}
				}
				if len(matched) == 0 {
					continue
				}
				syms = matched
			}
		}
		out.Files = append(out.Files, FileSymbolMap{
			Path:     rel,
			Language: lang,
			Bytes:    st.Size(),
			Symbols:  syms,
		})
		out.FileCount++
		out.SymbolCount += len(syms)
	}
	out.ElapsedMs = time.Since(started).Milliseconds()
	return out, nil
}

func estimateTokens(s string) int {
	if len(s) == 0 {
		return 0
	}
	return (len(s) + 3) / 4
}

func tokenizeTaskWords(task string) []string {
	stop := map[string]bool{
		"projeyi": true, "proje": true, "tamamla": true, "onar": true, "düzelt": true,
		"degistir": true, "dosya": true, "için": true, "with": true, "the": true, "and": true,
		"for": true, "from": true, "this": true, "that": true, "bir": true, "ve": true,
	}
	seen := map[string]bool{}
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(task), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
	}) {
		if len([]rune(w)) >= 2 && !stop[w] && !seen[w] {
			seen[w] = true
			words = append(words, w)
		}
	}
	sort.Strings(words)
	return words
}

// PackRelevantContext deterministically selects the most relevant files and
// symbols for task and packs them within maxTokens (strict UTF-8 safe bound).
// Returns (packedContext, selectedPaths, usedTokens, error).
func PackRelevantContext(root, task string, maxTokens int) (string, []string, int, error) {
	if maxTokens <= 0 {
		return "", nil, 0, nil
	}
	intel, err := BuildProjectIntelMap(root, "")
	if err != nil {
		return "", nil, 0, err
	}
	words := tokenizeTaskWords(task)
	type scoredFile struct {
		file  FileSymbolMap
		score int
	}
	ranked := make([]scoredFile, 0, len(intel.Files))
	for _, f := range intel.Files {
		score := 0
		lowPath := strings.ToLower(f.Path)
		for _, w := range words {
			if strings.Contains(lowPath, w) {
				score += 12
			}
			for _, sym := range f.Symbols {
				if strings.EqualFold(sym.Name, w) {
					score += 20
				} else if strings.Contains(strings.ToLower(sym.Name), w) {
					score += 8
				}
			}
		}
		switch strings.ToLower(filepath.Base(f.Path)) {
		case "go.mod", "package.json", "pyproject.toml", "main.go", "main.py", "readme.md":
			score += 3
		}
		ranked = append(ranked, scoredFile{file: f, score: score})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].file.Path < ranked[j].file.Path
	})

	maxBytes := maxTokens * 4
	var b strings.Builder
	var selected []string

	header := fmt.Sprintf("# Proje Bağlamı (%d dosya, %d sembol)\n", intel.FileCount, intel.SymbolCount)
	if len(header) <= maxBytes {
		b.WriteString(header)
	}

	for _, item := range ranked {
		var entry strings.Builder
		entry.WriteString(fmt.Sprintf("## %s [%s, %d B]\n", item.file.Path, item.file.Language, item.file.Bytes))
		for _, sym := range item.file.Symbols {
			label := sym.Name
			if sym.Signature != "" {
				label = sym.Signature
			}
			entry.WriteString(fmt.Sprintf("  L%d %s %s\n", sym.Line, sym.Kind, redactLine(label)))
		}
		chunk := entry.String()
		if b.Len()+len(chunk) > maxBytes {
			rem := maxBytes - b.Len()
			if rem > 32 && len(selected) == 0 {
				clipped, _ := clipUTF8(chunk, rem)
				b.WriteString(clipped)
				selected = append(selected, item.file.Path)
			}
			break
		}
		b.WriteString(chunk)
		selected = append(selected, item.file.Path)
	}

	packed := b.String()
	if len(packed) > maxBytes {
		packed, _ = clipUTF8(packed, maxBytes)
	}
	return packed, selected, estimateTokens(packed), nil
}
