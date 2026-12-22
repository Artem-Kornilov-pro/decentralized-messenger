// Command messenger runs the decentralized messenger node. With -demo it runs
// an in-process demonstration of signing, chaining, snapshotting, and
// verification; otherwise it starts the HTTP API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/api"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/broker"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/cache"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/chatlog"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/crypto"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/mirror"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/models"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/ratelimit"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/service"
	"github.com/Artem-Kornilov-pro/decentralized-messenger/internal/storage"
)

// Server tuning. These are conservative defaults that defend against slow
// clients (e.g. slowloris) while leaving room for 50 MiB video uploads on slow links.
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 2 * time.Minute
	writeTimeout      = 2 * time.Minute
	idleTimeout       = 120 * time.Second
	shutdownTimeout   = 15 * time.Second
	// maxRequestBytes caps a request body. A 50 MiB video (the largest
	// attachment) inflates ~1.37x under base64 and travels with JSON envelope
	// fields, so allow generous headroom.
	maxRequestBytes = 72 << 20
	// rateLimitIdleTimeout bounds memory growth on a long-running node: a
	// client IP's bucket is forgotten once it's been idle this long.
	rateLimitIdleTimeout = 10 * time.Minute
	// Backing services often come up after the node (e.g. in Docker Compose),
	// so connecting is retried for a while before giving up.
	connectTimeout    = 2 * time.Minute
	connectRetryDelay = 2 * time.Second
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	demo := flag.Bool("demo", false, "run an in-process demonstration and exit")
	rateLimitRPS := flag.Float64("rate-limit-rps", 5, "requests per second allowed per client IP; 0 disables rate limiting")
	rateLimitBurst := flag.Int("rate-limit-burst", 20, "burst size for the per-IP rate limiter")
	healthcheck := flag.Bool("healthcheck", false, "probe the node running at -addr and exit 0 if it is healthy")
	trustedProxies := flag.String("trusted-proxies", os.Getenv("TRUSTED_PROXIES"), "comma-separated IPs or CIDRs whose X-Forwarded-For header is trusted")
	mirrorOf := flag.String("mirror-of", os.Getenv("MIRROR_OF"), "URL of a node to follow; this node then keeps its own copy of the chats its users open")
	flag.Parse()
	setUpLogging(os.Getenv("LOG_FORMAT"))

	if *healthcheck {
		if err := probeHealth(*addr); err != nil {
			fatal("unhealthy", err)
		}
		return
	}

	store := buildStorage()
	defer store.Close()
	lg := chatlog.New(store, chatlog.WithCache(buildCache()), chatlog.WithBroker(buildBroker()))
	svc := service.New(lg)

	if *demo {
		if err := runDemo(svc); err != nil {
			fatal("demo failed", err)
		}
		return
	}

	proxies, err := parsePrefixes(*trustedProxies)
	if err != nil {
		fatal("invalid -trusted-proxies", err)
	}
	opts := []api.Option{api.WithTrustedProxies(proxies)}
	if *mirrorOf != "" {
		m, err := mirror.New(*mirrorOf, lg)
		if err != nil {
			fatal("invalid -mirror-of", err)
		}
		opts = append(opts, api.WithMirror(m))
		slog.Info("mirroring another node", "origin", redactURL(*mirrorOf))
	}
	if *rateLimitRPS > 0 {
		opts = append(opts, api.WithRateLimit(ratelimit.New(*rateLimitRPS, *rateLimitBurst, rateLimitIdleTimeout)))
		slog.Info("rate limit enabled", "rps", *rateLimitRPS, "burst", *rateLimitBurst)
	} else {
		slog.Info("rate limit disabled")
	}

	if err := serve(*addr, api.NewServer(svc, opts...).Handler()); err != nil {
		fatal("server failed", err)
	}
}

// setUpLogging switches to JSON lines when format is "json", for log collectors.
func setUpLogging(format string) {
	if format == "json" {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	}
}

func fatal(msg string, err error) {
	slog.Error(msg, "error", err)
	os.Exit(1)
}

// parsePrefixes parses a comma-separated list of IPs and CIDRs.
func parsePrefixes(list string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if addr, err := netip.ParseAddr(item); err == nil {
			prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}
		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			return nil, err
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}

// serve runs the HTTP server with hardened timeouts and shuts it down
// gracefully on SIGINT/SIGTERM, draining in-flight requests.
func serve(addr string, handler http.Handler) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           http.MaxBytesHandler(handler, maxRequestBytes),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}

	// Translate termination signals into a context cancellation.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return runUntilShutdown(ctx, srv)
}

