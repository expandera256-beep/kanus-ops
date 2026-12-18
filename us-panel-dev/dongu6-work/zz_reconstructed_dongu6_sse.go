// RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// SSEEvent is one server-sent event payload (model/plan/tool/terminal/repair).
type SSEEvent struct {
	Type string `json:"type"`
	Data any    `json:"data"`
	At   int64  `json:"at"`
}

type sseClient struct {
	ch     chan SSEEvent
	cancel context.CancelFunc
}

// SSEHub fans out events to loopback subscribers with clean unsubscribe.
type SSEHub struct {
	mu      sync.Mutex
	clients map[uint64]*sseClient
	next    atomic.Uint64
	closed  atomic.Bool
}

func NewSSEHub() *SSEHub {
	return &SSEHub{clients: map[uint64]*sseClient{}}
}

func (h *SSEHub) Subscribe(ctx context.Context) (uint64, <-chan SSEEvent, func()) {
	if h.closed.Load() {
		ch := make(chan SSEEvent)
		close(ch)
		return 0, ch, func() {}
	}
	id := h.next.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	c := &sseClient{ch: make(chan SSEEvent, 32), cancel: cancel}
	h.mu.Lock()
	h.clients[id] = c
	h.mu.Unlock()
	unsub := func() {
		h.mu.Lock()
		if cur, ok := h.clients[id]; ok {
			delete(h.clients, id)
			close(cur.ch)
		}
		h.mu.Unlock()
		cancel()
	}
	go func() {
		<-ctx.Done()
		unsub()
	}()
	return id, c.ch, unsub
}

func (h *SSEHub) Publish(ev SSEEvent) {
	if h.closed.Load() {
		return
	}
	if ev.At == 0 {
		ev.At = time.Now().UnixMilli()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.clients {
		select {
		case c.ch <- ev:
		default:
			// drop if slow consumer
		}
	}
}

func (h *SSEHub) Close() {
	if h.closed.Swap(true) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, c := range h.clients {
		c.cancel()
		close(c.ch)
		delete(h.clients, id)
	}
}

func (h *SSEHub) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

func sseOriginAllowed(r *http.Request) bool {
	if !isLoopbackHostHeader(r.Host) {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "http" || !strings.EqualFold(u.Host, r.Host) {
			return false
		}
	}
	return true
}

func (g *guiServer) eventsAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "yöntem yok", http.StatusMethodNotAllowed)
		return
	}
	if !sseOriginAllowed(r) {
		http.Error(w, "Yalnızca yerel bağlantı kabul edilir.", http.StatusForbidden)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE desteklenmiyor", http.StatusInternalServerError)
		return
	}
	if g.sse == nil {
		g.sse = NewSSEHub()
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	ctx := r.Context()
	_, ch, unsub := g.sse.Subscribe(ctx)
	defer unsub()
	fmt.Fprintf(w, "event: hello\ndata: {\"ok\":true}\n\n")
	flusher.Flush()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			raw, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, raw)
			flusher.Flush()
		}
	}
}

// CancelScope cancels model/subprocess/repair work via context.
type CancelScope struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	ctx    context.Context
}

func NewCancelScope(parent context.Context) *CancelScope {
	ctx, cancel := context.WithCancel(parent)
	return &CancelScope{ctx: ctx, cancel: cancel}
}

func (c *CancelScope) Context() context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ctx
}

func (c *CancelScope) Cancel() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
}

// ChatSession is one local multi-tab chat with JSON-serializable history.
type ChatSession struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	Mode   StudioMode `json:"mode"`
	Turns  []chatTurn `json:"turns"`
	Tokens int        `json:"tokens"`
}

// CompressChatHistory deterministically shrinks long histories under a token budget.
func CompressChatHistory(turns []chatTurn, maxTokens int) []chatTurn {
	if maxTokens <= 0 || len(turns) == 0 {
		return nil
	}
	var used int
	var out []chatTurn
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		cost := estimateTokens(t.Role + t.Text)
		if used+cost > maxTokens && len(out) > 0 {
			break
		}
		used += cost
		out = append(out, t)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// EstimateCreditFromTokens rough offline credit meter (1 credit ≈ 4k tokens).
func EstimateCreditFromTokens(tokens int) float64 {
	if tokens <= 0 {
		return 0
	}
	return float64(tokens) / 4000.0
}
