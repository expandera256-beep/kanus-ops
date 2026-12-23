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
	testSessionSecret = "test-session-secret-for-unit-tests-32-bytes"
	accountPassword   = "strong-test-password-123"
	wakeSecret        = "unit-test-wake-secret-token"
	proxyInput        = `{"model":"test-model","messages":[{"role":"user","content":"hi"}],"max_tokens":64,"stream":true}`
	goodEvents        = "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
)

func accountTestHandler(t *testing.T, st *Store) *AccountHandler {
	t.Helper()
	return NewAccountHandler(st, testSessionSecret, time.Hour)
}

func accountPost(h *AccountHandler, path, token string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", path, strings.NewReader(string(raw)))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func accountRegister(t *testing.T, h *AccountHandler, email, license string) {
	t.Helper()
	w := accountPost(h, "/account/register", "", map[string]string{
		"email":    email,
		"password": accountPassword,
		"license":  license,
	})
	if w.Code != 201 {
		t.Fatalf("register %s: %d %s", email, w.Code, w.Body.String())
	}
}

func accountLogin(t *testing.T, h *AccountHandler, email string) string {
	t.Helper()
	w := accountPost(h, "/account/login", "", map[string]string{
		"email":    email,
		"password": accountPassword,
	})
	if w.Code != 200 {
		t.Fatalf("login %s: %d %s", email, w.Code, w.Body.String())
	}
	var out struct {
		Session string `json:"session"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Session == "" {
		t.Fatalf("login json: %v %s", err, w.Body.String())
	}
	return out.Session
}

func proxyRequest(p *ModelProxy, key, body string, ctx context.Context) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	return w
}

func proxyFixture(t *testing.T, handler http.HandlerFunc) (*ModelProxy, *Store, string) {
	t.Helper()
	h, _ := setup(t)
	post(h, payload, sign("whsec", payload), "pf")
	key := h.Store.st.Orders["555"][0]
	srv := newModelsServer(handler)
	t.Cleanup(srv.Close)
	p, err := NewModelProxy(h.Store, srv.URL, "", "test-model", 45*time.Minute, 2, 16)
	if err != nil {
		t.Fatal(err)
	}
	return p, h.Store, key
}

type fakeGPU struct {
	srv         *httptest.Server
	wakeCode    int
	readyAfter  int32
	wakeCalls   int32
	statusCalls int32
	tokenFile   string
}

func newFakeGPU(t *testing.T, wakeCode int, readyAfter int32) *fakeGPU {
	t.Helper()
	f := &fakeGPU{wakeCode: wakeCode, readyAfter: readyAfter}
	f.tokenFile = filepath.Join(t.TempDir(), "wake.token")
	if err := os.WriteFile(f.tokenFile, []byte(wakeSecret), 0o600); err != nil {
		t.Fatal(err)
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Wake-Token") != wakeSecret && r.Header.Get("Authorization") != "Bearer "+wakeSecret {
			http.Error(w, "auth", 401)
			return
		}
		switch r.URL.Path {
		case "/a100/start":
			atomic.AddInt32(&f.wakeCalls, 1)
			w.WriteHeader(f.wakeCode)
			_, _ = fmt.Fprint(w, `{"ok":true}`)
		case "/a100/status":
			n := atomic.AddInt32(&f.statusCalls, 1)
			ready := f.readyAfter > 0 && n >= f.readyAfter
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"model_ready":%t,"state":"running"}`, ready)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func tokenFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "wake.token")
	if err := os.WriteFile(p, []byte(wakeSecret), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func testWaker(t *testing.T, f *fakeGPU) *GPUWaker {
	t.Helper()
	t.Setenv("US_GPU_WAKE_HTTP_ALLOW", "1")
	w, err := NewGPUWaker(f.srv.URL+"/a100/start", f.srv.URL+"/a100/status", f.tokenFile, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	w.PollMin, w.PollMax = 5*time.Millisecond, 10*time.Millisecond
	return w
}

func waitState(t *testing.T, w *GPUWaker, want string) GPUStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st := w.Status()
		if st.State == want {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for state %q; got %+v", want, w.Status())
	return GPUStatus{}
}
