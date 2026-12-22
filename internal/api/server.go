// Package api exposes the messenger over HTTP/JSON.
package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/chatlog"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/crypto"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/mirror"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/ratelimit"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/service"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/storage"
)

// pingInterval is how often handleStream sends a WebSocket ping to keep the
// connection alive through intermediary proxies.
const pingInterval = 20 * time.Second

const (
	// pongTimeout is how long a stream may stay silent before the client is
	// considered gone. Browsers answer pings automatically.
	pongTimeout = 3 * pingInterval
	// streamWriteTimeout bounds a single WebSocket write to a slow client.
	streamWriteTimeout = 10 * time.Second
	// maxStreamFrameBytes caps incoming frames: clients never send data here.
	maxStreamFrameBytes = 1024
)

// CheckOrigin is permissive: this project has no auth/session model to
// protect (the same trust boundary already accepted for chatID access), and a
// browser frontend served from a different origin/port than the API (e.g. a Vite
// dev server) must be able to open this connection. Revisit if this node is
// ever exposed beyond trusted/local deployments.
var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// Pagination defaults for the history endpoint.
const (
	defaultHistoryLimit = 50
	maxHistoryLimit     = 200
	maxHashesLimit      = 1000
)

// Server wires the Messenger service to HTTP handlers.
type Server struct {
	svc            *service.Messenger
	limiter        *ratelimit.Limiter
	trustedProxies []netip.Prefix
	mirror         *mirror.Mirror
}

// Option configures a Server.
type Option func(*Server)

// WithRateLimit applies l to every request except /healthz, returning 429 Too
// Many Requests once a client IP exceeds its budget. Omit this option to run
// without rate limiting (the default — existing callers are unaffected).
func WithRateLimit(l *ratelimit.Limiter) Option {
	return func(s *Server) { s.limiter = l }
}

// WithTrustedProxies makes the server take the client address from
// X-Forwarded-For on requests that arrive from one of the given networks.
func WithTrustedProxies(prefixes []netip.Prefix) Option {
	return func(s *Server) { s.trustedProxies = prefixes }
}

// WithMirror makes the server follow another node: it reads from its own copy of
// the chats and forwards new messages.
func WithMirror(m *mirror.Mirror) Option {
	return func(s *Server) { s.mirror = m }
}

// NewServer returns an HTTP server for the given service.
func NewServer(svc *service.Messenger, opts ...Option) *Server {
	s := &Server{svc: svc}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Handler returns the configured HTTP mux.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("POST /keys", s.handleGenerateKeys)
	mux.HandleFunc("POST /keys/content", s.handleGenerateContentKey)
	mux.HandleFunc("POST /chats/{chatID}/messages", s.submitHandler("messages", s.svc.SubmitText))
	mux.HandleFunc("POST /chats/{chatID}/photos", s.submitHandler("photos", s.svc.SubmitPhoto))
	mux.HandleFunc("POST /chats/{chatID}/videos", s.submitHandler("videos", s.svc.SubmitVideo))
	mux.HandleFunc("GET /chats/{chatID}/messages", s.refreshed(s.handleHistory))
	mux.HandleFunc("GET /chats/{chatID}/messages/{sequence}", s.refreshed(s.handleMessage))
	mux.HandleFunc("GET /chats/{chatID}/messages/{sequence}/proof", s.refreshed(s.handleProof))
	mux.HandleFunc("GET /chats/{chatID}/messages/{sequence}/verify", s.refreshed(s.handleVerifyMessage))
	mux.HandleFunc("GET /chats/{chatID}/verify", s.refreshed(s.handleVerify))
	mux.HandleFunc("GET /chats/{chatID}/hashes", s.refreshed(s.handleHashes))
	mux.HandleFunc("GET /chats/{chatID}/sync", s.refreshed(s.handleSync))
	mux.HandleFunc("GET /chats/{chatID}/ws", s.handleStream)

	var h http.Handler = mux
	if s.limiter != nil {
		h = s.limitRate(h)
	}
	return s.logRequests(h)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// refreshed makes a mirror update its copy of the chat before reading it.
func (s *Server) refreshed(next http.HandlerFunc) http.HandlerFunc {
	if s.mirror == nil {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		s.mirror.Refresh(r.Context(), r.PathValue("chatID"))
		next(w, r)
	}
}

// submitHandler stores new messages on this node, or forwards them if this node
// is a mirror.
func (s *Server) submitHandler(resource string, submit submitFunc) http.HandlerFunc {
	if s.mirror == nil {
		return s.handleSubmit(submit)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.mirror.Forward(r.Context(), r.PathValue("chatID"), resource, s.clientIP(r), r.Body)
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
		case errors.Is(err, mirror.ErrDiverged):
			writeError(w, http.StatusConflict, err.Error()+", so it does not accept new messages")
		case err != nil:
			slog.Warn("could not forward a message", "error", err)
			writeError(w, http.StatusServiceUnavailable, "the main node is unreachable; this mirror is read-only until it returns")
		default:
			w.Header().Set("Content-Type", "application/json")
			if resp.RetryAfter != "" {
				w.Header().Set("Retry-After", resp.RetryAfter)
			}
			w.WriteHeader(resp.Status)
			_, _ = w.Write(resp.Body)
		}
	}
}

