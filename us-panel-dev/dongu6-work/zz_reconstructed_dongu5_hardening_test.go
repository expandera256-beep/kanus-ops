// RECONSTRUCTED — NOT ORIGINAL (Döngü 5 geliştirme, 2026-12-18)

package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kiyas/licensesrv"
)

func TestDongu5_StartupAutoRecoversInterruptedTransaction(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a.txt")
	if err := os.WriteFile(a, []byte("original-v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := prepareProposal(root, "DOSYA a.txt\npartial-v2\nDOSYA b.txt\nsecond\n", map[string]bool{"a.txt": true}, map[string]string{"a.txt": hashContent([]byte("original-v1\n"))})
	if err != nil {
		t.Fatal(err)
	}
	var items []proposalBatchItem
	for _, f := range p.Files {
		full, err := checkProposalVersion(root, f)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, proposalBatchItem{file: f, full: full})
	}
	if err := beginTransaction(root, items); err != nil {
		t.Fatal(err)
	}
	// Simulate crash after writing first file.
	if err := os.WriteFile(a, []byte("partial-v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !pendingTransaction(root) {
		t.Fatal("expected pending transaction before enterPlace")
	}

	s := newView("q8")
	s.enterPlace(root, false)

	if pendingTransaction(root) {
		t.Fatal("expected pending transaction to be automatically recovered on enterPlace")
	}
	got, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original-v1\n" {
		t.Fatalf("expected original content restored, got %q", string(got))
	}
	if !strings.Contains(s.notice, "kurtarıldı") {
		t.Fatalf("expected recovery notice, got %q", s.notice)
	}
}

func TestDongu5_ApplyReplyFilesAtomicBatchRollbackOnFailure(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a.txt")
	b := filepath.Join(root, "b.txt")
	if err := os.WriteFile(a, []byte("old-a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("old-b\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var writeCalls atomic.Int32
	prevHook := atomicWriteTestHook
	atomicWriteTestHook = func(string) error {
		if writeCalls.Add(1) == 2 {
			return errors.New("simulated mid-batch disk failure")
		}
		return nil
	}
	t.Cleanup(func() { atomicWriteTestHook = prevHook })

	reply := "DOSYA a.txt\nnew-a\nDOSYA b.txt\nnew-b\n"
	note, blocked := applyReplyFilesCheckedVersioned(root, reply, nil, nil)
	if note != "" || len(blocked) == 0 {
		t.Fatalf("expected atomic failure, got note=%q blocked=%v", note, blocked)
	}
	gotA, _ := os.ReadFile(a)
	gotB, _ := os.ReadFile(b)
	if string(gotA) != "old-a\n" || string(gotB) != "old-b\n" {
		t.Fatalf("rollback failed: a=%q b=%q", string(gotA), string(gotB))
	}
}

func TestDongu5_PostCompletionRejectsRedirectWithoutAuthLeak(t *testing.T) {
	var leakedAuth atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leakedAuth.Store(true)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/v1/chat/completions", http.StatusTemporaryRedirect)
	}))
	defer redirector.Close()

	res := postCompletionContext(
		context.Background(),
		redirector.URL,
		"a100",
		"us1.secret-bearer-token",
		"hello",
		"sys",
		64,
		"",
		0,
		nil,
		defaultContextLimits(),
	)
	if res.ok {
		t.Fatal("3xx redirect must not succeed")
	}
	if res.status != http.StatusTemporaryRedirect {
		t.Fatalf("want status 307, got %d", res.status)
	}
	if leakedAuth.Load() {
		t.Fatal("Authorization header leaked across HTTP redirect")
	}
	if !strings.Contains(strings.ToLower(res.body), "yönlendirme") {
		t.Fatalf("expected redirect rejection message, got %q", res.body)
	}
}

func TestDongu5_GPUWarmingAndAccountClient429_503(t *testing.T) {
	// 1. Model 503 warming surfaces gpuWarmingMessage + guiSnap GPUWarming banner.
	warmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-US-GPU-State", "warming")
		w.Header().Set("Retry-After", "45")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("{\"state\":\"warming\",\"message\":\"GPU hazırlanıyor.\",\"retry_after\":45}"))
	}))
	defer warmSrv.Close()

	res := postCompletionContext(context.Background(), warmSrv.URL, "a100", "us1.test", "merhaba", "sys", 64, "", 0, nil, defaultContextLimits())
	if res.ok || !res.warming || res.status != http.StatusServiceUnavailable {
		t.Fatalf("expected warming result, got %+v", res)
	}
	if !strings.Contains(res.body, "Kredi düşülmedi") || !strings.Contains(res.body, "45") {
		t.Fatalf("unexpected warming message: %q", res.body)
	}

	s := newView("a100")
	s.setRoot(t.TempDir())
	s.applyModel(res)
	mux := guiMux(&s)
	req := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	req.Host = "127.0.0.1:4477"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("state status=%d", rec.Code)
	}
	var snap guiSnap
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if !snap.GPUWarming.Active || !strings.Contains(snap.GPUWarming.Message, "Kredi düşülmedi") {
		t.Fatalf("expected active GPUWarming in guiSnap, got %+v", snap.GPUWarming)
	}

	// 2. account_client distinguishes 429 and 503 with Retry-After.
	rateSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "12")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer rateSrv.Close()
	if _, err := accountRequest(rateSrv.URL, "login", "a@example.com", "long-password-123", ""); err == nil || !strings.Contains(err.Error(), "429") || !strings.Contains(err.Error(), "12") {
		t.Fatalf("expected 429 Retry-After error, got %v", err)
	}

	busySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer busySrv.Close()
	if _, _, err := accountBalances(busySrv.URL, "balance", strings.Repeat("a", 40), ""); err == nil || !strings.Contains(err.Error(), "503") || !strings.Contains(err.Error(), "7") {
		t.Fatalf("expected 503 Retry-After error, got %v", err)
	}
}

