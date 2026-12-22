// Package mirror keeps a node's own, independently verified copy of the chats of
// another node, called the origin.
//
// A mirror stores everything itself, so its chats stay readable when the origin
// is gone. New messages are forwarded to the origin, which alone decides their
// order; the mirror then copies the resulting entries. It checks every
// signature and hash before storing an entry and never replaces one it already
// has, so an origin that rewrites history cannot make a mirror forget it.
//
// The origin does not reveal which chats exist, because knowing a chat ID is
// what gives access to it. A mirror therefore follows the chats its own users
// open.
package mirror

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/broker"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/chatlog"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/storage"
)

const (
	// freshFor is how long a successful comparison with the origin is trusted.
	freshFor = time.Second
	// retryAfter is how long to serve the local copy before asking an origin
	// that failed again.
	retryAfter = 5 * time.Second
	// maxRefreshWait bounds how long a reader waits for a long history to be
	// copied. The copying itself goes on in the background.
	maxRefreshWait = 10 * time.Second

	dialTimeout    = 3 * time.Second
	hashesTimeout  = 5 * time.Second
	historyTimeout = 2 * time.Minute
	streamTimeout  = time.Minute // three missed pings from the origin
	maxStreamDelay = 30 * time.Second

	pageSize = 100
	// maxResponseBytes fits the largest history page a node sends: 32 MiB of
	// content plus one more video, in base64.
	maxResponseBytes = 160 << 20
	// maxAttempts bounds retries of a request the origin rate-limits.
	maxAttempts = 5
)

// ErrDiverged means the origin's history contradicts the mirror's copy.
var ErrDiverged = errors.New("the main node's history differs from the copy on this mirror")

// Mirror copies chats from an origin into a local log.
type Mirror struct {
	origin *url.URL
	log    *chatlog.Log
	client *http.Client
	dialer *websocket.Dialer

	mu    sync.Mutex
	chats map[string]*chat
}

// chat is the state of one mirrored chat, guarded by Mirror.mu.
type chat struct {
	pulling  chan struct{} // closed when the running pull ends; nil if none runs
	nextPull time.Time     // readers do not trigger a pull before this time
	err      error         // outcome of the last pull

	followers  int
	stopFollow context.CancelFunc
}

// New returns a mirror of the node at originURL that stores entries in log.
func New(originURL string, log *chatlog.Log) (*Mirror, error) {
	origin, err := url.Parse(originURL)
	if err != nil {
		return nil, err
	}
	if (origin.Scheme != "http" && origin.Scheme != "https") || origin.Host == "" {
		return nil, fmt.Errorf("%q is not an http(s) URL", originURL)
	}
	netDialer := &net.Dialer{Timeout: dialTimeout}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = netDialer.DialContext
	return &Mirror{
		origin: origin,
		log:    log,
		client: &http.Client{Transport: transport},
		dialer: &websocket.Dialer{NetDialContext: netDialer.DialContext, HandshakeTimeout: hashesTimeout},
		chats:  make(map[string]*chat),
	}, nil
}

// Refresh brings the local copy of a chat up to date before it is read. It
// returns quietly when the origin is unreachable or has diverged: the local copy
// is then the best there is.
func (m *Mirror) Refresh(ctx context.Context, chatID string) {
	m.mu.Lock()
	c := m.chat(chatID)
	if c.pulling == nil && time.Now().Before(c.nextPull) {
		m.mu.Unlock()
		return
	}
	done := m.startPull(chatID, c)
	m.mu.Unlock()

	timeout := time.NewTimer(maxRefreshWait)
	defer timeout.Stop()
	select {
	case <-done:
	case <-timeout.C:
	case <-ctx.Done():
	}
}

// Response is the origin's answer to a forwarded message.
type Response struct {
	Status     int
	Body       []byte
	RetryAfter string
}

