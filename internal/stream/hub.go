package stream

import (
	"errors"
	"sync"
)

// ErrHubFull is returned when the maximum number of simultaneous clients is reached.
var ErrHubFull = errors.New("stream hub: max clients reached")

// Hub broadcasts the latest video frame to connected clients using a zero-queue
// drop policy (1-slot buffered channel per client).
type Hub struct {
	mu         sync.RWMutex
	clients    map[chan []byte]struct{}
	maxClients int
}

// NewHub creates a Hub that allows up to maxClients simultaneous subscribers.
func NewHub(maxClients int) *Hub {
	if maxClients <= 0 {
		maxClients = 2
	}
	return &Hub{
		clients:    make(map[chan []byte]struct{}),
		maxClients: maxClients,
	}
}

// Subscribe registers a new client and returns its 1-slot frame channel along
// with an unsubscribe function. Returns ErrHubFull if the client limit is reached.
func (h *Hub) Subscribe() (<-chan []byte, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.clients) >= h.maxClients {
		return nil, nil, ErrHubFull
	}

	ch := make(chan []byte, 1)
	h.clients[ch] = struct{}{}

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.clients, ch)
			close(ch)
			h.mu.Unlock()
		})
	}

	return ch, unsubscribe, nil
}

// Broadcast pushes frame to every connected client without blocking.
// If a client's 1-slot buffer is full, the stale frame is drained and replaced
// with the latest frame.
func (h *Hub) Broadcast(frame []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for ch := range h.clients {
		select {
		case ch <- frame:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- frame:
			default:
			}
		}
	}
}

// ClientCount returns the number of currently subscribed clients.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}