// submitFunc is one of the service's Submit methods.
type submitFunc func(models.SignedMessage) (models.LogEntry, error)

// handleSubmit appends a message the client has already signed locally (see
// models.NewMessage and crypto.SignMessage). The server never sees a private
// key — only the resulting signature.
//
// The chat_id is taken from the URL path, not the body, so a message signed for
// a different chat fails verification instead of being accepted under the wrong
// chat.
func (s *Server) handleSubmit(submit submitFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var msg models.SignedMessage
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
				return
			}
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		if msg.SenderID == "" || len(msg.PublicKey) == 0 || len(msg.Signature) == 0 {
			writeError(w, http.StatusBadRequest, "sender_id, public_key and signature are required")
			return
		}
		msg.ChatID = r.PathValue("chatID")

		entry, err := submit(msg)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, entry)
	}
}

// writeServiceError maps a domain error to its HTTP status. Anything unexpected
// is logged and reported without details, which may describe infrastructure.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		writeError(w, http.StatusNotFound, "message not found")
	case errors.Is(err, chatlog.ErrDuplicateMessage):
		writeError(w, http.StatusConflict, "message is already in the log")
	case errors.Is(err, chatlog.ErrUnknownHistory):
		writeError(w, http.StatusConflict, "message refers to history this node does not have")
	case errors.Is(err, chatlog.ErrNotSnapshotted):
		writeError(w, http.StatusConflict, "no snapshot yet covers this message (snapshots seal every 100 messages)")
	case errors.Is(err, service.ErrContentTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, chatlog.ErrInvalidSignature),
		errors.Is(err, chatlog.ErrUnsupportedVersion),
		errors.Is(err, models.ErrInvalidMessage),
		errors.Is(err, service.ErrWrongContentType):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		slog.Error("request failed", "method", r.Method, "route", routePath(r.Pattern), "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// historyResponse is the paginated history payload. NextFrom is the sequence to
// pass as ?from= on the next request, or null when the end has been reached.
type historyResponse struct {
	Messages []models.LogEntry `json:"messages"`
	NextFrom *uint64           `json:"next_from"`
}

// handleHistory pages forward from ?from=, or returns the last ?tail= messages.
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	chatID := r.PathValue("chatID")
	query := r.URL.Query()
	if query.Has("tail") && (query.Has("from") || query.Has("limit")) {
		writeError(w, http.StatusBadRequest, "'tail' cannot be combined with 'from' or 'limit'")
		return
	}

	from, err := parseUintQuery(r, "from", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid 'from' parameter")
		return
	}
	countParam := "limit"
	if query.Has("tail") {
		countParam = "tail"
	}
	count, err := parseUintQuery(r, countParam, defaultHistoryLimit)
	if err != nil || count == 0 {
		writeError(w, http.StatusBadRequest, "invalid '"+countParam+"' parameter")
		return
	}
	limit := int(min(count, maxHistoryLimit))

	var page chatlog.Page
	if countParam == "tail" {
		page, err = s.svc.Tail(chatID, limit)
	} else {
		page, err = s.svc.History(chatID, from, limit)
	}
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, historyResponse{Messages: page.Entries, NextFrom: page.NextFrom})
}

