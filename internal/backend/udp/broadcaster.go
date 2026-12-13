// internal/backend/udp/broadcaster.go
package udp

import (
	"encoding/json"
	"log"
	"net"
	"sync"
)

type controlMsg struct {
	Type string `json:"type"` // "subscribe" | "unsubscribe"
}

type newChapterEvent struct {
	Type    string `json:"type"`
	MangaID string `json:"manga_id"`
	Chapter int    `json:"chapter"`
}

type Broadcaster struct {
	mu          sync.RWMutex
	subscribers map[string]net.Addr
	conn        net.PacketConn
}

func NewBroadcaster() *Broadcaster {
	return &Broadcaster{
		subscribers: make(map[string]net.Addr),
	}
}

func (b *Broadcaster) Bind(addr string) error {
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.conn = pc
	b.mu.Unlock()
	log.Printf("UDP chapter broadcaster listening on %s", pc.LocalAddr().String())
	return nil
}

func (b *Broadcaster) Addr() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.conn == nil {
		return ""
	}
	return b.conn.LocalAddr().String()
}

func (b *Broadcaster) Close() error {
	b.mu.RLock()
	pc := b.conn
	b.mu.RUnlock()
	if pc == nil {
		return nil
	}
	return pc.Close()
}

func (b *Broadcaster) ListenAndServe(addr string) error {
	if err := b.Bind(addr); err != nil {
		return err
	}
	return b.Serve()
}

func (b *Broadcaster) Serve() error {
	b.mu.RLock()
	pc := b.conn
	b.mu.RUnlock()

	buf := make([]byte, 2048)
	for {
		n, remoteAddr, err := pc.ReadFrom(buf)
		if err != nil {
			return err
		}
		var msg controlMsg
		if err := json.Unmarshal(buf[:n], &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "subscribe":
			b.mu.Lock()
			b.subscribers[remoteAddr.String()] = remoteAddr
			b.mu.Unlock()
		case "unsubscribe":
			b.mu.Lock()
			delete(b.subscribers, remoteAddr.String())
			b.mu.Unlock()
		}
	}
}

func (b *Broadcaster) NotifyNewChapter(mangaID string, chapter int) {
	payload, err := json.Marshal(newChapterEvent{
		Type:    "new_chapter",
		MangaID: mangaID,
		Chapter: chapter,
	})
	if err != nil {
		return
	}

	b.mu.RLock()
	pc := b.conn
	targets := make([]net.Addr, 0, len(b.subscribers))
	for _, addr := range b.subscribers {
		targets = append(targets, addr)
	}
	b.mu.RUnlock()

	if pc == nil {
		return
	}
	for _, addr := range targets {
		if _, err := pc.WriteTo(payload, addr); err != nil {
			log.Printf("udp notify %s failed: %v", addr.String(), err)
		}
	}
}