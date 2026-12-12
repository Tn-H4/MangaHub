// internal/backend/tcp/hub.go
package tcp

import (
	"bufio"
	"encoding/json"
	"log"
	"net"
	"sync"
	"time"

	"mangahub/internal/backend/service"
)

type authMsg struct {
	Type      string `json:"type"`
	Token     string `json:"token"`
	SessionID string `json:"session_id,omitempty"`
}

type progressEvent struct {
	Type    string `json:"type"`
	MangaID string `json:"manga_id"`
	Chapter int    `json:"chapter"`
	Version int    `json:"version"`
}

type client struct {
	conn      net.Conn
	userID    int64
	sessionID string
	mu        sync.Mutex // serializes writes to conn
}

type Hub struct {
	auth  *service.AuthService
	mu    sync.RWMutex
	users map[int64]map[*client]struct{}
}

func NewHub(auth *service.AuthService) *Hub {
	return &Hub{
		auth:  auth,
		users: make(map[int64]map[*client]struct{}),
	}
}

func (h *Hub) ListenAndServe(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	log.Printf("TCP progress hub listening on %s", addr)
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		go h.handleConn(conn)
	}
}

func (h *Hub) handleConn(conn net.Conn) {
	defer conn.Close()

	// Require auth as the first newline-delimited JSON line.
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		return
	}
	_ = conn.SetReadDeadline(time.Time{}) // clear deadline after auth

	var auth authMsg
	if err := json.Unmarshal(scanner.Bytes(), &auth); err != nil || auth.Token == "" {
		return
	}
	claims, err := h.auth.ParseToken(auth.Token)
	if err != nil {
		return
	}

	c := &client{conn: conn, userID: claims.UserID, sessionID: auth.SessionID}
	h.addClient(c)
	defer h.removeClient(c)

	// Confirm auth to the client (optional, helpful for TUI status).
	_ = c.writeLine([]byte(`{"type":"auth_ok"}`))

	// Block until client disconnects.
	for scanner.Scan() {
	}
}

func (h *Hub) NotifyProgress(userID int64, mangaID string, chapter int, version int) {
	payload, err := json.Marshal(progressEvent{
		Type:    "progress_updated",
		MangaID: mangaID,
		Chapter: chapter,
		Version: version,
	})
	if err != nil {
		return
	}

	h.mu.RLock()
	clients := make([]*client, 0, len(h.users[userID]))
	for c := range h.users[userID] {
		clients = append(clients, c)
	}
	h.mu.RUnlock()

	for _, c := range clients {
		if err := c.writeLine(payload); err != nil {
			_ = c.conn.Close()
		}
	}
}

func (h *Hub) addClient(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.users[c.userID] == nil {
		h.users[c.userID] = make(map[*client]struct{})
	}
	h.users[c.userID][c] = struct{}{}
}

func (h *Hub) removeClient(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if sessions, ok := h.users[c.userID]; ok {
		delete(sessions, c)
		if len(sessions) == 0 {
			delete(h.users, c.userID)
		}
	}
}

func (c *client) writeLine(payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := c.conn.Write(append(payload, '\n'))
	return err
}
