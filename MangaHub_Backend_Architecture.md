# MangaHub: Backend Backbone (HTTP + gRPC + WebSocket)

Scope: the minimum skeleton. TCP, UDP and Redis are left out but have hook points (section 8). Section 12 covers how the TUI connects to the backend.

## 1. Processes

```
 TUI / curl / Postman
        │ HTTP/JSON  + WebSocket (/ws)
        ▼
┌─────────────────────────────┐
│  cmd/backend  (Go + Gin)    │  :8080
│  REST + WS Hub              │
│  SQLite: users, user_library│
└──────────────┬──────────────┘
               │ gRPC (deadline on every call)
               ▼
┌─────────────────────────────┐
│  cmd/catalog (grpc-go)      │  :9092
│  SQLite: manga              │
└─────────────────────────────┘
```

- Two processes for now: `backend` and `catalog`. Start `catalog` first.
- Data ownership: backend owns `users` and `user_library`. Catalog owns `manga`.
- The backend never opens the catalog DB. It only calls gRPC.

## 2. Folder layout

```
mangahub/
├── go.mod
├── .env.example
├── api/proto/catalog/v1/catalog.proto
├── gen/catalogpb/                  # generated stubs (committed)
├── data/manga_seed.json            # 30+ manga, 4+ genres
├── cmd/
│   ├── backend/main.go             # wire everything, start Gin
│   ├── catalog/main.go             # wire everything, start gRPC
│   └── tui/main.go                 # start tview app (section 12)
└── internal/
    ├── config/config.go            # env: ports, JWT secret, DB paths, gRPC addr
    ├── backend/
    │   ├── router.go               # routes + middleware
    │   ├── db/db.go                # open SQLite + run migrations
    │   ├── model/                  # User, LibraryEntry structs
    │   ├── repository/             # SQL only (user_repo, library_repo)
    │   ├── service/                # business rules (auth, library)
    │   ├── catalogclient/client.go # wraps gRPC client + deadlines + error mapping
    │   ├── handler/                # auth, manga, library, admin, health, ws
    │   ├── middleware/auth.go      # JWT -> c.Set("userID")
    │   └── ws/                     # hub.go, client.go
    ├── catalog/
    │   ├── db/                     # repo.go, seed.go
    │   └── server.go               # implements CatalogServiceServer
    └── tui/
        ├── app.go                  # tview.Application, pages, navigation
        ├── session/session.go      # base URL, JWT, username
        ├── api/client.go           # HTTP client (login, search, library...)
        ├── api/chat.go             # WebSocket client
        └── screens/                # login, browser, details, library, chat, status
```

Layering rule: `handler → service → repository`. Handlers only parse/validate/respond. Repositories only run SQL. Services hold the rules (e.g. chapter ≤ total).

## 3. gRPC contract (`catalog.proto`)

```proto
syntax = "proto3";
package catalog.v1;
option go_package = "mangahub/gen/catalogpb";

service CatalogService {
  rpc SearchManga   (SearchRequest)  returns (SearchResponse);
  rpc GetManga      (GetRequest)     returns (Manga);
  rpc UpdateChapters(UpdateRequest)  returns (Manga);
}

message Manga {
  string id = 1;  string title = 2;  string author = 3;
  repeated string genres = 4;  string status = 5;
  int32 total_chapters = 6;  string description = 7;
}
message SearchRequest  { string query = 1; int32 limit = 2; }
message SearchResponse { repeated Manga items = 1; }
message GetRequest     { string id = 1; }
message UpdateRequest  { string id = 1; int32 total_chapters = 2; }
```

Catalog server behavior:
- Empty catalog at startup → import `manga_seed.json`.
- Unknown id → `codes.NotFound`.
- `total_chapters` lower than the current value → `codes.InvalidArgument`.

## 4. SQLite schemas

**Backend DB**

```sql
CREATE TABLE IF NOT EXISTS users (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  username      TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS user_library (
  user_id         INTEGER NOT NULL REFERENCES users(id),
  manga_id        TEXT    NOT NULL,
  status          TEXT    NOT NULL CHECK (status IN ('plan-to-read','reading','completed')),
  current_chapter INTEGER NOT NULL DEFAULT 0 CHECK (current_chapter >= 0),
  updated_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  version         INTEGER NOT NULL DEFAULT 1,
  PRIMARY KEY (user_id, manga_id)          -- blocks duplicates
);
```

**Catalog DB**

