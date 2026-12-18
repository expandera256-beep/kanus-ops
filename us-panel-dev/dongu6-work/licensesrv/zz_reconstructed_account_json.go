// RECONSTRUCTED — NOT ORIGINAL.
// Döngü 2 (17.12.2026, KAN.US executor). The original definitions of this
// surface were not found on the box, in GitHub, or in backups. This file was
// rewritten from call sites in this package, its tests, and the symbol NAMES
// visible in the stripped prod binary /opt/us-license-hook/us-license-hook.real
// (sha256 7d72f449…56f0). It is NOT a recovery of the original source and its
// behaviour may differ from prod. Fail-closed by design: unknown credentials,
// revoked/expired licenses and unreconstructed features (account sessions)
// are rejected. No secrets are embedded; all secrets come from Config/env.

package licensesrv

import (
	"encoding/json"
	"net/http"
)

func accountJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// accountCode maps a status to a generic, non-enumerating error code.
func accountCode(code int) string {
	switch code {
	case 400:
		return "bad_request"
	case 401:
		return "unauthorized"
	case 402:
		return "no_credit"
	case 403:
		return "forbidden"
	case 429:
		return "rate_limited"
	case 503:
		return "unavailable"
	}
	return "error"
}

func accountError(w http.ResponseWriter, code int) {
	accountJSON(w, code, map[string]string{"error": accountCode(code)})
}
