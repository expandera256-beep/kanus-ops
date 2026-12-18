package main

// f01 (Döngü 2, 17.12.2026): Windows Job Object ProcessMemoryLimit is a
// uintptr. On GOARCH=386 a uint64 limit of 4<<30 truncates to 0 and
// SetInformationJobObject rejects JOB_OBJECT_LIMIT_PROCESS_MEMORY with
// ERROR_INVALID_PARAMETER. jobMemoryLimit clamps the requested limit to a
// value representable (and meaningful) for the target pointer width.
// A positive request never becomes 0 (no silent "unlimited"/invalid limit).

import "unsafe"

// maxJobMemory32 is the clamp for 32-bit processes: the default user address
// space of a 32-bit Windows process is 2 GiB, so a larger per-process limit
// cannot be reached anyway.
const maxJobMemory32 uint64 = 2 << 30

func clampJobMemory(b uint64, ptrBits int) uint64 {
	if b == 0 {
		return 0
	}
	max := ^uint64(0)
	if ptrBits == 32 {
		max = maxJobMemory32
	}
	if b > max {
		b = max
	}
	return b
}

func jobMemoryLimit(b uint64) uintptr {
	return uintptr(clampJobMemory(b, int(unsafe.Sizeof(uintptr(0)))*8))
}
