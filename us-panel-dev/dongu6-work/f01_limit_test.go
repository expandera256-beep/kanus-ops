package main

import (
	"testing"
	"unsafe"
)

func TestF01ClampJobMemory(t *testing.T) {
	cases := []struct {
		in   uint64
		bits int
		want uint64
	}{
		{0, 32, 0}, {0, 64, 0},
		{4 << 30, 32, 2 << 30}, {4 << 30, 64, 4 << 30},
		{1 << 20, 32, 1 << 20}, {2 << 30, 32, 2 << 30},
		{(2 << 30) + 1, 32, 2 << 30}, {^uint64(0), 32, 2 << 30},
	}
	for _, c := range cases {
		if got := clampJobMemory(c.in, c.bits); got != c.want {
			t.Fatalf("clampJobMemory(%d,%d)=%d want %d", c.in, c.bits, got, c.want)
		}
	}
}

// Regression for f01 386 FAIL: the default 4 GiB limit must not become 0 on
// the build's native pointer width, and must fit in a uintptr losslessly.
func TestF01DefaultLimitNotZeroOnThisArch(t *testing.T) {
	got := jobMemoryLimit(defaultSafeLimits.MemoryBytes)
	if got == 0 {
		t.Fatalf("default memory limit truncated to 0 (ptr=%d bytes)", unsafe.Sizeof(uintptr(0)))
	}
	if uint64(got) > defaultSafeLimits.MemoryBytes {
		t.Fatalf("limit grew: %d > %d", got, defaultSafeLimits.MemoryBytes)
	}
	if unsafe.Sizeof(uintptr(0)) == 4 && uint64(got) != maxJobMemory32 {
		t.Fatalf("386: want %d got %d", maxJobMemory32, got)
	}
	if unsafe.Sizeof(uintptr(0)) == 8 && uint64(got) != defaultSafeLimits.MemoryBytes {
		t.Fatalf("amd64: want %d got %d", defaultSafeLimits.MemoryBytes, got)
	}
	// Demonstrate the original bug shape without relying on it: the old
	// conversion of a runtime uint64 4<<30 to uintptr is 0 on 32-bit.
	v := defaultSafeLimits.MemoryBytes
	if unsafe.Sizeof(uintptr(0)) == 4 && uintptr(v) != 0 {
		t.Fatalf("expected old truncation to 0 on 386, got %d", uintptr(v))
	}
}
