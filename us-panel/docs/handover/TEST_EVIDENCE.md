# Test Evidence — Döngü 6+

**Worktree:** `us-panel-dev/dongu6-work/`  
**When:** 2026-12-18 (Europe/Istanbul)  
**Secrets:** none in logs

| # | Check | Result | Notes |
|---|---|---|---|
| 1 | `node check_ui.mjs` | **PASS** RC=0 | Offline DOM/id binding |
| 2 | `go vet ./...` | **PASS** RC=0 | |
| 3 | `go test -race -count=1 -timeout 240s ./...` | **PASS** RC=0 | **354 PASS / 0 FAIL / 4 SKIP** (REA+trial sonrası) |
| 4 | `GOARCH=386 go test -count=1 -timeout 240s ./...` | **PASS** RC=0 | |
| 5 | Windows amd64 + 386 cross-build | **PASS** | See hashes below |
| 6 | Frozen SHA proof | **PASS** / **NOT FOUND** | pinned/v12 unchanged; r13h/term NOT FOUND |
| 7 | Native Windows WebView2 UI | **NOT TESTED** | Linux VM only |
| 8 | REA offline + `op:rea` | **PASS** | `TestDongu6_REA*` |
| 9 | turkdini trial scaffold + serve | **PASS** | `TestDongu6_TurkdiniTrialScaffoldAndServe`; local HTTP 200 |
| 10 | Ask blocks `trial-build` | **PASS** | 403 |

## Windows build artifacts

| Arch | Size (bytes) | SHA-256 |
|---|---:|---|
| amd64 | 8375808 | `337439a32ac43de50003a352595d940ac1a0cc957de55ce30d57e5c4d3fd064d` |
| 386 | 7829504 | `a7823ef3757d693486503122a8b51664ac9377ae795eb1c61b76a4a2f9081f64` |

Built via `scripts/build_windows.sh` with `-ldflags "-s -w -H=windowsgui -X main.r13bPatchSHA=<64-hex>"`.  
`TestR13bAAMetadata` requires Windows host + ldflag; **NOT TESTED** on this Linux agent (binary carries the ldflag for native Windows runs).

## Frozen originals

- `us-panel-dev/pinned/v12` per-file SHA list digest: `f4e1477c033edb4427feb70099aa589186918f78fcce070ea408c6638163ee8f` (before == after). Brief’s single digest `92d27f88…` did not match any file/aggregate in this archive copy.
- `us-panel-dev/r13h/term`: **NOT FOUND** (never recreated).

## Evidence paths

- `us-panel-dev/dongu6-work/evidence/` (logs, SHA files; `.exe` gitignored)
