# Test Matrix — Döngü 8

| Area | UI/API wired | Race | 386 | Windows native | Label |
|---|---|---|---|---|---|
| Ask RO (DOSYA 0 bytes + render/conn-save/chat-save 403) | **bağlı** (`/api/act`) | yes | yes | NOT TESTED | PASS |
| Atomic checkpoint Restore + rollback | **bağlı** (`checkpoint-restore`) | yes | yes | NOT TESTED | PASS |
| Ctrl+K real model (no US_INLINE_AFTER) | **bağlı** (`inline-edit`) | yes | yes | NOT TESTED | PASS |
| Plan real model (no US_PLAN_JSON / fixed-4) | **bağlı** (`agent-plan`/`plan-apply`) | yes | yes | NOT TESTED | PASS |
| Agent real model SEARCH/REPLACE | **bağlı** (`agent-run`) | yes | yes | NOT TESTED | PASS |
| Debug real model / `[yedek·model yok]` | **bağlı** (`debug-analyze`) | yes | yes | NOT TESTED | PASS |
| @ ResolveAtContext → model prompt | **bağlı** (`context-pack`→`task`) | yes | yes | NOT TESTED | PASS |
| Diff Studio buffer ≠ openText + multi-hunk | **bağlı** (`diff-view`/`hunk-apply`) | yes | yes | NOT TESTED | PASS |
| chat-load / mcp-call / test-detect GUI | **bağlı** | yes | yes | NOT TESTED | PASS |
| Multi-chat tabs JSON + credit meter | **bağlı** | yes | yes | NOT TESTED | PASS |
| cancel-scope kills terminal child | **bağlı** | yes | yes | NOT TESTED | PASS |
| MCP initialize→initialized→tools/* + server/tool | **bağlı** | yes | yes | NOT TESTED | PASS |
| Admin plaintext opt-in / online sync closed | **bağlı** (env gates) | yes | yes | NOT TESTED | PASS |
| Checkpoint ID + traversal | **bağlı** | yes | yes | NOT TESTED | PASS |
| SSE EventSource | **bağlı** (`gui.html`→`/api/events`) | yes | yes | NOT TESTED | PASS |
| SEARCH/REPLACE atomic + exact-1 | **bağlı** | yes | yes | NOT TESTED | PASS |
| @ autocomplete + `/api/search` | **bağlı** | yes | yes | NOT TESTED | PASS |
| Checkers + DetectTestRunner | **bağlı** | yes | yes | NOT TESTED | PASS |
| Git panel | **bağlı** | yes | yes | NOT TESTED | PASS |
| Windows PE `.syso` | n/a (build) | n/a | n/a | cross-build | PASS |
| WebView2 live UI | — | — | — | NOT TESTED | NOT TESTED |
| Live infra | — | — | — | — | SKIP |
| Modes A (Agent/Plan/Ask/Debug) base | **bağlı** | yes | yes | NOT TESTED | PASS |
| REA / trial / commercial fail-closed | **bağlı** | yes | yes | NOT TESTED | PASS |
| Modern GUI (`427fd80`) kept | **bağlı** (`gui.html`) | n/a | n/a | NOT TESTED | PASS |
