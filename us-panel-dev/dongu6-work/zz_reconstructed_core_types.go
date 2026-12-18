// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"strconv"
	"time"
	"unicode/utf8"
)

type workerID string

type pickItem struct {
	kind  string
	label string
	path  string
}

type projectRun struct {
	Task       string
	Root       string
	Reading    string
	Steps      string
	OrderTitle string
	OrderBody  string
	Files      []string
	Funcs      []string
	RunLine    string
	Lint       string
	Note       string
	OK         bool
	Elapsed    time.Duration
}

type modelResult struct {
	seq      int
	ok       bool
	limited  bool
	raw      string
	body     string
	partial  string
	thought  string
	elapsed  time.Duration
	provider string
	status   int
	metered    bool
	reqID      string
	warming    bool
	retryAfter string
}

type clarification struct {
	question string
	kind     string
	subject  string
	fresh    bool
	task     string
}

type jobMemory struct {
	LastTask   string
	LastFiles  []string
	LastResult string
	UpdatedAt  time.Time
}

type licenseDoc struct {
	Kind    string    `json:"kind"`
	Days    int       `json:"days,omitempty"`
	Prompts int       `json:"prompts,omitempty"`
	Credits int       `json:"credits,omitempty"`
	Seconds int       `json:"seconds,omitempty"`
	TRY     int       `json:"try,omitempty"`
	USD     int       `json:"usd,omitempty"`
	Issued  time.Time `json:"issued,omitempty"`
	Expires time.Time `json:"expires,omitempty"`
	Email   string    `json:"email,omitempty"`
}

type licenseState struct {
	Token       string    `json:"token,omitempty"`
	UsedPrompts int       `json:"used_prompts,omitempty"`
	UsedSeconds int       `json:"used_seconds,omitempty"`
	UpdatedAt   time.Time `json:"updated_at,omitempty"`
}

func itoa(n int) string { return strconv.Itoa(n) }

func clipUTF8(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}
