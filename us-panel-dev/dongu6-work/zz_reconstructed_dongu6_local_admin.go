// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ yerel admin hesabı, 2026-12-18)
package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	localAdminEmailDefault = "admin@kanus.local"
	localAdminFileName     = "local-accounts.json"
	localAdminMinPass      = 12
	localAdminMaxPass      = 72
)

// localAccountFile is a loopback-only credential store. Never used against a
// remote commercial gateway. Passwords are bcrypt hashes only.
type localAccountFile struct {
	Version  int                `json:"version"`
	Accounts []localAccountRec  `json:"accounts"`
	Updated  time.Time          `json:"updated"`
}

type localAccountRec struct {
	Email        string    `json:"email"`
	PasswordHash string    `json:"password_hash"`
	Role         string    `json:"role"` // "admin" | "user"
	Created      time.Time `json:"created"`
}

var (
	localAdminMu    sync.Mutex
	localBcryptCost = 12
	localDummyOnce  sync.Once
	localDummyHash  []byte
)

func localAdminDummyHash() []byte {
	localDummyOnce.Do(func() {
		h, err := bcrypt.GenerateFromPassword([]byte("kanus-local-admin-timing-dummy"), bcrypt.MinCost)
		if err != nil {
			panic(err)
		}
		localDummyHash = h
	})
	return localDummyHash
}

func localAccountsPath(root string) string {
	root = strings.TrimSpace(root)
	if root == "" {
		root = "."
	}
	return filepath.Join(root, ".uspanel", localAdminFileName)
}

func loadLocalAccounts(path string) (localAccountFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return localAccountFile{Version: 1}, nil
		}
		return localAccountFile{}, err
	}
	var f localAccountFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return localAccountFile{}, err
	}
	if f.Version == 0 {
		f.Version = 1
	}
	return f, nil
}

func saveLocalAccounts(path string, f localAccountFile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f.Updated = time.Now().UTC()
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func normLocalEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validLocalEmail(email string) bool {
	email = normLocalEmail(email)
	return strings.Contains(email, "@") && len(email) >= 5 && len(email) <= 254
}

func validLocalPassword(pw string) bool {
	n := len([]byte(pw))
	return n >= localAdminMinPass && n <= localAdminMaxPass
}

func generateLocalPassword() (string, error) {
	buf := make([]byte, 18)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	// URL-safe, no padding — easy to paste into the panel.
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func mintLocalSessionToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "usa1." + hex.EncodeToString(buf), nil
}

// BootstrapLocalAdmin creates the first admin when the store is empty.
// If email/password are empty, defaults to admin@kanus.local + random password.
// Returns email, plaintext password (only on create), and error.
func BootstrapLocalAdmin(root, email, password string) (string, string, error) {
	localAdminMu.Lock()
	defer localAdminMu.Unlock()

	path := localAccountsPath(root)
	f, err := loadLocalAccounts(path)
	if err != nil {
		return "", "", err
	}
	for _, a := range f.Accounts {
		if a.Role == "admin" {
			return "", "", errors.New("yerel admin zaten var: " + a.Email)
		}
	}
	email = normLocalEmail(email)
	if email == "" {
		email = localAdminEmailDefault
	}
	if !validLocalEmail(email) {
		return "", "", errors.New("e-posta geçersiz")
	}
	generated := false
	if password == "" {
		pw, err := generateLocalPassword()
		if err != nil {
			return "", "", err
		}
		password = pw
		generated = true
	}
	if !validLocalPassword(password) {
		return "", "", errors.New("parola 12–72 bayt olmalı")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), localBcryptCost)
	if err != nil {
		return "", "", err
	}
	f.Accounts = append(f.Accounts, localAccountRec{
		Email:        email,
		PasswordHash: string(hash),
		Role:         "admin",
		Created:      time.Now().UTC(),
	})
	if err := saveLocalAccounts(path, f); err != nil {
		return "", "", err
	}
	if !generated {
		// Caller supplied password — do not echo it back.
		return email, "", nil
	}
	return email, password, nil
}

func registerLocalAccount(root, email, password string) (role string, err error) {
	localAdminMu.Lock()
	defer localAdminMu.Unlock()

	email = normLocalEmail(email)
	if !validLocalEmail(email) {
		return "", errors.New("e-posta geçersiz")
	}
	if !validLocalPassword(password) {
		return "", errors.New("parola 12–72 bayt olmalı")
	}
	path := localAccountsPath(root)
	f, err := loadLocalAccounts(path)
	if err != nil {
		return "", err
	}
	for _, a := range f.Accounts {
		if a.Email == email {
			return "", errors.New("bu e-posta zaten kayıtlı")
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), localBcryptCost)
	if err != nil {
		return "", err
	}
	role = "user"
	if len(f.Accounts) == 0 {
		role = "admin" // first local account is admin
	}
	f.Accounts = append(f.Accounts, localAccountRec{
		Email:        email,
		PasswordHash: string(hash),
		Role:         role,
		Created:      time.Now().UTC(),
	})
	if err := saveLocalAccounts(path, f); err != nil {
		return "", err
	}
	return role, nil
}

