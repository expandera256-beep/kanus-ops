# Test Evidence — Döngü 7

**Worktree:** `us-panel-dev/dongu6-work/`  
**When:** 2026-12-18 (Europe/Istanbul)  
**Branch tip base:** `adb4a178` (`cursor/us-panel-dongu6-86b2`)  
**Secrets:** none in logs / no plaintext admin artifact published

| # | Check | Result | Notes |
|---|---|---|---|
| 1 | `node check_ui.mjs` | **PASS** RC=0 | Offline DOM/id binding; `innerHTML` count = 0 |
| 2 | `go vet ./...` | **PASS** RC=0 | |
| 3 | `go test -race -count=1 -timeout 240s ./...` | **PASS** RC=0 | **368 PASS / 0 FAIL / 5 SKIP** (main 270/0/4 + sub 98/0/1) |
| 4 | `GOARCH=386 go test -count=1 -timeout 240s ./...` | **PASS** RC=0 | |
| 5 | Windows amd64 + 386 (+ commercial) | **PASS** | SHA/size below; PE `.syso` embedded |
| 6 | Frozen SHA proof | **PASS** / **NOT FOUND** | pinned/v12 unchanged (`f4e1477c…`); r13h/term NOT FOUND |
| 7 | Native Windows WebView2 UI | **NOT TESTED** | Linux VM only |
| 8 | Ask mutator 403 suite | **PASS** | `TestDongu7_AskModeReturns403ForMutatingOps` |
| 9 | Checkpoint traversal reject | **PASS** | `TestDongu7_CheckpointPathTraversalRejected` |
| 10 | Hunk 0/>1 match reject | **PASS** | `TestDongu7_HunkSearchMustMatchExactlyOnce` |
| 11 | Admin plaintext opt-in / online sync closed | **PASS** | `TestDongu7_AdminPlaintextOptInOnly`, `TestDongu7_SyncAdminOnlineDefaultClosed` |
| 12 | P1 wire ops via `/api/act` | **PASS** | `TestDongu7_WireOpsReachAPI` + `evidence/dongu7-wiring.txt` |
| 13 | Live VPS/GCP/Shopify/DNS/SMTP | **SKIP** | intentional |
| 14 | `SyncAdminOnline` remote register | **SKIP** | default closed; not exercised live |

## Windows build artifacts (with PE resources)

| Build | Arch | Size (bytes) | SHA-256 |
|---|---|---:|---|
| studio | amd64 | 8729088 | `2888424106b770bf8146d1da1f8e6456b3c6f58d171b03298719a6a8274c3982` |
| studio | 386 | 8174080 | `7f07700dacf3b38574744dba14a1e3476be29c4cd4ba2a962f74d47a910342d4` |
| commercial | amd64 | 8729088 | `b5c8ce8a637aa0cd3f19bf3ddb2c87853e703b90aaf498d78b514ceb1003e47f` |
| commercial | 386 | 8174080 | `0f5ca794e6c08884672dfb949c630ab4ab6a6cef7ed611563177961120bee144` |

PE: `rsrc_windows_amd64.syso` / `rsrc_windows_386.syso` via `go-winres simply` (icon `kanus-us.ico`, VERSIONINFO, gui manifest asInvoker + PerMonitorV2). See `evidence/windows-build/PE_RESOURCES.txt`.

## Frozen originals

- Relative aggregate from `pinned/v12`: `f4e1477c033edb4427feb70099aa589186918f78fcce070ea408c6638163ee8f` (before == after).
- Repo-root path aggregate `e3077487…` differs only by path prefixes inside `sha256sum` lines.
- Brief digest `92d27f88…`: **not matched** in this tree (method/snapshot mismatch — not content change by Döngü 7).
- `us-panel-dev/r13h/term`: **NOT FOUND**.

## Evidence paths

- `us-panel-dev/dongu6-work/evidence/windows-build/`
- `us-panel-dev/dongu6-work/evidence/windows-build-commercial/`
- `us-panel-dev/dongu6-work/evidence/dongu7-wiring.txt`
