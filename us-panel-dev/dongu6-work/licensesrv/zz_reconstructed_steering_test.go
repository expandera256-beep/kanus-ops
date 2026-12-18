// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package licensesrv

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestSteering_SessionTokenHMACVerifiedEvenIfInMap(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st, err := OpenStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	secret := "test-hmac-secret-32-bytes-minimum!!"
	st.setSessionSecret(secret)
	if err := st.registerAccount("alice@example.com", "$2a$04$dummyhashdummyhashdummyhashdummyhashdummyhashdummyha", "", now); err != nil {
		t.Fatal(err)
	}
	// Inject a forged usa1. token directly into Sessions map (invalid HMAC signature).
	forged := "usa1.forgedpayload.badsignature"
	st.mu.Lock()
	st.st.Sessions[forged] = &Session{
		Email:     "alice@example.com",
		ExpiresAt: now.Add(24 * time.Hour),
	}
	_, err = st.sessionAccountLocked(forged, now)
	st.mu.Unlock()
	if err == nil {
		t.Fatal("forged usa1. session token with invalid HMAC MUST be rejected")
	}

	// Valid HMAC token created with issueSessionToken must succeed.
	ah := NewAccountHandler(st, secret, 24*time.Hour)
	validTok := ah.mintSessionToken()
	if err := st.createSession(validTok, "alice@example.com", now, 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	st.mu.Lock()
	acc, err := st.sessionAccountLocked(validTok, now)
	st.mu.Unlock()
	if err != nil || acc == nil || acc.Email != "alice@example.com" {
		t.Fatalf("valid HMAC session failed: err=%v acc=%+v", err, acc)
	}
}

func TestSteering_SettleAmountSucceedsAfterSessionExpiryWithinReservationTTL(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st, err := OpenStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	secret := "test-hmac-secret-32-bytes-minimum!!"
	st.setSessionSecret(secret)

	pBytes, _ := json.Marshal(map[string]any{"o": "ord-1", "p": "pro", "e": now.Add(30 * 24 * time.Hour).Unix()})
	encP := base64.RawURLEncoding.EncodeToString(pBytes)
	sig := hmac.New(sha256.New, []byte(secret))
	sig.Write([]byte(encP))
	licKey := "us1." + encP + "." + base64.RawURLEncoding.EncodeToString(sig.Sum(nil))

	st.mu.Lock()
	st.st.Licenses[licKey] = &License{
		Key:          licKey,
		Plan:         Plan{Kind: "sub", Days: 30, Credits: 100},
		ExpiresAt:    now.Add(30 * 24 * time.Hour),
		Credits:      100,
		IssuedAt:     now,
		Email:        "bob@example.com",
	}
	st.mu.Unlock()

	if err := st.registerAccount("bob@example.com", "$2a$04$dummyhashdummyhashdummyhashdummyhashdummyhashdummyha", licKey, now); err != nil {
		t.Fatal(err)
	}
	ah := NewAccountHandler(st, secret, 5*time.Minute)
	sessTok := ah.mintSessionToken()
	if err := st.createSession(sessTok, "bob@example.com", now, 5*time.Minute); err != nil {
		t.Fatal(err)
	}

	resID, err := st.ReserveForCredential(sessTok, 40, 45*time.Minute, now)
	if err != nil || resID == "" {
		t.Fatalf("reserve failed: resID=%q err=%v", resID, err)
	}

	later := now.Add(10 * time.Minute)
	if err := st.SettleAmount(sessTok, resID, 15, later); err != nil {
		t.Fatalf("SettleAmount failed after session expiry within reservation TTL: %v", err)
	}
	st.mu.Lock()
	gotCred := st.st.Licenses[licKey].Credits
	gotRes := st.st.Licenses[licKey].Reserved
	st.mu.Unlock()
	if gotCred != 85 || gotRes != 0 {
		t.Fatalf("expected credits=85 reserved=0 after partial settle(15 of 40), got credits=%d reserved=%d", gotCred, gotRes)
	}
	if err := st.SettleAmount(sessTok, resID, 15, later); err != nil {
		t.Fatalf("idempotent repeat SettleAmount failed: %v", err)
	}
}
