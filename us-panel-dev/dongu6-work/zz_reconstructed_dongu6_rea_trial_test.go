// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ REA + turkdini deneme, 2026-12-18)

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDongu6_REAPromptTurkishAndOffline(t *testing.T) {
	t.Setenv("US_REA_OFFLINE", "1")
	t.Setenv("US_REA", "")
	if !reaPrompt("tersten incele") || !reaPrompt("rea app.js") {
		t.Fatal("prompt detect")
	}
	root := t.TempDir()
	js := filepath.Join(root, "app.js")
	_ = os.WriteFile(js, []byte("function toplam(a,b){return a+b}\nfetch('https://example.com')\n"), 0o644)
	note := runREA(root, "app.js", "tersten incele")
	if !strings.Contains(note, "REA (çevrimdışı") || !strings.Contains(note, "JavaScript") {
		t.Fatal(note)
	}
	if strings.Contains(note, "function toplam") {
		t.Fatal("source body must not leak into report raw")
	}
}

func TestDongu6_REAActOpUsesOpenPath(t *testing.T) {
	t.Setenv("US_REA_OFFLINE", "1")
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "x.js"), []byte("const x = 1;\n"), 0o644)
	s := newView("q8")
	s.root = root
	s.openPath = "x.js"
	mux := guiMux(&s)
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"rea","text":"tersten incele","path":"x.js"}`))
	req.Host = "127.0.0.1:4477"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var snap map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &snap)
	rea, _ := snap["rea"].(string)
	if !strings.Contains(rea, "çevrimdışı") && !strings.Contains(rea, "JavaScript") && !strings.Contains(rea, "x.js") {
		// offline report mentions file name
		if !strings.Contains(rea, "x.js") && !strings.Contains(rea, "REA") {
			t.Fatalf("rea=%q", rea)
		}
	}
}

func TestDongu6_TurkdiniTrialScaffoldAndServe(t *testing.T) {
	root := t.TempDir()
	s := newView("q8")
	s.root = root
	msg := s.buildTrialSite("turkdini.com")
	if !strings.Contains(msg, "http://127.0.0.1:") {
		t.Fatalf("msg=%q", msg)
	}
	index := filepath.Join(root, "trials", "turkdini-com", "index.html")
	raw, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	if !strings.Contains(body, "Türk Dini") || !strings.Contains(body, trialAliveMark) {
		t.Fatal(body[:200])
	}
	if !strings.Contains(body, "canlı DNS yok") && !strings.Contains(body, "canlı hosting/DNS yoktur") {
		// footer or support line
		if !strings.Contains(strings.ToLower(body), "dns") {
			t.Fatal("expected offline disclaimer")
		}
	}
	// HTTP smoke via panel act
	mux := guiMux(&s)
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"trial-build","text":"turkdini.com"}`))
	req.Host = "127.0.0.1:4477"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestDongu6_AskBlocksTrialBuild(t *testing.T) {
	s := newView("q8")
	s.root = t.TempDir()
	mux := guiMux(&s)
	// set ask mode
	reqMode := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"set-mode","text":"ask"}`))
	reqMode.Host = "127.0.0.1:4477"
	reqMode.Header.Set("Content-Type", "application/json")
	wMode := httptest.NewRecorder()
	mux.ServeHTTP(wMode, reqMode)
	req := httptest.NewRequest(http.MethodPost, "/api/act", strings.NewReader(`{"op":"trial-build","text":"turkdini.com"}`))
	req.Host = "127.0.0.1:4477"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("want 403 got %d %s", w.Code, w.Body.String())
	}
}
