// Package ws provides a topic pub/sub hub and a gorilla-websocket client with
// safe write/ping pumps. The engine publishes job step/log frames here; the API
// job-stream handler subscribes and fans them to browsers.
package ws

import (
	"encoding/json"
	"sync"
	"time"
)

// Frame is the canonical WebSocket message envelope: {type, ts, seq, payload}.
type Frame struct {
	Type    string `json:"type"`
	Ts      int64  `json:"ts"`
	Seq     int64  `json:"seq,omitempty"`
	Payload any    `json:"payload,omitempty"`
}

// Encode marshals a frame, stamping ts (ms) if unset.
func Encode(typ string, seq int64, payload any) []byte {
	f := Frame{Type: typ, Ts: time.Now().UnixMilli(), Seq: seq, Payload: payload}
	b, _ := json.Marshal(f)
	return b
}

// Subscriber receives published byte messages on a buffered channel.
type Subscriber struct {
	ch chan []byte
}

// C exposes the receive channel.
func (s *Subscriber) C() <-chan []byte { return s.ch }

// Hub fans published messages out to subscribers grouped by topic. A slow
// subscriber is dropped (non-blocking send) rather than blocking the publisher.
type Hub struct {
	mu     sync.RWMutex
	topics map[string]map[*Subscriber]struct{}
}

// NewHub creates an empty hub.
func NewHub() *Hub {
	return &Hub{topics: make(map[string]map[*Subscriber]struct{})}
}

// Subscribe registers a new subscriber on a topic.
func (h *Hub) Subscribe(topic string) *Subscriber {
	sub := &Subscriber{ch: make(chan []byte, 64)}
	h.mu.Lock()
	if h.topics[topic] == nil {
		h.topics[topic] = make(map[*Subscriber]struct{})
	}
	h.topics[topic][sub] = struct{}{}
	h.mu.Unlock()
	return sub
}

// Unsubscribe removes a subscriber and closes its channel.
func (h *Hub) Unsubscribe(topic string, sub *Subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if subs, ok := h.topics[topic]; ok {
		if _, ok := subs[sub]; ok {
			delete(subs, sub)
			close(sub.ch)
		}
		if len(subs) == 0 {
			delete(h.topics, topic)
		}
	}
}

// Publish sends data to every subscriber of a topic (non-blocking).
func (h *Hub) Publish(topic string, data []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for sub := range h.topics[topic] {
		select {
		case sub.ch <- data:
		default:
			// drop for slow consumers; they recover via REST/seq backfill.
		}
	}
}

// PublishFrame is a convenience wrapper around Publish + Encode.
func (h *Hub) PublishFrame(topic, typ string, seq int64, payload any) {
	h.Publish(topic, Encode(typ, seq, payload))
}
