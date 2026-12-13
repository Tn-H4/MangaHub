# MangaHub

A Net-Centric project about manga discovery, library tracking, live chat, and notification system consisting of three independently runnable Go programs:

1. **gRPC Catalog Service** (`cmd/catalog`) - SQLite-backed manga catalog (`data/catalog.db`, auto-seeded from `data/manga_seed.json` when empty).
2. **MangaHub Backend** (`cmd/backend`) - Gin REST API, WebSocket chat hub, TCP progress hub, and UDP chapter broadcaster (`data/backend.db`).
3. **MangaHub TUI Client** (`cmd/tui`) - Terminal UI built with `tview`.

## Prerequisites

- **Go 1.25+** (built and tested with Go 1.26)
- No external database server or Docker required (uses embedded SQLite via `modernc.org/sqlite`).

## Configuration

Copy `.env.example` to `.env` if you want to override defaults:

```powershell
Copy-Item .env.example .env
```

Default ports and paths:

| Service / Protocol | Env Variable | Default |
|---|---|---|
| HTTP REST + WebSocket (`/ws`) | `HTTP_ADDR` | `:8080` |
| TCP Progress Sync Hub | `TCP_ADDR` | `:9090` |
| UDP Chapter Broadcaster | `UDP_ADDR` | `:9091` |
| gRPC Catalog Service | `GRPC_ADDR` / `CATALOG_GRPC_TARGET` | `:9092` / `localhost:9092` |

## Running the System

Open three separate terminals in `MangaHub/` and start the services in order:

```powershell
# Terminal 1: Start gRPC Catalog Service first
go run ./cmd/catalog

# Terminal 2: Start Gin + TCP + UDP + WebSocket Backend
go run ./cmd/backend

# Terminal 3 (and Terminal 4 for multi-client demos): Start TUI Client
go run ./cmd/tui
```

*(Optional: run `go build ./cmd/catalog ./cmd/backend ./cmd/tui` first to warm the Go build cache before your demo.)*

## Demo Accounts

User accounts are stored in `data/backend.db` (empty on fresh startup-register via the TUI Login screen or `POST /api/auth/register`):

- **Admin account:** Register with username `admin` (password >= 4 chars) to unlock admin-only endpoints (`POST /api/admin/manga/:id/release` and `POST /api/admin/createmanga`).
- **Standard user accounts:** Register any other username (e.g., `alice`, `bob`) for browsing, library tracking, TCP progress sync, UDP alerts, and WebSocket chat.

## Running Tests

```powershell
go test ./...
```

## Known Limitations

- **UDP delivery is best-effort:** New-chapter datagrams are not acknowledged or retransmitted if a client is offline.
- **TCP sender echo:** Updating progress in one TUI session notifies all active TCP sessions for that user (including the sender's own session).
- **Optional Redis cache (F07) not enabled:** `MangaCache` defaults to `NoopMangaCache` in `cmd/backend/main.go`.
- **Race detector on Windows:** `go test -race ./...` requires `CGO_ENABLED=1` with a C compiler installed.
