// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const localTunnelKey = "us-local-tunnel"

var embeddedGatewayURL = ""

func isLoopbackGateway(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func validateGateway(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("kapı adresi boş")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return errors.New("kapı adresi geçersiz")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopbackGateway(raw) {
			return nil
		}
		return errors.New("uzak kapı yalnızca HTTPS olabilir")
	default:
		return errors.New("kapı protokolü desteklenmiyor")
	}
}

func validateEndpoint(raw string) error { return validateGateway(raw) }

func activeGateway() string {
	if hookLicenseMode() {
		return activeLicenseURL()
	}
	if raw := strings.TrimSpace(os.Getenv("US_GATEWAY_URL")); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	if commercialRequired() {
		if emb := strings.TrimRight(strings.TrimSpace(embeddedGatewayURL), "/"); emb != "" {
			return emb
		}
		return defaultCommercialGateway()
	}
	if emb := strings.TrimRight(strings.TrimSpace(embeddedGatewayURL), "/"); emb != "" {
		return emb
	}
	return tunnelURL
}

func doorBases() []string {
	base := activeGateway()
	if base == "" {
		return nil
	}
	return []string{base}
}

var doorList = doorBases

func licenseSecret() string {
	if hookLicenseMode() {
		return ""
	}
	return strings.TrimSpace(os.Getenv("US_LICENSE_SECRET"))
}

func parseLicense(token string, now time.Time) (licenseDoc, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return licenseDoc{}, errors.New("lisans boş")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "us1" || parts[1] == "" || parts[2] == "" {
		return licenseDoc{}, errors.New("lisans biçimi geçersiz")
	}
	if hookLicenseMode() {
		return licenseDoc{Kind: "sub"}, nil
	}
	sec := licenseSecret()
	if sec == "" {
		return licenseDoc{}, errors.New("lisans anahtarı doğrulanamadı")
	}
	m := hmac.New(sha256.New, []byte(sec))
	m.Write([]byte(parts[1]))
	want := base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	if !hmac.Equal([]byte(parts[2]), []byte(want)) && !hmac.Equal([]byte(parts[2]), []byte(base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:6]))) {
		return licenseDoc{}, errors.New("lisans imzası geçersiz")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return licenseDoc{}, errors.New("lisans gövdesi okunamadı")
	}
	var doc licenseDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return licenseDoc{}, errors.New("lisans belgesi bozuk")
	}
	if !doc.Expires.IsZero() && now.After(doc.Expires) {
		return doc, errors.New("lisans süresi doldu")
	}
	return doc, nil
}

type creditGate struct {
	base     string
	required bool
}

func (s *session) isAdmin() bool {
	if hookLicenseMode() || commercialRequired() {
		return false
	}
	return s.admin
}

func (s *session) commercialOn() bool {
	if commercialRequired() || hookLicenseMode() {
		return true
	}
	return strings.TrimSpace(os.Getenv("US_REQUIRE_COMMERCIAL")) == "1"
}

func (s *session) creditGateway() creditGate {
	if hookLicenseMode() {
		return creditGate{base: activeLicenseURL(), required: false}
	}
	return creditGate{base: activeGateway(), required: s.commercialOn()}
}

func (s *session) modelKey() string {
	if hookLicenseMode() {
		if hookTokenPresent(s.ledger.Token) {
			return strings.TrimSpace(s.ledger.Token)
		}
		return ""
	}
	if commercialRequired() {
		// Paid customer session only — local admin / owner unlimited bridge never elevates.
		if s.paidCustomerSessionReady() {
			return strings.TrimSpace(s.key)
		}
		return ""
	}
	if s.accountGateway != "" && s.accountGateway == strings.TrimRight(activeGateway(), "/") && strings.TrimSpace(s.key) != "" {
		return strings.TrimSpace(s.key)
	}
	if strings.TrimSpace(s.key) != "" {
		return strings.TrimSpace(s.key)
	}
	if env := strings.TrimSpace(os.Getenv("US_KEY")); env != "" {
		return env
	}
	return ""
}

func (s *session) licenseBlock(now time.Time) string {
	if hookLicenseMode() {
		if !hookTokenPresent(s.ledger.Token) {
			return "Lisans anahtarı girilmedi (us1.*)."
		}
		return ""
	}
	if commercialRequired() {
		if !s.paidCustomerSessionReady() {
			return "Ticari sürüm için aktif sunucuda hesap girişi gereklidir."
		}
		return ""
	}
	if s.commercialOn() && !s.isAdmin() {
		if s.accountGateway != "" && s.accountGateway == strings.TrimRight(activeGateway(), "/") && strings.TrimSpace(s.key) != "" {
			return ""
		}
		if _, err := parseLicense(s.ledger.Token, now); err != nil {
			return "Geçerli lisans veya hesap oturumu gerekli."
		}
	}
	return ""
}

func (s *session) acceptLicense(token string, now time.Time) string {
	token = strings.TrimSpace(token)
	if hookLicenseMode() {
		if !hookTokenPresent(token) {
			return "Geçersiz lisans anahtarı biçimi."
		}
		s.ledger.Token = token
		s.ledger.UpdatedAt = now
		s.saveLicenseLedger()
		s.licenseNote = "Lisans kaydedildi."
		return s.licenseNote
	}
	doc, err := parseLicense(token, now)
	if err != nil {
		return "Lisans reddedildi: " + err.Error()
	}
	s.ledger.Token = token
	s.ledger.UpdatedAt = now
	s.saveLicenseLedger()
	s.licenseNote = "Lisans kaydedildi" + priceNote(doc) + "."
	return s.licenseNote
}

func (s *session) saveLicenseLedger() {
	path := strings.TrimSpace(os.Getenv("US_LICENSE_LEDGER"))
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if raw, err := json.MarshalIndent(s.ledger, "", "  "); err == nil {
		_ = os.WriteFile(path, raw, 0o600)
	}
}

func (s *session) allowanceLine(now time.Time) string {
	if hookLicenseMode() {
		if hookTokenPresent(s.ledger.Token) {
			return "Go lisans anahtarı kayıtlı (uzak sunucu doğrular)."
		}
		return "Go lisans anahtarı bekleniyor."
	}
	if s.commercialSessionReady() {
		return "Hesap oturumu aktif."
	}
	if doc, err := parseLicense(s.ledger.Token, now); err == nil {
		if doc.Kind == "use" {
			left := doc.Seconds - s.ledger.UsedSeconds
			if left < 0 {
				left = 0
			}
			return fmt.Sprintf("Saatlik lisans: %d sn kaldı.", left)
		}
		return fmt.Sprintf("Abonelik lisansı: %d istem.", doc.Prompts)
	}
	return "Lisans kayıtlı değil."
}

