package ws

import (
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = 20 * time.Second
)

// Upgrader accepts same-origin and dev connections. The Vite dev proxy forwards
// the browser Origin, so we allow all origins here (the API is local-only and
// role-gated via cookie/query).
var Upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin:     func(_ *http.Request) bool { return true },
}

// Client wraps a websocket connection with a buffered send queue and a single
// writer goroutine (the only goroutine allowed to write to the socket).
type Client struct {
	conn   *websocket.Conn
	send   chan []byte
	once   sync.Once
	closed chan struct{}
}

// Upgrade performs the WebSocket handshake and returns a Client.
func Upgrade(w http.ResponseWriter, r *http.Request) (*Client, error) {
	conn, err := Upgrader.Upgrade(w, r, nil)
	if err != nil {
		return nil, err
	}
	return &Client{
		conn:   conn,
		send:   make(chan []byte, 128),
		closed: make(chan struct{}),
	}, nil
}

// Send queues a message for delivery. Returns false if the client is closing or
// its queue is full (slow consumer).
func (c *Client) Send(b []byte) bool {
	select {
	case <-c.closed:
		return false
	case c.send <- b:
		return true
	default:
		return false
	}
}

// SendFrame queues an encoded frame.
func (c *Client) SendFrame(typ string, seq int64, payload any) bool {
	return c.Send(Encode(typ, seq, payload))
}

// Closed returns a channel closed when the client shuts down.
func (c *Client) Closed() <-chan struct{} { return c.closed }

// Close shuts down the client exactly once.
func (c *Client) Close() {
	c.once.Do(func() {
		close(c.closed)
		_ = c.conn.Close()
	})
}

// WritePump drains the send queue and emits periodic pings. It returns (and
// closes the client) on any write error or when the client is closed.
func (c *Client) WritePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.Close()
	}()
	for {
		select {
		case <-c.closed:
			return
		case msg := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// ReadPump reads messages, dispatching each to onMessage, until the peer closes
// or times out. It enforces a read deadline refreshed by pongs. Pass a nil
// onMessage for read-only streams (it still drains to detect close/pong).
func (c *Client) ReadPump(onMessage func(data []byte)) {
	defer c.Close()
	c.conn.SetReadLimit(1 << 20)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		if onMessage != nil {
			onMessage(data)
		}
	}
}
