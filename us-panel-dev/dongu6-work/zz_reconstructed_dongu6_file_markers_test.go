// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ FILE→DOSYA normalizasyonu, 2026-12-18)
package main

import "testing"

func TestNormalizeFileMarkerLine(t *testing.T) {
	cases := map[string]string{
		"<!-- FILE index.html -->": "DOSYA index.html",
		"FILE styles.css":          "DOSYA styles.css",
		"FILE: app.js":             "DOSYA app.js",
		"# FILE css/site.css":      "DOSYA css/site.css",
		"DOSYA keep.html":          "DOSYA keep.html",
		"normal text":              "normal text",
	}
	for in, want := range cases {
		if got := normalizeFileMarkerLine(in); got != want {
			t.Fatalf("%q => %q, want %q", in, got, want)
		}
	}
}

func TestReplyHasFileBlocksFromHTMLComment(t *testing.T) {
	body := "```html\n<!-- FILE index.html -->\n<html></html>\n```\n"
	if !replyHasFileBlocks(body) {
		t.Fatal("expected FILE comment to normalize into DOSYA")
	}
	files, blocked := parseReplyFiles(t.TempDir(), body)
	if len(blocked) != 0 || len(files) != 1 || files[0].rel != "index.html" {
		t.Fatalf("files=%v blocked=%v", files, blocked)
	}
}
