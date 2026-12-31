// Package chat carries live events from the daemon to the desktop and phone apps.
package chat

import (
	"sync"

	"kairo/internal/config"
)

// Event kinds: "notice" (reminder, job result, alert), "message" (a session has
// new messages or steps), "status" (a session started or stopped working),
// "approvals" (the open questions changed), "alert" (the phone app has something
// new to notify about), "today" (the Today page changed).
type Event struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`

	Session string `json:"session,omitempty"`
}

func SocketPath() string {
	return config.Path("kairo.sock")
}

type Hub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

func (h *Hub) Subscribe() (chan Event, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[chan Event]struct{}{}
	}
	ch := make(chan Event, 64)
	h.subs[ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// Publish never blocks: a window that falls behind misses events.
func (h *Hub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
		}
	}
}
