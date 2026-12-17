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

## Running the System

### Ports

| Port | Protocol | Used for | Must be reachable from other computers? |
|---|---|---|---|
| 8080 | TCP | REST API + WebSocket chat | Yes |
| 9090 | TCP | Reading-progress sync | Yes |
| 9091 | UDP | New-chapter alerts | Yes |
| 9092 | TCP | gRPC Catalog (backend only) | No |

### Option A: everything on one computer

Open separate terminals in `MangaHub/` and start the processes in order:

```bash
# Terminal 1: gRPC Catalog Service (start first)
go run ./cmd/catalog

# Terminal 2: Gin + WebSocket + TCP + UDP Backend
go run ./cmd/backend

# Terminal 3 (and more terminals for multi-client demos): TUI client
go run ./cmd/tui
```

No configuration is needed. The TUI defaults to `localhost`.

### Option B: server and TUI on different computers

Computer 1 (server) runs the catalog and backend. Computer 2 (client) runs only the TUI. Both must be on the same network (same Wi-Fi, router or phone hotspot).

#### Step 1: Start the server (Computer 1)

```bash
go run ./cmd/catalog
go run ./cmd/backend
```

The backend must listen on all interfaces (`:8080`, `:9090`, `:9091`, with no host before the colon).

#### Step 2: Find the server's IP (Computer 1)

**Linux**
```bash
hostname -I
```
Use the address on your Wi-Fi or Ethernet interface, e.g. `192.168.0.184`. Ignore `127.0.0.1` and Docker's `172.17.x.x`.

**Windows**
```cmd
ipconfig
```
Use the `IPv4 Address` of the active adapter.

Check the backend is listening on all interfaces (Linux):
```bash
ss -tulpn | grep -E '8080|9090|9091'
```
You want `*:8080` or `0.0.0.0:8080`, not `127.0.0.1:8080`.

#### Step 3: Open the ports (Computer 1)

**Linux, ufw** (check with `sudo ufw status`; if it says `inactive`, skip this step)
```bash
sudo ufw allow 8080/tcp
sudo ufw allow 9090/tcp
sudo ufw allow 9091/udp
```

**Linux, firewalld**
```bash
sudo firewall-cmd --add-port=8080/tcp --add-port=9090/tcp --add-port=9091/udp --permanent
sudo firewall-cmd --reload
```

**Windows** (cmd run as Administrator)
```cmd
netsh advfirewall firewall add rule name="MangaHub TCP" dir=in action=allow protocol=TCP localport=8080,9090
netsh advfirewall firewall add rule name="MangaHub UDP" dir=in action=allow protocol=UDP localport=9091
```
Set the Wi-Fi network profile to **Private**.

#### Step 4: Point the TUI at the server (Computer 2)

Replace `192.168.0.184` with the server's IP from Step 2.

**Windows cmd**
```cmd
set BACKEND_URL=http://192.168.0.184:8080
set TCP_ADDR=192.168.0.184:9090
set UDP_ADDR=192.168.0.184:9091
go run ./cmd/tui
```

**Windows PowerShell**
```powershell
$env:BACKEND_URL="http://192.168.0.184:8080"
$env:TCP_ADDR="192.168.0.184:9090"
$env:UDP_ADDR="192.168.0.184:9091"
go run ./cmd/tui
```

**Linux / macOS**
```bash
export BACKEND_URL=http://192.168.0.184:8080
export TCP_ADDR=192.168.0.184:9090
export UDP_ADDR=192.168.0.184:9091
go run ./cmd/tui
```

Chat (WebSocket) uses `BACKEND_URL`, so it needs no separate setting.

#### Step 5: Verify before launching the TUI (Computer 2)

```
ping 192.168.0.184
curl http://192.168.0.184:8080/api/health
```

Health returning OK means the TUI can connect. The backend terminal on Computer 1 also logs each request.

#### Troubleshooting

| Symptom | Likely cause |
|---|---|
| `ping` fails | The computers are on different networks, or the network isolates devices (common on campus Wi-Fi). Use a phone hotspot or a router you control |
| `ping` works but `curl` times out | Firewall (Step 3), or the backend is bound to `127.0.0.1` only |
| TUI says backend unreachable and the server log is silent | The TUI is still using `localhost`. Re-check the Step 4 variables in the same terminal |
| Login works but no chapter alerts | Inbound UDP is blocked on the client. Allow the TUI program through its firewall |
| It worked, then broke after changing network | The server IP changed. Redo Step 2 and Step 4, then restart the backend |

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
