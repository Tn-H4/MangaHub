# MangaHub

Terminal-based manga discovery, library tracking, new-chapter notification, and live discussion system built in Go across three independently runnable processes:

1. **gRPC Catalog Service (`cmd/catalog`)** — Standalone gRPC server owning `data/catalog.db` (SQLite, auto-seeded from `data/manga_seed.json` when empty).
2. **MangaHub Backend (`cmd/backend`)** — Gin REST API, Gorilla WebSocket chat hub, TCP progress sync hub, and UDP chapter broadcaster owning `data/backend.db` (SQLite, WAL mode).
3. **MangaHub TUI Client (`cmd/tui`)** — Terminal UI built with `tview` (multiple concurrent instances supported).

## Prerequisites & Required Services

- **Go 1.25+** (built and tested with Go 1.26)
- **No external services required** — embedded SQLite (`modernc.org/sqlite`) is used; no Docker or external database server is needed.
- Start `cmd/catalog` first, then `cmd/backend`, then one or more `cmd/tui` clients.

## Configuration & Ports

Copy `.env.example` to `.env` to override defaults (e.g., when running TUI clients from another machine on the LAN):

```powershell
Copy-Item .env.example .env
```

| Service / Protocol | Env Variable | Default |
|---|---|---|
| HTTP REST + WebSocket (`/ws`) | `HTTP_ADDR` | `:8080` |
| TCP Progress Sync Hub | `TCP_ADDR` | `:9090` |
| UDP Chapter Broadcaster | `UDP_ADDR` | `:9091` |
| gRPC Catalog Service | `GRPC_ADDR` / `CATALOG_GRPC_TARGET` | `:9092` / `localhost:9092` |

## Running the System

Open separate terminals in `MangaHub/` and start the three processes in order:

```powershell
# Terminal 1: gRPC Catalog Service (start first)
go run ./cmd/catalog

# Terminal 2: Gin + WebSocket + TCP + UDP Backend
go run ./cmd/backend

# Terminal 3 (and additional terminals for multi-client demos): TUI Client
go run ./cmd/tui
```

## Demo Accounts

Accounts are persisted in `data/backend.db` (empty on fresh startup; register via the TUI Login screen or `POST /api/auth/register`):

- **Admin account:** Register with username `admin` (password >= 4 chars) to access admin-only endpoints (`POST /api/admin/manga/:id/release`, `POST /api/admin/createmanga`).
- **Standard accounts:** Register any other username (e.g., `alice`, `bob`) for browsing, library tracking, TCP progress sync, UDP alerts, and WebSocket chat.

## Running Tests

```powershell
# Standard test run
go test ./...

# Race-detector verification (matches report; requires CGO_ENABLED=1 + C compiler, e.g., on Linux/WSL)
go test -race -v -count=1 ./internal/backend ./internal/tui/api ./internal/tui/screens
```

For the live 20-worker concurrent progress stress test (`tools/raceupdate`), see [RACE_TEST_GUIDE.md](RACE_TEST_GUIDE.md).

## Known Limitations

- **Best-effort UDP alerts:** New-chapter datagrams are neither acknowledged nor retransmitted; offline clients miss announcements until they refresh.
- **Single-instance in-memory hubs & ephemeral chat:** TCP, UDP, and WebSocket registries live in backend memory and chat messages are not persisted.
- **TCP sender echo:** `NotifyProgress` broadcasts to all active TCP sessions of a user (including the originating session), kept consistent via monotonic version ordering.
- **Race detector on Windows:** `go test -race` requires `CGO_ENABLED=1` with a C compiler installed (or running on Linux/WSL).
