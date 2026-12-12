package api

import (
	"encoding/json"
	"errors"
	"net"
	"sync"

	"mangahub/internal/tui/session"
)

type Notifier struct {
	conn      *net.UDPConn
	srv       *net.UDPAddr
	closeOnce sync.Once
}

func (n *Notifier) listen(onNotice func(mangaID string, chapter int)) {
	buf := make([]byte, 2048)
	for {
		sz, _, err := n.conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return // Close() was called, stop the goroutine
			}
			continue // transient error (common on Windows), keep listening
		}
		var m struct {
			Type    string `json:"type"`
			MangaID string `json:"manga_id"`
			Chapter int    `json:"chapter"`
		}
		if json.Unmarshal(buf[:sz], &m) == nil && m.Type == "new_chapter" && onNotice != nil {
			onNotice(m.MangaID, m.Chapter)
		}
	}
}

func SubscribeUDP(s *session.Session, udpAddr string, onNotice func(mangaID string, chapter int)) (*Notifier, error) {
	sa, err := net.ResolveUDPAddr("udp", udpAddr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", nil)
	if err != nil {
		return nil, err
	}
	sub, _ := json.Marshal(map[string]string{"type": "subscribe", "token": s.GetToken()})
	if _, err := conn.WriteToUDP(sub, sa); err != nil {
		conn.Close()
		return nil, err
	}
	n := &Notifier{conn: conn, srv: sa}
	go n.listen(onNotice)
	return n, nil
}

func (n *Notifier) Close() {
	if n == nil {
		return
	}
	n.closeOnce.Do(func() {
		if n.conn == nil {
			return
		}
		b, _ := json.Marshal(map[string]string{"type": "unsubscribe"})
		_, _ = n.conn.WriteToUDP(b, n.srv)
		_ = n.conn.Close()
	})
}