```sql
CREATE TABLE IF NOT EXISTS manga (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, author TEXT,
  genres TEXT,            -- comma-separated or JSON array
  status TEXT, total_chapters INTEGER NOT NULL DEFAULT 0, description TEXT
);
```

## 5. REST endpoints (backbone set)

| Method | Path | Auth | Does |
|---|---|---|---|
| POST | `/api/auth/register` | no | validate → bcrypt → insert (409 if username taken) |
| POST | `/api/auth/login` | no | check hash → return JWT |
| GET | `/api/manga?q=` | JWT | gRPC `SearchManga` |
| GET | `/api/manga/:id` | JWT | gRPC `GetManga` |
| GET | `/api/library` | JWT | rows for the token's user only |
| POST | `/api/library` | JWT | add `{manga_id, status}`; verify manga exists via gRPC |
| PUT | `/api/library/:mangaId/progress` | JWT | validate `0 ≤ chapter ≤ total` (total from gRPC), update row, `version++` |
| POST | `/api/admin/manga/:id/release` | JWT + admin | gRPC `UpdateChapters` |
| GET | `/api/health` | no | `{"status":"ok"}` |
| GET | `/ws?room=general` | JWT | upgrade to WebSocket |

Always take the user id from the verified JWT, never from the request body.

## 6. Error mapping (catalog client → HTTP)

| gRPC code | HTTP |
|---|---|
| `NotFound` | 404 |
| `InvalidArgument` | 400 |
| `DeadlineExceeded` / `Unavailable` | 503 `{"error":"catalog service unavailable"}` |
| other | 500 |

Every gRPC call uses `context.WithTimeout(ctx, 2*time.Second)`. This is how you get a bounded error instead of a hang when the catalog is stopped.

Other statuses: 401 missing/invalid token, 403 not admin, 409 duplicate username or library entry.

## 7. WebSocket Hub (chat)

```go
type Hub struct {
    rooms      map[string]map[*Client]bool
    register   chan *Client
    unregister chan *Client
    broadcast  chan Message   // {Room, Text, From}
}
```

- One goroutine owns the `rooms` map (`Hub.Run()` with a `select`), so no mutex is needed.
- Each `Client` has a `send chan []byte`, a `readPump` goroutine and a `writePump` goroutine.
- Broadcast sends only to clients in `msg.Room`.
- On read error or close: `unregister` → remove from the room → close `send`.
- Gorilla upgrader plus JWT check before the upgrade. Room membership is decided server-side from the query param, not trusted from message payloads.

## 8. Hook points for later (TCP / UDP / Redis)

Define these interfaces now with no-op implementations, so you don't have to refactor later:

```go
// used by library service after the DB write succeeds
type ProgressNotifier interface {
    NotifyProgress(userID int64, mangaID string, chapter int, version int)
}

// used by admin release handler after gRPC UpdateChapters succeeds
type ReleaseNotifier interface {
    NotifyNewChapter(mangaID string, chapter int)
}

// used by the manga detail handler
type MangaCache interface {
    Get(id string) (*Manga, bool)
    Set(id string, m *Manga)
    Invalidate(id string)
}
```

- TCP hub implements `ProgressNotifier`.
- UDP broadcaster implements `ReleaseNotifier`.
- Redis implements `MangaCache`.
- Backbone passes no-op versions into the services.

## 9. Config (`.env.example`)

```
HTTP_ADDR=:8080
GRPC_ADDR=:9092
CATALOG_GRPC_TARGET=localhost:9092
BACKEND_DB_PATH=./data/backend.db
CATALOG_DB_PATH=./data/catalog.db
SEED_PATH=./data/manga_seed.json
JWT_SECRET=change-me
```

## 10. Build order

1. `go mod init`, folder skeleton, config loader.
2. `catalog.proto` → generate stubs (`protoc` with `protoc-gen-go` and `protoc-gen-go-grpc`).
3. Catalog service: SQLite + seed + 3 RPCs. Test with `grpcurl`.
4. Backend DB + migrations, auth (register/login, bcrypt, JWT middleware).
5. `catalogclient` with timeouts and error mapping; `/api/manga` endpoints.
6. Library endpoints + progress validation.
7. Admin release endpoint.
8. WebSocket hub and `/ws`.
9. Tests: auth failure, invalid chapter, catalog down → 503, two WS clients in different rooms.

## 11. Libraries

