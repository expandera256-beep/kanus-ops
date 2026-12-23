package licensesrv

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	bcryptOps          atomic.Int64
	defaultDummyOnce   sync.Once
	defaultDummyBcrypt []byte
)

func cost12DummyHash() []byte {
	defaultDummyOnce.Do(func() {
		defaultDummyBcrypt, _ = bcrypt.GenerateFromPassword([]byte("dummy-constant-time-sentinel"), 12)
	})
	return defaultDummyBcrypt
}

type AccountHandler struct {
	Store              *Store
	Secret             string
	SessionTTL         time.Duration
	Now                func() time.Time
	Model              *ModelProxy
	PrivacyUnavailable bool
	EraseEnabled       bool
	KeepDays           int
	AdminToken         string
	cost               int
	dummy              []byte
	work               chan struct{}
	bcryptWait         time.Duration
	acctLimit          *accountLimiter
}

func NewAccountHandler(st *Store, secret string, ttl time.Duration) *AccountHandler {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	if st != nil && secret != "" {
		st.mu.Lock()
		st.sessionSecret = secret
		st.mu.Unlock()
	}
	conc := envInt("US_BCRYPT_CONCURRENCY", 2, 1, 32)
	waitSec := envInt("US_BCRYPT_WAIT_SECONDS", 5, 1, 60)
	return &AccountHandler{
		Store:      st,
		Secret:     secret,
		SessionTTL: ttl,
		cost:       12,
		dummy:      cost12DummyHash(),
		work:       make(chan struct{}, conc),
		bcryptWait: time.Duration(waitSec) * time.Second,
		acctLimit:  newAccountLimiter(),
	}
}

func (a *AccountHandler) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *AccountHandler) issueSession(email string, now time.Time) string {
	doc := struct {
		Email string `json:"email"`
		Exp   int64  `json:"exp"`
		JTI   string `json:"jti"`
	}{
		Email: email,
		Exp:   now.Add(a.SessionTTL).Unix(),
		JTI:   randID()[:16],
	}
	raw, _ := json.Marshal(doc)
	body := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(a.Secret))
	mac.Write([]byte(body))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return "usa1." + body + "." + sig
}

func (s *Store) verifySession(token string, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.verifySessionLocked(token, now)
}

