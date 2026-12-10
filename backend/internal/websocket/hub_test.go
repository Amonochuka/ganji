package websocket

import (
	"errors"
	"sync"
	"testing"
)

func TestHubPublishesOnlyWithinDealRoom(t *testing.T) {
	hub := NewHub(2)
	first, err := hub.Add("deal-1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := hub.Add("deal-2")
	if err != nil {
		t.Fatal(err)
	}

	if delivered := hub.Publish("deal-1", Event{Type: "deal.changed"}); delivered != 1 {
		t.Fatalf("delivered to %d subscriptions, want 1", delivered)
	}
	got := <-first.Events
	if got.DealID != "deal-1" || got.Type != "deal.changed" || got.OccurredAt.IsZero() {
		t.Fatalf("unexpected event: %+v", got)
	}
	select {
	case got := <-second.Events:
		t.Fatalf("event crossed deal rooms: %+v", got)
	default:
	}
}

func TestHubRemoveIsIdempotentAndClosesSubscription(t *testing.T) {
	hub := NewHub(1)
	subscription, err := hub.Add("deal-1")
	if err != nil {
		t.Fatal(err)
	}

	hub.Remove(subscription)
	hub.Remove(subscription)
	if delivered := hub.Publish("deal-1", Event{Type: "deal.changed"}); delivered != 0 {
		t.Fatalf("removed subscription received publication; delivered=%d", delivered)
	}
	if _, ok := <-subscription.Events; ok {
		t.Fatal("expected subscription channel to be closed")
	}
}

func TestHubEvictsOnlySlowSubscriber(t *testing.T) {
	hub := NewHub(1)
	slow, err := hub.Add("deal-1")
	if err != nil {
		t.Fatal(err)
	}
	fast, err := hub.Add("deal-1")
	if err != nil {
		t.Fatal(err)
	}

	event := Event{Type: "deal.changed"}
	if delivered := hub.Publish("deal-1", event); delivered != 2 {
		t.Fatalf("first publish reached %d subscriptions, want 2", delivered)
	}
	<-fast.Events

	if delivered := hub.Publish("deal-1", event); delivered != 1 {
		t.Fatalf("second publish reached %d subscriptions, want only fast subscriber", delivered)
	}
	<-fast.Events
	if _, ok := <-slow.Events; !ok {
		t.Fatal("slow subscriber should retain its queued event before closure")
	}
	if _, ok := <-slow.Events; ok {
		t.Fatal("slow subscriber should be removed and closed")
	}

	if delivered := hub.Publish("deal-1", event); delivered != 1 {
		t.Fatalf("evicted subscriber was retained; delivered=%d", delivered)
	}
	<-fast.Events
}

func TestHubCloseClosesRoomsAndRejectsNewSubscriptions(t *testing.T) {
	hub := NewHub(1)
	subscription, err := hub.Add("deal-1")
	if err != nil {
		t.Fatal(err)
	}

	hub.Close()
	hub.Close()
	if _, ok := <-subscription.Events; ok {
		t.Fatal("expected hub close to close subscription")
	}
	if delivered := hub.Publish("deal-1", Event{Type: "deal.changed"}); delivered != 0 {
		t.Fatalf("closed hub delivered to %d subscriptions", delivered)
	}
	if _, err := hub.Add("deal-2"); !errors.Is(err, ErrHubClosed) {
		t.Fatalf("Add error = %v, want ErrHubClosed", err)
	}
}

func TestHubRejectsEmptyDealID(t *testing.T) {
	hub := NewHub(1)
	for _, dealID := range []string{"", " \t\n"} {
		if _, err := hub.Add(dealID); !errors.Is(err, ErrInvalidSubscription) {
			t.Errorf("Add(%q) error = %v, want ErrInvalidSubscription", dealID, err)
		}
	}
}

func TestHubConcurrentLifecycle(t *testing.T) {
	hub := NewHub(4)
	const workers = 32
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)

	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			<-start

			subscription, err := hub.Add("deal-1")
			if err != nil {
				if !errors.Is(err, ErrHubClosed) {
					t.Errorf("Add returned unexpected error: %v", err)
				}
				return
			}
			for j := 0; j < 8; j++ {
				hub.Publish("deal-1", Event{Type: "deal.changed"})
			}
			hub.Remove(subscription)
		}()
	}

	close(start)
	hub.Close()
	wg.Wait()
}
