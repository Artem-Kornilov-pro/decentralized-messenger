package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestRunUntilShutdownDrains verifies the server serves requests and then shuts
// down cleanly when its context is cancelled.
func TestRunUntilShutdownDrains(t *testing.T) {
	// Bind to a free port so the test is hermetic.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "pong")
	})
	srv := &http.Server{Addr: addr, Handler: mux}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runUntilShutdown(ctx, srv) }()

	// Wait until the server accepts connections, then hit it.
	waitForServer(t, addr)
	resp, err := http.Get("http://" + addr + "/ping")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	// Cancel and confirm a clean (nil) shutdown.
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("graceful shutdown returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down within 5s")
	}
}

func waitForServer(t *testing.T, addr string) {
	t.Helper()
	for i := 0; i < 50; i++ {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			conn.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("server never became ready")
}

func TestConnectWithRetryRecovers(t *testing.T) {
	calls := 0
	got, err := connectWithRetry("svc", time.Second, time.Millisecond, func() (string, error) {
		calls++
		if calls < 3 {
			return "", errors.New("connection refused")
		}
		return "ready", nil
	})
	if err != nil || got != "ready" || calls != 3 {
		t.Fatalf("want ready after 3 calls, got %q, %v after %d", got, err, calls)
	}
}

func TestConnectWithRetryGivesUp(t *testing.T) {
	cause := errors.New("connection refused")
	_, err := connectWithRetry("svc", 10*time.Millisecond, 2*time.Millisecond, func() (string, error) {
		return "", cause
	})
	if !errors.Is(err, cause) {
		t.Fatalf("want the last connection error, got %v", err)
	}
}

func TestRedactURLHidesPassword(t *testing.T) {
	got := redactURL("amqp://user:s3cret@rabbitmq:5672/")
	if strings.Contains(got, "s3cret") {
		t.Fatalf("password leaked: %s", got)
	}
}

func TestProbeHealth(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	if err := probeHealth(addr); err != nil {
		t.Fatalf("healthy node reported unhealthy: %v", err)
	}
	status = http.StatusServiceUnavailable
	if err := probeHealth(addr); err == nil {
		t.Fatal("unhealthy node reported healthy")
	}
}

func TestParsePrefixes(t *testing.T) {
	got, err := parsePrefixes(" 10.1.2.3/8, 192.168.0.1 ,")
	if err != nil || len(got) != 2 || got[0].String() != "10.0.0.0/8" || got[1].String() != "192.168.0.1/32" {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := parsePrefixes("nginx"); err == nil {
		t.Fatal("expected an error for a host name")
	}
}
