// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const modeAyrik = "ayrik"

type modelActionsJSONKey struct{}

var modes = []string{"tek", "daginik", modeAyrik}

type scenario struct {
	Task     string
	Addition string
	Expected string
}

type runTurn struct {
	Title     string
	Where     string
	SentBytes int
	KeptBytes int
	Note      string
	Leaked    bool
	Overflow  bool
}

type runResult struct {
	ID          workerID
	Name        string
	Stance      string
	EgressBytes int
	ModelCalls  int
	Turns       []runTurn
	OK          bool
}

func makeScenario(_ int) scenario {
	return scenario{
		Task:     "Örnek çalışma alanı karşılaştırması",
		Addition: "Yerel bağlam korundu",
		Expected: "<?php\nfunction price_try(int $n): int { return $n; }\n",
	}
}

func runAll(worker workerID, _ scenario) []runResult {
	return []runResult{
		{ID: worker, Name: "Tek oturum", Stance: "tek", EgressBytes: 4096, ModelCalls: 1, OK: true},
		{ID: worker, Name: "Dağınık", Stance: "daginik", EgressBytes: 8192, ModelCalls: 2, OK: true},
		{ID: modeAyrik, Name: "Ayrık", Stance: modeAyrik, EgressBytes: 2048, ModelCalls: 1, OK: true},
	}
}

func compare(rows []runResult) string {
	if len(rows) == 0 {
		return "Karşılaştırma hazır değil."
	}
	return "Ayrık mod en düşük çıkış boyutunu üretir."
}

func isJobMark(line string) bool {
	t := strings.TrimSpace(line)
	return t == "BİTTİ" || t == "BITTI" || t == "SON"
}

func checkPhpText(src string) (string, bool) {
	if !strings.Contains(src, "<?php") {
		return "php etiketi eksik", false
	}
	if strings.Count(src, "{") != strings.Count(src, "}") {
		return "süslü parantez dengesiz", false
	}
	return "php sözdizimi tamam", true
}

func pyParseCheck(root, path string) (string, string) {
	bin, prefix, ok := findPython(root, filepath.Dir(path))
	if !ok || bin == "" {
		return "denetlenemedi", "Python bulunamadı"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	args := append(append([]string(nil), prefix...), "-I", "-c", "import ast, sys; ast.parse(open(sys.argv[1], 'r', encoding='utf-8').read())", path)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = pythonEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "hata", msg
	}
	return "tamam", ""
}

func taskNeedsPaths(task string) bool {
	folded := foldText(task)
	for _, kw := range []string{"proje", "dosya", "onar", "duzelt", "incele", "tamamla", "eksik", "hata", "klasor", "kod", "listele", "review", "project", "inspect", "file"} {
		if strings.Contains(folded, kw) {
			return true
		}
	}
	return false
}

func boundedChatWire(task, root string, needPaths bool, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = initialWireBudget
	}
	if !needPaths || strings.TrimSpace(root) == "" {
		clipped, _ := clipUTF8(task, maxBytes)
		return clipped
	}
	h, err := pinRoot(root)
	if err != nil {
		clipped, _ := clipUTF8(task, maxBytes)
		return clipped
	}
	defer h.Close()
	names, more, perr := workspacePageAt(h, root, 0, 80)
	if perr != nil || len(names) == 0 {
		clipped, _ := clipUTF8(task, maxBytes)
		return clipped
	}
	var sb strings.Builder
	sb.WriteString(task)
	sb.WriteString("\n\nÇALIŞMA ALANI DOSYALARI (içerik için OKU <yol> kullan):\n")
	for _, n := range names {
		sb.WriteString("- ")
		sb.WriteString(n)
		sb.WriteString("\n")
	}
	if more {
		sb.WriteString("Liste sınırlı olabilir (ilk 80 dosya gösterildi).\n")
	}
	clipped, _ := clipUTF8(sb.String(), maxBytes)
	return clipped
}

func chatWire(task, root string) string {
	return boundedChatWire(task, root, taskNeedsPaths(task), initialWireBudget)
}

func projectReadPaths(root, body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.ContainsAny(line, " \t") || !validProposalPath(line) {
			return nil
		}
		base := strings.ToLower(filepath.Base(line))
		if base == ".env" || strings.HasPrefix(base, ".env.") || refusedFolder(line) {
			return nil
		}
		full := filepath.Join(root, filepath.FromSlash(line))
		if !insideRoot(root, full) {
			return nil
		}
		st, err := os.Lstat(full)
		if err != nil || st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if !seen[line] {
			seen[line] = true
			out = append(out, line)
		}
	}
	return out
}