`gin-gonic/gin`, `mattn/go-sqlite3` (or `modernc.org/sqlite` if you want no CGO), `golang-jwt/jwt/v5`, `golang.org/x/crypto/bcrypt`, `google.golang.org/grpc`, `google.golang.org/protobuf`, `gorilla/websocket`.

## 12. TUI to backend connection

The TUI never touches SQLite or gRPC. It only talks to the backend on `:8080`:

```
tview screens ──► api.Client (HTTP/JSON, Bearer JWT) ──► Gin :8080
tview chat    ──► api.Chat   (WebSocket /ws?room=)    ──► Gin :8080
```

### 12.1 Config

```
BACKEND_URL=http://localhost:8080     # WS URL is derived: ws://localhost:8080/ws
```

Read it once in `cmd/tui/main.go` with a default, and pass it into the client. Don't hardcode it in screens.

### 12.2 Session (shared state)

```go
package session

type Session struct {
    BaseURL  string
    Token    string // set after login
    Username string
}
```

One `*Session` is created in `main.go` and passed to the API client and every screen.

### 12.3 HTTP client (`internal/tui/api/client.go`)

```go
package api

import (
    "bytes"
    "encoding/json"
    "fmt"
    "net/http"
    "time"

    "mangahub/internal/tui/session"
)

type Client struct {
    s    *session.Session
    http *http.Client
}

func New(s *session.Session) *Client {
    return &Client{s: s, http: &http.Client{Timeout: 5 * time.Second}} // never hang the UI
}

// APIError carries the backend's status + {"error": "..."} message.
type APIError struct {
    Status  int
    Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("%d: %s", e.Status, e.Message) }

func (c *Client) do(method, path string, body, out any) error {
    var rdr *bytes.Reader
    if body != nil {
        b, _ := json.Marshal(body)
        rdr = bytes.NewReader(b)
    } else {
        rdr = bytes.NewReader(nil)
    }
    req, err := http.NewRequest(method, c.s.BaseURL+path, rdr)
    if err != nil {
        return err
    }
    req.Header.Set("Content-Type", "application/json")
    if c.s.Token != "" {
        req.Header.Set("Authorization", "Bearer "+c.s.Token)
    }
    resp, err := c.http.Do(req)
    if err != nil {
        return fmt.Errorf("backend unreachable: %w", err)
    }
    defer resp.Body.Close()

    if resp.StatusCode >= 400 {
        var e struct{ Error string `json:"error"` }
        _ = json.NewDecoder(resp.Body).Decode(&e)
        return &APIError{Status: resp.StatusCode, Message: e.Error}
    }
    if out != nil {
        return json.NewDecoder(resp.Body).Decode(out)
    }
    return nil
}

func (c *Client) Login(user, pass string) error {
    var out struct{ Token string `json:"token"` }
    err := c.do("POST", "/api/auth/login",
        map[string]string{"username": user, "password": pass}, &out)
    if err != nil {
        return err
    }
    c.s.Token, c.s.Username = out.Token, user
    return nil
}

func (c *Client) Register(user, pass string) error {
    return c.do("POST", "/api/auth/register",
        map[string]string{"username": user, "password": pass}, nil)
}

func (c *Client) Search(q string) ([]Manga, error) {
    var out []Manga // match whatever JSON shape your backend returns
    err := c.do("GET", "/api/manga?q="+url.QueryEscape(q), nil, &out)
    return out, err
}

func (c *Client) UpdateProgress(mangaID string, chapter int) error {
    return c.do("PUT", "/api/library/"+mangaID+"/progress",
        map[string]int{"current_chapter": chapter}, nil)
}
```

(add `net/url` to imports; `GetManga`, `Library`, `AddToLibrary` follow the same `do(...)` pattern.)

Notes:
- The login response shape (`{"token": "..."}`) and the progress body field must match what your backend handlers actually return/expect. Keep them consistent.
- 5s client timeout is separate from the backend's 2s gRPC deadline. A stopped catalog shows up as a 503 in a couple of seconds, not a freeze.

### 12.4 Show errors by status

```go
func friendly(err error) string {
    var ae *api.APIError
    if errors.As(err, &ae) {
        switch ae.Status {
        case 400: return "Invalid input: " + ae.Message
        case 401: return "Please log in again"
        case 404: return "Not found"
        case 409: return "Already exists"
        case 503: return "Catalog service unavailable"
        }
        return ae.Message
    }
    return err.Error() // e.g. "backend unreachable"
}
```

### 12.5 tview threading rule (important)

