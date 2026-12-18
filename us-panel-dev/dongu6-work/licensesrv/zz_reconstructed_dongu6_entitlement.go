// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)

package licensesrv

import (
	"strings"
	"time"
)

// MaxCreditCap is the commercial remaining-credit ceiling (brief G).
const MaxCreditCap = 100000

// CapAvailable clamps entitlement availability to [0, MaxCreditCap].
func CapAvailable(n int) int {
	if n < 0 {
		return 0
	}
	if n > MaxCreditCap {
		return MaxCreditCap
	}
	return n
}

// LookupEntitlementHybrid prefers explicit kind when both sub and use licenses
// exist on a session: returns the kind matching prefer ("sub"|"use"|""), and
// sums only that kind's available units. Empty prefer keeps legacy behaviour
// but still caps Available and surfaces Kind as "hybrid" when both present.
func (s *Store) LookupEntitlementHybrid(key string, now time.Time, prefer string) (EntitlementView, bool) {
	prefer = strings.ToLower(strings.TrimSpace(prefer))
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.HasPrefix(key, "usa1.") {
		acc, err := s.sessionAccountLocked(key, now)
		if err != nil {
			return EntitlementView{}, false
		}
		var subAvail, useAvail int
		var hasSub, hasUse, anyValid bool
		for _, k := range acc.Licenses {
			l := s.st.Licenses[k]
			if l == nil || !validLicense(l, now) {
				continue
			}
			anyValid = true
			a := l.Credits - l.Reserved
			if a < 0 {
				a = 0
			}
			switch l.Plan.Kind {
			case "use":
				hasUse = true
				useAvail += a
			default:
				hasSub = true
				subAvail += a
			}
		}
		view := EntitlementView{Valid: anyValid}
		switch prefer {
		case "use":
			view.Kind = "use"
			view.Available = CapAvailable(useAvail)
		case "sub":
			view.Kind = "sub"
			view.Available = CapAvailable(subAvail)
		default:
			if hasSub && hasUse {
				view.Kind = "hybrid"
				view.Available = CapAvailable(subAvail + useAvail)
			} else if hasUse {
				view.Kind = "use"
				view.Available = CapAvailable(useAvail)
			} else {
				view.Kind = "sub"
				view.Available = CapAvailable(subAvail)
			}
		}
		return view, true
	}
	l, ok := s.st.Licenses[key]
	if !ok || l == nil {
		return EntitlementView{}, false
	}
	avail := l.Credits - l.Reserved
	return EntitlementView{
		Valid:     validLicense(l, now),
		Kind:      l.Plan.Kind,
		Available: CapAvailable(avail),
	}, true
}
