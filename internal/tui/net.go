package tui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// ProgressEvent is pushed by the TCP progress hub.
type ProgressEvent struct {
	Type    string `json:"type"`
	MangaID string `json:"manga_id"`
	Chapter int    `json:"chapter"`
	Version int    `json:"version"`
}

// ChapterEvent is pushed by the UDP chapter broadcaster.
type ChapterEvent struct {
	Type    string `json:"type"`
	MangaID string `json:"manga_id"`
	Chapter int    `json:"chapter"`
}

// ChatMessage is exchanged over WebSocket.
type ChatMessage struct {
	Room string `json:"room"`
	Text string `json:"text"`
	From string `json:"from"`
}

// TCPClient connects to the backend TCP hub, authenticates, and listens for progress events.
type TCPClient struct {
	conn   net.Conn
	closed chan struct{}
	once   sync.Once
}

func ConnectTCP(addr, token string, onEvent func(ProgressEvent), onDisconnect func(error)) (*TCPClient, error) {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, err
	}

	authLine, err := json.Marshal(map[string]string{
		"type":  "auth",
		"token": token,
	})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if _, err := conn.Write(append(authLine, '\n')); err != nil {
		_ = conn.Close()
		return nil, err
	}

	tc := &TCPClient{
		conn:   conn,
		closed: make(chan struct{}),
	}

	go func() {
		scanner := bufio.NewScanner(conn)
		for scanner.Scan() {
			var ev ProgressEvent
			if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
				continue
			}
			if ev.Type == "progress_updated" && onEvent != nil {
				onEvent(ev)
			}
		}
		err := scanner.Err()
		select {
		case <-tc.closed:
		default:
			if onDisconnect != nil {
				onDisconnect(err)
			}
		}
	}()

	return tc, nil
}

func (c *TCPClient) Close() {
	c.once.Do(func() {
		close(c.closed)
		_ = c.conn.Close()
	})
}

// UDPClient sends subscribe/unsubscribe datagrams and listens for new_chapter alerts.
type UDPClient struct {
	conn       *net.UDPConn
	serverAddr *net.UDPAddr
	closed     chan struct{}
	once       sync.Once
}

func StartUDP(serverAddr string, onEvent func(ChapterEvent), onError func(error)) (*UDPClient, error) {
	raddr, err := net.ResolveUDPAddr("udp", serverAddr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil, err
	}

	uc := &UDPClient{
		conn:       conn,
		serverAddr: raddr,
		closed:     make(chan struct{}),
	}

	go func() {
		buf := make([]byte, 2048)
		for {
			n, _, err := conn.ReadFromUDP(buf)
			if err != nil {
				select {
				case <-uc.closed:
					return
				default:
					if onError != nil {
						onError(err)
					}
					return
				}
			}
			var ev ChapterEvent
			if err := json.Unmarshal(buf[:n], &ev); err != nil {
				continue
			}
			if ev.Type == "new_chapter" && onEvent != nil {
				onEvent(ev)
			}
		}
	}()

	return uc, nil
}

func (u *UDPClient) Subscribe() error {
	return u.sendControl("subscribe")
}

func (u *UDPClient) Unsubscribe() error {
	return u.sendControl("unsubscribe")
}

func (u *UDPClient) sendControl(kind string) error {
	payload, err := json.Marshal(map[string]string{"type": kind})
	if err != nil {
		return err
	}
	_, err = u.conn.WriteToUDP(payload, u.serverAddr)
	return err
}

func (u *UDPClient) Close() {
	u.once.Do(func() {
		close(u.closed)
		_ = u.conn.Close()
	})
}

// WSClient manages a single room-scoped WebSocket connection.
type WSClient struct {
	conn   *websocket.Conn
	mu     sync.Mutex
	closed chan struct{}
	once   sync.Once
}

func ConnectWS(wsURL, token string, onMsg func(ChatMessage), onDisconnect func(error)) (*WSClient, error) {
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+token)

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		return nil, err
	}

	wc := &WSClient{
		conn:   conn,
		closed: make(chan struct{}),
	}

	go func() {
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				select {
				case <-wc.closed:
				default:
					if onDisconnect != nil {
						onDisconnect(err)
					}
				}
				return
			}
			var msg ChatMessage
			if err := json.Unmarshal(raw, &msg); err != nil {
				continue
			}
			if onMsg != nil {
				onMsg(msg)
			}
		}
	}()

	return wc, nil
}

func (w *WSClient) Send(text string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.conn.WriteJSON(map[string]string{"text": text})
}

func (w *WSClient) Close() {
	w.once.Do(func() {
		close(w.closed)
		w.mu.Lock()
		_ = w.conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
		_ = w.conn.Close()
		w.mu.Unlock()
	})
}

func FormatChatLine(m ChatMessage) string {
	return fmt.Sprintf("[yellow][%s][] [green]%s[]: %s", m.Room, m.From, m.Text)
}
