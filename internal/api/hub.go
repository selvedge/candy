package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/selvedge/candy/internal/engine"
)

// publishInterval caps pushes at five per second (6.4), whatever the bus load.
const publishInterval = 200 * time.Millisecond

type client struct {
	send chan []byte
}

// hub fans state and bus data out to every browser. Publishing runs on its
// own goroutine and never blocks on a slow browser, so page loads and
// disconnects cannot disturb cyclic timing (NF-2).
type hub struct {
	eng *engine.Engine
	log *slog.Logger

	mu      sync.Mutex
	clients map[*client]struct{}
	defs    bool
}

func newHub(eng *engine.Engine, log *slog.Logger) *hub {
	return &hub{eng: eng, log: log, clients: map[*client]struct{}{}}
}

type stateMessage struct {
	Type    string `json:"type"`
	Clients int    `json:"clients"`
	engine.State
}

func (h *hub) stateBytes(clients int) ([]byte, uint64) {
	st, v := h.eng.Snapshot()
	b, _ := json.Marshal(stateMessage{Type: "state", Clients: clients, State: st})
	return b, v
}

// notifyDefs tells every browser to refetch definitions.
func (h *hub) notifyDefs() {
	h.mu.Lock()
	h.defs = true
	h.mu.Unlock()
}

func (h *hub) broadcast(b []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.send <- b:
		default:
			// The browser is not keeping up. Drop it; it reconnects and
			// receives a complete state.
			delete(h.clients, c)
			close(c.send)
		}
	}
}

func (h *hub) run(stop <-chan struct{}) {
	t := time.NewTicker(publishInterval)
	defer t.Stop()
	var lastVersion uint64
	lastClients := -1
	lastState := time.Time{}
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		h.mu.Lock()
		n := len(h.clients)
		defs := h.defs
		h.defs = false
		h.mu.Unlock()
		if n == 0 {
			lastClients = 0
			h.eng.Bus(true) // keep the pending trace from going stale
			continue
		}
		if defs {
			h.broadcast([]byte(`{"type":"defs"}`))
		}
		// State goes out when it changed, and at least once a second so
		// counters and error figures stay fresh.
		if v := h.eng.Version(); v != lastVersion || n != lastClients || time.Since(lastState) > time.Second {
			b, ver := h.stateBytes(n)
			lastVersion, lastClients, lastState = ver, n, time.Now()
			h.broadcast(b)
		}
		b, _ := json.Marshal(struct {
			Type       string                         `json:"type"`
			Interfaces map[string]engine.BusInterface `json:"interfaces"`
		}{"bus", h.eng.Bus(true)})
		h.broadcast(b)
	}
}

func (h *hub) serve(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// Same-origin by default; the Vite dev server proxies from localhost.
		OriginPatterns: []string{"localhost:*", "127.0.0.1:*"},
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	c := &client{send: make(chan []byte, 32)}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	n := len(h.clients)
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if _, ok := h.clients[c]; ok {
			delete(h.clients, c)
			close(c.send)
		}
		h.mu.Unlock()
	}()

	// CloseRead handles pings and notices when the browser goes away.
	ctx := conn.CloseRead(r.Context())
	first, _ := h.stateBytes(n)
	if err := write(ctx, conn, first); err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case b, ok := <-c.send:
			if !ok {
				conn.Close(websocket.StatusPolicyViolation, "too slow")
				return
			}
			if err := write(ctx, conn, b); err != nil {
				return
			}
		}
	}
}

func write(ctx context.Context, conn *websocket.Conn, b []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, b)
}
