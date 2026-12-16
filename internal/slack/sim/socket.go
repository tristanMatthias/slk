package sim

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"github.com/tristanmatthias/slk/internal/slack"
)

// The world's Socket Mode: a real websocket on localhost, pushing what
// happens to whoever's connected, as Slack would.

type sockets struct {
	once   sync.Once
	server *httptest.Server
	mu     sync.Mutex
	subs   map[chan []byte]int // in the order they connected
	n      int
	joined int
}

// socketURL starts the socket the first time it's asked for.
func (w *World) socketURL() string {
	s := &w.sock
	s.once.Do(func() {
		s.mu.Lock()
		s.subs = map[chan []byte]int{}
		s.mu.Unlock()
		s.server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(rw, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			ch := make(chan []byte, 256)
			s.mu.Lock()
			s.joined++
			s.subs[ch] = s.joined
			s.mu.Unlock()
			defer func() { s.mu.Lock(); delete(s.subs, ch); s.mu.Unlock() }()
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			go func() { // acks are read and dropped
				defer stop()
				for {
					if _, _, err := c.Read(ctx); err != nil {
						return
					}
				}
			}()
			_ = c.Write(ctx, websocket.MessageText, []byte(`{"type":"hello"}`))
			for {
				select {
				case b := <-ch:
					if c.Write(ctx, websocket.MessageText, b) != nil {
						return
					}
				case <-ctx.Done():
					return
				}
			}
		}))
	})
	return "ws" + strings.TrimPrefix(s.server.URL, "http")
}

// Connected is how many are listening on the socket.
func (w *World) Connected() int {
	w.sock.mu.Lock()
	defer w.sock.mu.Unlock()
	return len(w.sock.subs)
}

// emit pushes an event to everyone connected.
func (w *World) emit(event obj) {
	s := &w.sock
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.subs) == 0 {
		return
	}
	s.n++
	b, _ := json.Marshal(obj{"type": "events_api", "envelope_id": "env" + slack.TS(w.clock) + string(rune('a'+s.n%26)),
		"payload": obj{"event": event}})
	// Like Slack, each event goes to one connection, taking turns.
	subs := make([]chan []byte, 0, len(s.subs))
	for ch := range s.subs {
		subs = append(subs, ch)
	}
	slices.SortFunc(subs, func(a, b chan []byte) int { return cmp.Compare(s.subs[a], s.subs[b]) })
	select {
	case subs[s.n%len(subs)] <- b:
	default: // a listener that's stopped reading misses out
	}
}

func (w *World) emitMessage(m slack.Message) {
	e := wireMsg(m)
	e["type"], e["channel"] = "message", m.Channel
	w.emit(e)
}
