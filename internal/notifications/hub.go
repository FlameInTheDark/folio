package notifications

import (
	"sync"
)

type Event struct {
	Name string `json:"-"`
	Data any    `json:"data"`
}

type Hub struct {
	mu      sync.RWMutex
	clients map[int64]map[chan Event]struct{}
}

func NewHub() *Hub {
	return &Hub{clients: make(map[int64]map[chan Event]struct{})}
}

func (h *Hub) Subscribe(userID int64) (<-chan Event, func()) {
	ch := make(chan Event, 64)
	h.mu.Lock()
	if h.clients[userID] == nil {
		h.clients[userID] = make(map[chan Event]struct{})
	}
	h.clients[userID][ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			if clients := h.clients[userID]; clients != nil {
				delete(clients, ch)
				if len(clients) == 0 {
					delete(h.clients, userID)
				}
			}
			h.mu.Unlock()
			close(ch)
		})
	}
}

func (h *Hub) Publish(userID int64, event Event) {
	if h == nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.clients[userID] {
		select {
		case ch <- event:
		default:
		}
	}
}
