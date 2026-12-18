// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ kalıcı/online admin, 2026-12-18)
package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	localAdminCredsFile    = "admin-credentials.txt"
	localAdminMinPass      = 12
	localAdminMaxPass      = 72
)

// localAccountFile is the durable credential store under UserConfigDir/us
// (shared across every panel build/version). Passwords are bcrypt hashes only.
type localAccountFile struct {
	Version  int               `json:"version"`
	Accounts []localAccountRec `json:"accounts"`
	Online   localOnlineMeta   `json:"online,omitempty"`
	Updated  time.Time         `json:"updated"`
}

type localOnlineMeta struct {
	Gateway   string    `json:"gateway,omitempty"`
	SyncedAt  time.Time `json:"synced_at,omitempty"`
	LastError string    `json:"last_error,omitempty"`
	OK        bool      `json:"ok,omitempty"`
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

// persistentAdminDir is shared by every EXE/version on this machine.
func persistentAdminDir() string {
	if d := strings.TrimSpace(os.Getenv("US_ADMIN_DIR")); d != "" {
		return d
	}
	dir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return filepath.Join(".", ".uspanel")
	}
	return filepath.Join(dir, "us")
}

func localAccountsPath(_ string) string {
	return filepath.Join(persistentAdminDir(), localAdminFileName)
}

func localAdminCredentialsPath() string {
	return filepath.Join(persistentAdminDir(), localAdminCredsFile)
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

func migrateProjectAdminIfNeeded(projectRoot string) {
	projectRoot = strings.TrimSpace(projectRoot)
	if projectRoot == "" {
		return
	}
	legacy := filepath.Join(projectRoot, ".uspanel", localAdminFileName)
	dest := localAccountsPath("")
	if _, err := os.Stat(dest); err == nil {
		return
	}
	raw, err := os.ReadFile(legacy)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(dest), 0o700)
	_ = os.WriteFile(dest, raw, 0o600)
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
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func mintLocalSessionToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "usa1." + hex.EncodeToString(buf), nil
}

// writeAdminCredentialsFile writes plaintext credentials only when the explicit
// developer opt-in US_ADMIN_PLAINTEXT_CREDS=1 is set. Default: never write plaintext.
func writeAdminCredentialsFile(email, password string) error {
	if strings.TrimSpace(os.Getenv("US_ADMIN_PLAINTEXT_CREDS")) != "1" {
		return nil
	}
	path := localAdminCredentialsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	body := fmt.Sprintf(
		"WARNING=plaintext-opt-in-US_ADMIN_PLAINTEXT_CREDS\nemail=%s\npassword=%s\nstore=%s\nscope=persistent-across-versions\nnote=DEV ONLY — do not ship as artifact\n",
		email, password, localAccountsPath(""),
	)
	return os.WriteFile(path, []byte(body), 0o600)
}

func findAdminLocked(f localAccountFile) *localAccountRec {
	for i := range f.Accounts {
		if f.Accounts[i].Role == "admin" {
			return &f.Accounts[i]
		}
	}
	return nil
}

