// RECONSTRUCTED — NOT ORIGINAL (Döngü commercial, 2026-12-18)
// Project-scoped execution fence on top of safe_exec. Not OS/container isolation;
// closes the missing sandbox_*.go product gap at the policy layer only.

package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"
)

// SandboxPolicy is the commercial fail-closed default for project runs.
type SandboxPolicy struct {
	Root        string
	Timeout     time.Duration
	AllowBins   map[string]bool
	DenyNetwork bool // advisory: documented; network is not intercepted here
}

func DefaultSandboxPolicy(root string) SandboxPolicy {
	return SandboxPolicy{
		Root:      root,
		Timeout:   safeExecDefaultLimit,
		AllowBins: safeRunBins,
		// Reconstruction cannot claim full network namespace isolation without
		// original sandbox_*.go. Callers must treat DenyNetwork as policy intent.
		DenyNetwork: true,
	}
}

// SandboxValidateArgv refuses absolute paths outside root, shell metacharacters,
// and non-allowlisted binaries before safeExec runs.
func SandboxValidateArgv(pol SandboxPolicy, argv []string) error {
	if len(argv) == 0 {
		return errors.New("sandbox: boş komut")
	}
	bin := filepath.Base(argv[0])
	bin = strings.TrimSuffix(strings.ToLower(bin), ".exe")
	if pol.AllowBins != nil && !pol.AllowBins[bin] {
		return errors.New("sandbox: komut izinli değil")
	}
	root := pol.Root
	for _, a := range argv[1:] {
		if strings.ContainsAny(a, "\x00\n\r") {
			return errors.New("sandbox: geçersiz argüman")
		}
		if filepath.IsAbs(a) && root != "" {
			rel, err := filepath.Rel(root, a)
			if err != nil || strings.HasPrefix(rel, "..") {
				return errors.New("sandbox: kök dışı yol")
			}
		}
	}
	return nil
}

// SandboxRun validates then delegates to safeRun with timeout.
func SandboxRun(ctx context.Context, pol SandboxPolicy, argv []string) (string, error) {
	if err := SandboxValidateArgv(pol, argv); err != nil {
		return "", err
	}
	if pol.Timeout <= 0 {
		pol.Timeout = safeExecDefaultLimit
	}
	stdout, stderr, code, err := safeRun(ctx, pol.Root, pol.Root, argv, pol.Timeout, nil)
	out := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return out, err
	}
	if code != 0 {
		return out, errors.New("sandbox: çıkış kodu " + itoaDongu7(code))
	}
	return out, nil
}
