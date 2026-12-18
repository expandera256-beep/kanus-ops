# US Panel — Project State (Döngü 8)

**Date:** 2026-12-18 (Europe/Istanbul)  
**User:** Demir  
**Writable tree:** `us-panel-dev/dongu6-work/` (module `kiyas`)  
**Branch:** `dongu8-fix` (from `cursor/kanus-nihai-ac-8475` @ `427fd80` — modern GUI kept)  
**PRs #2 / #3 / #7:** left open / untouched

## Frozen originals

- `us-panel-dev/r13h/term`: **NOT FOUND** (not recreated)
- `us-panel-dev/pinned/v12` relative aggregate (`cd pinned/v12 && find . -type f | LC_ALL=C sort | xargs sha256sum | sha256sum`): `92d27f8864c7353415879b10e84df9226258b0efd04fb897228421561253ea72` (unchanged by Döngü 8)
- Repo-root path aggregate differs (`08face16…`) because `sha256sum` lines embed path prefixes — method, not content drift
- Stripping the `us-panel-dev/pinned/v12/` prefix from those lines and re-hashing recovers `92d27f88…` (same order → same digest)
- Prior handover `f4e1477c…` vs brief `92d27f88…` is **line ordering** of `find`/`sha256sum` input (locale/sort), not a path-prefix or content change; with `LC_ALL=C sort` both relative and prefix-stripped aggregates match `92d27f88…`

## Döngü 8 delivered (gaps closed)

### P0 — Ask RO + atomic Restore
- Ask: DOSYA via `askReadOnly` → disk writes 0; `render`/`conn-save`/`chat-save` → `ModeGuard.AllowWrite` 403
- `Restore(id)` → `restoreCheckpointAtomic` → `applyProposalBatch` (partial failure rolls back)

### P1 — Real model Ctrl+K / Plan / Agent / Debug
- No `US_INLINE_AFTER` / `US_PLAN_JSON` / fixed SEARCH=REPLACE stubs
- Unbound model → clear `model bağlı değil` / `[yedek·model yok]`

### P1 — GUI/API wiring
- `ResolveAtContext` injected into model prompt; Diff Studio buffer ≠ `openText`
- `chat-load` / `mcp-call` / `test-detect` GUI; multi-chat tabs JSON; live credit meter; `cancel-scope` kills terminal child

### P1 — MCP handshake
- `initialize` → `notifications/initialized` → `tools/list|call`; permission key `server/tool`

### P2 — Single build + honest handover
- See `TEST_EVIDENCE.md` / `TEST_MATRIX.md`

## Keep

- Modern minimal GUI from `427fd80` (not reverted)
- Prior P0-2/P0-3, EventSource, `/api/search`, `innerHTML=0`, proposal syntax, DetectTestRunner, Git, Windows `.syso`