// BootstrapLocalAdmin creates the first admin when the store is empty.
func BootstrapLocalAdmin(root, email, password string) (string, string, error) {
	migrateProjectAdminIfNeeded(root)
	localAdminMu.Lock()
	defer localAdminMu.Unlock()

	path := localAccountsPath(root)
	f, err := loadLocalAccounts(path)
	if err != nil {
		return "", "", err
	}
	if a := findAdminLocked(f); a != nil {
		return "", "", errors.New("kalıcı admin zaten var: " + a.Email)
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
	if generated {
		_ = writeAdminCredentialsFile(email, password)
		return email, password, nil
	}
	_ = writeAdminCredentialsFile(email, password)
	return email, "", nil
}

// EnsurePersistentAdmin guarantees an admin exists for every version on this machine.
// Returns email, plaintext password (only when newly created), created flag, error.
func EnsurePersistentAdmin(projectRoot string) (email, password string, created bool, err error) {
	migrateProjectAdminIfNeeded(projectRoot)
	localAdminMu.Lock()
	path := localAccountsPath("")
	f, err := loadLocalAccounts(path)
	if err != nil {
		localAdminMu.Unlock()
		return "", "", false, err
	}
	if a := findAdminLocked(f); a != nil {
		localAdminMu.Unlock()
		return a.Email, "", false, nil
	}
	localAdminMu.Unlock()
	email, password, err = BootstrapLocalAdmin(projectRoot, localAdminEmailDefault, "")
	if err != nil {
		// race: another process created it
		if strings.Contains(err.Error(), "zaten var") {
			return localAdminEmailDefault, "", false, nil
		}
		return "", "", false, err
	}
	return email, password, true, nil
}

// SyncAdminOnline registers the durable admin against a remote HTTPS gateway.
// Default closed: requires US_ADMIN_ONLINE_SYNC=1. Loopback/empty → local-only.
// 409 / "reddedildi" is NOT treated as success.
func SyncAdminOnline(email, password string) (string, error) {
	if hookLicenseMode() || commercialRequired() {
		return "hook/commercial: skip", nil
	}
	if strings.TrimSpace(os.Getenv("US_ADMIN_ONLINE_SYNC")) != "1" {
		return "online sync kapalı (US_ADMIN_ONLINE_SYNC≠1)", nil
	}
	gw := strings.TrimSpace(os.Getenv("US_GATEWAY_URL"))
	if gw == "" {
		gw = strings.TrimSpace(embeddedGatewayURL)
	}
	gw = strings.TrimRight(gw, "/")
	if gw == "" || isLoopbackGateway(gw) {
		return "offline/loopback: local-only", nil
	}
	if err := validateGateway(gw); err != nil {
		return "", err
	}
	if !strings.HasPrefix(strings.ToLower(gw), "https://") {
		return "", errors.New("online admin yalnız HTTPS kapıda")
	}
	_, err := accountRequest(gw, "register", email, password, "")
	meta := localOnlineMeta{Gateway: gw, SyncedAt: time.Now().UTC()}
	if err != nil {
		msg := err.Error()
		meta.OK = false
		meta.LastError = truncateRunes(msg, 120)
		_ = patchOnlineMeta(meta)
		return "", err
	}
	meta.OK = true
	_ = patchOnlineMeta(meta)
	return "online: admin kaydı tamam", nil
}

func patchOnlineMeta(meta localOnlineMeta) error {
	localAdminMu.Lock()
	defer localAdminMu.Unlock()
	path := localAccountsPath("")
	f, err := loadLocalAccounts(path)
	if err != nil {
		return err
	}
	f.Online = meta
	return saveLocalAccounts(path, f)
}

func registerLocalAccount(root, email, password string) (role string, err error) {
	migrateProjectAdminIfNeeded(root)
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
	if findAdminLocked(f) == nil {
		role = "admin"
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
	migrateProjectAdminIfNeeded(root)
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

func isPersistentAdminEmail(email string) bool {
	email = normLocalEmail(email)
	path := localAccountsPath("")
	f, err := loadLocalAccounts(path)
	if err != nil {
		return email == localAdminEmailDefault
	}
	if a := findAdminLocked(f); a != nil {
		return a.Email == email
	}
	return email == localAdminEmailDefault
}

func preferLocalAccountAuth() bool {
	if hookLicenseMode() || commercialRequired() {
		return false
	}
	gw := strings.TrimSpace(activeGateway())
	if gw == "" || isLoopbackGateway(gw) {
		return true
	}
	if strings.TrimSpace(os.Getenv("US_GATEWAY_URL")) == "" && strings.TrimSpace(embeddedGatewayURL) == "" {
		return true
	}
	return false
}

func (s *session) applyLocalSession(email, role, token string) {
	s.key = token
	s.accountGateway = "http://127.0.0.1:4477"
	s.admin = role == "admin"
	saveAccountSessionMeta(email)
	if s.admin {
		s.notice = "Admin girişi yapıldı: " + email
	} else {
		s.notice = "Hesap girişi yapıldı: " + email
	}
	s.noteLog("hesap", s.notice)
}

func (s *session) clearLocalSession() {
	s.key = ""
	s.admin = false
	s.accountGateway = ""
	s.accountHistory = nil
	clearAccountSessionMeta()
	s.notice = "Hesap oturumu kapatıldı."
	s.noteLog("hesap", s.notice)
}

func (s *session) ensureAdminReady() {
	if hookLicenseMode() || commercialRequired() {
		// Commercial desktop never auto-mints a local admin bypass.
		if commercialRequired() {
			if note := s.commercialFriendlyNotice(); note != "" && strings.TrimSpace(s.notice) == "" {
				s.notice = note
			}
		}
		return
	}
	email, pass, created, err := EnsurePersistentAdmin(s.root)
	if err != nil {
		s.notice = "Admin hazırlığı: " + err.Error()
		return
	}
	if !created {
		return
	}
	note, syncErr := SyncAdminOnline(email, pass)
	if syncErr != nil {
		s.notice = "Kalıcı admin oluşturuldu (" + email + "); online: " + syncErr.Error()
	} else {
		s.notice = "Kalıcı admin oluşturuldu (" + email + "); " + note
	}
	s.noteLog("hesap", s.notice)
}

func (s *session) handleAccountOp(op, email, password, license string) {
	if hookLicenseMode() {
		s.notice = "Bu sürümde Python hesap işlemleri kapalıdır."
		return
	}
	if commercialRequired() && op != "account-logout" && !commercialAccountOpsAllowed() {
		s.notice = "Ticari sürüm: önce geçerli HTTPS kapı adresini kaydedin, sonra giriş/kayıt yapın."
		return
	}
	switch op {
	case "account-logout":
		s.clearLocalSession()
		return
	case "account-register":
		if commercialRequired() {
			// Commercial: remote HTTPS only (no local admin elevation).
			if _, err := accountRequest(activeGateway(), "register", email, password, license); err != nil {
				s.notice = err.Error()
				return
			}
			s.notice = "Hesap açıldı. Giriş yapın."
			s.noteLog("hesap", s.notice)
			return
		}
		// Dev: keep a durable local copy so every version can authenticate offline.
		role, err := registerLocalAccount(s.root, email, password)
		if err != nil && preferLocalAccountAuth() {
			s.notice = "Kayıt başarısız: " + err.Error()
			return
		}
		if !preferLocalAccountAuth() {
			if vErr := validateGateway(activeGateway()); vErr != nil {
				if err != nil {
					s.notice = "Kayıt başarısız: " + err.Error()
					return
				}
				s.notice = "Yerel hesap açıldı (" + role + "). Kapı yok; online atlandı."
				return
			}
			if _, rErr := accountRequest(activeGateway(), "register", email, password, license); rErr != nil {
				if err != nil {
					s.notice = rErr.Error()
					return
				}
				s.notice = "Yerel hesap açıldı (" + role + "); online: " + rErr.Error()
				return
			}
			s.notice = "Hesap açıldı (yerel+" + role + " + online). Giriş yapın."
			return
		}
		if err != nil {
			s.notice = "Kayıt başarısız: " + err.Error()
			return
		}
		s.notice = "Hesap açıldı (" + role + "). Giriş yapın."
		s.noteLog("hesap", s.notice)
		return
	case "account-login":
		if commercialRequired() {
			rtok, rErr := accountRequest(activeGateway(), "login", email, password, license)
			if rErr != nil {
				s.notice = rErr.Error()
				return
			}
			s.key = rtok
			s.accountGateway = strings.TrimRight(activeGateway(), "/")
			s.admin = false // commercial never elevates desktop admin
			saveAccountSessionMeta(email)
			s.notice = "Hesap girişi yapıldı."
			s.noteLog("hesap", s.notice)
			return
		}
		// Dev: prefer durable local admin (works every version / offline).
		role, tok, err := loginLocalAccount(s.root, email, password)
		if err == nil {
			s.applyLocalSession(normLocalEmail(email), role, tok)
			return
		}
		if preferLocalAccountAuth() {
			s.notice = err.Error()
			return
		}
		if vErr := validateGateway(activeGateway()); vErr != nil {
			s.notice = err.Error()
			return
		}
		rtok, rErr := accountRequest(activeGateway(), "login", email, password, license)
		if rErr != nil {
			s.notice = rErr.Error()
			return
		}
		s.key = rtok
		s.accountGateway = strings.TrimRight(activeGateway(), "/")
		s.admin = isPersistentAdminEmail(email)
		saveAccountSessionMeta(email)
		if s.admin {
			s.notice = "Online admin girişi yapıldı: " + normLocalEmail(email)
		} else {
			s.notice = "Hesap girişi yapıldı."
		}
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
		s.notice = "Uzak hesap işlemi bu derlemede sınırlı."
		return
	default:
		s.notice = "Bilinmeyen hesap işlemi."
	}
}
