// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestDongu6_ParseStudioMode(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want StudioMode
		ok   bool
	}{
		{"agent", ModeAgent, true},
		{"", ModeAgent, true},
		{"PLAN", ModePlan, true},
		{"ask", ModeAsk, true},
		{"debug", ModeDebug, true},
		{"hack", "", false},
	} {
		got, err := parseStudioMode(tc.in)
		if tc.ok && (err != nil || got != tc.want) {
			t.Fatalf("%q: got %q err=%v", tc.in, got, err)
		}
		if !tc.ok && err == nil {
			t.Fatalf("%q: expected error", tc.in)
		}
	}
}

func TestDongu6_AskModeBlocksWritesAndMutatingCommands(t *testing.T) {
	g := NewModeGuard(ModeAsk)
	if err := g.AllowWrite("save"); err == nil {
		t.Fatal("expected write block")
	}
	if err := g.AllowMutatingCommand("rm -rf /tmp/x"); err == nil {
		t.Fatal("expected cmd block")
	}
	for _, bad := range []string{"git add -A", "sed -i s/a/b/ file.go", "pip uninstall x", "npm uninstall lodash"} {
		if err := g.AllowMutatingCommand(bad); err == nil {
			t.Fatalf("expected blocked: %s", bad)
		}
	}
	if err := g.AllowMutatingCommand("go test ./..."); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := SafeWriteFile(g, root, "a.txt", []byte("x")); err == nil {
		t.Fatal("SafeWriteFile should fail in Ask")
	}
}

func TestDongu6_PlanThenApplyHandsOffToAgent(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	plan, err := BuildPlanFromTask(root, "main girişini incele")
	if err != nil || !plan.Ready || len(plan.Steps) == 0 {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	g := NewModeGuard(ModePlan)
	if err := ApplyPlanToAgent(g, plan); err != nil {
		t.Fatal(err)
	}
	if g.Mode() != ModeAgent {
		t.Fatalf("mode=%s", g.Mode())
	}
}

func TestDongu6_DebugHypothesesFromSymptom(t *testing.T) {
	rep := AnalyzeDebugSymptom("undefined: Store", []string{"store.go"})
	if len(rep.Hypotheses) == 0 || rep.TargetFiles[0] != "store.go" {
		t.Fatalf("%+v", rep)
	}
}

func TestDongu6_AgentLoopAskFailsClosed(t *testing.T) {
	g := NewModeGuard(ModeAsk)
	_, err := RunAgentBoundedLoop(context.Background(), g, t.TempDir(), "x", nil, nil)
	if err == nil {
		t.Fatal("expected ask failure")
	}
}

func TestDongu6_AgentLoopRepairAndCancel(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o644)
	g := NewModeGuard(ModeAgent)
	var calls int
	propose := AgentProposalFn(func(context.Context, string, string, []string) (string, error) {
		return "DOSYA a.go\nSEARCH\npackage a\nREPLACE\npackage a\n", nil
	})
	turn, err := RunAgentBoundedLoopWithPropose(context.Background(), g, root, "a paketi", propose, func(string) error { return nil }, func(context.Context) error {
		calls++
		if calls < 2 {
			return context.DeadlineExceeded
		}
		return nil
	})
	if err != nil || !turn.TestOK || !turn.RepairUsed {
		t.Fatalf("turn=%+v err=%v calls=%d", turn, err, calls)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = RunAgentBoundedLoopWithPropose(ctx, g, root, "a", propose, nil, func(context.Context) error { return nil })
	if err == nil {
		t.Fatal("expected cancel")
	}
}

func TestDongu6_AgentLoopUnboundModelNoStub(t *testing.T) {
	g := NewModeGuard(ModeAgent)
	_, err := RunAgentBoundedLoop(context.Background(), g, t.TempDir(), "x", nil, nil)
	if err == nil || !errors.Is(err, ErrModelUnbound) {
		t.Fatalf("want ErrModelUnbound got %v", err)
	}
}

func TestDongu6_ModeGuardConcurrentSet(t *testing.T) {
	g := NewModeGuard(ModeAgent)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			modes := []StudioMode{ModeAgent, ModePlan, ModeAsk, ModeDebug}
			_ = g.SetMode(modes[i%len(modes)])
			_ = g.Mode()
			_ = g.AllowWrite("x")
		}(i)
	}
	wg.Wait()
	time.Sleep(time.Millisecond)
}
