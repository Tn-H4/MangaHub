package ws

import "encoding/json"

type Message struct {
	Room string `json:"room"`
	Text string `json:"text"`
	From string `json:"from"`
}

type Hub struct {
	rooms      map[string]map[*Client]bool
	register   chan *Client
	unregister chan *Client
	broadcast  chan Message
}

func NewHub() *Hub {
	return &Hub{
		rooms:      make(map[string]map[*Client]bool),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		broadcast:  make(chan Message, 64),
	}
}

// Run owns the rooms map in a single goroutine, so no mutex is needed.
func (h *Hub) Run() {
	for {
		select {
		case client := <-h.register:
			if h.rooms[client.room] == nil {
				h.rooms[client.room] = make(map[*Client]bool)
			}
			h.rooms[client.room][client] = true

		case client := <-h.unregister:
			if members, ok := h.rooms[client.room]; ok {
				if _, exists := members[client]; exists {
					delete(members, client)
					close(client.send)
					if len(members) == 0 {
						delete(h.rooms, client.room)
					}
				}
			}

		case msg := <-h.broadcast:
			payload, err := json.Marshal(msg)
			if err != nil {
				continue
			}
			members := h.rooms[msg.Room]
			for client := range members {
				select {
				case client.send <- payload:
				default:
					delete(members, client)
					close(client.send)
				}
			}
		}
	}
}

func (h *Hub) Register(c *Client) {
	h.register <- c
}
