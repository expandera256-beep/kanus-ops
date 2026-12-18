// RECONSTRUCTED — NOT ORIGINAL (Döngü 5 geliştirme, 2026-12-18)

package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"kiyas/licensesrv"
)

func TestDongu5_HookMuxExposesAccountRequests(t *testing.T) {
	t.Setenv("US_SESSION_SECRET", "dongu5-hook-session-secret")
	st, err := licensesrv.OpenStore(filepath.Join(t.TempDir(), "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	mux := newMux(licensesrv.Config{}, st)

	// Unauthenticated POST /account/requests must return 401 (not 404).
	req := httptest.NewRequest(http.MethodPost, "/account/requests", strings.NewReader("{}"))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 from wired /account/requests, got %d: %s", rec.Code, rec.Body.String())
	}
}