// hashesResponse lists entry hashes in order, starting at the requested one.
type hashesResponse struct {
	Hashes   []string `json:"hashes"`
	NextFrom *uint64  `json:"next_from"`
}

func (s *Server) handleHashes(w http.ResponseWriter, r *http.Request) {
	from, err := parseUintQuery(r, "from", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid 'from' parameter")
		return
	}
	count, err := parseUintQuery(r, "limit", maxHashesLimit)
	if err != nil || count == 0 {
		writeError(w, http.StatusBadRequest, "invalid 'limit' parameter")
		return
	}
	limit := int(min(count, maxHashesLimit))

	hashes, err := s.svc.Hashes(r.PathValue("chatID"), from, limit)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resp := hashesResponse{Hashes: append([]string{}, hashes...)}
	if len(hashes) == limit {
		next := from + uint64(limit)
		resp.NextFrom = &next
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleMessage(w http.ResponseWriter, r *http.Request) {
	chatID := r.PathValue("chatID")
	sequence, err := strconv.ParseUint(r.PathValue("sequence"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "sequence must be a non-negative integer")
		return
	}

	entry, err := s.svc.Message(chatID, sequence)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleVerifyMessage(w http.ResponseWriter, r *http.Request) {
	chatID := r.PathValue("chatID")
	sequence, err := strconv.ParseUint(r.PathValue("sequence"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "sequence must be a non-negative integer")
		return
	}

	result, err := s.svc.VerifyMessage(chatID, sequence)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleProof(w http.ResponseWriter, r *http.Request) {
	chatID := r.PathValue("chatID")
	sequence, err := strconv.ParseUint(r.PathValue("sequence"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "sequence must be a non-negative integer")
		return
	}

	proof, err := s.svc.ProveInclusion(chatID, sequence)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, proof)
}

// parseUintQuery reads an unsigned integer query parameter, returning fallback
// when the parameter is absent.
func parseUintQuery(r *http.Request, key string, fallback uint64) (uint64, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback, nil
	}
	return strconv.ParseUint(raw, 10, 64)
}

func (s *Server) handleGenerateContentKey(w http.ResponseWriter, r *http.Request) {
	key, err := crypto.NewContentKey()
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]byte{"content_key": key})
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	result, err := s.svc.Verify(r.PathValue("chatID"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	bundle, err := s.svc.Sync(r.PathValue("chatID"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

// handleStream upgrades to a WebSocket and pushes log events (new entries,
// sealed snapshots) for chatID as they happen, so clients don't have to poll
// GET /chats/{chatID}/messages. Events are a notification only — clients
// fetch the actual message via the existing REST endpoints.
//
// Subscribe() delivers every chat's events; filtering by ChatID happens here
// rather than via per-chat broker routing. That's fine at this project's
// scale — revisit with per-chat routing keys if fan-out volume ever matters.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	chatID := r.PathValue("chatID")

	// Subscribe before upgrading so the subscription is guaranteed to exist
	// once the client's handshake completes — otherwise an event published
	// between upgrade and subscribe would be missed.
	events, cancel, err := s.svc.Subscribe()
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	defer cancel()
	if s.mirror != nil {
		defer s.mirror.Follow(chatID)()
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	conn.SetReadLimit(maxStreamFrameBytes)
	_ = conn.SetReadDeadline(time.Now().Add(pongTimeout))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongTimeout))
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			return
		case evt, ok := <-events:
			if !ok {
				return
			}
			if evt.ChatID != chatID {
				continue
			}
			_ = conn.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
			if err := conn.WriteJSON(evt); err != nil {
				return
			}
		case <-ticker.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(streamWriteTimeout)); err != nil {
				return
			}
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// GenerateKeyPairResponse is returned by the key-generation endpoint.
type GenerateKeyPairResponse struct {
	PublicKey  []byte `json:"public_key"`
	PrivateKey []byte `json:"private_key"`
}

// handleGenerateKeys is a convenience endpoint for local development that mints
// a fresh Ed25519 key pair. Production clients generate keys locally and never
// transmit private keys.
func (s *Server) handleGenerateKeys(w http.ResponseWriter, r *http.Request) {
	priv, pub, err := crypto.GenerateKeyPair()
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, GenerateKeyPairResponse{PublicKey: pub, PrivateKey: priv})
}
