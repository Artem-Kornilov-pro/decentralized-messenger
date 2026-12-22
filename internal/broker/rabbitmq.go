package broker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	// exchangeName is the topic exchange chat-log events are published to.
	exchangeName = "messenger.log.events"

	publishTimeout    = 5 * time.Second
	reconnectMinDelay = 500 * time.Millisecond
	reconnectMaxDelay = 15 * time.Second
)

// errDisconnected is returned by Publish while the connection is being
// re-established.
var errDisconnected = errors.New("broker: not connected to RabbitMQ")

// RabbitMQ is a Broker backed by RabbitMQ. Events are published to a durable
// topic exchange, routed by "<kind>.<chatID>".
//
// The node consumes the exchange through a single queue and fans events out to
// local subscribers in memory, so the number of WebSocket clients does not
// affect the number of AMQP queues. A lost connection is re-established in the
// background; subscriptions survive it, but events published meanwhile by
// other nodes are missed. That is safe because events only announce that the
// log advanced.
type RabbitMQ struct {
	url string
	hub *InMemory

	mu        sync.Mutex // guards publishCh
	publishCh *amqp.Channel

	stop    chan struct{}
	stopped chan struct{}
	once    sync.Once
}

// compile-time assertion that RabbitMQ satisfies the Broker port.
var _ Broker = (*RabbitMQ)(nil)

// link is one live connection: a channel to publish on and a stream of
// deliveries, on separate channels so that a slow consumer cannot stall
// publishing.
type link struct {
	conn       *amqp.Connection
	publishCh  *amqp.Channel
	deliveries <-chan amqp.Delivery
}

// NewRabbitMQ connects to the given AMQP URL and starts consuming events. It
// fails if the first connection cannot be established.
func NewRabbitMQ(url string) (*RabbitMQ, error) {
	l, err := dial(url)
	if err != nil {
		return nil, err
	}
	r := &RabbitMQ{
		url:       url,
		hub:       NewInMemory(),
		publishCh: l.publishCh,
		stop:      make(chan struct{}),
		stopped:   make(chan struct{}),
	}
	go r.run(l)
	return r, nil
}

func dial(url string) (*link, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, err
	}
	l, err := setUp(conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return l, nil
}

// setUp declares the exchange and this node's queue. The queue is exclusive and
// auto-deleted: it only lives as long as the connection.
func setUp(conn *amqp.Connection) (*link, error) {
	publishCh, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	consumeCh, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	if err := consumeCh.ExchangeDeclare(exchangeName, "topic", true, false, false, false, nil); err != nil {
		return nil, fmt.Errorf("declare exchange: %w", err)
	}
	q, err := consumeCh.QueueDeclare("", false, true, true, false, nil)
	if err != nil {
		return nil, fmt.Errorf("declare queue: %w", err)
	}
	if err := consumeCh.QueueBind(q.Name, "#", exchangeName, false, nil); err != nil {
		return nil, fmt.Errorf("bind queue: %w", err)
	}
	deliveries, err := consumeCh.Consume(q.Name, "", true, true, false, false, nil)
	if err != nil {
		return nil, fmt.Errorf("consume: %w", err)
	}
	return &link{conn: conn, publishCh: publishCh, deliveries: deliveries}, nil
}

// run forwards events until Close, reconnecting whenever the link breaks.
func (r *RabbitMQ) run(l *link) {
	defer close(r.stopped)
	for {
		r.forward(l)
		r.setPublishChannel(nil)
		_ = l.conn.Close()

		if l = r.reconnect(); l == nil {
			return
		}
		r.setPublishChannel(l.publishCh)
		log.Print("broker: reconnected to RabbitMQ")
	}
}

// forward delivers events to local subscribers until the link breaks or the
// broker is closed.
func (r *RabbitMQ) forward(l *link) {
	// A channel can fail on its own; treat that as a broken link too.
	publishClosed := l.publishCh.NotifyClose(make(chan *amqp.Error, 1))
	for {
		select {
		case <-r.stop:
			return
		case <-publishClosed:
			return
		case d, ok := <-l.deliveries:
			if !ok {
				return
			}
			var evt Event
			if err := json.Unmarshal(d.Body, &evt); err != nil {
				log.Printf("broker: skipping malformed event: %v", err)
				continue
			}
			_ = r.hub.Publish(evt)
		}
	}
}

// reconnect dials with exponential backoff until it succeeds. It returns nil
// once the broker is closed.
func (r *RabbitMQ) reconnect() *link {
	delay := reconnectMinDelay
	for {
		select {
		case <-r.stop:
			return nil
		case <-time.After(delay):
		}
		l, err := dial(r.url)
		if err == nil {
			return l
		}
		delay = min(delay*2, reconnectMaxDelay)
		log.Printf("broker: RabbitMQ is unavailable, next attempt in %s: %v", delay, err)
	}
}

func (r *RabbitMQ) setPublishChannel(ch *amqp.Channel) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.publishCh = ch
}

// Close stops consuming and tears down the connection.
func (r *RabbitMQ) Close() error {
	r.once.Do(func() { close(r.stop) })
	<-r.stopped
	return nil
}

// Publish sends the event to every node. While RabbitMQ is unreachable it still
// notifies this node's own subscribers and reports the error, so clients
// connected to the same node keep receiving live updates.
func (r *RabbitMQ) Publish(event Event) error {
	err := r.publishRemote(event)
	if err != nil {
		_ = r.hub.Publish(event)
	}
	return err
}

func (r *RabbitMQ) publishRemote(event Event) error {
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), publishTimeout)
	defer cancel()

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.publishCh == nil {
		return errDisconnected
	}
	routingKey := string(event.Kind) + "." + event.ChatID
	return r.publishCh.PublishWithContext(ctx, exchangeName, routingKey, false, false, amqp.Publishing{
		ContentType: "application/json",
		Timestamp:   time.Now(),
		Body:        body,
	})
}

// Subscribe returns a buffered channel of events from every node, including
// this one.
func (r *RabbitMQ) Subscribe() (<-chan Event, func(), error) {
	return r.hub.Subscribe()
}