func loginLocalAccount(root, email, password string) (role, session string, err error) {
	localAdminMu.Lock()
	defer localAdminMu.Unlock()

	email = normLocalEmail(email)
	if !validLocalEmail(email) || password == "" || len(password) > localAdminMaxPass {
		return "", "", errors.New("giriş reddedildi")
	}
	path := localAccountsPath(root)
	f, err := loadLocalAccounts(path)
	if err != nil {
		return "", "", err
	}
	var rec *localAccountRec
	for i := range f.Accounts {
		if f.Accounts[i].Email == email {
			rec = &f.Accounts[i]
			break
		}
	}
	// Timing equalizer: always bcrypt even when missing.
	hash := localAdminDummyHash()
	if rec != nil {
		hash = []byte(rec.PasswordHash)
	}
	cmpErr := bcrypt.CompareHashAndPassword(hash, []byte(password))
	if cmpErr != nil || rec == nil {
		return "", "", errors.New("giriş reddedildi")
	}
	tok, err := mintLocalSessionToken()
	if err != nil {
		return "", "", err
	}
	return rec.Role, tok, nil
}

func preferLocalAccountAuth() bool {
	if hookLicenseMode() || commercialRequired() {
		return false
	}
	gw := strings.TrimSpace(activeGateway())
	if gw == "" || isLoopbackGateway(gw) {
		return true
	}
	// No remote account path configured for offline studio.
	if strings.TrimSpace(os.Getenv("US_GATEWAY_URL")) == "" && strings.TrimSpace(embeddedGatewayURL) == "" {
		return true
	}
	return false
}

func (s *session) applyLocalSession(email, role, token string) {
	s.key = token
	s.accountGateway = "http://127.0.0.1:4477"
	s.admin = role == "admin"
	if s.admin {
		s.notice = "Yerel admin girişi yapıldı: " + email
	} else {
		s.notice = "Yerel hesap girişi yapıldı: " + email
	}
	s.noteLog("hesap", s.notice)
}

func (s *session) clearLocalSession() {
	s.key = ""
	s.admin = false
	s.accountGateway = ""
	s.accountHistory = nil
	s.notice = "Hesap oturumu kapatıldı."
	s.noteLog("hesap", s.notice)
}

func (s *session) handleAccountOp(op, email, password, license string) {
	if hookLicenseMode() {
		s.notice = "Bu sürümde Python hesap işlemleri kapalıdır."
		return
	}
	switch op {
	case "account-logout":
		s.clearLocalSession()
		return
	case "account-register":
		if preferLocalAccountAuth() {
			role, err := registerLocalAccount(s.root, email, password)
			if err != nil {
				s.notice = "Kayıt başarısız: " + err.Error()
				return
			}
			s.notice = "Hesap açıldı (" + role + "). Giriş yapın."
			s.noteLog("hesap", s.notice)
			return
		}
		if err := validateGateway(activeGateway()); err != nil {
			s.notice = "Kapı ayarlanmadı; yerel kayıt için gateway boş/loopback olmalı."
			return
		}
		if _, err := accountRequest(activeGateway(), "register", email, password, license); err != nil {
			s.notice = err.Error()
			return
		}
		s.notice = "Hesap açıldı. Giriş yapın."
		return
	case "account-login":
		if preferLocalAccountAuth() {
			role, tok, err := loginLocalAccount(s.root, email, password)
			if err != nil {
				s.notice = err.Error()
				return
			}
			s.applyLocalSession(normLocalEmail(email), role, tok)
			return
		}
		if err := validateGateway(activeGateway()); err != nil {
			s.notice = "Kapı ayarlanmadı."
			return
		}
		tok, err := accountRequest(activeGateway(), "login", email, password, license)
		if err != nil {
			s.notice = err.Error()
			return
		}
		s.key = tok
		s.accountGateway = strings.TrimRight(activeGateway(), "/")
		s.admin = false
		s.notice = "Hesap girişi yapıldı."
		s.noteLog("hesap", s.notice)
		return
	case "account-balance", "account-credits", "account-redeem", "account-requests", "account-workers":
		if preferLocalAccountAuth() {
			if !s.isAdmin() && strings.TrimSpace(s.key) == "" {
				s.notice = "Önce giriş yapın."
				return
			}
			s.notice = "Yerel stüdyo: uzak bakiye/kredi yok (offline)."
			return
		}
		s.notice = "Uzak hesap işlemi bu çevrimdışı derlemede sınırlı."
		return
	default:
		s.notice = "Bilinmeyen hesap işlemi."
	}
}
