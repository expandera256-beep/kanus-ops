// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReconstructedSecurityInsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "leak.txt"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(root, "escape")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skip("symlink unavailable")
	}

	if !insideRoot(root, root) {
		t.Fatal("root itself must be insideRoot")
	}
	if !insideRoot(root, filepath.Join(root, "sub", "a.go")) {
		t.Fatal("child path must be insideRoot")
	}
	for _, bad := range []string{
		filepath.Join(root, "..", "other"),
		filepath.Join(linkPath, "leak.txt"),
		"\\\\server\\share\\file.txt",
		"//server/share/file.txt",
		"Z:\\foreign\\file.txt",
		filepath.Join(root, "bad\x00name"),
	} {
		if insideRoot(root, bad) {
			t.Fatalf("expected insideRoot=false for %q", bad)
		}
	}
}

func TestReconstructedSecurityRefusedFolder(t *testing.T) {
	for _, bad := range []string{
		"/etc",
		"/etc/ssh",
		"/root",
		"/tmp/proj/.git",
		"/tmp/proj/.ssh",
		"/tmp/proj/secrets",
		"C:\\Windows\\System32",
	} {
		if !refusedFolder(bad) {
			t.Fatalf("expected refusedFolder=true for %q", bad)
		}
	}
	safe := t.TempDir()
	if refusedFolder(safe) {
		t.Fatalf("expected refusedFolder=false for %q", safe)
	}
}

func TestReconstructedSecurityRedactLine(t *testing.T) {
	samples := []struct {
		in     string
		secret string
	}{
		{"Authorization: Bearer supersecretvalue12345", "supersecretvalue12345"},
		{"shopify=shpss_abcdef1234567890", "shpss_abcdef1234567890"},
		{"stripe=sk_live_9876543210abcdef", "sk_live_9876543210abcdef"},
		{"session=usa1.abc123def456.sig987654", "usa1.abc123def456.sig987654"},
		{"license=us1.abc123def456.sig987654", "us1.abc123def456.sig987654"},
		{"password=MyTopSecretPass123", "MyTopSecretPass123"},
		{"token=tok_hidden_value_999", "tok_hidden_value_999"},
		{"-----BEGIN PRIVATE KEY-----\nMIIEvAIBADAN\n-----END PRIVATE KEY-----", "MIIEvAIBADAN"},
	}
	for _, tc := range samples {
		got := redactLine(tc.in)
		if strings.Contains(got, tc.secret) {
			t.Fatalf("redactLine leaked %q in %q", tc.secret, got)
		}
	}
}
