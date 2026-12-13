package api_test

import (
	"context"
	"net"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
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
	"mangahub/internal/tui/api"
	"mangahub/internal/tui/session"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func startBackendServer(t *testing.T, withCatalog bool) *httptest.Server {
	t.Helper()
	tmpDir := t.TempDir()

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	grpcAddr := lis.Addr().String()

	var grpcSrv *grpc.Server
	var catRepo *catalogdb.Repo
	if withCatalog {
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

	authSvc := service.NewAuthService(repository.NewUserRepo(sqlDB), "test-secret")
	libSvc := service.NewLibraryService(repository.NewLibraryRepo(sqlDB), catClient, service.NoopProgressNotifier{})

	hub := ws.NewHub()
	go hub.Run()

	router := backend.NewRouter(backend.RouterDeps{
		AuthService:     authSvc,
		LibraryService:  libSvc,
		CatalogClient:   catClient,
		MangaCache:      service.NoopMangaCache{},
		ReleaseNotifier: service.NoopReleaseNotifier{},
		WSHub:           hub,
	})

	srv := httptest.NewServer(router)
	t.Cleanup(func() {
		srv.Close()
		_ = catClient.Close()
		_ = sqlDB.Close()
		if grpcSrv != nil {
			grpcSrv.Stop()
		}
		if catRepo != nil {
			_ = catRepo.Close()
		}
	})
	return srv
}

func TestTUIClientEndToEnd(t *testing.T) {
	srv := startBackendServer(t, true)
	sess := session.New(srv.URL)
	client := api.New(sess)

	// 1. Health
	status, err := client.Health()
	if err != nil || status != "ok" {
		t.Fatalf("health failed: status=%q err=%v", status, err)
	}

	// 2. Register + Login
	if err := client.Register("alice", "secret123"); err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if err := client.Login("alice", "secret123"); err != nil {
		t.Fatalf("login failed: %v", err)
	}
	if !sess.IsLoggedIn() || sess.GetUsername() != "alice" {
		t.Fatalf("expected logged in session for alice")
	}

	// 3. Search + GetManga
	items, err := client.Search("one")
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(items) != 1 || items[0].ID != "one-piece" {
		t.Fatalf("unexpected search results: %+v", items)
	}

	manga, err := client.GetManga("one-piece")
	if err != nil || manga.TotalChapters != 100 {
		t.Fatalf("get manga failed: manga=%+v err=%v", manga, err)
	}

	// 4. AddToLibrary + Library + UpdateProgress
	entry, err := client.AddToLibrary("one-piece", "reading")
	if err != nil || entry.MangaID != "one-piece" {
		t.Fatalf("add to library failed: entry=%+v err=%v", entry, err)
	}

	entries, err := client.Library()
	if err != nil || len(entries) != 1 {
		t.Fatalf("list library failed: entries=%+v err=%v", entries, err)
	}

	updated, err := client.UpdateProgress("one-piece", 25)
	if err != nil || updated.CurrentChapter != 25 || updated.Version != 2 {
		t.Fatalf("update progress failed: updated=%+v err=%v", updated, err)
	}

	// Invalid chapter -> 400
	if _, err := client.UpdateProgress("one-piece", 999); err == nil {
		t.Fatalf("expected error for chapter exceeding total")
	}

	// 5. Non-admin release -> 403
	if _, err := client.AdminRelease("one-piece", 105); err == nil {
		t.Fatalf("expected 403 for non-admin release")
	}

	// Admin release -> 200
	adminSess := session.New(srv.URL)
	adminClient := api.New(adminSess)
	if err := adminClient.Register("admin", "adminpass"); err != nil {
		t.Fatalf("register admin failed: %v", err)
	}
	if err := adminClient.Login("admin", "adminpass"); err != nil {
		t.Fatalf("login admin failed: %v", err)
	}
	released, err := adminClient.AdminRelease("one-piece", 105)
	if err != nil || released.TotalChapters != 105 {
		t.Fatalf("admin release failed: released=%+v err=%v", released, err)
	}
}

func TestTUIClientCatalogDownReturnsFriendly503(t *testing.T) {
	srv := startBackendServer(t, false)
	sess := session.New(srv.URL)
	client := api.New(sess)

	if err := client.Register("bob", "secret123"); err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if err := client.Login("bob", "secret123"); err != nil {
		t.Fatalf("login failed: %v", err)
	}

	_, err := client.Search("one")
	if err == nil {
		t.Fatalf("expected error when catalog is down")
	}
	if got := api.FriendlyError(err); got != "Catalog service unavailable" {
		t.Fatalf("expected 'Catalog service unavailable', got %q (raw err: %v)", got, err)
	}
}

func TestTUIChatWebSocket(t *testing.T) {
	srv := startBackendServer(t, true)

	sessA := session.New(srv.URL)
	clientA := api.New(sessA)
	_ = clientA.Register("userA", "secret123")
	if err := clientA.Login("userA", "secret123"); err != nil {
		t.Fatalf("login A: %v", err)
	}

	sessB := session.New(srv.URL)
	clientB := api.New(sessB)
	_ = clientB.Register("userB", "secret123")
	if err := clientB.Login("userB", "secret123"); err != nil {
		t.Fatalf("login B: %v", err)
	}

	chatA, err := api.DialChat(sessA, "general")
	if err != nil {
		t.Fatalf("dial A: %v", err)
	}
	defer chatA.Close()

	chatB, err := api.DialChat(sessB, "general")
	if err != nil {
		t.Fatalf("dial B: %v", err)
	}
	defer chatB.Close()

	got := make(chan api.ChatMsg, 1)
	go chatB.Listen(func(m api.ChatMsg) {
		got <- m
	}, nil)

	time.Sleep(50 * time.Millisecond)

	if err := chatA.Send("general", "hello from tui"); err != nil {
		t.Fatalf("send: %v", err)
	}

	select {
	case msg := <-got:
		if msg.From != "userA" || msg.Room != "general" || msg.Text != "hello from tui" {
			t.Fatalf("unexpected message: %+v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for chat message")
	}
}
