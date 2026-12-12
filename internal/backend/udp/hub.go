package udp

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"sync"
)

type message struct {
	Type    string `json:"type"`
	Token   string `json:"token,omitempty"`
	MangaID string `json:"manga_id,omitempty"`
	Chapter int    `json:"chapter,omitempty"`
}

type Hub struct {
	conn   *net.UDPConn
	verify func(token string) error // reuse your JWT verify function
	mu     sync.RWMutex
	subs   map[string]*net.UDPAddr // key: addr.String()
}

func New(addr string, verify func(string) error) (*Hub, error) {
	ua, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", ua)
	if err != nil {
		return nil, err
	}
	return &Hub{conn: conn, verify: verify, subs: map[string]*net.UDPAddr{}}, nil
}

// Run reads subscribe/unsubscribe datagrams. Call in a goroutine.
func (h *Hub) Run() {
	buf := make([]byte, 2048)
	for {
		n, from, err := h.conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// On Windows, sending to a closed port can surface here as
			// "forcibly closed by the remote host". Never exit on it.
			continue
		}
		var m message
		if json.Unmarshal(buf[:n], &m) != nil {
			continue // ignore garbage
		}
		switch m.Type {
		case "subscribe":
			if h.verify(m.Token) != nil {
				h.reply(from, message{Type: "error"})
				continue
			}
			h.mu.Lock()
			h.subs[from.String()] = from
			h.mu.Unlock()
			h.reply(from, message{Type: "subscribed"})
		case "unsubscribe":
			h.mu.Lock()
			delete(h.subs, from.String())
			h.mu.Unlock()
			h.reply(from, message{Type: "unsubscribed"})
		}
	}
}

func (h *Hub) reply(to *net.UDPAddr, m message) {
	b, _ := json.Marshal(m)
	_, _ = h.conn.WriteToUDP(b, to)
}

// NotifyNewChapter implements ReleaseNotifier.
func (h *Hub) NotifyNewChapter(mangaID string, chapter int) {
	b, _ := json.Marshal(message{Type: "new_chapter", MangaID: mangaID, Chapter: chapter})

	h.mu.RLock()
	targets := make([]*net.UDPAddr, 0, len(h.subs))
	for _, a := range h.subs {
		targets = append(targets, a)
	}
	h.mu.RUnlock()

	for _, a := range targets {
		if _, err := h.conn.WriteToUDP(b, a); err != nil {
			log.Printf("udp send to %s failed: %v", a, err)
			h.mu.Lock()
			delete(h.subs, a.String()) // drop dead receiver, keep going
			h.mu.Unlock()
		}
	}
}

func (h *Hub) Addr() string { return h.conn.LocalAddr().String() }
func (h *Hub) Close() error { return h.conn.Close() }
