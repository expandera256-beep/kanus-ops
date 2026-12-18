// RECONSTRUCTED — NOT ORIGINAL (Panel-ext account system upgrade, 2026-12-19)
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// AccountStatus is a non-secret snapshot for the GUI.
type AccountStatus struct {
	SignedIn       bool   `json:"signedIn"`
	Admin          bool   `json:"admin"`
	EmailHint      string `json:"emailHint,omitempty"` // masked
	Gateway        string `json:"gateway"`
	GatewayOK      bool   `json:"gatewayOK"`
	Channel        string `json:"channel"`
	CommercialReady bool  `json:"commercialReady"`
	LocalStudio    bool   `json:"localStudio"`
	HookMode       bool   `json:"hookMode"`
	SessionPresent bool   `json:"sessionPresent"`
	LocalAccounts  int    `json:"localAccounts"`
	HintTR         string `json:"hintTR"`
}

type accountSessionMeta struct {
	EmailHint string    `json:"emailHint"`
	Updated   time.Time `json:"updated"`
}

func accountSessionMetaPath() string {
	return filepath.Join(persistentAdminDir(), "account-session-meta.json")
}

func maskEmail(email string) string {
	email = normLocalEmail(email)
	at := strings.IndexByte(email, '@')
	if at <= 1 {
		return "***"
	}
	return string(email[0]) + "***" + email[at:]
}

func saveAccountSessionMeta(email string) {
	meta := accountSessionMeta{EmailHint: maskEmail(email), Updated: time.Now().UTC()}
	_ = os.MkdirAll(filepath.Dir(accountSessionMetaPath()), 0o700)
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(accountSessionMetaPath(), raw, 0o600)
}

func loadAccountSessionMeta() accountSessionMeta {
	raw, err := os.ReadFile(accountSessionMetaPath())
	if err != nil {
		return accountSessionMeta{}
	}
	var m accountSessionMeta
	_ = json.Unmarshal(raw, &m)
	return m
}

func clearAccountSessionMeta() {
	_ = os.Remove(accountSessionMetaPath())
}

func buildAccountStatus(s *session) AccountStatus {
	st := AccountStatus{
		Channel:  releaseChannel,
		HookMode: hookLicenseMode(),
		Gateway:  strings.TrimRight(activeGateway(), "/"),
	}
	st.GatewayOK = st.Gateway != "" && validateGateway(st.Gateway) == nil
	st.LocalStudio = !commercialRequired() && !hookLicenseMode()
	if s != nil {
		st.SignedIn = strings.TrimSpace(s.key) != "" || s.isAdmin()
		st.Admin = s.isAdmin()
		st.SessionPresent = len(strings.TrimSpace(s.key)) >= 32
		st.CommercialReady = s.commercialSessionReady()
		if ag := strings.TrimSpace(s.accountGateway); ag != "" {
			st.Gateway = ag
		}
	}
	meta := loadAccountSessionMeta()
	st.EmailHint = meta.EmailHint
	if f, err := loadLocalAccounts(localAccountsPath("")); err == nil {
		st.LocalAccounts = len(f.Accounts)
	}
	switch {
	case st.HookMode:
		st.HintTR = "Go lisans (us1.*) modu — hesap formu kapalı."
	case commercialRequired() && !st.CommercialReady:
		st.HintTR = "Ticari: HTTPS kapı + giriş gerekli."
	case st.SignedIn && st.Admin:
		st.HintTR = "Yerel admin oturumu açık."
	case st.SignedIn:
		st.HintTR = "Oturum açık."
	default:
		st.HintTR = "Giriş yapılmadı."
	}
	return st
}

func changeLocalPassword(email, oldPass, newPass string) error {
	email = normLocalEmail(email)
	if !validLocalEmail(email) {
		return errString("hesap: e-posta geçersiz")
	}
	if !validLocalPassword(newPass) {
		return errString("hesap: yeni parola 12–72 karakter olmalı")
	}
	localAdminMu.Lock()
	defer localAdminMu.Unlock()
	path := localAccountsPath("")
	f, err := loadLocalAccounts(path)
	if err != nil {
		return err
	}
	idx := -1
	for i := range f.Accounts {
		if normLocalEmail(f.Accounts[i].Email) == email {
			idx = i
			break
		}
	}
	if idx < 0 {
		_ = bcrypt.CompareHashAndPassword(localAdminDummyHash(), []byte(oldPass))
		return errString("hesap: kullanıcı yok")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(f.Accounts[idx].PasswordHash), []byte(oldPass)); err != nil {
		return errString("hesap: eski parola yanlış")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPass), localBcryptCost)
	if err != nil {
		return errString("hesap: hash başarısız")
	}
	f.Accounts[idx].PasswordHash = string(hash)
	return saveLocalAccounts(path, f)
}

func (g *guiServer) handleAccountExt(w http.ResponseWriter, st *panelExtState, op, text, path string) bool {
	switch op {
	case "account-status":
		writeExtNotice(g, "account-status:"+marshalExt(buildAccountStatus(g.s)))
		return true

	case "account-profile":
		status := buildAccountStatus(g.s)
		prof := map[string]any{
			"status": status,
			"ops":    []string{"account-login", "account-register", "account-logout", "account-balance", "account-status", "account-change-password"},
			"store":  "UserConfigDir/us (local-accounts.json) — git'e yazılmaz",
		}
		writeExtNotice(g, "account-profile:"+marshalExt(prof))
		return true

	case "account-change-password":
		if hookLicenseMode() || commercialRequired() {
			http.Error(w, "ticari/hook: yerel parola değişimi kapalı; HTTPS hesap kullanın", http.StatusForbidden)
			return true
		}
		var req struct {
			Email       string `json:"email"`
			OldPassword string `json:"oldPassword"`
			NewPassword string `json:"newPassword"`
		}
		if err := json.Unmarshal([]byte(text), &req); err != nil {
			http.Error(w, "account-change-password JSON geçersiz", http.StatusBadRequest)
			return true
		}
		if err := changeLocalPassword(req.Email, req.OldPassword, req.NewPassword); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		// Zero sensitive fields in notice.
		writeExtNotice(g, "hesap: parola güncellendi ("+maskEmail(req.Email)+")")
		_ = path
		return true

	case "account-remember-email":
		// Stores only masked hint after successful login (called from GUI).
		email := strings.TrimSpace(text)
		if email == "" {
			http.Error(w, "e-posta boş", http.StatusBadRequest)
			return true
		}
		saveAccountSessionMeta(email)
		writeExtNotice(g, "account-meta:"+maskEmail(email))
		return true
	}
	return false
}
