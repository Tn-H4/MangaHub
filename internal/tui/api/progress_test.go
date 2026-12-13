package api_test

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	backenddb "mangahub/internal/backend/db"
	"mangahub/internal/backend/repository"
	"mangahub/internal/backend/service"
	"mangahub/internal/backend/tcp"
	"mangahub/internal/tui/api"
	"mangahub/internal/tui/session"
)

func TestSubscribeTCPReceivesSameUserProgressAndIsolatesOtherUsers(t *testing.T) {
	sqlDB, err := backenddb.Open(filepath.Join(t.TempDir(), "backend.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer sqlDB.Close()

	authSvc := service.NewAuthService(repository.NewUserRepo(sqlDB), "test-secret")
	ctx := context.Background()

	alice, err := authSvc.Register(ctx, "alice", "pass1234")
	if err != nil {
		t.Fatalf("register alice: %v", err)
	}
	if _, err := authSvc.Register(ctx, "bob", "pass1234"); err != nil {
		t.Fatalf("register bob: %v", err)
	}
	aliceTok, err := authSvc.Login(ctx, "alice", "pass1234")
	if err != nil {
		t.Fatalf("login alice: %v", err)
	}
	bobTok, err := authSvc.Login(ctx, "bob", "pass1234")
	if err != nil {
		t.Fatalf("login bob: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	_ = ln.Close()
	addr := ln.Addr().String()

	hub := tcp.NewHub(authSvc)
	go func() { _ = hub.ListenAndServe(addr) }()

	// Wait briefly for listener to bind.
	time.Sleep(50 * time.Millisecond)

	sessA := session.New("http://localhost:8080")
	sessA.SetAuth(aliceTok, "alice")
	sessB := session.New("http://localhost:8080")
	sessB.SetAuth(bobTok, "bob")

	type ev struct {
		mangaID string
		chapter int
		version int
	}
	gotAlice := make(chan ev, 1)
	gotBob := make(chan ev, 1)

	psAlice, err := api.SubscribeTCP(sessA, addr, func(mangaID string, ch, ver int) {
		gotAlice <- ev{mangaID, ch, ver}
	}, nil)
	if err != nil {
		t.Fatalf("subscribe alice: %v", err)
	}
	defer psAlice.Close()

	psBob, err := api.SubscribeTCP(sessB, addr, func(mangaID string, ch, ver int) {
		gotBob <- ev{mangaID, ch, ver}
	}, nil)
	if err != nil {
		t.Fatalf("subscribe bob: %v", err)
	}
	defer psBob.Close()

	// Give the hub a moment to register both sessions after auth_ok.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		hub.NotifyProgress(alice.ID, "one-piece", 42, 3)
		select {
		case e := <-gotAlice:
			if e.mangaID != "one-piece" || e.chapter != 42 || e.version != 3 {
				t.Fatalf("unexpected event: %+v", e)
			}
			select {
			case b := <-gotBob:
				t.Fatalf("bob should not receive alice's progress event, got %+v", b)
			case <-time.After(100 * time.Millisecond):
				return
			}
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for TCP progress_updated event")
}
