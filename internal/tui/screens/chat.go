package screens

import (
	"fmt"
	"strings"
	"sync"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"mangahub/internal/tui/api"
)

type ChatScreen struct {
	Root      tview.Primitive
	deps      Deps
	roomInput *tview.InputField
	chatView  *tview.TextView
	msgInput  *tview.InputField

	mu     sync.Mutex
	conn   *api.Chat
	room   string
	connID uint64
}

func NewChat(deps Deps) *ChatScreen {
	s := &ChatScreen{
		deps: deps,
		room: "general",
	}

	s.roomInput = tview.NewInputField().
		SetLabel(" Room: ").
		SetText("general").
		SetFieldWidth(24)

	s.roomInput.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			s.Connect(s.roomInput.GetText())
			s.deps.App.SetFocus(s.msgInput)
		case tcell.KeyTab:
			s.deps.App.SetFocus(s.msgInput)
		}
	})

	joinBtn := tview.NewButton("Join Room").SetSelectedFunc(func() {
		s.Connect(s.roomInput.GetText())
		s.deps.App.SetFocus(s.msgInput)
	})
	reconnectBtn := tview.NewButton("Reconnect").SetSelectedFunc(func() {
		s.Connect(s.currentRoom())
		s.deps.App.SetFocus(s.msgInput)
	})

	roomBar := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(s.roomInput, 0, 1, false).
		AddItem(nil, 1, 0, false).
		AddItem(joinBtn, 13, 0, false).
		AddItem(nil, 1, 0, false).
		AddItem(reconnectBtn, 13, 0, false)
	roomBar.SetBorder(true).SetTitle(" Chat Room (Tab: Switch Room/Message) ")

	s.chatView = tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWordWrap(true).
		SetChangedFunc(func() {
			s.chatView.ScrollToEnd()
		})
	s.chatView.SetBorder(true).SetTitle(" Messages — #general ")

	s.msgInput = tview.NewInputField().
		SetLabel(" Message: ").
		SetPlaceholder("Type a message and press Enter...").
		SetFieldWidth(0)

	s.msgInput.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			s.sendCurrentMessage()
		case tcell.KeyTab:
			s.deps.App.SetFocus(s.roomInput)
		}
	})
	s.msgInput.SetBorder(true)

	s.Root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(roomBar, 3, 0, false).
		AddItem(s.chatView, 0, 1, false).
		AddItem(s.msgInput, 3, 0, true)

	return s
}

func (s *ChatScreen) Focus() {
	s.deps.App.SetFocus(s.msgInput)
}

func (s *ChatScreen) currentRoom() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.room == "" {
		return "general"
	}
	return s.room
}

func (s *ChatScreen) Enter() {
	s.Connect(s.currentRoom())
	s.Focus()
}

// Connect closes any active WebSocket connection and joins the given room.
func (s *ChatScreen) Connect(room string) {
	room = strings.TrimSpace(room)
	if room == "" {
		room = "general"
	}

	s.mu.Lock()
	old := s.conn
	s.conn = nil
	s.room = room
	s.connID++
	myID := s.connID
	s.mu.Unlock()

	if old != nil {
		_ = old.Close()
	}

	s.roomInput.SetText(room)
	s.chatView.SetTitle(fmt.Sprintf(" Messages — #%s ", tview.Escape(room)))
	fmt.Fprintf(s.chatView, "[gray]--- Connecting to #%s ---[-]\n", tview.Escape(room))
	s.deps.SetStatus(fmt.Sprintf("[yellow]Connecting to chat room #%s...[-]", room))

	go func() {
		chat, err := api.DialChat(s.deps.Session, room)
		if err != nil {
			s.deps.App.QueueUpdateDraw(func() {
				if !s.isActive(myID) {
					return
				}
				if IsUnauthorized(err) {
					s.deps.OnLogout()
					s.deps.SetStatus("[red]Please log in again[-]")
					return
				}
				fmt.Fprintf(s.chatView, "[red]Failed to join #%s: %s[-]\n", tview.Escape(room), tview.Escape(api.FriendlyError(err)))
				s.deps.SetStatus("[red]" + api.FriendlyError(err) + "[-]")
			})
			return
		}

		s.mu.Lock()
		if s.connID != myID {
			s.mu.Unlock()
			_ = chat.Close()
			return
		}
		s.conn = chat
		s.mu.Unlock()

		s.deps.App.QueueUpdateDraw(func() {
			if !s.isActive(myID) {
				return
			}
			fmt.Fprintf(s.chatView, "[green]Connected to #%s[-]\n", tview.Escape(room))
			s.deps.SetStatus(fmt.Sprintf("[green]Connected to #%s[-]", room))
		})

		chat.Listen(
			func(m api.ChatMsg) {
				s.deps.App.QueueUpdateDraw(func() {
					if !s.isActive(myID) {
						return
					}
					from := m.From
					if from == "" {
						from = "system"
					}
					fmt.Fprintf(s.chatView, "[yellow]%s[white]: %s\n", tview.Escape(from), tview.Escape(m.Text))
				})
			},
			func(err error) {
				s.deps.App.QueueUpdateDraw(func() {
					if !s.isActive(myID) {
						return
					}
					s.mu.Lock()
					if s.connID == myID {
						s.conn = nil
					}
					s.mu.Unlock()
					fmt.Fprintf(s.chatView, "[gray]--- Disconnected from #%s ---[-]\n", tview.Escape(room))
					s.deps.SetStatus("[yellow]Chat disconnected[-]")
				})
			},
		)
	}()
}

// Disconnect closes the active WebSocket connection so the backend Hub unregisters this client.
func (s *ChatScreen) Disconnect() {
	s.mu.Lock()
	old := s.conn
	s.conn = nil
	s.connID++
	s.mu.Unlock()

	if old != nil {
		_ = old.Close()
	}
}

func (s *ChatScreen) isActive(id uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connID == id
}

func (s *ChatScreen) sendCurrentMessage() {
	text := strings.TrimSpace(s.msgInput.GetText())
	if text == "" {
		return
	}

	s.mu.Lock()
	chat := s.conn
	room := s.room
	s.mu.Unlock()

	if chat == nil {
		s.deps.SetStatus("[red]Not connected to chat. Press Reconnect.[-]")
		return
	}

	s.msgInput.SetText("")
	go func() {
		if err := chat.Send(room, text); err != nil {
			s.deps.App.QueueUpdateDraw(func() {
				s.deps.SetStatus("[red]Failed to send message: " + err.Error() + "[-]")
			})
		}
	}()
}
