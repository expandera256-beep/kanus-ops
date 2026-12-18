// RECONSTRUCTED — NOT ORIGINAL
package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSandboxRejectsOutsideRootAndUnknownBin(t *testing.T) {
	root := t.TempDir()
	pol := DefaultSandboxPolicy(root)
	if err := SandboxValidateArgv(pol, []string{"rm", "-rf", "/"}); err == nil {
		t.Fatal("rm allowed")
	}
	outside := filepath.Join(filepath.Dir(root), "outside.txt")
	if err := SandboxValidateArgv(pol, []string{"go", "test", outside}); err == nil || !strings.Contains(err.Error(), "kök dışı") {
		t.Fatalf("%v", err)
	}
	if err := SandboxValidateArgv(pol, []string{"go", "version"}); err != nil {
		t.Fatal(err)
	}
}

func TestSandboxRunGoVersion(t *testing.T) {
	root := t.TempDir()
	pol := DefaultSandboxPolicy(root)
	pol.Timeout = 30 * time.Second
	out, err := SandboxRun(context.Background(), pol, []string{"go", "version"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "go version") {
		t.Fatalf("%q", out)
	}
}
