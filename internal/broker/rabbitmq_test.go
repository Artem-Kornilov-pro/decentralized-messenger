package broker

import (
	"errors"
	"os"
	"testing"
	"time"
)

// newTestRabbitMQ connects to the server at RABBITMQ_TEST_URL and skips the test
// when it is not set; see `make test-integration`.
func newTestRabbitMQ(t *testing.T) *RabbitMQ {
	t.Helper()
	url := os.Getenv("RABBITMQ_TEST_URL")
	if url == "" {
		t.Skip("RABBITMQ_TEST_URL is not set")
	}
	r, err := NewRabbitMQ(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

// waitFor publishes evt from pub until it arrives on sub, retrying while either
// side is reconnecting.
func waitFor(t *testing.T, pub *RabbitMQ, sub <-chan Event, evt Event) {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		if err := pub.Publish(evt); err != nil && !errors.Is(err, errDisconnected) {
			t.Logf("publish: %v", err)
		}
		select {
		case got := <-sub:
			if got == evt {
				return
			}
		case <-time.After(200 * time.Millisecond):
		case <-deadline:
			t.Fatalf("event %+v was not delivered", evt)
		}
	}
}

func TestRabbitMQDeliversBetweenNodes(t *testing.T) {
	a, b := newTestRabbitMQ(t), newTestRabbitMQ(t)
	sub, cancel, err := b.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	waitFor(t, a, sub, Event{Kind: EntryAppended, ChatID: "between-nodes", Sequence: 7, EntryHash: "abc"})
}

func TestRabbitMQSurvivesConnectionLoss(t *testing.T) {
	r := newTestRabbitMQ(t)
	sub, cancel, err := r.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	waitFor(t, r, sub, Event{Kind: EntryAppended, ChatID: "before-loss"})

	// Closing the publishing channel breaks the link the same way a server-side
	// channel error does; the node must rebuild it on its own.
	r.mu.Lock()
	_ = r.publishCh.Close()
	r.mu.Unlock()

	waitFor(t, r, sub, Event{Kind: EntryAppended, ChatID: "after-loss"})
}

func TestRabbitMQCloseIsIdempotent(t *testing.T) {
	r := newTestRabbitMQ(t)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Publish(Event{Kind: EntryAppended}); !errors.Is(err, errDisconnected) {
		t.Fatalf("want errDisconnected after Close, got %v", err)
	}
}

func TestDisconnectedBrokerStillNotifiesLocalSubscribers(t *testing.T) {
	r := &RabbitMQ{hub: NewInMemory()} // no live connection
	sub, cancel, err := r.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()

	evt := Event{Kind: EntryAppended, ChatID: "c1"}
	if err := r.Publish(evt); !errors.Is(err, errDisconnected) {
		t.Fatalf("want errDisconnected, got %v", err)
	}
	select {
	case got := <-sub:
		if got != evt {
			t.Fatalf("got %+v", got)
		}
	default:
		t.Fatal("local subscriber was not notified")
	}
}
