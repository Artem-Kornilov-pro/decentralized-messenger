// Command messenger runs the decentralized messenger node. With -demo it runs
// an in-process demonstration of signing, chaining, snapshotting, and
// verification; otherwise it starts the HTTP API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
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
	flag.Parse()

	if *healthcheck {
		if err := probeHealth(*addr); err != nil {
			log.Fatalf("unhealthy: %v", err)
		}
		return
	}

	store := buildStorage()
	defer store.Close()
	lg := chatlog.New(store, chatlog.WithCache(buildCache()), chatlog.WithBroker(buildBroker()))
	svc := service.New(lg)

	if *demo {
		if err := runDemo(svc); err != nil {
			log.Fatalf("demo failed: %v", err)
		}
		return
	}

	var opts []api.Option
	if *rateLimitRPS > 0 {
		opts = append(opts, api.WithRateLimit(ratelimit.New(*rateLimitRPS, *rateLimitBurst, rateLimitIdleTimeout)))
		log.Printf("rate limit: %.1f req/s, burst %d, per client IP", *rateLimitRPS, *rateLimitBurst)
	} else {
		log.Print("rate limit: disabled")
	}

	if err := serve(*addr, api.NewServer(svc, opts...).Handler()); err != nil {
		log.Fatalf("server error: %v", err)
	}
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
		log.Printf("messenger node listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Print("shutdown signal received, draining connections")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		log.Print("shutdown complete")
		return nil
	}
}

// buildStorage selects the ScyllaDB adapter when SCYLLA_HOSTS is set (comma
// separated), falling back to the in-memory store otherwise.
func buildStorage() storage.Storage {
	hosts := os.Getenv("SCYLLA_HOSTS")
	if hosts == "" {
		log.Print("storage: using in-memory store")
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
			log.Fatalf("storage: SCYLLA_REPLICATION_FACTOR must be a number, got %q", raw)
		}
		cfg.ReplicationFactor = rf
	}
	s, err := connectWithRetry("ScyllaDB", connectTimeout, connectRetryDelay, func() (*storage.Scylla, error) {
		return storage.NewScylla(cfg)
	})
	if err != nil {
		log.Fatalf("storage: %v", err)
	}
	log.Printf("storage: using ScyllaDB keyspace %q at %s", cfg.Keyspace, hosts)
	return s
}

// buildCache selects the Redis adapter when REDIS_ADDR is set.
func buildCache() cache.Cache {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		log.Print("cache: using in-memory cache")
		return cache.NewInMemory()
	}
	r := cache.NewRedis(addr, os.Getenv("REDIS_PASSWORD"), 0, time.Hour)
	// The cache is an optimisation: an unreachable Redis slows the node down
	// but must not stop it from starting.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.Ping(ctx); err != nil {
		log.Printf("cache: Redis at %s is not reachable yet: %v", addr, err)
	} else {
		log.Printf("cache: using Redis at %s", addr)
	}
	return r
}

// buildBroker selects the RabbitMQ adapter when RABBITMQ_URL is set.
func buildBroker() broker.Broker {
	rawURL := os.Getenv("RABBITMQ_URL")
	if rawURL == "" {
		log.Print("broker: using in-memory broker")
		return broker.NewInMemory()
	}
	b, err := connectWithRetry("RabbitMQ", connectTimeout, connectRetryDelay, func() (*broker.RabbitMQ, error) {
		return broker.NewRabbitMQ(rawURL)
	})
	if err != nil {
		log.Fatalf("broker: %v", err)
	}
	log.Printf("broker: using RabbitMQ at %s", redactURL(rawURL))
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
		log.Printf("waiting for %s: %v", name, err)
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
