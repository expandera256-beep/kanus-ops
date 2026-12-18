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
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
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
	// ErrInvalid: unknown/revoked/expired license, foreign or unknown reservation.
	ErrInvalid = errors.New("license invalid")
	// ErrNoCredit: license valid but available balance is insufficient.
	ErrNoCredit = errors.New("insufficient credit")
	// errAccountsNotReconstructed: account sessions (usa1.) are fail-closed.
	errAccountsNotReconstructed = errors.New("account sessions not reconstructed (fail-closed)")
)

// Plan is a purchasable entitlement. Kind "sub" = prompt credits, "use" = wall seconds.
type Plan struct {
	Kind    string `json:"kind,omitempty"`
	Days    int    `json:"days,omitempty"`
	Prompts int    `json:"prompts,omitempty"`
	Credits int    `json:"credits,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
}

// License is one purchased unit. The map key is the opaque license key.
type License struct {
	Key       string    `json:"-"` // in-memory convenience; the map key is authoritative
	Plan      Plan      `json:"plan"`
	Email     string    `json:"email,omitempty"` // buyer contact (PII): needed for redelivery; never logged
	OrderID   int64     `json:"order_id"`
	LineID    int64     `json:"line_id"`
	Credits   int       `json:"credits"`
	Reserved  int       `json:"reserved"`
	MeterUnit string    `json:"meter_unit,omitempty"`
	Revoked   bool      `json:"revoked"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type Reservation struct {
	CreatedAt time.Time `json:"created_at"`
	Key       string    `json:"key"`
	Amount    int       `json:"amount"`
	Expires   time.Time `json:"expires"`
}

type Settlement struct {
	CreatedAt time.Time `json:"created_at"`
	Key       string    `json:"key"`
	Commit    bool      `json:"commit"`
	Amount    int       `json:"amount"`
	SettledAt time.Time `json:"settled_at"`
}

type Refund struct {
	OrderID int64         `json:"order_id"`
	Lines   map[int64]int `json:"lines"`
}

// Mail is an outbox item. Persisted bodies hold only masked license keys.
type Mail struct {
	ID        string    `json:"id"`
	To        string    `json:"to"`
	Subject   string    `json:"subject"`
	Body      string    `json:"body"`
	OrderID   int64     `json:"order_id,omitempty"`
	OrderName string    `json:"order_name,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Attempts  int       `json:"attempts"`
	NextTry   time.Time `json:"next_try"`
	SentAt    time.Time `json:"sent_at"`
	Dead      bool      `json:"dead"`
	LastErr   string    `json:"last_err,omitempty"`
	Skipped   string    `json:"skipped,omitempty"`
}

// Account: placeholder for the (unreconstructed) account subsystem. Only the
// bcrypt hash is stored, never a password.
type Account struct {
	Email        string    `json:"email,omitempty"`
	PasswordHash string    `json:"password_hash"`
	CreatedAt    time.Time `json:"created_at"`
	Licenses     []string  `json:"licenses,omitempty"`
}

type Session struct {
	Email     string    `json:"email"`
	ExpiresAt time.Time `json:"expires_at"`
}

type state struct {
	Licenses     map[string]*License     `json:"licenses"`
	Reservations map[string]*Reservation `json:"reservations"`
	Settlements  map[string]Settlement   `json:"settlements"`
	Orders       map[string][]string     `json:"orders"`
	Cancelled    map[string]bool         `json:"cancelled"`
	Refunds      map[string]Refund       `json:"refunds"`
	Webhooks     map[string]time.Time    `json:"webhooks"`
	Outbox       []*Mail                 `json:"outbox"`
	Accounts     map[string]*Account     `json:"accounts"`
	Sessions     map[string]*Session     `json:"sessions,omitempty"`
}

func (st *state) init() {
	if st.Licenses == nil {
		st.Licenses = map[string]*License{}
	}
	if st.Reservations == nil {
		st.Reservations = map[string]*Reservation{}
	}
	if st.Settlements == nil {
		st.Settlements = map[string]Settlement{}
	}
	if st.Orders == nil {
		st.Orders = map[string][]string{}
	}
	if st.Cancelled == nil {
		st.Cancelled = map[string]bool{}
	}
	if st.Refunds == nil {
		st.Refunds = map[string]Refund{}
	}
	if st.Webhooks == nil {
		st.Webhooks = map[string]time.Time{}
	}
	if st.Accounts == nil {
		st.Accounts = map[string]*Account{}
	}
	if st.Sessions == nil {
		st.Sessions = map[string]*Session{}
	}
}

// Store is the single-writer JSON ledger (file lock + atomic rename).
type Store struct {
	mu            sync.Mutex
	path          string
	lock          *os.File
	sessionSecret string
	st            state
}

// OpenStore takes the exclusive writer lock and loads the ledger. A missing,
// empty or whitespace-only file is an empty ledger; invalid JSON is an error.
func OpenStore(path string) (*Store, error) {
	f, err := lockStore(path)
	if err != nil {
		return nil, err
	}
	s := &Store{path: path, lock: f}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		unlockStore(f)
		return nil, err
	}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &s.st); err != nil {
			unlockStore(f)
			return nil, err
		}
	}
	s.st.init()
	return s, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := unlockStore(s.lock)
	s.lock = nil
	return err
}

func (s *Store) saveLocked() error {
	if s.lock == nil {
		return errors.New("store closed")
	}
	data, err := json.Marshal(&s.st)
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err = os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return err
	}
	_ = syncStoreDir(filepath.Dir(s.path))
	return nil
}

// transactionLocked runs fn; on fn error or failed durable save the in-memory
// ledger is restored to the pre-transaction snapshot.
func (s *Store) transactionLocked(fn func() error) error {
	snap, err := json.Marshal(&s.st)
	if err != nil {
		return err
	}
	restore := func() {
		var back state
		if json.Unmarshal(snap, &back) == nil {
			back.init()
			s.st = back
		}
	}
	if err := fn(); err != nil {
		restore()
		return err
	}
	if err := s.saveLocked(); err != nil {
		restore()
		return err
	}
	return nil
}

// License returns a copy of the license.
func (s *Store) License(key string) (License, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.st.Licenses[key]
	if !ok || l == nil {
		return License{}, false
	}
	return *l, true
}

// Outbox returns copies of the queued mails.
func (s *Store) Outbox() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Mail, 0, len(s.st.Outbox))
	for _, m := range s.st.Outbox {
		out = append(out, *m)
	}
	return out
}

func validLicense(l *License, now time.Time) bool {
	return l != nil && !l.Revoked && now.Before(l.ExpiresAt)
}

// expireLocked releases reservations past their expiry. Caller persists.
func (s *Store) expireLocked(now time.Time) {
	for id, r := range s.st.Reservations {
		if now.Before(r.Expires) {
			continue
		}
		if l := s.st.Licenses[r.Key]; l != nil {
			l.Reserved = max(0, l.Reserved-r.Amount)
		}
		delete(s.st.Reservations, id)
	}
}

// revokeLocked: revoked licenses keep no spendable balance and no holds.
func (s *Store) revokeLocked(key string) {
	l := s.st.Licenses[key]
	if l == nil {
		return
	}
	l.Revoked = true
	l.Credits = 0
	l.Reserved = 0
	for id, r := range s.st.Reservations {
		if r.Key == key {
			delete(s.st.Reservations, id)
		}
	}
}

// Reserve holds amount prompt credits on a "sub" license.
func (s *Store) Reserve(key string, amount int, ttl time.Duration, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := randID()
	err := s.transactionLocked(func() error {
		s.expireLocked(now)
		l := s.st.Licenses[key]
		if !validLicense(l, now) || l.Plan.Kind != "sub" || amount <= 0 || ttl <= 0 {
			return ErrInvalid
		}
		if l.Credits-l.Reserved < amount {
			return ErrNoCredit
		}
		l.Reserved += amount
		s.st.Reservations[id] = &Reservation{CreatedAt: now, Key: key, Amount: amount, Expires: now.Add(ttl)}
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// Settle commits or releases a reservation by id (operator/test path).
func (s *Store) Settle(id string, commit bool) error {
	s.mu.Lock()
	r, ok := s.st.Reservations[id]
	key := ""
	if ok {
		key = r.Key
	} else if done, seen := s.st.Settlements[id]; seen {
		key = done.Key
	}
	s.mu.Unlock()
	if key == "" {
		return ErrInvalid
	}
	return s.settleFor(key, id, commit, time.Now())
}

// settleFor settles only a reservation owned by key. Idempotent for an
// identical repeat; any conflicting repeat is ErrInvalid.
func (s *Store) settleFor(key, id string, commit bool, now time.Time) error {
	s.mu.Lock()
	if done, ok := s.st.Settlements[id]; ok {
		s.mu.Unlock()
		if done.Key == key && done.Commit == commit {
			return nil
		}
		return ErrInvalid
	}
	r, ok := s.st.Reservations[id]
	if !ok || r.Key != key {
		s.mu.Unlock()
		return ErrInvalid
	}
	amount := 0
	if commit {
		amount = r.Amount
	}
	s.mu.Unlock()
	return s.settleAmount(key, id, amount, now)
}

// modelLicenseLocked resolves a model credential to a license key.
// Account session tokens (usa1.) are fail-closed until reconstructed.
func (s *Store) modelLicenseLocked(key string, now time.Time) (string, error) {
	if strings.HasPrefix(key, "usa1.") {
		acc, err := s.sessionAccountLocked(key, now)
		if err != nil {
			return "", ErrInvalid
		}
		firstValid := ""
		for _, k := range acc.Licenses {
			l := s.st.Licenses[k]
			if !validLicense(l, now) {
				continue
			}
			if firstValid == "" {
				firstValid = k
			}
			if l.Credits-l.Reserved > 0 || (l.Plan.Kind == "use" && l.MeterUnit == "" && l.Credits == 0 && l.Plan.Seconds > 0) {
				return k, nil
			}
		}
		if firstValid != "" {
			return firstValid, nil
		}
		return "", ErrInvalid
	}
	if !validLicense(s.st.Licenses[key], now) {
		return "", ErrInvalid
	}
	return key, nil
}

func (s *Store) authorizedCredential(key string, now time.Time) bool {
	if key == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.modelLicenseLocked(key, now)
	return err == nil
}

// modelSpendable: read-only admission check (no sweep, no write).
func (s *Store) modelSpendable(key string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.modelLicenseLocked(key, now)
	if err != nil {
		return err
	}
	l := s.st.Licenses[k]
	switch l.Plan.Kind {
	case "sub":
		if l.Credits-l.Reserved < 1 {
			return ErrNoCredit
		}
	case "use":
		avail := l.Credits - l.Reserved
		if l.MeterUnit == "" && l.Credits == 0 && l.Reserved == 0 {
			avail = l.Plan.Seconds
		}
		if avail < 1 {
			return ErrNoCredit
		}
	default:
		return ErrInvalid
	}
	return nil
}

func (s *Store) reservationKey(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.st.Reservations[id]; ok {
		return r.Key
	}
	return ""
}

func (s *Store) accountCreditStatus(token string, now time.Time) (any, error) {
	return s.AccountBalance(token, now)
}

func randID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable")
	}
	return hex.EncodeToString(b)
}

// MintKey: "us1.<random>.<check>". The check part is an HMAC tag under the
// operator's license secret (from env/config, never embedded).
func MintKey(secret string) string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable")
	}
	body := base64.RawURLEncoding.EncodeToString(b)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(body))
	return "us1." + body + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:6])
}

// envInt reads an integer env var, clamped to [lo, hi]; invalid -> def.
func envInt(name string, def, lo, hi int) int {
	v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil {
		return def
	}
	return min(hi, max(lo, v))
}


// SettleAmount commits amount (0..reserved) for reservation id owned by key and
// releases the remainder. Idempotent for identical repeats. Supports usa1. sessions.
func (s *Store) SettleAmount(key, id string, amount int, now time.Time) error {
	s.mu.Lock()
	resolved, err := s.modelLicenseLocked(key, now)
	if err != nil {
		// Even if a usa1. session expired during the 45-minute reservation TTL,
		// settle/refund idempotently against the reservation's resolved us1. key
		// when key is either that us1. key or a validly-signed session whose
		// account owns that us1. key.
		rkey := ""
		if r, ok := s.st.Reservations[id]; ok {
			rkey = r.Key
		} else if done, ok := s.st.Settlements[id]; ok {
			rkey = done.Key
		}
		if rkey != "" {
			if rkey == key {
				resolved, err = rkey, nil
			} else if strings.HasPrefix(key, "usa1.") && verifySessionTokenHMAC(s.sessionSecret, key) {
				if sess := s.st.Sessions[key]; sess != nil {
					if acc := s.st.Accounts[sess.Email]; acc != nil {
						for _, owned := range acc.Licenses {
							if owned == rkey {
								resolved, err = rkey, nil
								break
							}
						}
					}
				}
			}
		}
	}
	s.mu.Unlock()
	if err != nil || resolved == "" {
		return ErrInvalid
	}
	return s.settleAmount(resolved, id, amount, now)
}

// ReserveForCredential reserves amount credits for a license key or usa1. session.
func (s *Store) ReserveForCredential(key string, amount int, ttl time.Duration, now time.Time) (string, error) {
	s.mu.Lock()
	resolved, err := s.modelLicenseLocked(key, now)
	s.mu.Unlock()
	if err != nil {
		return "", ErrInvalid
	}
	return s.Reserve(resolved, amount, ttl, now)
}

// EntitlementView is a read-only view for downstream metered gates (e.g. imagegate).
type EntitlementView struct {
	Valid     bool
	Kind      string
	Available int
}

// LookupEntitlement resolves a license key or usa1. session into a read-only view.
func (s *Store) LookupEntitlement(key string, now time.Time) (EntitlementView, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.HasPrefix(key, "usa1.") {
		acc, err := s.sessionAccountLocked(key, now)
		if err != nil {
			return EntitlementView{}, false
		}
		avail := 0
		anyValid := false
		kind := ""
		for _, k := range acc.Licenses {
			l := s.st.Licenses[k]
			if l == nil {
				continue
			}
			if kind == "" {
				kind = l.Plan.Kind
			}
			if validLicense(l, now) {
				anyValid = true
				kind = l.Plan.Kind
				a := l.Credits - l.Reserved
				if a > 0 {
					avail += a
				}
			}
		}
		return EntitlementView{Valid: anyValid, Kind: kind, Available: avail}, true
	}
	l, ok := s.st.Licenses[key]
	if !ok || l == nil {
		return EntitlementView{}, false
	}
	avail := l.Credits - l.Reserved
	if avail < 0 {
		avail = 0
	}
	return EntitlementView{
		Valid:     validLicense(l, now),
		Kind:      l.Plan.Kind,
		Available: avail,
	}, true
}
