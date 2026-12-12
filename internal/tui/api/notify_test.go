package api_test

import (
	"errors"
	"testing"
	"time"

	"mangahub/internal/backend/udp"
	"mangahub/internal/tui/api"
	"mangahub/internal/tui/session"
)

func TestSubscribeUDPReceivesChapterRelease(t *testing.T) {
	hub, err := udp.New("127.0.0.1:0", func(tok string) error {
		if tok != "valid-token" {
			return errors.New("invalid token")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("start udp hub: %v", err)
	}
	defer hub.Close()
	go hub.Run()

	sess := session.New("http://localhost:8080")
	sess.SetAuth("valid-token", "alice")

	type notice struct {
		mangaID string
		chapter int
	}
	got := make(chan notice, 1)

	notifier, err := api.SubscribeUDP(sess, hub.Addr(), func(mangaID string, chapter int) {
		got <- notice{mangaID: mangaID, chapter: chapter}
	})
	if err != nil {
		t.Fatalf("subscribe udp: %v", err)
	}
	defer notifier.Close()

	// Give the hub a moment to process the subscribe datagram, then broadcast.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		hub.NotifyNewChapter("one-piece", 1105)
		select {
		case n := <-got:
			if n.mangaID != "one-piece" || n.chapter != 1105 {
				t.Fatalf("unexpected notice: %+v", n)
			}
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for new_chapter UDP notification")
}
