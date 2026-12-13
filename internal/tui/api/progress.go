package api

import (
	"bufio"
	"encoding/json"
	"net"
	"sync"
	"time"

	"mangahub/internal/tui/session"
)

type ProgressSync struct {
	conn      net.Conn
	closeOnce sync.Once
	closed    chan struct{}
}

func SubscribeTCP(s *session.Session, tcpAddr string, onProgress func(mangaID string, chapter, version int), onDisconnect func(error)) (*ProgressSync, error) {
	conn, err := net.DialTimeout("tcp", tcpAddr, 5*time.Second)
	if err != nil {
		return nil, err
	}

	authLine, err := json.Marshal(map[string]string{
		"type":  "auth",
		"token": s.GetToken(),
	})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if _, err := conn.Write(append(authLine, '\n')); err != nil {
		_ = conn.Close()
		return nil, err
	}

	ps := &ProgressSync{
		conn:   conn,
		closed: make(chan struct{}),
	}

	go func() {
		scanner := bufio.NewScanner(conn)
		for scanner.Scan() {
			var ev struct {
				Type    string `json:"type"`
				MangaID string `json:"manga_id"`
				Chapter int    `json:"chapter"`
				Version int    `json:"version"`
			}
			if json.Unmarshal(scanner.Bytes(), &ev) == nil && ev.Type == "progress_updated" && onProgress != nil {
				onProgress(ev.MangaID, ev.Chapter, ev.Version)
			}
		}
		err := scanner.Err()
		select {
		case <-ps.closed:
		default:
			if onDisconnect != nil {
				onDisconnect(err)
			}
		}
	}()

	return ps, nil
}

func (p *ProgressSync) Close() {
	if p == nil {
		return
	}
	p.closeOnce.Do(func() {
		close(p.closed)
		if p.conn != nil {
			_ = p.conn.Close()
		}
	})
}
