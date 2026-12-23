package licensesrv

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalid  = errors.New("invalid license or reservation")
	ErrNoCredit = errors.New("insufficient credit")
)

type Plan struct {
	Kind    string `json:"kind"`
	Days    int    `json:"days"`
	Prompts int    `json:"prompts"`
	Credits int    `json:"credits"`
	Seconds int    `json:"seconds"`
}

type License struct {
	Key       string    `json:"key"`
	OrderID   int64     `json:"orderId"`
	LineID    int64     `json:"lineId"`
	Email     string    `json:"email"`
	Plan      Plan      `json:"plan"`
	Credits   int       `json:"credits"`
	Reserved  int       `json:"reserved"`
	MeterUnit string    `json:"meterUnit,omitempty"`
	Revoked   bool      `json:"revoked"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type Mail struct {
	ID        string    `json:"id"`
	OrderID   int64     `json:"orderId,omitempty"`
	OrderName string    `json:"orderName,omitempty"`
	To        string    `json:"to"`
	Subject   string    `json:"subject"`
	Body      string    `json:"body"`
	Attempts  int       `json:"attempts"`
	NextTry   time.Time `json:"nextTry"`
	SentAt    time.Time `json:"sentAt"`
	Dead      bool      `json:"dead"`
	Skipped   string    `json:"skipped,omitempty"`
	LastErr   string    `json:"lastErr,omitempty"`
}

type Reservation struct {
	CreatedAt time.Time `json:"createdAt"`
	Key       string    `json:"key"`
	Amount    int       `json:"amount"`
	Expires   time.Time `json:"expires"`
}

type Settlement struct {
	CreatedAt time.Time `json:"createdAt"`
	Key       string    `json:"key"`
	Commit    bool      `json:"commit"`
	Amount    int       `json:"amount"`
	SettledAt time.Time `json:"settledAt"`
}

type Refund struct {
	OrderID int64         `json:"orderId"`
	Lines   map[int64]int `json:"lines"`
}

type Account struct {
	Email        string    `json:"email"`
	PasswordHash string    `json:"passwordHash"`
	Licenses     []string  `json:"licenses"`
	CreatedAt    time.Time `json:"createdAt"`
	Disabled     bool      `json:"disabled,omitempty"`
}

type state struct {
	Accounts      map[string]*Account     `json:"accounts"`
	LicenseOwners map[string]string       `json:"licenseOwners"`
	Webhooks      map[string]time.Time    `json:"webhooks"`
	Orders        map[string][]string     `json:"orders"`
	Licenses      map[string]*License     `json:"licenses"`
	Outbox        []*Mail                 `json:"outbox"`
	Reservations  map[string]*Reservation `json:"reservations"`
	Settlements   map[string]Settlement   `json:"settlements"`
	Cancelled     map[string]bool         `json:"cancelled"`
	Refunds       map[string]Refund       `json:"refunds"`
}

type Store struct {
	mu            sync.Mutex
	path          string
	lock          *os.File
	st            state
	commitGrace   time.Duration
	sessionSecret string
}

type AccountBalance struct {
	Kind       string        `json:"kind"`
	Remaining  int           `json:"remaining"`
	Reserved   int           `json:"reserved"`
	Available  int           `json:"available"`
	Unit       string        `json:"unit"`
	History    []CreditUsage `json:"history"`
	ObservedAt time.Time     `json:"observedAt"`
}

func newEmptyState() state {
	return state{
		Accounts:      map[string]*Account{},
		LicenseOwners: map[string]string{},
		Webhooks:      map[string]time.Time{},
		Orders:        map[string][]string{},
		Licenses:      map[string]*License{},
		Outbox:        []*Mail{},
		Reservations:  map[string]*Reservation{},
		Settlements:   map[string]Settlement{},
		Cancelled:     map[string]bool{},
		Refunds:       map[string]Refund{},
	}
}

func (st *state) normalize() {
	if st.Accounts == nil {
		st.Accounts = map[string]*Account{}
	}
	if st.LicenseOwners == nil {
		st.LicenseOwners = map[string]string{}
	}
	if st.Webhooks == nil {
		st.Webhooks = map[string]time.Time{}
	}
	if st.Orders == nil {
		st.Orders = map[string][]string{}
	}
	if st.Licenses == nil {
		st.Licenses = map[string]*License{}
	}
	if st.Outbox == nil {
		st.Outbox = []*Mail{}
	}
	if st.Reservations == nil {
		st.Reservations = map[string]*Reservation{}
	}
	if st.Settlements == nil {
		st.Settlements = map[string]Settlement{}
	}
	if st.Cancelled == nil {
		st.Cancelled = map[string]bool{}
	}
	if st.Refunds == nil {
		st.Refunds = map[string]Refund{}
	}
}

func OpenStore(path string) (*Store, error) {
	lockFile, err := lockStore(path)
	if err != nil {
		return nil, err
	}
	s := &Store{
		path:        path,
		lock:        lockFile,
		st:          newEmptyState(),
		commitGrace: commitGraceFromEnv(),
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			_ = unlockStore(lockFile)
			return nil, err
		}
		if err := s.saveLocked(); err != nil {
			_ = unlockStore(lockFile)
			return nil, err
		}
		return s, nil
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		if err := s.saveLocked(); err != nil {
			_ = unlockStore(lockFile)
			return nil, err
		}
		return s, nil
	}
	if err := json.Unmarshal(raw, &s.st); err != nil {
		_ = unlockStore(lockFile)
		return nil, err
	}
	s.st.normalize()
	return s, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock == nil {
		return nil
	}
	f := s.lock
	s.lock = nil
	return unlockStore(f)
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".store-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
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
	_ = syncStoreDir(dir)
	return nil
}

func (s *Store) transactionLocked(fn func() error) error {
	snapshot, err := json.Marshal(s.st)
	if err != nil {
		return err
	}
	if err := fn(); err != nil {
		var restored state
		if json.Unmarshal(snapshot, &restored) == nil {
			restored.normalize()
			s.st = restored
		}
		return err
	}
	if err := s.saveLocked(); err != nil {
		var restored state
		if json.Unmarshal(snapshot, &restored) == nil {
			restored.normalize()
			s.st = restored
		}
		return err
	}
	return nil
}

func (s *Store) License(key string) (License, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.st.Licenses[key]
	if !ok || l == nil {
		return License{}, false
	}
	return *l, true
}

func (s *Store) Outbox() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Mail, 0, len(s.st.Outbox))
	for _, m := range s.st.Outbox {
		if m != nil {
			out = append(out, *m)
		}
	}
	return out
}

func (s *Store) ReservationLockedUntil(r *Reservation) time.Time {
	if r == nil {
		return time.Time{}
	}
	if s.commitGrace <= 0 {
		return r.Expires
	}
	return r.Expires.Add(s.commitGrace)
}

func (s *Store) expireLocked(now time.Time) {
	for id, r := range s.st.Reservations {
		if r == nil {
			delete(s.st.Reservations, id)
			continue
		}
		if !now.Before(s.ReservationLockedUntil(r)) {
			if l := s.st.Licenses[r.Key]; l != nil {
				l.Reserved -= r.Amount
				if l.Reserved < 0 {
					l.Reserved = 0
				}
			}
			s.st.Settlements[id] = Settlement{
				CreatedAt: r.CreatedAt,
				Key:       r.Key,
				Commit:    false,
				Amount:    0,
				SettledAt: now,
			}
			delete(s.st.Reservations, id)
		}
	}
}

func (s *Store) revokeLocked(key string) {
	l := s.st.Licenses[key]
	if l == nil {
		return
	}
	l.Revoked = true
	l.Credits = 0
	l.Reserved = 0
	for id, r := range s.st.Reservations {
		if r != nil && r.Key == key {
			delete(s.st.Reservations, id)
		}
	}
}

func (s *Store) Reserve(key string, amount int, ttl time.Duration, now time.Time) (string, error) {
	if amount <= 0 || ttl <= 0 {
		return "", ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := randID()
	err := s.transactionLocked(func() error {
		s.expireLocked(now)
		l, ok := s.st.Licenses[key]
		if !ok || l == nil || l.Revoked || !now.Before(l.ExpiresAt) {
			return ErrInvalid
		}
		if l.Credits-l.Reserved < amount {
			return ErrNoCredit
		}
		l.Reserved += amount
		s.st.Reservations[id] = &Reservation{
			CreatedAt: now,
			Key:       key,
			Amount:    amount,
			Expires:   now.Add(ttl),
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) Settle(id string, commit bool) error {
	s.mu.Lock()
	var key string
	if r, ok := s.st.Reservations[id]; ok && r != nil {
		key = r.Key
	} else if done, ok := s.st.Settlements[id]; ok {
		key = done.Key
	}
	s.mu.Unlock()
	if key == "" {
		return ErrInvalid
	}
	return s.settleFor(key, id, commit, time.Now())
}

func (s *Store) settleFor(key, id string, commit bool, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if done, ok := s.st.Settlements[id]; ok {
		if done.Key == key && done.Commit == commit {
			return nil
		}
		return ErrInvalid
	}
	r, ok := s.st.Reservations[id]
	if !ok || r == nil || r.Key != key {
		return ErrInvalid
	}
	return s.transactionLocked(func() error {
		l, ok := s.st.Licenses[key]
		if !ok || l == nil {
			return ErrInvalid
		}
		if l.Reserved < r.Amount {
			return errors.New("ledger invariant violation: reserved underflow")
		}
		if commit {
			if l.Revoked || !now.Before(l.ExpiresAt) || !now.Before(s.ReservationLockedUntil(r)) {
				return ErrInvalid
			}
			if l.Credits < r.Amount {
				return errors.New("ledger invariant violation: credit underflow")
			}
			l.Reserved -= r.Amount
			l.Credits -= r.Amount
			s.st.Settlements[id] = Settlement{CreatedAt: r.CreatedAt, Key: key, Commit: true, Amount: r.Amount, SettledAt: now}
		} else {
			l.Reserved -= r.Amount
			s.st.Settlements[id] = Settlement{CreatedAt: r.CreatedAt, Key: key, Commit: false, Amount: 0, SettledAt: now}
		}
		delete(s.st.Reservations, id)
		return nil
	})
}

func (s *Store) reservationKey(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.st.Reservations[id]; ok && r != nil {
		return r.Key
	}
	return ""
}

func (s *Store) authorizedCredential(cred string, now time.Time) bool {
	if cred == "" {
		return false
	}
	if strings.HasPrefix(cred, "usa1.") {
		_, err := s.verifySession(cred, now)
		return err == nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.st.Licenses[cred]
	return ok && l != nil && !l.Revoked && now.Before(l.ExpiresAt)
}

func (s *Store) modelLicenseLocked(cred string, now time.Time) (string, error) {
	if !strings.HasPrefix(cred, "usa1.") {
		l, ok := s.st.Licenses[cred]
		if !ok || l == nil || l.Revoked || !now.Before(l.ExpiresAt) {
			return "", ErrInvalid
		}
		return cred, nil
	}
	email, err := s.verifySessionLocked(cred, now)
	if err != nil {
		return "", ErrInvalid
	}
	acct := s.st.Accounts[email]
	if acct == nil || acct.Disabled {
		return "", ErrInvalid
	}
	var bestKey string
	var bestExp time.Time
	hasActive := false
	for _, k := range acct.Licenses {
		l := s.st.Licenses[k]
		if l == nil || l.Revoked || !now.Before(l.ExpiresAt) {
			continue
		}
		hasActive = true
		avail := l.Credits - l.Reserved
		if l.Plan.Kind == "use" && l.MeterUnit == "" && l.Credits == 0 && l.Reserved == 0 {
			avail = l.Plan.Seconds
		}
		if avail > 0 {
			if bestKey == "" || l.ExpiresAt.Before(bestExp) {
				bestKey = k
				bestExp = l.ExpiresAt
			}
		}
	}
	if bestKey != "" {
		return bestKey, nil
	}
	if hasActive {
		return "", ErrNoCredit
	}
	return "", ErrInvalid
}

func (s *Store) checkSpendableLocked(cred string, now time.Time) error {
	s.expireLocked(now)
	key, err := s.modelLicenseLocked(cred, now)
	if err != nil {
		return err
	}
	l := s.st.Licenses[key]
	if l == nil || l.Revoked || !now.Before(l.ExpiresAt) {
		return ErrInvalid
	}
	avail := l.Credits - l.Reserved
	if l.Plan.Kind == "use" && l.MeterUnit == "" && l.Credits == 0 && l.Reserved == 0 {
		avail = l.Plan.Seconds
	}
	if avail <= 0 {
		return ErrNoCredit
	}
	return nil
}

func (s *Store) modelSpendable(cred string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checkSpendableLocked(cred, now)
}

func (s *Store) wakeIfSpendable(cred string, now time.Time, onSpendable func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkSpendableLocked(cred, now); err != nil {
		return err
	}
	if onSpendable != nil {
		onSpendable()
	}
	return nil
}

func (s *Store) AccountBalance(token string, now time.Time) (AccountBalance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	email, err := s.verifySessionLocked(token, now)
	if err != nil {
		return AccountBalance{}, ErrInvalid
	}
	acct := s.st.Accounts[email]
	if acct == nil || acct.Disabled {
		return AccountBalance{}, ErrInvalid
	}
	out := AccountBalance{Kind: "account", Unit: "credits", History: []CreditUsage{}, ObservedAt: now}
	for _, k := range acct.Licenses {
		l := s.st.Licenses[k]
		if l == nil || l.Revoked || !now.Before(l.ExpiresAt) {
			continue
		}
		out.Remaining += l.Credits
		out.Reserved += l.Reserved
	}
	out.Available = out.Remaining - out.Reserved
	return out, nil
}

func (s *Store) accountCreditStatus(token string, now time.Time) (AccountBalance, error) {
	return s.AccountBalance(token, now)
}

func (s *Store) RetentionRun(keepDays int, now time.Time) (int, error) {
	if keepDays <= 0 {
		return 0, nil
	}
	cutoff := now.Add(-time.Duration(keepDays) * 24 * time.Hour)
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	err := s.transactionLocked(func() error {
		for id, ts := range s.st.Webhooks {
			if ts.Before(cutoff) {
				delete(s.st.Webhooks, id)
				removed++
			}
		}
		return nil
	})
	return removed, err
}

func randID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func envInt(name string, def, minVal, maxVal int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < minVal || v > maxVal {
		return def
	}
	return v
}

// commitGraceFromEnv parses US_CREDIT_COMMIT_GRACE_SECONDS with strict overflow
// handling: default 10m, 0 allowed for legacy tests, capped at 15m (900s).
func commitGraceFromEnv() time.Duration {
	const (
		defSec = 600
		maxSec = 900
	)
	raw := strings.TrimSpace(os.Getenv("US_CREDIT_COMMIT_GRACE_SECONDS"))
	if raw == "" {
		return defSec * time.Second
	}
	if raw == "-0" {
		return 0
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return defSec * time.Second
	}
	if v < 0 {
		return defSec * time.Second
	}
	if v > maxSec {
		return maxSec * time.Second
	}
	return time.Duration(v) * time.Second
}