// runUntilShutdown serves until srv fails or ctx is cancelled, then drains
// in-flight requests within shutdownTimeout. It is decoupled from OS signals so
// the shutdown path can be tested with any cancellable context.
func runUntilShutdown(ctx context.Context, srv *http.Server) error {
	errCh := make(chan error, 1)
	go func() {
		slog.Info("node is listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		slog.Info("shutting down, draining connections")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		slog.Info("shutdown complete")
		return nil
	}
}

// buildStorage selects the ScyllaDB adapter when SCYLLA_HOSTS is set (comma
// separated), falling back to the in-memory store otherwise.
func buildStorage() storage.Storage {
	hosts := os.Getenv("SCYLLA_HOSTS")
	if hosts == "" {
		slog.Info("storage ready", "adapter", "memory")
		return storage.NewInMemoryStorage()
	}
	cfg := storage.ScyllaConfig{
		Hosts:             strings.Split(hosts, ","),
		Keyspace:          envOr("SCYLLA_KEYSPACE", "messenger"),
		ReplicationFactor: 1,
	}
	if raw := os.Getenv("SCYLLA_REPLICATION_FACTOR"); raw != "" {
		rf, err := strconv.Atoi(raw)
		if err != nil {
			fatal("invalid SCYLLA_REPLICATION_FACTOR", err)
		}
		cfg.ReplicationFactor = rf
	}
	s, err := connectWithRetry("ScyllaDB", connectTimeout, connectRetryDelay, func() (*storage.Scylla, error) {
		return storage.NewScylla(cfg)
	})
	if err != nil {
		fatal("storage is unavailable", err)
	}
	slog.Info("storage ready", "adapter", "scylladb", "hosts", hosts, "keyspace", cfg.Keyspace)
	return s
}

// buildCache selects the Redis adapter when REDIS_ADDR is set.
func buildCache() cache.Cache {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		slog.Info("cache ready", "adapter", "memory")
		return cache.NewInMemory()
	}
	r := cache.NewRedis(addr, os.Getenv("REDIS_PASSWORD"), 0, time.Hour)
	// The cache is an optimisation: an unreachable Redis slows the node down
	// but must not stop it from starting.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.Ping(ctx); err != nil {
		slog.Warn("cache is not reachable yet", "adapter", "redis", "addr", addr, "error", err)
	} else {
		slog.Info("cache ready", "adapter", "redis", "addr", addr)
	}
	return r
}

// buildBroker selects the RabbitMQ adapter when RABBITMQ_URL is set.
func buildBroker() broker.Broker {
	rawURL := os.Getenv("RABBITMQ_URL")
	if rawURL == "" {
		slog.Info("broker ready", "adapter", "memory")
		return broker.NewInMemory()
	}
	b, err := connectWithRetry("RabbitMQ", connectTimeout, connectRetryDelay, func() (*broker.RabbitMQ, error) {
		return broker.NewRabbitMQ(rawURL)
	})
	if err != nil {
		fatal("broker is unavailable", err)
	}
	slog.Info("broker ready", "adapter", "rabbitmq", "url", redactURL(rawURL))
	return b
}

// connectWithRetry calls connect until it succeeds or timeout elapses.
func connectWithRetry[T any](name string, timeout, delay time.Duration, connect func() (T, error)) (T, error) {
	deadline := time.Now().Add(timeout)
	for {
		v, err := connect()
		if err == nil {
			return v, nil
		}
		if time.Now().Add(delay).After(deadline) {
			var zero T
			return zero, fmt.Errorf("connect %s: %w", name, err)
		}
		slog.Info("waiting for dependency", "name", name, "error", err)
		time.Sleep(delay)
	}
}

// redactURL hides the password of a connection URL so it is safe to log.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(unparseable URL)"
	}
	return u.Redacted()
}

// probeHealth calls the liveness endpoint of a node listening on addr. The
// runtime image has no shell or curl, so the binary doubles as its own probe.
func probeHealth(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "" {
		host = "127.0.0.1"
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func runDemo(svc *service.Messenger) error {
	priv, pub, err := crypto.GenerateKeyPair()
	if err != nil {
		return err
	}
	const chatID = "demo-chat"

	for i := 1; i <= 3; i++ {
		// A real client builds and signs the message locally, then submits
		// only the result; the private key never leaves this point.
		msg := models.NewMessage(chatID, "alice", pub, []byte(fmt.Sprintf("message %d", i)), models.ContentTypeText, "", false)
		msg = crypto.SignMessage(msg, priv)

		entry, err := svc.SubmitText(msg)
		if err != nil {
			return err
		}
		fmt.Printf("appended seq=%d hash=%s…\n", entry.Sequence, entry.EntryHash[:16])
	}

	result, err := svc.Verify(chatID)
	if err != nil {
		return err
	}
	fmt.Printf("verify: valid=%t entries=%d %s\n", result.Valid, result.Entries, result.Reason)

	bundle, err := svc.Sync(chatID)
	if err != nil {
		return err
	}
	fmt.Printf("sync: %d new entries, current hash %s…\n", len(bundle.NewEntries), bundle.CurrentHash[:16])

	if !result.Valid {
		os.Exit(1)
	}
	return nil
}
