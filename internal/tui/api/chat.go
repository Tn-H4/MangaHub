package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/gorilla/websocket"

	"mangahub/internal/tui/session"
)

type ChatMsg struct {
	Type string `json:"type,omitempty"`
	Room string `json:"room"`
	From string `json:"from,omitempty"`
	Text string `json:"text"`
}

type Chat struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func DialChat(s *session.Session, room string) (*Chat, error) {
	room = strings.TrimSpace(room)
	if room == "" {
		room = "general"
	}

	wsBase := s.GetBaseURL()
	switch {
	case strings.HasPrefix(wsBase, "https://"):
		wsBase = "wss://" + strings.TrimPrefix(wsBase, "https://")
	case strings.HasPrefix(wsBase, "http://"):
		wsBase = "ws://" + strings.TrimPrefix(wsBase, "http://")
	}

	wsURL := fmt.Sprintf("%s/ws?room=%s", wsBase, url.QueryEscape(room))
	h := http.Header{}
	if tok := s.GetToken(); tok != "" {
		h.Set("Authorization", "Bearer "+tok)
	}

	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, h)
	if err != nil {
		if resp != nil {
			return nil, &APIError{Status: resp.StatusCode, Message: "chat connection rejected"}
		}
		return nil, fmt.Errorf("chat unreachable: %w", err)
	}
	return &Chat{conn: conn}, nil
}

func (c *Chat) Send(room, text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.WriteJSON(ChatMsg{
		Type: "chat",
		Room: room,
		Text: text,
	})
}

// Listen blocks until the connection closes; run it in a goroutine.
// Callers must wrap widget updates inside app.QueueUpdateDraw.
func (c *Chat) Listen(onMsg func(ChatMsg), onClose func(error)) {
	for {
		var m ChatMsg
		if err := c.conn.ReadJSON(&m); err != nil {
			if onClose != nil {
				onClose(err)
			}
			return
		}
		if onMsg != nil {
			onMsg(m)
		}
	}
}

func (c *Chat) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}
