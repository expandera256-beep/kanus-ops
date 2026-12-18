// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package imagegate

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSteering_PersistentJobStoreNeverWritesRawBearerTokenToDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.json")
	store, err := OpenPersistentJobStore(path)
	if err != nil {
		t.Fatal(err)
	}
	rawTok := "usa1.supersecrettokenpayload.rawsignature999"
	job := &Job{
		ID:     "job-sec-1",
		Status: "pending",
		owner:  rawTok,
	}
	if err := store.Save(
		map[string]*Job{"job-sec-1": job},
		map[string]string{rawTok + "\x00idem-key-1": "job-sec-1"},
	); err != nil {
		t.Fatal(err)
	}
	rawDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawDisk), rawTok) || strings.Contains(string(rawDisk), "usa1.") {
		t.Fatalf("raw Bearer token leaked onto disk in jobs.json: %s", rawDisk)
	}
	if !strings.Contains(string(rawDisk), "sha256:") {
		t.Fatalf("expected hashed owner_hash on disk: %s", rawDisk)
	}

	store2, err := OpenPersistentJobStore(path)
	if err != nil {
		t.Fatal(err)
	}
	jobs, idem, err := store2.Load()
	if err != nil {
		t.Fatal(err)
	}
	got, ok := jobs["job-sec-1"]
	if !ok || got.owner != hashIdemSlot(rawTok) {
		t.Fatalf("reloaded job should hold owner hash: ok=%v got=%+v", ok, got)
	}
	if got.owner == hashIdemSlot("usa1.other.token") {
		t.Fatal("reloaded job must not match different token")
	}
	if id, ok := idem[hashIdemSlot(rawTok+"\x00idem-key-1")]; !ok || id != "job-sec-1" {
		t.Fatalf("reloaded idem lookup failed: id=%q ok=%v idem=%+v", id, ok, idem)
	}
}

type nilRatesLedger struct{}

func (nilRatesLedger) Lookup(string, time.Time) (LicenseInfo, bool) {
	return LicenseInfo{Valid: true, Kind: "sub", Available: 100}, true
}
func (nilRatesLedger) Reserve(string, int, time.Duration, time.Time) (string, error) { return "r1", nil }
func (nilRatesLedger) SettleAmount(string, string, int, time.Time) error             { return nil }

func TestSteering_NilRatesReturns503TariffPendingNoPanic(t *testing.T) {
	g := &Gate{
		Rates:  nil,
		Ledger: nilRatesLedger{},
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/image", bytes.NewBufferString("{\"prompt\":\"test\"}"))
	req.Header.Set("Authorization", "Bearer us1.dummy.sig")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "idem-nil-rates-1")
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when Rates==nil, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "tariff_pending") {
		t.Fatalf("expected tariff_pending error, got %s", rec.Body.String())
	}
}
