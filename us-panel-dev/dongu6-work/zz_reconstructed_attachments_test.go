// RECONSTRUCTED — NOT ORIGINAL
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttachEnforcesDot12Capacity(t *testing.T) {
	root := t.TempDir()
	s := newView("a100")
	s.root = root

	big := filepath.Join(root, "big.bin")
	if err := os.WriteFile(big, make([]byte, attachMaxFileBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	s.attachWithLimits("big.bin")
	if !strings.Contains(s.notice, "256") || len(s.attached) != 0 {
		t.Fatalf("oversize accepted: notice=%q n=%d", s.notice, len(s.attached))
	}

	for i := 0; i < attachMaxFiles; i++ {
		name := fmt.Sprintf("f%d.txt", i)
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		s.attachWithLimits(name)
		if s.notice != "" {
			t.Fatalf("file %d: %q", i, s.notice)
		}
	}
	if len(s.attached) != attachMaxFiles {
		t.Fatalf("want %d got %d", attachMaxFiles, len(s.attached))
	}
	_ = os.WriteFile(filepath.Join(root, "overflow.txt"), []byte("y"), 0o600)
	s.attachWithLimits("overflow.txt")
	if !strings.Contains(s.notice, "12") || len(s.attached) != attachMaxFiles {
		t.Fatalf("13th file: notice=%q n=%d", s.notice, len(s.attached))
	}
}

func TestAttachEnforcesTotalBudget(t *testing.T) {
	root := t.TempDir()
	s := newView("a100")
	s.root = root
	// Four × 256 KiB = 1 MiB; fifth file must fail total budget (still under per-file).
	for i := 0; i < 4; i++ {
		name := fmt.Sprintf("c%d.bin", i)
		if err := os.WriteFile(filepath.Join(root, name), make([]byte, attachMaxFileBytes), 0o600); err != nil {
			t.Fatal(err)
		}
		s.attachWithLimits(name)
		if s.notice != "" || len(s.attached) != i+1 {
			t.Fatalf("chunk %d: notice=%q n=%d", i, s.notice, len(s.attached))
		}
	}
	_ = os.WriteFile(filepath.Join(root, "overflow.bin"), make([]byte, 1), 0o600)
	s.attachWithLimits("overflow.bin")
	if !strings.Contains(s.notice, "1 MiB") || len(s.attached) != 4 {
		t.Fatalf("total budget: notice=%q n=%d", s.notice, len(s.attached))
	}
}
