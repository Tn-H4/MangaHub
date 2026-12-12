package backend_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"google.golang.org/grpc"

	"mangahub/gen/catalogpb"
	"mangahub/internal/backend"
	"mangahub/internal/backend/catalogclient"
	backenddb "mangahub/internal/backend/db"
	"mangahub/internal/backend/repository"
	"mangahub/internal/backend/service"
	"mangahub/internal/backend/ws"
	"mangahub/internal/catalog"
	catalogdb "mangahub/internal/catalog/db"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type testEnv struct {
	router      *gin.Engine
	grpcServer  *grpc.Server
	grpcAddr    string
	catClient   *catalogclient.Client
	cleanupFunc func()
}

func setupTestEnv(t *testing.T, startCatalog bool) *testEnv {
	t.Helper()
	tmpDir := t.TempDir()

	// Reserve a local TCP port for the catalog gRPC server.
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	grpcAddr := lis.Addr().String()

	var grpcSrv *grpc.Server
	var catRepo *catalogdb.Repo
	if startCatalog {
		catRepo, err = catalogdb.Open(filepath.Join(tmpDir, "catalog.db"))
		if err != nil {
			t.Fatalf("open catalog db: %v", err)
		}
		if err := catRepo.InsertMany(context.Background(), []catalogdb.MangaRecord{
			{
				ID:            "one-piece",
				Title:         "One Piece",
				Author:        "Eiichiro Oda",
				Genres:        []string{"Action", "Adventure"},
				Status:        "ongoing",
				TotalChapters: 100,
				Description:   "Pirate adventure",
			},
		}); err != nil {
			t.Fatalf("seed catalog: %v", err)
		}
		grpcSrv = grpc.NewServer()
		catalogpb.RegisterCatalogServiceServer(grpcSrv, catalog.NewServer(catRepo))
		go func() {
			_ = grpcSrv.Serve(lis)
		}()
	} else {
		// Close listener immediately so catalog is guaranteed down.
		_ = lis.Close()
	}

	sqlDB, err := backenddb.Open(filepath.Join(tmpDir, "backend.db"))
	if err != nil {
		t.Fatalf("open backend db: %v", err)
	}

	catClient, err := catalogclient.Dial(grpcAddr)
	if err != nil {
		t.Fatalf("dial catalog: %v", err)
	}

	userRepo := repository.NewUserRepo(sqlDB)
	libraryRepo := repository.NewLibraryRepo(sqlDB)
	authSvc := service.NewAuthService(userRepo, "test-secret")
	librarySvc := service.NewLibraryService(libraryRepo, catClient, service.NoopProgressNotifier{})

	hub := ws.NewHub()
	go hub.Run()

	router := backend.NewRouter(backend.RouterDeps{
		AuthService:     authSvc,
		LibraryService:  librarySvc,
		CatalogClient:   catClient,
		MangaCache:      service.NoopMangaCache{},
		ReleaseNotifier: service.NoopReleaseNotifier{},
		WSHub:           hub,
	})

	cleanup := func() {
		_ = catClient.Close()
		_ = sqlDB.Close()
		if grpcSrv != nil {
			grpcSrv.Stop()
		}
		if catRepo != nil {
			_ = catRepo.Close()
		}
	}
	t.Cleanup(cleanup)

	return &testEnv{
		router:      router,
		grpcServer:  grpcSrv,
		grpcAddr:    grpcAddr,
		catClient:   catClient,
		cleanupFunc: cleanup,
	}
}

func registerAndLogin(t *testing.T, router *gin.Engine, username, password string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})

	regReq := httptest.NewRequest(http.MethodPost, "/api/auth/register", bytes.NewReader(body))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	router.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register failed: status=%d body=%s", regRec.Code, regRec.Body.String())
	}

	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: status=%d body=%s", loginRec.Code, loginRec.Body.String())
	}

	var resp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(loginRec.Body.Bytes(), &resp); err != nil || resp.Token == "" {
		t.Fatalf("missing token in login response: %s", loginRec.Body.String())
	}
	return resp.Token
}

func TestAuthFailure(t *testing.T) {
	env := setupTestEnv(t, true)

	// Missing token -> 401
	req := httptest.NewRequest(http.MethodGet, "/api/manga?q=one", nil)
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing token, got %d", rec.Code)
	}

	// Invalid token -> 401
	req = httptest.NewRequest(http.MethodGet, "/api/library", nil)
	req.Header.Set("Authorization", "Bearer invalid.jwt.token")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid token, got %d", rec.Code)
	}

	// Non-admin calling admin endpoint -> 403
	token := registerAndLogin(t, env.router, "alice", "secret123")
	req = httptest.NewRequest(http.MethodPost, "/api/admin/manga/one-piece/release", strings.NewReader(`{"total_chapters":105}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %d", rec.Code)
	}

	// Non-admin calling /api/admin/createmanga -> 403, old /api/admin/manga -> 404
	req = httptest.NewRequest(http.MethodPost, "/api/admin/createmanga", strings.NewReader(`{"id":"test","title":"Test","genres":["Action"]}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin on /api/admin/createmanga, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/admin/manga", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for removed /api/admin/manga route, got %d", rec.Code)
	}
}

