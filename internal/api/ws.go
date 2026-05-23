package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	CheckOrigin:     func(r *http.Request) bool { return true },
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

// client wraps a single WebSocket connection with a dedicated write goroutine,
// eliminating the need for a write mutex (gorilla/websocket is not concurrent-write safe).
type client struct {
	conn   *websocket.Conn
	sendCh chan []byte
	hub    *Hub
}

func newClient(conn *websocket.Conn, hub *Hub) *client {
	return &client{conn: conn, sendCh: make(chan []byte, 32), hub: hub}
}

// writePump drains sendCh and writes messages; one goroutine per connection.
func (c *client) writePump() {
	defer func() {
		c.hub.unregister(c)
		c.conn.Close()
	}()
	for msg := range c.sendCh {
		c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			return
		}
	}
}

// readPump detects client disconnects and drives pong handling.
func (c *client) readPump() {
	defer func() {
		c.hub.unregister(c)
		c.conn.Close()
	}()
	c.conn.SetReadLimit(512)
	c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}

// Hub manages all active WebSocket clients and broadcasts metrics snapshots.
type Hub struct {
	mu      sync.RWMutex
	clients map[*client]struct{}
	srv     *Server
}

func newHub(srv *Server) *Hub {
	return &Hub{clients: make(map[*client]struct{}), srv: srv}
}

// ServeWS upgrades an HTTP connection to WebSocket and registers it with the Hub.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.srv.log.Warn("ws upgrade failed", "err", err)
		return
	}
	c := newClient(conn, h)
	h.register(c)
	go c.writePump()
	go c.readPump()
}

func (h *Hub) register(c *client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.sendCh) // signals writePump to exit
	}
	h.mu.Unlock()
}

// broadcast enqueues a message to every connected client's write channel.
func (h *Hub) broadcast(data []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		select {
		case c.sendCh <- data:
		default:
			// Slow client — drop the message rather than blocking the broadcast loop.
		}
	}
}

// run is the main broadcast loop.
func (h *Hub) run(ctx context.Context) {
	ticker := time.NewTicker(h.srv.broadcastInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			snap := h.srv.metrics.Snapshot()
			if h.srv.frontier != nil {
				snap.FrontierDepth = h.srv.frontier.Len()
			}

			// Persist to PostgreSQL (best-effort)
			if h.srv.querier != nil {
				_ = h.srv.querier.InsertCrawlStat(ctx,
					snap.QPS, snap.PagesTotal, snap.PagesDeduped,
					snap.URLsDiscovered, snap.Errors,
					snap.FrontierDepth, snap.ActiveWorkers)
			}

			data, err := json.Marshal(snap)
			if err != nil {
				continue
			}
			h.broadcast(data)
		}
	}
}

// ConnectedClients returns the number of active WebSocket connections.
func (h *Hub) ConnectedClients() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}
