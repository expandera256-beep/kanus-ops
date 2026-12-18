// RECONSTRUCTED — NOT ORIGINAL (Panel-ext CLI plugin, 2026-12-19)
package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// CLIHelp lists the sandboxed CLI surface available from the panel.
func CLIHelp() map[string]any {
	bins := make([]string, 0, len(safeRunBins))
	for b := range safeRunBins {
		bins = append(bins, b)
	}
	return map[string]any{
		"surface": "panel-cli",
		"bins":    bins,
		"ops":     []string{"cli-run", "cli-help"},
		"ask":     "Ask modunda yalnız salt-okunur komutlar; mutasyon 403",
		"format":  `{"op":"cli-run","text":"go test ./..."} veya text JSON argv: ["go","test","./..."]`,
	}
}

func parseCLIArgv(text string) ([]string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errCLIEmpty
	}
	if strings.HasPrefix(text, "[") {
		var argv []string
		if err := json.Unmarshal([]byte(text), &argv); err != nil {
			return nil, errCLIBadArgv
		}
		if len(argv) == 0 {
			return nil, errCLIEmpty
		}
		return argv, nil
	}
	// Simple field split — no shell expansion.
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return nil, errCLIEmpty
	}
	return fields, nil
}

var (
	errCLIEmpty   = errString("cli: boş komut")
	errCLIBadArgv = errString("cli: argv JSON geçersiz")
)

type errString string

func (e errString) Error() string { return string(e) }

func (g *guiServer) handleCLIExt(w http.ResponseWriter, _ *panelExtState, op, text string) bool {
	switch op {
	case "cli-help":
		writeExtNotice(g, "cli-help:"+marshalExt(CLIHelp()))
		return true
	case "cli-run":
		argv, err := parseCLIArgv(text)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		cmdLine := strings.Join(argv, " ")
		if g.mode != nil {
			if err := g.mode.AllowMutatingCommand(cmdLine); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return true
			}
			// Explicit write gate for clearly mutating CLI (Ask already covered above).
			if looksLikeCLIWrite(cmdLine) {
				if err := g.mode.AllowWrite("cli-run"); err != nil {
					http.Error(w, err.Error(), http.StatusForbidden)
					return true
				}
			}
		}
		root := ""
		if g.s != nil {
			root = g.s.root
		}
		pol := DefaultSandboxPolicy(root)
		pol.Timeout = 2 * time.Minute
		ctx := panelExtCancelCtx(g)
		out, runErr := SandboxRun(ctx, pol, argv)
		notice := "cli-run ok"
		if runErr != nil {
			notice = "cli-run hata: " + runErr.Error()
		}
		if out != "" {
			notice += "\n" + truncateRunes(out, 4000)
		}
		writeExtNotice(g, notice)
		if g.sse != nil {
			g.sse.Publish(SSEEvent{Type: "tool", Data: "cli-run"})
		}
		return true
	}
	return false
}

func looksLikeCLIWrite(cmd string) bool {
	low := strings.ToLower(cmd)
	for _, bad := range []string{
		"rm ", "del ", "git commit", "git push", "git add", "npm install",
		"go get", "pip install", "mkdir", "touch ", ">", "tee ",
	} {
		if strings.Contains(low, bad) {
			return true
		}
	}
	return false
}
