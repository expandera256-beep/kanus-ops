# US Panel — Project State (Döngü 7)

**Date:** 2026-12-18 (Europe/Istanbul)  
**User:** Demir  
**Writable tree:** `us-panel-dev/dongu6-work/` (module `kiyas`)  
**Branch:** `cursor/us-panel-dongu7-ecd3` (from `cursor/us-panel-dongu6-86b2` @ `adb4a178`)  
**PR #2:** left open / untouched (Döngü 6 worker owns it)

## Frozen originals

- `us-panel-dev/r13h/term`: **NOT FOUND** (not recreated)
- `us-panel-dev/pinned/v12` relative-path aggregate SHA-256: `f4e1477c033edb4427feb70099aa589186918f78fcce070ea408c6638163ee8f` (before == after Döngü 7)
- Repo-root path aggregate differs (`e3077487…`) because `sha256sum` lines embed path strings — method, not content drift
- Brief’s older digest `92d27f88…` does not match any file/aggregate in this archive copy (likely prior tree or different aggregation)

## Döngü 7 delivered

### P0 Security (wired + tested)
- Ask mode fail-closed on `proposal-apply` / `undo` / `run` / `save` / `terminal-start` (allowlist) / hunk+checkpoint mutate → **403**
- Admin plaintext credentials opt-in only (`US_ADMIN_PLAINTEXT_CREDS=1`); `SyncAdminOnline` default closed (`US_ADMIN_ONLINE_SYNC=1`); 409/reddedildi not success
- Checkpoint `Restore(id)` validates `^[0-9TZ]+-[0-9a-f]{12}$` and rejects `../` `/` `\`

### P1 End-to-end wiring (gui.html → `/api/act` / `/api/events`)
See wired column in `TEST_MATRIX.md`. Features without GUI/API wiring are **not** reported as done.

### P2 Packaging
- `go-winres simply` → `rsrc_windows_{amd64,386}.syso` (icon + VERSIONINFO + gui/asInvoker/PerMonitorV2)
- `scripts/build_windows.sh` + commercial rebuild with updated SHA/size under `evidence/windows-build*`

## Acceptance (honest)

See `TEST_EVIDENCE.md`. Native Windows WebView2: **NOT TESTED**. Live infra: **SKIP**.