func TestDongu5_DesktopToLicensesrvAccountContractEndToEnd(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "store.json")
	st, err := licensesrv.OpenStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := time.Now().UTC().Truncate(time.Second)
	wh := &licensesrv.Handler{
		Store: st,
		Cfg: licensesrv.Config{
			WebhookSecret: "test-whsec-d5",
			LicenseSecret: "test-licsec-d5",
			Plans:         map[int64]licensesrv.Plan{42: {Kind: "sub", Days: 30, Prompts: 25, Credits: 25}},
			Now:           func() time.Time { return now },
		},
	}
	body := `{"id":905,"email":"u@example.com","financial_status":"paid","line_items":[{"id":1,"product_id":42,"quantity":2}]}`
	mac := hmac.New(sha256.New, []byte("test-whsec-d5"))
	mac.Write([]byte(body))
	r := httptest.NewRequest(http.MethodPost, "/webhooks/shopify/orders-paid", strings.NewReader(body))
	r.Header.Set("X-Shopify-Topic", "orders/paid")
	r.Header.Set("X-Shopify-Webhook-Id", "wh-d5-contract")
	r.Header.Set("X-Shopify-Hmac-Sha256", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	w := httptest.NewRecorder()
	wh.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("mint failed: %d %s", w.Code, w.Body.String())
	}
	rawStore, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	var dump struct {
		Orders map[string][]string `json:"orders"`
	}
	if err := json.Unmarshal(rawStore, &dump); err != nil || len(dump.Orders["905"]) != 2 {
		t.Fatalf("minted keys: %v %+v", err, dump.Orders)
	}
	key1, key2 := dump.Orders["905"][0], dump.Orders["905"][1]

	// Create one completed settlement and one active reservation for /account/requests.
	resID1, err := st.Reserve(key1, 1, 45*time.Minute, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SettleAmount(key1, resID1, 1, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Reserve(key1, 1, 45*time.Minute, now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}

	ah := licensesrv.NewAccountHandler(st, "session-secret-dongu5", 24*time.Hour)
	srv := httptest.NewServer(ah)
	defer srv.Close()

	// 1. Register via desktop accountRequest
	if _, err := accountRequest(srv.URL, "register", "u@example.com", "StrongPass123!", key1); err != nil {
		t.Fatalf("register failed: %v", err)
	}
	// 2. Login via desktop accountRequest (sends {"email","password","license":""}, expects {"session":...})
	sessTok, err := accountRequest(srv.URL, "login", "u@example.com", "StrongPass123!", "")
	if err != nil || !strings.HasPrefix(sessTok, "usa1.") {
		t.Fatalf("login failed: tok=%q err=%v", sessTok, err)
	}
	// 3. Redeem second license via desktop accountBalances (expects remaining + seconds_remaining)
	rem, secs, err := accountBalances(srv.URL, "redeem", sessTok, key2)
	if err != nil || rem != 49 || secs < 0 {
		t.Fatalf("redeem failed: rem=%d secs=%d err=%v", rem, secs, err)
	}
	// 4. Balance via desktop accountBalances
	rem2, secs2, err := accountBalances(srv.URL, "balance", sessTok, "")
	if err != nil || rem2 != 49 || secs2 < 0 {
		t.Fatalf("balance failed: rem=%d secs=%d err=%v", rem2, secs2, err)
	}
	// 5. Requests history via desktop accountRequests (POST /account/requests)
	reqs, err := accountRequests(srv.URL, sessTok)
	if err != nil || len(reqs) < 2 {
		t.Fatalf("accountRequests failed: len=%d err=%v reqs=%+v", len(reqs), err, reqs)
	}
}

func TestDongu5_OfflineGUIAndUndoRejectActions(t *testing.T) {
	// Verify gui.html has zero external CDN/font/script references.
	html := string(guiPage)
	for _, bad := range []string{"https://cdn", "http://cdn", "fonts.googleapis.com", "unpkg.com", "jsdelivr.net", "<script src=", "<link rel=\"stylesheet\""} {
		if strings.Contains(strings.ToLower(html), bad) {
			t.Fatalf("offline gui.html contains external asset reference: %s", bad)
		}
	}

	root := t.TempDir()
	f := filepath.Join(root, "hello.txt")
	if err := os.WriteFile(f, []byte("v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := newView("q8")
	s.setRoot(root)
	prop, err := prepareProposal(root, "DOSYA hello.txt\nv2\n", map[string]bool{"hello.txt": true}, map[string]string{"hello.txt": hashContent([]byte("v1\n"))})
	if err != nil {
		t.Fatal(err)
	}
	s.proposal = prop

	mux := guiMux(&s)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Reject proposal via /api/act
	resp, err := http.Post(srv.URL+"/api/act", "application/json", strings.NewReader("{\"op\":\"proposal-reject\"}"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("proposal-reject status=%d body=%s", resp.StatusCode, string(body))
	}
	if s.proposal != nil {
		t.Fatal("proposal should be cleared after proposal-reject")
	}

	// Re-apply and then Undo via /api/act
	s.proposal = prop
	resp2, err := http.Post(srv.URL+"/api/act", "application/json", strings.NewReader("{\"op\":\"proposal-apply\"}"))
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if b, _ := os.ReadFile(f); string(b) != "v2\n" {
		t.Fatalf("expected v2 after apply, got %q", string(b))
	}

	resp3, err := http.Post(srv.URL+"/api/act", "application/json", strings.NewReader("{\"op\":\"undo\"}"))
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if b, _ := os.ReadFile(f); string(b) != "v1\n" {
		t.Fatalf("expected v1 after undo, got %q", string(b))
	}
}