func (s *Store) verifySessionLocked(token string, now time.Time) (string, error) {
	if s.sessionSecret == "" || !strings.HasPrefix(token, "usa1.") {
		return "", ErrInvalid
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "usa1" {
		return "", ErrInvalid
	}
	mac := hmac.New(sha256.New, []byte(s.sessionSecret))
	mac.Write([]byte(parts[1]))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return "", ErrInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrInvalid
	}
	var doc struct {
		Email string `json:"email"`
		Exp   int64  `json:"exp"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Email == "" || now.Unix() >= doc.Exp {
		return "", ErrInvalid
	}
	acct := s.st.Accounts[doc.Email]
	if acct == nil || acct.Disabled {
		return "", ErrInvalid
	}
	return doc.Email, nil
}

func accountJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func accountError(w http.ResponseWriter, code int) {
	accountJSON(w, code, map[string]string{"error": http.StatusText(code)})
}

func (a *AccountHandler) acquireWork(r *http.Request) (func(), int, time.Duration) {
	start := time.Now()
	if r.Context().Err() != nil {
		return nil, 499, 0
	}
	select {
	case a.work <- struct{}{}:
		return func() { <-a.work }, 0, time.Since(start)
	default:
	}
	timer := time.NewTimer(a.bcryptWait)
	defer timer.Stop()
	select {
	case a.work <- struct{}{}:
		return func() { <-a.work }, 0, time.Since(start)
	case <-r.Context().Done():
		return nil, 499, time.Since(start)
	case <-timer.C:
		return nil, 503, time.Since(start)
	}
}

func (a *AccountHandler) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w := withBackpressure(rw, "5", func() int { return len(a.work) }, func() int { return cap(a.work) })
	w.Header().Set("Cache-Control", "no-store")
	now := a.now()
	switch r.URL.Path {
	case "/account/register":
		if r.Method != http.MethodPost {
			accountError(w, 405)
			return
		}
		var in struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			License  string `json:"license"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&in) != nil {
			accountError(w, 400)
			return
		}
		email := strings.ToLower(strings.TrimSpace(in.Email))
		if len(email) < 3 || !strings.Contains(email, "@") || len(in.Password) < 12 || len(in.Password) > 72 {
			accountError(w, 400)
			return
		}
		rel, status, waited := a.acquireWork(r)
		w.Header().Set("X-US-Queue-Wait-Ms", strconv.FormatInt(waited.Milliseconds(), 10))
		if status == 503 {
			w.Header().Set("Retry-After", "5")
			accountJSON(w, 503, map[string]string{"status": "busy", "error": "server busy"})
			return
		}
		if status != 0 {
			accountError(w, 503)
			return
		}
		bcryptOps.Add(1)
		hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), a.cost)
		rel()
		if err != nil {
			accountError(w, 500)
			return
		}
		a.Store.mu.Lock()
		err = a.Store.transactionLocked(func() error {
			if _, exists := a.Store.st.Accounts[email]; exists {
				return errors.New("exists")
			}
			var owned []string
			if in.License != "" {
				l, ok := a.Store.st.Licenses[in.License]
				if !ok || l == nil || l.Revoked || !now.Before(l.ExpiresAt) {
					return ErrInvalid
				}
				if prev := a.Store.st.LicenseOwners[in.License]; prev != "" && prev != email {
					return ErrInvalid
				}
				a.Store.st.LicenseOwners[in.License] = email
				owned = []string{in.License}
			}
			a.Store.st.Accounts[email] = &Account{
				Email:        email,
				PasswordHash: string(hash),
				Licenses:     owned,
				CreatedAt:    now,
			}
			return nil
		})
		a.Store.mu.Unlock()
		if err != nil {
			accountError(w, 400)
			return
		}
		accountJSON(w, 201, map[string]bool{"ok": true})

	case "/account/login":
		if r.Method != http.MethodPost {
			accountError(w, 405)
			return
		}
		var in struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&in) != nil {
			accountError(w, 400)
			return
		}
		email := strings.ToLower(strings.TrimSpace(in.Email))
		if email == "" || len(in.Password) > 72 {
			accountError(w, 401)
			return
		}
		if blocked, left := a.acctLimit.blocked(email, now); blocked {
			w.Header().Set("Retry-After", retryAfterSeconds(left))
			accountJSON(w, 429, map[string]string{"error": "too many failed attempts"})
			return
		}
		rel, status, waited := a.acquireWork(r)
		w.Header().Set("X-US-Queue-Wait-Ms", strconv.FormatInt(waited.Milliseconds(), 10))
		if status == 503 {
			w.Header().Set("Retry-After", "5")
			accountJSON(w, 503, map[string]string{"status": "busy", "error": "server busy"})
			return
		}
		if status != 0 {
			accountError(w, 503)
			return
		}
		a.Store.mu.Lock()
		acct := a.Store.st.Accounts[email]
		var pwHash []byte
		found := acct != nil && !acct.Disabled && acct.PasswordHash != ""
		if found {
			pwHash = []byte(acct.PasswordHash)
		} else {
			pwHash = a.dummy
		}
		a.Store.mu.Unlock()
		bcryptOps.Add(1)
		cmpErr := bcrypt.CompareHashAndPassword(pwHash, []byte(in.Password))
		rel()
		if !found || cmpErr != nil {
			a.acctLimit.fail(email, now)
			accountError(w, 401)
			return
		}
		a.acctLimit.reset(email)
		tok := a.issueSession(email, now)
		accountJSON(w, 200, map[string]string{"session": tok, "token": tok})

	case "/account/balance":
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || token == r.Header.Get("Authorization") {
			accountError(w, 401)
			return
		}
		bal, err := a.Store.AccountBalance(token, now)
		if err != nil {
			accountError(w, 401)
			return
		}
		accountJSON(w, 200, bal)

	case "/account/redeem":
		if r.Method != http.MethodPost {
			accountError(w, 405)
			return
		}
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || token == r.Header.Get("Authorization") {
			accountError(w, 401)
			return
		}
		var in struct {
			License string `json:"license"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil || in.License == "" {
			accountError(w, 400)
			return
		}
		a.Store.mu.Lock()
		err := a.Store.transactionLocked(func() error {
			email, err := a.Store.verifySessionLocked(token, now)
			if err != nil {
				return ErrInvalid
			}
			l, ok := a.Store.st.Licenses[in.License]
			if !ok || l == nil || l.Revoked || !now.Before(l.ExpiresAt) {
				return ErrInvalid
			}
			if prev := a.Store.st.LicenseOwners[in.License]; prev != "" {
				return ErrInvalid
			}
			a.Store.st.LicenseOwners[in.License] = email
			acct := a.Store.st.Accounts[email]
			acct.Licenses = append(acct.Licenses, in.License)
			return nil
		})
		a.Store.mu.Unlock()
		if err != nil {
			accountError(w, 400)
			return
		}
		bal, _ := a.Store.AccountBalance(token, now)
		accountJSON(w, 200, bal)

	case "/account/workers":
		if a.Model != nil {
			a.Model.AccountWorkers(w, r)
			return
		}
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !a.Store.authorizedCredential(token, now) {
			accountError(w, 401)
			return
		}
		accountJSON(w, 200, map[string]any{"workers": []any{}})

	case "/account/privacy/retention-run":
		if r.Method != http.MethodPost {
			accountError(w, 405)
			return
		}
		adminTok := a.AdminToken
		if adminTok == "" {
			adminTok = strings.TrimSpace(os.Getenv("US_PRIVACY_ADMIN_TOKEN"))
		}
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if adminTok == "" || auth == r.Header.Get("Authorization") || !hmac.Equal([]byte(adminTok), []byte(auth)) {
			accountError(w, 401)
			return
		}
		removed, err := a.Store.RetentionRun(a.KeepDays, now)
		if err != nil {
			accountError(w, 500)
			return
		}
		accountJSON(w, 200, map[string]any{"ok": true, "webhooksRemoved": removed})

	case "/account/privacy/erase/request", "/account/privacy/erase/confirm", "/account/privacy/preferences", "/account/privacy/export":
		if a.PrivacyUnavailable {
			w.Header().Set("Retry-After", "60")
			accountJSON(w, 503, map[string]string{"error": "privacy unavailable"})
			return
		}
		if (r.URL.Path == "/account/privacy/erase/request" || r.URL.Path == "/account/privacy/erase/confirm") && !a.EraseEnabled {
			accountError(w, 404)
			return
		}
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || token == r.Header.Get("Authorization") {
			accountError(w, 401)
			return
		}
		email, err := a.Store.verifySession(token, now)
		if err != nil {
			accountError(w, 401)
			return
		}
		accountJSON(w, 200, map[string]any{"ok": true, "account": maskEmail(email)})

	default:
		http.NotFound(w, r)
	}
}
