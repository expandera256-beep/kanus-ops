# Test Matrix — Döngü 7

| Area | UI/API wired | Race | 386 | Windows native | Label |
|---|---|---|---|---|---|
| Ask read-only mutator 403 | **bağlı** (`/api/act`) | yes | yes | NOT TESTED | PASS |
| Admin plaintext opt-in / online sync closed | **bağlı** (env gates) | yes | yes | NOT TESTED | PASS |
| Checkpoint ID + traversal | **bağlı** (`checkpoint-*`) | yes | yes | NOT TESTED | PASS |
| SSE EventSource + cancel-scope | **bağlı** (`gui.html`→`/api/events`) | yes | yes | NOT TESTED | PASS |
| Ctrl+K (no stub; model required) | **bağlı** (`inline-edit`) | yes | yes | NOT TESTED | PASS |
| Agent / Plan / Debug flows | **bağlı** (`agent-plan`/`plan-apply`/`debug-analyze`) | yes | yes | NOT TESTED | PASS |
| Diff studio + checkpoints UI | **bağlı** | yes | yes | NOT TESTED | PASS |
| SEARCH/REPLACE atomic + exact-1 | **bağlı** (`hunk-apply`) | yes | yes | NOT TESTED | PASS |
| @ autocomplete + `/api/search` box | **bağlı** | yes | yes | NOT TESTED | PASS |
| Checkers warning + test-detect | **bağlı** | yes | yes | NOT TESTED | PASS |
| MCP stdio JSON-RPC + Git panel | **bağlı** | yes | yes | NOT TESTED | PASS |
| Chat save/load/new + credit meter | **bağlı** | yes | yes | NOT TESTED | PASS |
| Windows PE `.syso` | n/a (build) | n/a | n/a | cross-build | PASS |
| WebView2 live UI | — | — | — | NOT TESTED | NOT TESTED |
| Live infra | — | — | — | — | SKIP |
| Modes A (Agent/Plan/Ask/Debug) base | **bağlı** | yes | yes | NOT TESTED | PASS |
| REA / trial / commercial fail-closed | **bağlı** (Döngü 6) | yes | yes | NOT TESTED | PASS |