func TestInvalidChapterProgress(t *testing.T) {
	env := setupTestEnv(t, true)
	token := registerAndLogin(t, env.router, "bob", "secret123")

	// Add manga to library first.
	addReq := httptest.NewRequest(http.MethodPost, "/api/library", strings.NewReader(`{"manga_id":"one-piece","status":"reading"}`))
	addReq.Header.Set("Authorization", "Bearer "+token)
	addReq.Header.Set("Content-Type", "application/json")
	addRec := httptest.NewRecorder()
	env.router.ServeHTTP(addRec, addReq)
	if addRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 adding to library, got %d: %s", addRec.Code, addRec.Body.String())
	}

	// Exceeding total_chapters (100) -> 400
	progReq := httptest.NewRequest(http.MethodPut, "/api/library/one-piece/progress", strings.NewReader(`{"chapter":101}`))
	progReq.Header.Set("Authorization", "Bearer "+token)
	progReq.Header.Set("Content-Type", "application/json")
	progRec := httptest.NewRecorder()
	env.router.ServeHTTP(progRec, progReq)
	if progRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for chapter > total, got %d: %s", progRec.Code, progRec.Body.String())
	}

	// Negative chapter -> 400
	negReq := httptest.NewRequest(http.MethodPut, "/api/library/one-piece/progress", strings.NewReader(`{"chapter":-1}`))
	negReq.Header.Set("Authorization", "Bearer "+token)
	negReq.Header.Set("Content-Type", "application/json")
	negRec := httptest.NewRecorder()
	env.router.ServeHTTP(negRec, negReq)
	if negRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative chapter, got %d: %s", negRec.Code, negRec.Body.String())
	}

	// Valid chapter -> 200 and version increments to 2
	okReq := httptest.NewRequest(http.MethodPut, "/api/library/one-piece/progress", strings.NewReader(`{"chapter":42}`))
	okReq.Header.Set("Authorization", "Bearer "+token)
	okReq.Header.Set("Content-Type", "application/json")
	okRec := httptest.NewRecorder()
	env.router.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid chapter, got %d: %s", okRec.Code, okRec.Body.String())
	}
	var updated struct {
		CurrentChapter int `json:"current_chapter"`
		Version        int `json:"version"`
	}
	if err := json.Unmarshal(okRec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if updated.CurrentChapter != 42 || updated.Version != 2 {
		t.Fatalf("expected chapter=42 version=2, got %+v", updated)
	}
}

func TestCatalogDownReturns503(t *testing.T) {
	env := setupTestEnv(t, false)
	token := registerAndLogin(t, env.router, "charlie", "secret123")

	req := httptest.NewRequest(http.MethodGet, "/api/manga/one-piece", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when catalog is down, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "catalog service unavailable") {
		t.Fatalf("expected catalog service unavailable message, got %s", rec.Body.String())
	}
}

func TestWebSocketRoomIsolation(t *testing.T) {
	env := setupTestEnv(t, true)
	srv := httptest.NewServer(env.router)
	defer srv.Close()

	tokenA := registerAndLogin(t, env.router, "userA", "secret123")
	tokenB := registerAndLogin(t, env.router, "userB", "secret123")

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")

	dial := func(room, token string) *websocket.Conn {
		h := http.Header{}
		h.Set("Authorization", "Bearer "+token)
		conn, _, err := websocket.DefaultDialer.Dial(wsURL+"/ws?room="+room, h)
		if err != nil {
			t.Fatalf("dial ws room %s: %v", room, err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}

	connA1 := dial("room-a", tokenA)
	connA2 := dial("room-a", tokenB)
	connB := dial("room-b", tokenB)

	// Give the hub goroutine a moment to register all clients.
	time.Sleep(50 * time.Millisecond)

	if err := connA1.WriteMessage(websocket.TextMessage, []byte(`{"text":"hello room a"}`)); err != nil {
		t.Fatalf("write ws message: %v", err)
	}

	// connA2 (same room) must receive the message.
	_ = connA2.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, raw, err := connA2.ReadMessage()
	if err != nil {
		t.Fatalf("expected message on room-a peer, got error: %v", err)
	}
	var msg ws.Message
	if err := json.Unmarshal(raw, &msg); err != nil {
		t.Fatalf("unmarshal ws message: %v", err)
	}
	if msg.Room != "room-a" || msg.Text != "hello room a" || msg.From != "userA" {
		t.Fatalf("unexpected ws message: %+v", msg)
	}

	// connB (different room) must NOT receive anything.
	_ = connB.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if _, rawB, err := connB.ReadMessage(); err == nil {
		t.Fatalf("expected no message in room-b, got %s", string(rawB))
	}
}
