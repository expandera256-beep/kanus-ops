# Test Evidence — Döngü 8

**Worktree:** `us-panel-dev/dongu6-work/`  
**When:** 2026-12-18 (Europe/Istanbul)  
**Branch tip base:** `427fd80` (`cursor/kanus-nihai-ac-8475` — modern GUI kept)  
**Working branch:** `dongu8-fix`  
**Secrets:** none in logs / no plaintext admin artifact published  
**Live infra:** none

| # | Check | Result | Notes |
|---|---|---|---|
| 1 | `node check_ui.mjs` | **PASS** RC=0 | Offline DOM/id binding; `innerHTML` count = 0 |
| 2 | `go vet ./...` | **PASS** RC=0 | |
| 3 | `go test -race -count=1 -timeout 240s ./...` | **PASS** RC=0 | **394 PASS / 0 FAIL / 5 SKIP** |
| 4 | `GOARCH=386 go test -count=1 -timeout 240s ./...` | **PASS** RC=0 | packages ok |
| 5 | Windows amd64 + 386 (+ commercial) | **PASS** | SHA/size below; PE `.syso` embedded |
| 6 | Frozen SHA proof | **PASS** / **NOT FOUND** | pinned/v12 `92d27f88…` (LC_ALL=C); r13h/term NOT FOUND |
| 7 | Native Windows WebView2 UI | **NOT TESTED** | Linux VM only |
| 8 | Ask RO + DOSYA 0 bytes + writers 403 | **PASS** | `TestDongu8_AskModeBlocksTaskDosyaAndWriters`, expanded `TestDongu7_AskModeReturns403ForMutatingOps` |
| 9 | Atomic checkpoint restore + rollback | **PASS** | `TestDongu8_CheckpointRestoreAtomicRollback` |
| 10 | Ctrl+K / Plan / Agent / Debug real model e2e | **PASS** | `TestDongu8_InlinePlanAgentDebugRealModelE2E` (+ unbound FAIL-closed) |
| 11 | Diff buffer ≠ openText; multi-hunk; @ inject | **PASS** | `TestDongu8_DiffViewDoesNotOverwriteOpenText`, `TestDongu8_MultiHunkSequentialApply`, `TestDongu8_ContextPackInjectsAtRefs` |
| 12 | MCP handshake + `server/tool` + race | **PASS** | `TestDongu8_MCPHandshakePermissionKeyRace` |
| 13 | Chat tabs persist; cancel-scope; no env stubs | **PASS** | `TestDongu8_ChatTabsPersist`, `TestDongu8_CancelScopeStopsTerminal`, `TestDongu8_NoEnvStubs` |
| 14 | Live VPS/GCP/Shopify/DNS/SMTP | **SKIP** | intentional |
| 15 | `SyncAdminOnline` remote register | **SKIP** | default closed; not exercised live |

## Windows build artifacts (with PE resources)

| Build | Arch | Size (bytes) | SHA-256 |
|---|---|---:|---|
| studio | amd64 | 8814592 | `b02308a5e7bd705a53b9e8f60cdc605d619e1c32c5522f4e2fac679b3a14a5d0` |
| studio | 386 | 8250880 | `975165f76d1db9220d73929e7852e270d472acc1e605e9085255e3006f2ed1e8` |
| commercial | amd64 | 8814592 | `a242dda686a9926da14d637ad0109ceda1eb3f29ab28e7714bff2cbb4c3e6870` |
| commercial | 386 | 8250880 | `4cb342ffdc42021d797a2aa7de020a22bd825d66a55492b8d59383a051e7ab5d` |

PE: `rsrc_windows_amd64.syso` / `rsrc_windows_386.syso` via `go-winres simply` (icon `kanus-us.ico`, VERSIONINFO, gui manifest asInvoker + PerMonitorV2).

Sidecars: `evidence/windows-build/*.sha256` + `*.size`; `evidence/windows-build-commercial/*.sha256` + `*.size`; log `evidence/windows_build_dongu8.log`.

## Frozen originals

- Relative aggregate from `pinned/v12` with `LC_ALL=C sort`: `92d27f8864c7353415879b10e84df9226258b0efd04fb897228421561253ea72`.
- Repo-root path aggregate `08face16…` differs only by path prefixes inside `sha256sum` lines; prefix-stripped rehash → `92d27f88…`.
- Prior `f4e1477c…` vs `92d27f88…`: **line ordering** (sort/locale), not content change.
- `us-panel-dev/r13h/term`: **NOT FOUND**.

## Evidence paths

- `us-panel-dev/dongu6-work/evidence/windows-build/`
- `us-panel-dev/dongu6-work/evidence/windows-build-commercial/`
- `us-panel-dev/dongu6-work/evidence/dongu8-wiring.txt`
- `us-panel-dev/dongu6-work/evidence/go_test_race_dongu8.log`
- `us-panel-dev/dongu6-work/evidence/go_test_386_dongu8.log`
