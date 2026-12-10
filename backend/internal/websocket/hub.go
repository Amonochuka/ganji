package websocket

import (
	"errors"
	"strings"
	"sync"
	"time"
)

const defaultQueueSize = 16

var (
	ErrInvalidSubscription = errors.New("websocket: deal id is required")
	ErrHubClosed           = errors.New("websocket: hub is closed")
)

// Event contains notification metadata only. Clients fetch authoritative deal
// state through the REST API rather than trusting event payloads.
type Event struct {
	Type        string    `json:"type"`
	DealID      string    `json:"deal_id"`
	Revision    uint64    `json:"revision,omitempty"`
	MilestoneID string    `json:"milestone_id,omitempty"`
	OccurredAt  time.Time `json:"occurred_at"`
}

// Subscription receives events published to one deal room. Its channel is
// closed when it is removed, evicted for a full queue, or the hub is closed.
type Subscription struct {
	DealID string
	Events <-chan Event

	events chan Event
	hub    *Hub
}

// Hub fans out deal events to bounded, in-memory per-deal subscriptions.
type Hub struct {
	mu        sync.Mutex
	rooms     map[string]map[*Subscription]struct{}
	queueSize int
	closed    bool
}

func NewHub(queueSize int) *Hub {
	if queueSize <= 0 {
		queueSize = defaultQueueSize
	}
	return &Hub{
		rooms:     make(map[string]map[*Subscription]struct{}),
		queueSize: queueSize,
	}
}

// Add creates a subscription to a deal room.
func (h *Hub) Add(dealID string) (*Subscription, error) {
	if strings.TrimSpace(dealID) == "" {
		return nil, ErrInvalidSubscription
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrHubClosed
	}

	dealID = strings.TrimSpace(dealID)
	events := make(chan Event, h.queueSize)
	subscription := &Subscription{
		DealID: dealID,
		Events: events,
		events: events,
		hub:    h,
	}
	if h.rooms[dealID] == nil {
		h.rooms[dealID] = make(map[*Subscription]struct{})
	}
	h.rooms[dealID][subscription] = struct{}{}
	return subscription, nil
}

// Remove unregisters a subscription. It is safe to call more than once.
func (h *Hub) Remove(subscription *Subscription) {
	if subscription == nil || subscription.hub != h {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(subscription)
}

// Publish sends an event to subscribers of dealID without blocking. A
// subscription whose bounded queue is full is removed so it cannot impede
// producers or retain permanently stale clients. The return value is the
// number of subscriptions that accepted the event.
func (h *Hub) Publish(dealID string, event Event) int {
	dealID = strings.TrimSpace(dealID)
	if dealID == "" || event.Type == "" {
		return 0
	}

	event.DealID = dealID
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return 0
	}

	room := h.rooms[dealID]
	delivered := 0
	for subscription := range room {
		select {
		case subscription.events <- event:
			delivered++
		default:
			h.removeLocked(subscription)
		}
	}
	return delivered
}

// Close closes all subscriptions and prevents further additions or publishes.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for _, room := range h.rooms {
		for subscription := range room {
			close(subscription.events)
		}
	}
	h.rooms = make(map[string]map[*Subscription]struct{})
}

func (h *Hub) removeLocked(subscription *Subscription) {
	room := h.rooms[subscription.DealID]
	if _, ok := room[subscription]; !ok {
		return
	}
	delete(room, subscription)
	close(subscription.events)
	if len(room) == 0 {
		delete(h.rooms, subscription.DealID)
	}
}
