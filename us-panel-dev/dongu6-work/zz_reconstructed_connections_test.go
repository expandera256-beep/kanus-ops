// RECONSTRUCTED — NOT ORIGINAL
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestConnStoreCRUDSelectAndPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".uspanel-connections.json")
	cs, err := newConnStore(path)
	if err != nil {
		t.Fatal(err)
	}
	v := ConnSettings{
		Profiles: []ConnProfile{{ID: "m1", Name: "local-mcp", Kind: "mcp", URL: "http://127.0.0.1:9/mcp"}},
		Selected: "m1",
	}
	if err := cs.Save(v, nil); err != nil {
		t.Fatal(err)
	}
	cs2, err := newConnStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got := cs2.View()
	if len(got.Profiles) != 1 || got.Selected != "m1" {
		t.Fatalf("%+v", got)
	}
	if err := cs2.Select("missing"); err == nil {
		t.Fatal("missing select ok")
	}
	if err := validConnSettings(ConnSettings{Profiles: []ConnProfile{{ID: "x", Name: "x", Kind: "mcp", URL: "http://evil.example/with?q=1"}}}); err == nil {
		t.Fatal("query in URL accepted")
	}
}

func TestConnProbeHTTPInitialize(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		method, _ := req["method"].(string)
		switch method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26","serverInfo":{"name":"fixture"},"capabilities":{}}}`))
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		default:
			http.Error(w, "bad", 400)
		}
	}))
	defer srv.Close()
	cs, _ := newConnStore("")
	_ = cs.Save(ConnSettings{Profiles: []ConnProfile{{ID: "p", Name: "p", Kind: "mcp", URL: srv.URL}}}, nil)
	out, err := cs.Probe(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if out["connected"] != true || out["server"] != "fixture" {
		t.Fatalf("%v", out)
	}
	if out["tool_execution"] != false {
		t.Fatal("probe must not imply tool execution")
	}
}

func TestConnRejectsNonLocalHTTP(t *testing.T) {
	err := validConnSettings(ConnSettings{Profiles: []ConnProfile{
		{ID: "x", Name: "x", Kind: "mcp", URL: "http://example.com/mcp"},
	}})
	if err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("%v", err)
	}
}
