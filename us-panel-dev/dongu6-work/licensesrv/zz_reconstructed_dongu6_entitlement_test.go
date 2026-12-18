// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)

package licensesrv

import (
	"path/filepath"
	"testing"
	"time"
)

func TestDongu6_LookupEntitlementHybridAndCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.json")
	st, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	st.mu.Lock()
	st.st.Licenses["us1.sub"] = &License{
		Key: "us1.sub", Plan: Plan{Kind: "sub", Days: 30, Credits: 50, Prompts: 50},
		Credits: 50, ExpiresAt: now.Add(24 * time.Hour),
	}
	st.st.Licenses["us1.use"] = &License{
		Key: "us1.use", Plan: Plan{Kind: "use", Days: 30, Seconds: 3600},
		Credits: 3600, ExpiresAt: now.Add(24 * time.Hour),
	}
	st.st.Licenses["us1.huge"] = &License{
		Key: "us1.huge", Plan: Plan{Kind: "sub", Days: 30, Credits: 500000, Prompts: 500000},
		Credits: 250000, ExpiresAt: now.Add(24 * time.Hour),
	}
	// Minimal account+session for usa1 path: reuse helpers if available.
	st.mu.Unlock()

	view, ok := st.LookupEntitlement("us1.huge", now)
	if !ok || view.Available != MaxCreditCap {
		t.Fatalf("cap: %+v ok=%v", view, ok)
	}
	if CapAvailable(999999) != MaxCreditCap {
		t.Fatal(CapAvailable(999999))
	}

	sub, ok := st.LookupEntitlementHybrid("us1.sub", now, "sub")
	if !ok || sub.Kind != "sub" || sub.Available != 50 {
		t.Fatalf("%+v", sub)
	}
	use, ok := st.LookupEntitlementHybrid("us1.use", now, "use")
	if !ok || use.Kind != "use" || use.Available != 3600 {
		t.Fatalf("%+v", use)
	}
}
