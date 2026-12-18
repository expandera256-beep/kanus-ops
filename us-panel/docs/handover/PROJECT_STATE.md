# US Panel — Project State (Döngü 6+)

**Date:** 2026-12-18 (Europe/Istanbul)  
**User:** Demir  
**Writable tree:** `us-panel-dev/dongu6-work/` (from Cycle 5 zip `us-panel-dongu5-source.zip`)  
**Branch:** `cursor/us-panel-dongu6-86b2`

## Baseline

- Cycle 5 worktree `/workspace/kanus-dongu3/us-panel-work/` was absent on the VM.
- Demir uploaded real Cycle 5 source zip; unpacked into `us-panel-dev/dongu6-work/`.
- Frozen originals: `us-panel-dev/r13h/term` **NOT FOUND**; `us-panel-dev/pinned/v12` **unchanged** (per-file SHA list aggregate `f4e1477c…8163ee8f`).

## Döngü 6+ delivered (A–G)

- **A** Agent / Plan / Ask / Debug modes with Ask fail-closed writes
- **B** `@` mentions, Ctrl+K inline diff accept/reject, Ctrl+Shift+P palette, slash commands
- **C** Incremental index + `GET /api/search` (BM25), rules (`.uspanelrules` / `.cursorrules` / `.uspanelignore`), `PackRelevantContext`
- **D** Checkpoints, SEARCH/REPLACE hunks, unified ↔ side-by-side text views
- **E** `GET /api/events` SSE (loopback/Origin 403), cancel scopes, chat compression + credit meter
- **F** MCP client skeleton (policy + timeout/size caps), checker warnings, test runner detect, safe git panel
- **G** Dark/Light + TR/EN UI, `LookupEntitlement` hybrid + 100000 cap, `/v1/image` Option A retained, `scripts/build_windows.sh` with `-X main.r13bPatchSHA`
- **REA** Tersten mühendis: `POST /api/act` `op:rea`, offline analyzers, optional external REA via `US_REA`
- **Trial scaffold** `op:trial-build` + `trials/turkdini-com/` offline deneme sitesi (canlı DNS/hosting yok)

## Acceptance (honest)

See `TEST_EVIDENCE.md`. Suite green on Linux race (**354 PASS / 0 FAIL / 4 SKIP**) + GOARCH=386 + Windows cross-build artifacts (SHA/size). Native Windows WebView2 runtime: **NOT TESTED** on this Linux VM. Live deploy: **SKIP**.
