// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package imagegate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"kiyas/licensesrv"
)

// LicensesrvLedger adapts *licensesrv.Store to imagegate.Ledger.
// Supports both us1. license keys and usa1. account session tokens.
type LicensesrvLedger struct {
	Store *licensesrv.Store
}

func NewLicensesrvLedger(st *licensesrv.Store) *LicensesrvLedger {
	return &LicensesrvLedger{Store: st}
}

func (l *LicensesrvLedger) Lookup(key string, now time.Time) (LicenseInfo, bool) {
	if l == nil || l.Store == nil {
		return LicenseInfo{}, false
	}
	v, ok := l.Store.LookupEntitlement(key, now)
	if !ok {
		return LicenseInfo{}, false
	}
	return LicenseInfo{Valid: v.Valid, Kind: v.Kind, Available: v.Available}, true
}

func (l *LicensesrvLedger) Reserve(key string, amount int, ttl time.Duration, now time.Time) (string, error) {
	if l == nil || l.Store == nil {
		return "", ErrInvalid
	}
	id, err := l.Store.ReserveForCredential(key, amount, ttl, now)
	if err != nil {
		if errors.Is(err, licensesrv.ErrNoCredit) {
			return "", ErrNoCredit
		}
		return "", ErrInvalid
	}
	return id, nil
}

func (l *LicensesrvLedger) SettleAmount(key, reservationID string, amount int, now time.Time) error {
	if l == nil || l.Store == nil {
		return ErrInvalid
	}
	if err := l.Store.SettleAmount(key, reservationID, amount, now); err != nil {
		return ErrInvalid
	}
	return nil
}

type persistedJob struct {
	ID           string    `json:"id"`
	Status       string    `json:"status"`
	Model        string    `json:"model"`
	Size         string    `json:"size"`
	N            int       `json:"n"`
	Produced     int       `json:"produced"`
	Reason       string    `json:"partial_reason,omitempty"`
	Reserved     int       `json:"reserved"`
	Committed    int       `json:"committed"`
	Released     int       `json:"released"`
	CreatedAt    time.Time `json:"created_at"`
	ExpiresAt    time.Time `json:"outputs_expire_at"`
	FallbackUsed bool      `json:"fallback_used"`
	FallbackTry  int       `json:"fallback_attempts"`
	OwnerHash    string    `json:"owner_hash"`
	Idem         string    `json:"idem"`
	Fingerprint  string    `json:"fingerprint"`
	Resv         string    `json:"resv"`
	Settled      bool      `json:"settled"`
}

type jobStoreSnapshot struct {
	Jobs map[string]persistedJob `json:"jobs"`
	Idem map[string]string       `json:"idem"`
}

// PersistentJobStore saves and restores image jobs atomically (temp + rename, 0600).
type PersistentJobStore struct {
	mu   sync.Mutex
	path string
}

func OpenPersistentJobStore(path string) (*PersistentJobStore, error) {
	if path == "" {
		return nil, errors.New("job store path required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	s := &PersistentJobStore{path: path}
	if _, _, err := s.Load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *PersistentJobStore) Load() (map[string]*Job, map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	jobs := map[string]*Job{}
	idem := map[string]string{}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return jobs, idem, nil
		}
		return nil, nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return jobs, idem, nil
	}
	var snap jobStoreSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, nil, err
	}
	for id, pj := range snap.Jobs {
		j := &Job{
			ID:          pj.ID,
			Status:      pj.Status,
			Model:       pj.Model,
			Size:        pj.Size,
			N:           pj.N,
			Produced:    pj.Produced,
			Reason:      pj.Reason,
			Reserved:    pj.Reserved,
			Committed:   pj.Committed,
			Released:    pj.Released,
			CreatedAt:   pj.CreatedAt,
			ExpiresAt:   pj.ExpiresAt,
			owner:       pj.OwnerHash,
			idem:        pj.Idem,
			fingerprint: pj.Fingerprint,
			resv:        pj.Resv,
			settled:     pj.Settled,
		}
		j.Fallback.Used = pj.FallbackUsed
		j.Fallback.Attempts = pj.FallbackTry
		jobs[id] = j
	}
	for k, v := range snap.Idem {
		idem[k] = v
	}
	return jobs, idem, nil
}

func (s *PersistentJobStore) Save(jobs map[string]*Job, idem map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := jobStoreSnapshot{
		Jobs: make(map[string]persistedJob, len(jobs)),
		Idem: make(map[string]string, len(idem)),
	}
	for id, j := range jobs {
		snap.Jobs[id] = persistedJob{
			ID:           j.ID,
			Status:       j.Status,
			Model:        j.Model,
			Size:         j.Size,
			N:            j.N,
			Produced:     j.Produced,
			Reason:       j.Reason,
			Reserved:     j.Reserved,
			Committed:    j.Committed,
			Released:     j.Released,
			CreatedAt:    j.CreatedAt,
			ExpiresAt:    j.ExpiresAt,
			FallbackUsed: j.Fallback.Used,
			FallbackTry:  j.Fallback.Attempts,
			OwnerHash:    ownerDigest(j.owner),
			Idem:         j.idem,
			Fingerprint:  j.fingerprint,
			Resv:         j.resv,
			Settled:      j.settled,
		}
	}
	for k, v := range idem {
		snap.Idem[hashIdemSlot(k)] = v
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".imagejobs-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func (g *Gate) initJobsLocked() {
	if g.jobs != nil {
		return
	}
	if g.JobStore != nil {
		if jobs, idem, err := g.JobStore.Load(); err == nil {
			g.jobs, g.idem = jobs, idem
			return
		}
	}
	g.jobs, g.idem = map[string]*Job{}, map[string]string{}
}

func (g *Gate) persistLocked() {
	if g.JobStore == nil {
		return
	}
	_ = g.JobStore.Save(g.jobs, g.idem)
}


func ownerDigest(owner string) string {
	if len(owner) == 71 && owner[:7] == "sha256:" {
		return owner
	}
	sum := sha256.Sum256([]byte(owner))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func hashIdemSlot(slot string) string {
	if len(slot) == 71 && slot[:7] == "sha256:" {
		return slot
	}
	sum := sha256.Sum256([]byte(slot))
	return "sha256:" + hex.EncodeToString(sum[:])
}
