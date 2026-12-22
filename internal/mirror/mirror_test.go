package mirror_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/api"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/broker"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/chatlog"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/crypto"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/mirror"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/service"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/storage"
)

// A chat ID that has to be escaped in every URL.
const chatID = "демо/chat #1"

type node struct {
	*httptest.Server
	log *chatlog.Log
	// handler can be swapped to make the node misbehave or disappear.
	handler atomic.Pointer[http.Handler]
}

func startNode(t *testing.T, mirrorOf string) *node {
	t.Helper()
	n := &node{log: chatlog.New(storage.NewInMemoryStorage(), chatlog.WithBroker(broker.NewInMemory()))}
	var opts []api.Option
	if mirrorOf != "" {
		m, err := mirror.New(mirrorOf, n.log)
		if err != nil {
			t.Fatal(err)
		}
		opts = append(opts, api.WithMirror(m))
	}
	n.serve(api.NewServer(service.New(n.log), opts...).Handler())
	n.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		(*n.handler.Load()).ServeHTTP(w, r)
	}))
	t.Cleanup(n.Close)
	return n
}

func (n *node) serve(h http.Handler) { n.handler.Store(&h) }

// goDark makes the node answer nothing useful, like a proxy without a backend.
func (n *node) goDark() {
	n.serve(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
}

func (n *node) url(resource string) string {
	return n.URL + "/chats/%D0%B4%D0%B5%D0%BC%D0%BE%2Fchat%20%231/" + resource
}

func (n *node) post(t *testing.T, text string) (int, string) {
	t.Helper()
	priv, pub, _ := crypto.GenerateKeyPair()
	msg := models.NewMessage(chatID, "alice", pub, []byte(text), models.ContentTypeText, "", false)
	body, _ := json.Marshal(crypto.SignMessage(msg, priv))
	resp, err := http.Post(n.url("messages"), "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var answer bytes.Buffer
	_, _ = answer.ReadFrom(resp.Body)
	return resp.StatusCode, answer.String()
}

func (n *node) mustPost(t *testing.T, text string) {
	t.Helper()
	if status, answer := n.post(t, text); status != http.StatusCreated {
		t.Fatalf("post: %d %s", status, answer)
	}
}

func (n *node) texts(t *testing.T) string {
	t.Helper()
	resp, err := http.Get(n.url("messages?limit=200"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var page struct{ Messages []models.LogEntry }
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, e := range page.Messages {
		texts = append(texts, string(e.Message.Content))
	}
	return strings.Join(texts, " ")
}

func TestMirrorKeepsItsOwnCopy(t *testing.T) {
	origin := startNode(t, "")
	m := startNode(t, origin.URL)
	for i := 0; i < 2*models.SnapshotInterval+5; i++ { // more than two pages
		priv, pub, _ := crypto.GenerateKeyPair()
		msg := models.NewMessage(chatID, "alice", pub, []byte(fmt.Sprint(i)), models.ContentTypeText, "", false)
		if _, err := origin.log.Append(crypto.SignMessage(msg, priv)); err != nil {
			t.Fatal(err)
		}
	}

	if got, want := m.texts(t), origin.texts(t); got != want {
		t.Fatalf("copy differs:\n got %s\nwant %s", got, want)
	}
	a, _ := origin.log.Tip(chatID)
	b, _ := m.log.Tip(chatID)
	if a != b {
		t.Fatalf("tips differ: %+v and %+v", a, b)
	}
	if res, err := m.log.Verify(chatID); err != nil || !res.Valid {
		t.Fatalf("the copy does not verify: %+v, %v", res, err)
	}
	if _, err := m.log.ProveInclusion(chatID, 150); err != nil {
		t.Fatalf("the mirror must seal its own snapshots: %v", err)
	}

	origin.goDark()
	time.Sleep(1100 * time.Millisecond) // the last comparison is no longer fresh
	if !strings.HasPrefix(m.texts(t), "0 1 2") {
		t.Fatal("the copy must stay readable without the origin")
	}
	if status, answer := m.post(t, "x"); status != http.StatusBadGateway && status != http.StatusServiceUnavailable {
		t.Fatalf("a mirror must not accept messages on its own: %d %s", status, answer)
	}
}

func TestMirrorForwardsMessages(t *testing.T) {
	origin := startNode(t, "")
	m := startNode(t, origin.URL)
	origin.mustPost(t, "one")
	m.mustPost(t, "two")
	origin.mustPost(t, "three")
	m.mustPost(t, "four")
	for name, n := range map[string]*node{"origin": origin, "mirror": m} {
		if got := n.texts(t); got != "one two three four" {
			t.Errorf("%s has %q", name, got)
		}
	}

	// The origin's refusals reach the author unchanged.
	resp, err := http.Post(m.url("messages"), "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}

	origin.Close()
	if status, answer := m.post(t, "five"); status != http.StatusServiceUnavailable || !strings.Contains(answer, "read-only") {
		t.Fatalf("want 503, got %d %s", status, answer)
	}
}

func TestMirrorStreamsEventsFromTheOrigin(t *testing.T) {
	origin := startNode(t, "")
	m := startNode(t, origin.URL)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(m.url("ws"), "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	origin.mustPost(t, "hello")
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var evt broker.Event
	if err := conn.ReadJSON(&evt); err != nil {
		t.Fatal(err)
	}
	if evt.Kind != broker.EntryAppended || evt.ChatID != chatID || evt.Sequence != 0 {
		t.Fatalf("unexpected event %+v", evt)
	}
	// The event is sent only once the mirror itself has the entry.
	if tip, err := m.log.Tip(chatID); err != nil || tip.EntryHash != evt.EntryHash {
		t.Fatalf("announced before it was stored: %+v, %v", tip, err)
	}
}

func TestMirrorRefusesRewrittenHistory(t *testing.T) {
	for name, history := range map[string][]string{
		"removed":               {},
		"replaced":              {"forged"},
		"replaced and extended": {"forged", "more"},
	} {
		t.Run(name, func(t *testing.T) {
			origin := startNode(t, "")
			m := startNode(t, origin.URL)
			origin.mustPost(t, "original")
			if got := m.texts(t); got != "original" {
				t.Fatalf("got %q", got)
			}

			// The origin comes back with a different log for the same chat.
			other := startNode(t, "")
			for _, text := range history {
				other.mustPost(t, text)
			}
			origin.serve(*other.handler.Load())

			time.Sleep(1100 * time.Millisecond) // the last comparison is no longer fresh
			if got := m.texts(t); got != "original" {
				t.Fatalf("the mirror replaced its copy with %q", got)
			}
			if status, answer := m.post(t, "reply"); status != http.StatusConflict || !strings.Contains(answer, "differs") {
				t.Fatalf("want 409, got %d %s", status, answer)
			}
		})
	}
}

func TestMirrorRefusesForgedEntries(t *testing.T) {
	origin := startNode(t, "")
	origin.mustPost(t, "real")
	entry, _ := origin.log.Entry(chatID, 0)
	entry.Message.Content = []byte("forged")
	entry.EntryHash = entry.ComputeHash() // a consistent hash, but no valid signature
	origin.serve(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"messages": []models.LogEntry{entry}})
	}))

	m := startNode(t, origin.URL)
	if got := m.texts(t); got != "" {
		t.Fatalf("the mirror accepted %q", got)
	}
}

func TestMirrorWaitsWhenRateLimited(t *testing.T) {
	origin := startNode(t, "")
	origin.mustPost(t, "hello")
	working := *origin.handler.Load()
	var requests atomic.Int32
	origin.serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		working.ServeHTTP(w, r)
	}))
	m := startNode(t, origin.URL)
	if got := m.texts(t); got != "hello" {
		t.Fatalf("got %q", got)
	}
}

func TestNewRejectsBadURLs(t *testing.T) {
	for _, raw := range []string{"", "localhost:8080", "ftp://host", "http://", "://"} {
		if _, err := mirror.New(raw, nil); err == nil {
			t.Errorf("%q must be rejected", raw)
		}
	}
}
