//go:build windows

// RECONSTRUCTED — NOT ORIGINAL (Demir t123u onaylı Döngü 4B, 2026-12-18)

package main

import (
	"os/exec"
	"runtime"
	"testing"
)

func TestSafeLimitsWindowsJobObjectNative(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/c", "ping", "-n", "3", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	cleanup, err := applySafeLimits(cmd.Process, defaultSafeLimits)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("applySafeLimits(arch=%s, mem=%d) failed: %v", runtime.GOARCH, defaultSafeLimits.MemoryBytes, err)
	}
	// Closing job object with KILL_ON_JOB_CLOSE must terminate the child cleanly.
	cleanup()
	_ = cmd.Wait()
	t.Logf("JobObject OK on windows/%s (clamped=%d)", runtime.GOARCH, jobMemoryLimit(defaultSafeLimits.MemoryBytes))
}