Never block or write to widgets from the wrong goroutine:

- Button/key handlers run on the UI goroutine. Do **not** make HTTP calls directly inside them or the UI freezes.
- Run the call in a goroutine, then update widgets through `QueueUpdateDraw`.

```go
loginBtn := func() {
    user, pass := userField.GetText(), passField.GetText()
    go func() {
        err := client.Login(user, pass)          // network, off the UI goroutine
        app.QueueUpdateDraw(func() {             // widget changes, on the UI goroutine
            if err != nil {
                statusBar.SetText(friendly(err))
                return
            }
            pages.SwitchToPage("browser")
        })
    }()
}
```

Same rule for WebSocket messages, which arrive on a background goroutine.

### 12.6 Chat over WebSocket (`internal/tui/api/chat.go`)

```go
package api

import (
    "net/http"
    "strings"

    "github.com/gorilla/websocket"
    "mangahub/internal/tui/session"
)

type ChatMsg struct {
    Type string `json:"type"`
    Room string `json:"room"`
    From string `json:"from,omitempty"`
    Text string `json:"text"`
}

type Chat struct{ conn *websocket.Conn }

func DialChat(s *session.Session, room string) (*Chat, error) {
    wsURL := strings.Replace(s.BaseURL, "http", "ws", 1) + "/ws?room=" + room
    h := http.Header{}
    h.Set("Authorization", "Bearer "+s.Token)
    conn, _, err := websocket.DefaultDialer.Dial(wsURL, h)
    if err != nil {
        return nil, err
    }
    return &Chat{conn: conn}, nil
}

func (c *Chat) Send(room, text string) error {
    return c.conn.WriteJSON(ChatMsg{Type: "chat", Room: room, Text: text})
}

// Listen blocks; run it in a goroutine. onMsg must use QueueUpdateDraw.
func (c *Chat) Listen(onMsg func(ChatMsg), onClose func(error)) {
    for {
        var m ChatMsg
        if err := c.conn.ReadJSON(&m); err != nil {
            onClose(err)
            return
        }
        onMsg(m)
    }
}

func (c *Chat) Close() error { return c.conn.Close() }
```

Usage in the chat screen:

```go
chat, err := api.DialChat(sess, "general")
// ...
go chat.Listen(
    func(m api.ChatMsg) {
        app.QueueUpdateDraw(func() {
            fmt.Fprintf(chatView, "[yellow]%s[white]: %s\n", m.From, m.Text)
        })
    },
    func(err error) {
        app.QueueUpdateDraw(func() { statusBar.SetText("Chat disconnected") })
    },
)
```

Notes:
- Switching rooms = `Close()` the old connection, `DialChat` the new room.
- Call `Close()` when leaving the chat screen so the backend Hub unregisters the client.
- The backend `/ws` handler must accept the `Authorization` header (same JWT middleware). Go clients can set headers; browsers can't, which is why this works here.
- The backend should set `From` from the verified JWT username, not trust the client.

### 12.7 Screen flow wiring (`app.go`)

```go
app := tview.NewApplication()
pages := tview.NewPages()
pages.AddPage("login",   screens.Login(app, pages, client, sess), true, true)
pages.AddPage("browser", screens.Browser(app, pages, client),     true, false)
pages.AddPage("library", screens.Library(app, pages, client),     true, false)
pages.AddPage("chat",    screens.Chat(app, pages, sess),          true, false)
if err := app.SetRoot(pages, true).EnableMouse(true).Run(); err != nil {
    log.Fatal(err)
}
```

Keep a persistent status bar (or a `Help`/`Status` page) for feedback such as "Searching...", "Catalog service unavailable", "Chat disconnected".

### 12.8 Run order (Windows cmd, one window each, from project root)

```cmd
go run ./cmd/catalog
go run ./cmd/backend
go run ./cmd/tui
```

For a second session, open another window and run `go run ./cmd/tui` again. Use a different terminal for each TUI instance. tview needs a real terminal (Windows Terminal or cmd both work, but avoid IDE output panes).

### 12.9 Quick connection checklist

1. `curl http://localhost:8080/api/health` returns ok before launching the TUI.
2. Login returns a token and the browser screen loads.
3. Search returns manga (proves TUI → Gin → gRPC → catalog).
4. Stop the catalog, search again: the status bar shows "Catalog service unavailable" and the UI stays responsive.
5. Two TUIs in `general` see each other's messages; a third in another room does not.
