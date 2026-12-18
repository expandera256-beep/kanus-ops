// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)
// Test-only fixture helpers; no real secrets.

package licensesrv

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	wakeSecret        = "test-wake-token-not-a-real-secret"
	testSessionSecret = "test-session-secret-not-a-real-secret"
	accountPassword   = "TestPass-2026-Safe!"
	proxyInput        = `{"model":"test-model","stream":true,"max_tokens":16,"messages":[{"role":"user","content":"selam"}]}`
	goodEvents        = "data: {\"choices\":[{\"delta\":{\"content\":\"merhaba\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: [DONE]\n\n"
)

func tokenFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "wake.token")
	if err := os.WriteFile(p, []byte(wakeSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func waitState(t *testing.T, g *GPUWaker, want string) GPUStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st := g.Status(); st.State == want {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	st := g.Status()
	t.Fatalf("state=%q reason=%q, want %q", st.State, st.Reason, want)
	return st
}

func accountTestHandler(t *testing.T, st *Store) *AccountHandler {
	t.Helper()
	a := NewAccountHandler(st, testSessionSecret, time.Hour)
	a.cost = 4
	return a
}

func accountPost(a *AccountHandler, path, token string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", path, strings.NewReader(string(raw)))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}

func accountRegister(t *testing.T, a *AccountHandler, email, license string) {
	t.Helper()
	w := accountPost(a, "/account/register", "", map[string]string{
		"email":    email,
		"password": accountPassword,
		"license":  license,
	})
	if w.Code != 200 {
		t.Fatalf("register %s: %d %s", email, w.Code, w.Body.String())
	}
}

func accountLogin(t *testing.T, a *AccountHandler, email string) string {
	t.Helper()
	w := accountPost(a, "/account/login", "", map[string]string{
		"email":    email,
		"password": accountPassword,
	})
	if w.Code != 200 {
		t.Fatalf("login %s: %d %s", email, w.Code, w.Body.String())
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Token == "" {
		t.Fatalf("login decode: %v %s", err, w.Body.String())
	}
	return out.Token
}

type fakeGPU struct {
	startStatus int
	readyAfter  int32
	wakeCalls   int32
	statusCalls int32
	srv         *httptest.Server
}

func newFakeGPU(t *testing.T, startStatus int, readyAfter int32) *fakeGPU {
	t.Helper()
	f := &fakeGPU{startStatus: startStatus, readyAfter: readyAfter}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a100/start":
			atomic.AddInt32(&f.wakeCalls, 1)
			w.WriteHeader(f.startStatus)
			fmt.Fprint(w, `{"ok":true}`)
		case "/a100/status":
			n := atomic.AddInt32(&f.statusCalls, 1)
			ready := f.readyAfter > 0 && n >= f.readyAfter
			fmt.Fprintf(w, `{"model_ready":%v}`, ready)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func testWaker(t *testing.T, f *fakeGPU) *GPUWaker {
	t.Helper()
	g, err := NewGPUWaker(f.srv.URL+"/a100/start", f.srv.URL+"/a100/status", tokenFile(t), 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	g.PollMin = time.Millisecond
	g.PollMax = 2 * time.Millisecond
	g.FailCooldown = 5 * time.Millisecond
	return g
}

func proxyFixture(t *testing.T, upstream http.HandlerFunc) (*ModelProxy, *Store, string) {
	t.Helper()
	h, _ := setup(t)
	post(h, payload, sign("whsec", payload), "proxy-fix")
	key := h.Store.st.Orders["555"][0]
	srv := newModelsServer(upstream)
	t.Cleanup(srv.Close)
	p, err := NewModelProxy(h.Store, srv.URL, "", "test-model", 45*time.Minute, 1, 32)
	if err != nil {
		t.Fatal(err)
	}
	return p, h.Store, key
}

func proxyRequest(p *ModelProxy, key, body string, ctx context.Context) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)).WithContext(ctx)
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	return w
}