// Forward submits a message to the origin on behalf of clientIP and waits until
// the resulting entry is part of the local copy. Resource is the endpoint the
// client used: messages, photos or videos.
func (m *Mirror) Forward(ctx context.Context, chatID, resource, clientIP string, body io.Reader) (Response, error) {
	m.mu.Lock()
	err := m.chat(chatID).err
	m.mu.Unlock()
	if errors.Is(err, ErrDiverged) {
		return Response{}, ErrDiverged
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.url(chatID, resource, nil), body)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	// Lets an origin that trusts this mirror rate-limit its users one by one.
	req.Header.Set("X-Forwarded-For", clientIP)
	resp, err := m.do(req)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return Response{}, err
	}

	if resp.StatusCode == http.StatusCreated {
		var entry models.EntryRef
		if err := json.Unmarshal(payload, &entry); err != nil {
			return Response{}, fmt.Errorf("decode the main node's answer: %w", err)
		}
		// The message is stored at the origin either way, so this is not an error
		// for its author.
		if err := m.catchUp(ctx, chatID, entry.Sequence); err != nil {
			slog.Warn("could not copy a forwarded message yet", "error", err)
		}
	}
	return Response{
		Status:     resp.StatusCode,
		Body:       payload,
		RetryAfter: resp.Header.Get("Retry-After"),
	}, nil
}

// Follow copies new entries of a chat as they appear at the origin, until stop
// is called. Calls for the same chat share one connection.
func (m *Mirror) Follow(chatID string) (stop func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.chat(chatID)
	c.followers++
	if c.followers == 1 {
		ctx, cancel := context.WithCancel(context.Background())
		c.stopFollow = cancel
		go m.follow(ctx, chatID)
	}
	return sync.OnceFunc(func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if c.followers--; c.followers == 0 {
			c.stopFollow()
			m.forgetIfUnused(chatID, c)
		}
	})
}

// chat returns the state of a chat. Caller must hold m.mu.
func (m *Mirror) chat(chatID string) *chat {
	c := m.chats[chatID]
	if c == nil {
		c = &chat{}
		m.chats[chatID] = c
	}
	return c
}

// forgetIfUnused drops the state of a chat nobody watches once it says nothing
// that the next pull would not find out again. Without this, requests for
// made-up chat IDs would pile up in memory. Caller must hold m.mu.
func (m *Mirror) forgetIfUnused(chatID string, c *chat) {
	if c.followers == 0 && c.pulling == nil && c.err == nil && !time.Now().Before(c.nextPull) {
		delete(m.chats, chatID)
	}
}

// startPull starts copying a chat in the background, or joins a pull that is
// already running. The returned channel is closed when it ends. Caller must hold
// m.mu.
func (m *Mirror) startPull(chatID string, c *chat) <-chan struct{} {
	if c.pulling != nil {
		return c.pulling
	}
	done := make(chan struct{})
	c.pulling = done
	go func() {
		err := m.pull(context.Background(), chatID)

		m.mu.Lock()
		defer m.mu.Unlock()
		defer close(done)
		wait := freshFor
		if err != nil {
			wait = retryAfter
		}
		// Reported once per change, not on every retry. The chat ID stays out of
		// the log because it gives access to the chat.
		if err != nil && (c.err == nil || errors.Is(err, ErrDiverged) != errors.Is(c.err, ErrDiverged)) {
			slog.Error("could not follow the main node; serving the local copy", "error", err)
		} else if err == nil && c.err != nil {
			slog.Info("following the main node again")
		}
		c.err = err
		c.pulling = nil
		c.nextPull = time.Now().Add(wait)
		time.AfterFunc(wait, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.chats[chatID] == c {
				m.forgetIfUnused(chatID, c)
			}
		})
	}()
	return done
}

// catchUp waits until the local copy includes the given sequence.
func (m *Mirror) catchUp(ctx context.Context, chatID string, sequence uint64) error {
	// A pull that was already running may have looked before the entry appeared,
	// so a second one can be necessary.
	for attempt := 0; ; attempt++ {
		tip, err := m.log.Tip(chatID)
		if err == nil && tip.Sequence >= sequence {
			return nil
		}
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return err
		}
		if attempt == 2 {
			return fmt.Errorf("the main node did not return entry %d", sequence)
		}

		m.mu.Lock()
		c := m.chat(chatID)
		done := m.startPull(chatID, c)
		m.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
		m.mu.Lock()
		err = c.err
		m.mu.Unlock()
		if err != nil {
			return err
		}
	}
}

