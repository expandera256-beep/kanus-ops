// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func resolvePathStrict(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	clean := filepath.Clean(abs)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved), nil
	}
	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean, nil
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{filepath.Clean(resolved)}, tail...)
			return filepath.Clean(filepath.Join(parts...)), nil
		}
	}
}

func hasWindowsUNCorForeignDrive(root, target string) bool {
	if strings.HasPrefix(target, `\\`) || strings.HasPrefix(target, "//") {
		return true
	}
	isDrive := func(s string) (byte, bool) {
		if len(s) >= 2 && s[1] == ':' && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) {
			c := s[0]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			return c, true
		}
		return 0, false
	}
	if td, ok := isDrive(target); ok {
		if rd, rok := isDrive(root); !rok || rd != td {
			return true
		}
	}
	return false
}

// insideRoot reports whether target resolves strictly inside root (never root
// itself and never escaping via "..", symlinks, UNC paths, or foreign drives).
func insideRoot(root, target string) bool {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(target) == "" {
		return false
	}
	if strings.ContainsRune(root, 0) || strings.ContainsRune(target, 0) {
		return false
	}
	if hasWindowsUNCorForeignDrive(root, target) {
		return false
	}
	normTarget := strings.ReplaceAll(target, `\`, string(filepath.Separator))
	if !filepath.IsAbs(normTarget) {
		normTarget = filepath.Join(root, normTarget)
	}
	rRoot, err := resolvePathStrict(root)
	if err != nil {
		return false
	}
	rTarget, err := resolvePathStrict(normTarget)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(rRoot, rTarget)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	if info, err := os.Lstat(normTarget); err == nil && info.Mode()&os.ModeSymlink != 0 {
		realT, err := filepath.EvalSymlinks(normTarget)
		if err != nil {
			return false
		}
		rel2, err := filepath.Rel(rRoot, filepath.Clean(realT))
		if err != nil || rel2 == ".." || strings.HasPrefix(rel2, ".."+string(filepath.Separator)) {
			return false
		}
	}
	return true
}

var refusedSegments = map[string]bool{
	".git":        true,
	".ssh":        true,
	".gnupg":      true,
	".aws":        true,
	".kube":       true,
	"secrets":     true,
	".env":        true,
	".us-history": true,
	".us-pending": true,
}

var refusedUnixPrefixes = []string{
	"/etc", "/usr", "/bin", "/sbin", "/var", "/proc", "/sys", "/dev", "/boot", "/lib", "/lib64", "/root",
}

// refusedFolder returns true for sensitive system, VCS, or secret directories.
func refusedFolder(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || trimmed == "." || strings.ContainsRune(trimmed, 0) {
		return true
	}
	norm := strings.ReplaceAll(trimmed, `\`, "/")
	clean := filepath.Clean(trimmed)
	if isRootPath(clean) || norm == "/" {
		return true
	}
	lowerNorm := strings.ToLower(strings.TrimRight(norm, "/"))
	for _, pref := range refusedUnixPrefixes {
		if lowerNorm == pref || strings.HasPrefix(lowerNorm, pref+"/") {
			return true
		}
	}
	for _, winSys := range []string{"c:/windows", "c:/program files", "c:/program files (x86)", "c:/programdata", "c:/system volume information"} {
		if lowerNorm == winSys || strings.HasPrefix(lowerNorm, winSys+"/") {
			return true
		}
	}
	if len(lowerNorm) == 2 && lowerNorm[1] == ':' {
		return true
	}
	for _, seg := range strings.Split(lowerNorm, "/") {
		if seg == "" {
			continue
		}
		if refusedSegments[seg] || systemDirName(seg) {
			return true
		}
	}
	return false
}

var (
	rePEMBlock = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	reBearer   = regexp.MustCompile(`(?i)\b(Bearer\s+)[A-Za-z0-9._~+/=-]{8,}`)
	reAuthHdr  = regexp.MustCompile(`(?i)\b(Authorization\s*:\s*)([^\r\n]+)`)
	reTokens   = regexp.MustCompile(`\b(shpss_[A-Za-z0-9_\-]{6,}|shpat_[A-Za-z0-9_\-]{6,}|sk_[A-Za-z0-9_\-]{8,}|sk-[A-Za-z0-9_\-]{8,}|ghp_[A-Za-z0-9]{10,}|AIza[0-9A-Za-z_\-]{20,}|usa1\.[A-Za-z0-9_\-\.]{8,}|us1\.[A-Za-z0-9_\-\.]{8,})`)
	reKVSecret = regexp.MustCompile(`(?i)\b(password|passwd|secret|token|api_key|apikey|webhook_secret|session_secret|private_key)(\s*[=:]\s*)([^\s,;"'\r\n]+)`)
)

func redactLine(s string) string {
	if s == "" {
		return ""
	}
	out := rePEMBlock.ReplaceAllString(s, "[REDACTED_PEM]")
	out = reAuthHdr.ReplaceAllString(out, "1[REDACTED]")
	out = reBearer.ReplaceAllString(out, "1[REDACTED]")
	out = reTokens.ReplaceAllString(out, "[REDACTED]")
	out = reKVSecret.ReplaceAllString(out, "12[REDACTED]")
	return out
}
