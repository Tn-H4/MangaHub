# Concurrency & Race Test Guide

Quick-reference guide to run each concurrency and race test individually or together.

> **Prerequisite:** Run all commands from the repository root (`/home/thinh/MangaHub(main)/MangaHub`) on Linux with `gcc` installed (required for Go's `-race` detector).

---

## Test 1: Concurrent Chapter Progress Update & TCP Sync (In-Process)

**What it tests:**
Fires 20 concurrent `PUT /api/library/:mangaId/progress` requests across 3 rounds and listens on the TCP progress hub.

**Command:**
```bash
go test -v -race -count=1 ./internal/backend -run TestConcurrentProgressUpdateAndTCPSync
```

**PASS criteria:**
- Every `PUT` returns `HTTP 200` (no `500` / `database is locked`).
- Returned versions are unique and contiguous: `v(start+1) .. v(start+N)`.
- Stored DB version equals `start + N`, and final chapter matches the highest version.
- TCP listener receives all `N` events and converges to DB state using `ignore version <= local`.
- No `WARNING: DATA RACE` output.

---

## Test 2: Live End-to-End Load & Race Test (`tools/raceupdate`)

**What it tests:**
Runs the same 20-worker × 3-round concurrent progress update test against live `cmd/catalog` and `cmd/backend` processes using a real account.

**Commands (3 terminals):**

1. **Terminal 1 — Catalog gRPC server:**
   ```bash
   go run ./cmd/catalog
   ```
2. **Terminal 2 — Backend with race detector:**
   ```bash
   go run -race ./cmd/backend
   ```
3. **Terminal 3 — Concurrent updater:**
   ```bash
   go run ./tools/raceupdate -user giathinh0612 -pass giathinh0612 -workers 20 -rounds 3
   ```

**PASS criteria:**
- Terminal 3 prints `PASS` for every round and `OVERALL: PASS`.
- Terminal 2 prints **zero** `WARNING: DATA RACE` messages.
- `INFO ... TCP events arrived out of order` is normal and not a failure.

---

## Test 3: UDP Broadcaster Concurrency

**What it tests:**
Concurrent `subscribe`/`unsubscribe` traffic while `NotifyNewChapter` broadcasts, plus confirming a dead/closed UDP receiver does not block delivery to live receivers.

**Command:**
```bash
go test -v -race -count=1 ./internal/backend -run TestUDPBroadcasterConcurrency
```

**PASS criteria:**
- `--- PASS: TestUDPBroadcasterConcurrency` with no `WARNING: DATA RACE`.

---

## Test 4: WebSocket Chat Hub Concurrency

**What it tests:**
Concurrent client joins, broadcasts, and abrupt disconnects; verifies disconnected clients are cleaned up and remaining clients still receive messages.

**Command:**
```bash
go test -v -race -count=1 ./internal/backend -run TestWSHubConcurrency
```

**PASS criteria:**
- `--- PASS: TestWSHubConcurrency` with no `WARNING: DATA RACE`.

---

## Test 5: TCP Progress Hub Concurrency & Abrupt Disconnect

**What it tests:**
Concurrent TCP client logins and abrupt socket closes while `NotifyProgress` pushes events; verifies live clients still receive events without hangs or crashes.

**Command:**
```bash
go test -v -race -count=1 ./internal/backend -run TestTCPHubConcurrencyAndAbruptDisconnect
```

**PASS criteria:**
- `--- PASS: TestTCPHubConcurrencyAndAbruptDisconnect` with no `WARNING: DATA RACE`.

---

## Test 6: Full Repository Race Test Suite

**Run all concurrency tests together:**
```bash
go test -v -race -count=1 ./internal/backend -run 'TestConcurrentProgressUpdateAndTCPSync|TestUDPBroadcasterConcurrency|TestWSHubConcurrency|TestTCPHubConcurrencyAndAbruptDisconnect'
```

**Run every test in the entire repo:**
```bash
go test -race -count=1 ./...
```

---

## Test 7: Manual Abrupt-Disconnect Check (Demo)

**Steps:**
1. Start `cmd/catalog`, `cmd/backend` (with `-race`), and two TUI instances (`TUI-1` and `TUI-2`).
2. Close `TUI-2` abruptly using the terminal window's **X** button (no clean exit).
3. Immediately trigger an admin chapter release and send a WebSocket chat message from `TUI-1`.

**PASS criteria:**
- Backend does not crash, hang, or print `WARNING: DATA RACE`.
- `TUI-1` continues working normally.

---

## Fixes Applied

| Issue | Location | Fix |
|---|---|---|
| SQLite `SQLITE_BUSY` / `database is locked` under concurrent writes | `internal/backend/db/db.go` | Added `SetMaxOpenConns(1)`, `PRAGMA busy_timeout = 5000`, and `PRAGMA journal_mode = WAL` |
| Non-atomic `UPDATE` + separate `SELECT` (`r.Get`) | `internal/backend/repository/library_repo.go` | Replaced with a single atomic `UPDATE ... RETURNING ...` statement |