// pull compares the local copy with the origin and copies what is missing.
func (m *Mirror) pull(ctx context.Context, chatID string) error {
	for {
		var from uint64
		tip, err := m.log.Tip(chatID)
		switch {
		case err == nil:
			from = tip.Sequence + 1
			var known struct {
				Hashes []string `json:"hashes"`
			}
			query := url.Values{"from": {strconv.FormatUint(tip.Sequence, 10)}, "limit": {"2"}}
			if err := m.get(ctx, hashesTimeout, m.url(chatID, "hashes", query), &known); err != nil {
				return err
			}
			if len(known.Hashes) == 0 {
				return fmt.Errorf("%w: entry %d is gone", ErrDiverged, tip.Sequence)
			}
			if known.Hashes[0] != tip.EntryHash {
				return fmt.Errorf("%w: entry %d was replaced", ErrDiverged, tip.Sequence)
			}
			if len(known.Hashes) == 1 {
				return nil // nothing new
			}
		case !errors.Is(err, storage.ErrNotFound):
			return err
		}

		var page struct {
			Messages []models.LogEntry `json:"messages"`
		}
		query := url.Values{"from": {strconv.FormatUint(from, 10)}, "limit": {strconv.Itoa(pageSize)}}
		if err := m.get(ctx, historyTimeout, m.url(chatID, "messages", query), &page); err != nil {
			return err
		}
		if len(page.Messages) == 0 {
			return nil
		}
		for _, entry := range page.Messages {
			if err := m.log.Replicate(chatID, entry); err != nil {
				if contradicts(err) {
					err = fmt.Errorf("%w: entry %d: %w", ErrDiverged, entry.Sequence, err)
				}
				return err
			}
		}
	}
}

// contradicts tells an entry that must not be accepted from a local failure, such
// as a database that is down.
func contradicts(err error) bool {
	for _, reason := range []error{
		chatlog.ErrConflictingEntry,
		chatlog.ErrInvalidSignature,
		chatlog.ErrUnknownHistory,
		chatlog.ErrDuplicateMessage,
		models.ErrInvalidMessage,
	} {
		if errors.Is(err, reason) {
			return true
		}
	}
	return false
}

// follow keeps a stream to the origin open until ctx is cancelled.
func (m *Mirror) follow(ctx context.Context, chatID string) {
	delay := time.Second
	for {
		started := time.Now()
		if err := m.stream(ctx, chatID); err != nil && ctx.Err() == nil {
			slog.Debug("stream from the main node ended", "error", err)
		}
		if time.Since(started) > maxStreamDelay {
			delay = time.Second // it worked for a while; start over
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
			delay = min(2*delay, maxStreamDelay)
		}
	}
}

func (m *Mirror) stream(ctx context.Context, chatID string) error {
	wsURL := "ws" + strings.TrimPrefix(m.url(chatID, "ws", nil), "http")
	conn, resp, err := m.dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		if resp != nil {
			return fmt.Errorf("%w: %s", err, resp.Status)
		}
		return err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()

	extend := func() { _ = conn.SetReadDeadline(time.Now().Add(streamTimeout)) }
	conn.SetPingHandler(func(data string) error {
		extend()
		return conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(dialTimeout))
	})

	// Entries appended before the stream was open are not announced.
	m.mu.Lock()
	done := m.startPull(chatID, m.chat(chatID))
	m.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}

	for {
		extend()
		var evt broker.Event
		if err := conn.ReadJSON(&evt); err != nil {
			return err
		}
		if evt.Kind != broker.EntryAppended {
			continue
		}
		if err := m.catchUp(ctx, chatID, evt.Sequence); err != nil {
			return err
		}
	}
}

// url builds the address of a chat resource at the origin.
func (m *Mirror) url(chatID, resource string, query url.Values) string {
	u := m.origin.JoinPath("chats", url.PathEscape(chatID), resource)
	u.RawQuery = query.Encode()
	return u.String()
}

// get fetches JSON from the origin, waiting when it is rate-limited.
func (m *Mirror) get(ctx context.Context, timeout time.Duration, address string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for attempt := 1; ; attempt++ {
		wait, err := m.getOnce(ctx, address, v)
		if wait == 0 || attempt == maxAttempts {
			return err
		}
		select {
		case <-time.After(wait * time.Duration(attempt)):
		case <-ctx.Done():
			return err
		}
	}
}

// do sends a request. Its errors leave out the URL, which contains the chat ID.
func (m *Mirror) do(req *http.Request) (*http.Response, error) {
	resp, err := m.client.Do(req)
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	if err != nil {
		return nil, fmt.Errorf("main node: %w", err)
	}
	return resp, nil
}

// getOnce makes one request. A non-zero wait means that it was rate-limited.
func (m *Mirror) getOnce(ctx context.Context, address string, v any) (wait time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, err
	}
	resp, err := m.do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		return time.Duration(max(seconds, 1)) * time.Second, errors.New("main node: rate limit exceeded")
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("main node: unexpected status %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(v); err != nil {
		return 0, fmt.Errorf("main node: %w", err)
	}
	return 0, nil
}
