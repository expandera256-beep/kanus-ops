// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package licensesrv

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// bcryptOps counts actual bcrypt hash/compare operations (for concurrency/cancel tests).
var bcryptOps atomic.Int64

var (
	dummyHashOnce sync.Once
	dummyHashVal  []byte
)

func getDummyHash() []byte {
	dummyHashOnce.Do(func() {
		h, err := bcrypt.GenerateFromPassword([]byte("kanus-dummy-timing-equalizer-never-used"), 12)
		if err != nil {
			panic("bcrypt dummy init failed: " + err.Error())
		}
		dummyHashVal = h
	})
	return dummyHashVal
}

// AccountBalance aggregates all valid licenses owned by an account.
type AccountBalance struct {
	Kind             string    `json:"kind"`
	Remaining        int       `json:"remaining"`
	Available        int       `json:"available"`
	Reserved         int       `json:"reserved"`
	Committed        int       `json:"committed"`
	Refunded         int       `json:"refunded"`
	Licenses         int       `json:"licenses"`
	SecondsRemaining int       `json:"seconds_remaining"`
	ExpiresAt        time.Time `json:"expires_at,omitempty"`
}

// AccountModelRequest matches desktop account_client.go /account/requests schema.
type AccountModelRequest struct {
	ID      string `json:"request_id"`
	State   string `json:"state"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
}

// AccountHandler handles /account/{register,login,redeem,balance} with
// bounded bcrypt concurrency, per-account login rate limiting, and short-lived
// usa1. session tokens. No secrets are embedded.
type AccountHandler struct {
	Store         *Store
	sessionSecret string
	sessionTTL    time.Duration
	work          chan struct{}
	bcryptWait    time.Duration
	cost          int
	dummy         []byte
	acctLimit     *accountLimiter
	Now           func() time.Time
}

func NewAccountHandler(st *Store, sessionSecret string, ttl time.Duration) *AccountHandler {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	conc := envInt("US_BCRYPT_CONCURRENCY", 2, 1, 64)
	waitSec := envInt("US_BCRYPT_WAIT_SECONDS", 10, 1, 60)
	if st != nil && sessionSecret != "" {
		st.setSessionSecret(sessionSecret)
	}
	return &AccountHandler{
		Store:         st,
		sessionSecret: sessionSecret,
		sessionTTL:    ttl,
		work:          make(chan struct{}, conc),
		bcryptWait:    time.Duration(waitSec) * time.Second,
		cost:          12,
		dummy:         getDummyHash(),
		acctLimit:     newAccountLimiter(),
	}
}

func (a *AccountHandler) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func normEmail(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func (a *AccountHandler) acquireBcrypt(ctx context.Context) (func(), time.Duration, int) {
	if ctx.Err() != nil {
		return nil, 0, http.StatusRequestTimeout
	}
	start := time.Now()
	select {
	case a.work <- struct{}{}:
		if ctx.Err() != nil {
			<-a.work
			return nil, time.Since(start), http.StatusRequestTimeout
		}
		return func() { <-a.work }, time.Since(start), 0
	default:
	}
	timer := time.NewTimer(a.bcryptWait)
	defer timer.Stop()
	select {
	case a.work <- struct{}{}:
		if ctx.Err() != nil {
			<-a.work
			return nil, time.Since(start), http.StatusRequestTimeout
		}
		return func() { <-a.work }, time.Since(start), 0
	case <-ctx.Done():
		return nil, time.Since(start), http.StatusRequestTimeout
	case <-timer.C:
		return nil, time.Since(start), http.StatusServiceUnavailable
	}
}

func (a *AccountHandler) writeBusy(w http.ResponseWriter, waited time.Duration) {
	w.Header().Set("Retry-After", "5")
	w.Header().Set("X-US-Queue-Wait-Ms", strconv.FormatInt(waited.Milliseconds(), 10))
	w.Header().Set(hdrQueueDepth, strconv.Itoa(len(a.work)))
	w.Header().Set(hdrQueueLimit, strconv.Itoa(cap(a.work)))
	accountJSON(w, http.StatusServiceUnavailable, map[string]string{
		"status": "busy",
		"error":  "unavailable",
	})
}

func (a *AccountHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		accountError(w, http.StatusServiceUnavailable)
		return
	}
	switch r.URL.Path {
	case "/account/register":
		if r.Method != http.MethodPost {
			accountError(w, http.StatusMethodNotAllowed)
			return
		}
		a.handleRegister(w, r)
	case "/account/login":
		if r.Method != http.MethodPost {
			accountError(w, http.StatusMethodNotAllowed)
			return
		}
		a.handleLogin(w, r)
	case "/account/redeem":
		if r.Method != http.MethodPost {
			accountError(w, http.StatusMethodNotAllowed)
			return
		}
		a.handleRedeem(w, r)
	case "/account/balance":
		if r.Method != http.MethodPost && r.Method != http.MethodGet {
			accountError(w, http.StatusMethodNotAllowed)
			return
		}
		a.handleBalance(w, r)
	case "/account/requests":
		if r.Method != http.MethodPost && r.Method != http.MethodGet {
			accountError(w, http.StatusMethodNotAllowed)
			return
		}
		a.handleRequests(w, r)
	default:
		http.NotFound(w, r)
	}
}

func decodeAccountBody(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 8192))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func (a *AccountHandler) handleRegister(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		License  string `json:"license,omitempty"`
	}
	if err := decodeAccountBody(r, &in); err != nil {
		accountError(w, http.StatusBadRequest)
		return
	}
	email := normEmail(in.Email)
	if !strings.Contains(email, "@") || len(email) < 3 || len(email) > 254 {
		accountError(w, http.StatusBadRequest)
		return
	}
	if len(in.Password) < 8 || len(in.Password) > 72 {
		accountError(w, http.StatusBadRequest)
		return
	}
	release, waited, code := a.acquireBcrypt(r.Context())
	if code != 0 {
		if code == http.StatusServiceUnavailable {
			a.writeBusy(w, waited)
			return
		}
		accountError(w, code)
		return
	}
	bcryptOps.Add(1)
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), a.cost)
	release()
	if err != nil {
		accountError(w, http.StatusBadRequest)
		return
	}
	now := a.now()
	lic := strings.TrimSpace(in.License)
	if err := a.Store.registerAccount(email, string(hash), lic, now); err != nil {
		if errors.Is(err, ErrInvalid) {
			accountError(w, http.StatusBadRequest)
			return
		}
		accountError(w, http.StatusConflict)
		return
	}
	accountJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *AccountHandler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		License  string `json:"license,omitempty"`
	}
	if err := decodeAccountBody(r, &in); err != nil {
		accountError(w, http.StatusBadRequest)
		return
	}
	email := normEmail(in.Email)
	if email == "" || in.Password == "" || len(in.Password) > 72 {
		accountError(w, http.StatusUnauthorized)
		return
	}
	now := a.now()
	if blocked, secs := a.acctLimit.blocked(email, now); blocked {
		w.Header().Set("Retry-After", retryAfterSeconds(secs))
		w.Header().Set(hdrQueueDepth, strconv.Itoa(len(a.work)))
		w.Header().Set(hdrQueueLimit, strconv.Itoa(cap(a.work)))
		accountError(w, http.StatusTooManyRequests)
		return
	}
	release, waited, code := a.acquireBcrypt(r.Context())
	if code != 0 {
		if code == http.StatusServiceUnavailable {
			a.writeBusy(w, waited)
			return
		}
		accountError(w, code)
		return
	}
	hash, exists := a.Store.accountHash(email)
	target := a.dummy
	if exists && hash != "" {
		target = []byte(hash)
	}
	bcryptOps.Add(1)
	cmpErr := bcrypt.CompareHashAndPassword(target, []byte(in.Password))
	release()

	if !exists || cmpErr != nil {
		a.acctLimit.fail(email, now)
		accountError(w, http.StatusUnauthorized)
		return
	}
	a.acctLimit.reset(email)
	tok := a.mintSessionToken()
	if err := a.Store.createSession(tok, email, now, a.sessionTTL); err != nil {
		accountError(w, http.StatusServiceUnavailable)
		return
	}
	accountJSON(w, http.StatusOK, map[string]any{
		"token":      tok,
		"session":    tok,
		"expires_at": now.Add(a.sessionTTL).UTC().Format(time.RFC3339),
	})
}

func (a *AccountHandler) mintSessionToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable")
	}
	body := base64.RawURLEncoding.EncodeToString(b)
	m := hmac.New(sha256.New, []byte(a.sessionSecret))
	m.Write([]byte(body))
	return "usa1." + body + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:8])
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
}

func (a *AccountHandler) handleRedeem(w http.ResponseWriter, r *http.Request) {
	tok := bearerToken(r)
	if !strings.HasPrefix(tok, "usa1.") {
		accountError(w, http.StatusUnauthorized)
		return
	}
	var in struct {
		License string `json:"license"`
	}
	if err := decodeAccountBody(r, &in); err != nil || strings.TrimSpace(in.License) == "" {
		accountError(w, http.StatusBadRequest)
		return
	}
	now := a.now()
	if err := a.Store.redeemLicense(tok, strings.TrimSpace(in.License), now); err != nil {
		if errors.Is(err, errUnauthorizedSession) {
			accountError(w, http.StatusUnauthorized)
			return
		}
		accountError(w, http.StatusForbidden)
		return
	}
	bal, _ := a.Store.AccountBalance(tok, now)
	accountJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"remaining":         bal.Remaining,
		"seconds_remaining": bal.SecondsRemaining,
	})
}

func (a *AccountHandler) handleBalance(w http.ResponseWriter, r *http.Request) {
	tok := bearerToken(r)
	if !strings.HasPrefix(tok, "usa1.") {
		accountError(w, http.StatusUnauthorized)
		return
	}
	bal, err := a.Store.AccountBalance(tok, a.now())
	if err != nil {
		accountError(w, http.StatusUnauthorized)
		return
	}
	accountJSON(w, http.StatusOK, bal)
}

var errUnauthorizedSession = errors.New("unauthorized session")
var errAccountExists = errors.New("account exists")

func (s *Store) registerAccount(email, passwordHash, licenseKey string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Accounts[email]; ok {
		return errAccountExists
	}
	var owned []string
	if licenseKey != "" {
		l := s.st.Licenses[licenseKey]
		if l == nil || l.Revoked {
			return ErrInvalid
		}
		if s.licenseOwnerLocked(licenseKey) != "" {
			return ErrInvalid
		}
		owned = append(owned, licenseKey)
	}
	prev := s.st.Accounts[email]
	s.st.Accounts[email] = &Account{
		Email:        email,
		PasswordHash: passwordHash,
		Licenses:     owned,
		CreatedAt:    now,
	}
	if err := s.saveLocked(); err != nil {
		if prev == nil {
			delete(s.st.Accounts, email)
		} else {
			s.st.Accounts[email] = prev
		}
		return err
	}
	return nil
}

func (s *Store) licenseOwnerLocked(licenseKey string) string {
	for email, acc := range s.st.Accounts {
		for _, k := range acc.Licenses {
			if k == licenseKey {
				return email
			}
		}
	}
	return ""
}

func (s *Store) accountHash(email string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.st.Accounts[email]
	if !ok || acc == nil {
		return "", false
	}
	return acc.PasswordHash, true
}

func (s *Store) createSession(token, email string, now time.Time, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Sessions[token] = &Session{
		Email:     email,
		ExpiresAt: now.Add(ttl),
	}
	if err := s.saveLocked(); err != nil {
		delete(s.st.Sessions, token)
		return err
	}
	return nil
}

func (s *Store) setSessionSecret(secret string) {
	s.mu.Lock()
	s.sessionSecret = secret
	s.mu.Unlock()
}

func verifySessionTokenHMAC(secret, token string) bool {
	if secret == "" {
		return false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "usa1" || parts[1] == "" || parts[2] == "" {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(parts[1]))
	want := base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:8])
	return hmac.Equal([]byte(parts[2]), []byte(want))
}

func (s *Store) sessionAccountLocked(token string, now time.Time) (*Account, error) {
	if !strings.HasPrefix(token, "usa1.") {
		return nil, errUnauthorizedSession
	}
	if !verifySessionTokenHMAC(s.sessionSecret, token) {
		return nil, errUnauthorizedSession
	}
	sess := s.st.Sessions[token]
	if sess == nil || (!sess.ExpiresAt.IsZero() && now.After(sess.ExpiresAt)) {
		return nil, errUnauthorizedSession
	}
	acc := s.st.Accounts[sess.Email]
	if acc == nil {
		return nil, errUnauthorizedSession
	}
	return acc, nil
}

func (s *Store) redeemLicense(token, licenseKey string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, err := s.sessionAccountLocked(token, now)
	if err != nil {
		return err
	}
	l := s.st.Licenses[licenseKey]
	if l == nil || l.Revoked {
		return ErrInvalid
	}
	owner := s.licenseOwnerLocked(licenseKey)
	if owner == acc.Email {
		return nil
	}
	if owner != "" {
		return ErrInvalid
	}
	acc.Licenses = append(acc.Licenses, licenseKey)
	if err := s.saveLocked(); err != nil {
		acc.Licenses = acc.Licenses[:len(acc.Licenses)-1]
		return err
	}
	return nil
}

// AccountBalance aggregates credits across all non-revoked, non-expired licenses
// owned by the session's account.
func (s *Store) AccountBalance(token string, now time.Time) (AccountBalance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, err := s.sessionAccountLocked(token, now)
	if err != nil {
		return AccountBalance{}, err
	}
	out := AccountBalance{Kind: "account"}
	ownedSet := map[string]bool{}
	for _, k := range acc.Licenses {
		l := s.st.Licenses[k]
		if l == nil || l.Revoked {
			continue
		}
		if !l.ExpiresAt.IsZero() && now.After(l.ExpiresAt) {
			continue
		}
		ownedSet[k] = true
		out.Licenses++
		out.Remaining += l.Credits
		out.Reserved += l.Reserved
		avail := l.Credits - l.Reserved
		if avail < 0 {
			avail = 0
		}
		out.Available += avail
		if l.ExpiresAt.After(out.ExpiresAt) {
			out.ExpiresAt = l.ExpiresAt
		}
		if l.Plan.Kind == "hour" && !l.ExpiresAt.IsZero() && l.ExpiresAt.After(now) {
			secs := int(l.ExpiresAt.Sub(now).Seconds())
			if secs > 0 {
				out.SecondsRemaining += secs
			}
		}
	}
	for _, st := range s.st.Settlements {
		if !ownedSet[st.Key] {
			continue
		}
		if st.Commit {
			out.Committed++
		} else {
			out.Refunded++
		}
	}
	return out, nil
}

func (a *AccountHandler) handleRequests(w http.ResponseWriter, r *http.Request) {
	tok := bearerToken(r)
	if !strings.HasPrefix(tok, "usa1.") {
		accountError(w, http.StatusUnauthorized)
		return
	}
	items, err := a.Store.AccountRequests(tok, a.now())
	if err != nil {
		accountError(w, http.StatusUnauthorized)
		return
	}
	accountJSON(w, http.StatusOK, map[string]any{"requests": items})
}

func sanitizeRequestID(id string) string {
	var b strings.Builder
	for _, c := range id {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b.WriteRune(c)
		}
		if b.Len() >= 128 {
			break
		}
	}
	out := b.String()
	if len(out) < 8 {
		out = "req-" + out + strings.Repeat("0", 8-len(out))
	}
	return out
}

// AccountRequests returns up to 20 most recent reservation/settlement records
// belonging to the authenticated account's licenses.
func (s *Store) AccountRequests(token string, now time.Time) ([]AccountModelRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, err := s.sessionAccountLocked(token, now)
	if err != nil {
		return nil, err
	}
	owned := map[string]bool{}
	for _, k := range acc.Licenses {
		owned[k] = true
	}
	items := make([]AccountModelRequest, 0)
	for id, r := range s.st.Reservations {
		if !owned[r.Key] {
			continue
		}
		created := r.CreatedAt.Unix()
		if created < 0 {
			created = 0
		}
		updated := created
		items = append(items, AccountModelRequest{
			ID:      sanitizeRequestID(id),
			State:   "reserved",
			Created: created,
			Updated: updated,
		})
	}
	for id, st := range s.st.Settlements {
		if !owned[st.Key] {
			continue
		}
		created := st.CreatedAt.Unix()
		if created < 0 {
			created = 0
		}
		updated := st.SettledAt.Unix()
		if updated < created {
			updated = created
		}
		state := "refunded"
		if st.Commit {
			state = "completed"
		}
		items = append(items, AccountModelRequest{
			ID:      sanitizeRequestID(id),
			State:   state,
			Created: created,
			Updated: updated,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Updated != items[j].Updated {
			return items[i].Updated > items[j].Updated
		}
		return items[i].ID < items[j].ID
	})
	if len(items) > 20 {
		items = items[:20]
	}
	return items, nil
}
