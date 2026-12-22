package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestClientIP(t *testing.T) {
	s := NewServer(nil, WithTrustedProxies([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}))
	for name, tc := range map[string]struct {
		peer      string
		forwarded []string
		want      string
	}{
		"direct client":                    {"203.0.113.1:1", nil, "203.0.113.1"},
		"direct client forging the header": {"203.0.113.1:1", []string{"1.1.1.1"}, "203.0.113.1"},
		"behind the proxy":                 {"10.0.0.2:1", []string{"203.0.113.1"}, "203.0.113.1"},
		"forged entry before the real one": {"10.0.0.2:1", []string{"1.1.1.1, 203.0.113.1"}, "203.0.113.1"},
		"chain of trusted proxies":         {"10.0.0.2:1", []string{"203.0.113.1", "10.0.0.3"}, "203.0.113.1"},
		"proxy without the header":         {"10.0.0.2:1", nil, "10.0.0.2"},
		"garbage from the proxy":           {"10.0.0.2:1", []string{"unknown"}, "10.0.0.2"},
		"IPv4-mapped proxy address":        {"[::ffff:10.0.0.2]:1", []string{"203.0.113.1"}, "203.0.113.1"},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tc.peer
			for _, v := range tc.forwarded {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := s.clientIP(r); got != tc.want {
				t.Fatalf("want %s, got %s", tc.want, got)
			}
		})
	}
}

func TestRequestLogOmitsChatID(t *testing.T) {
	var out bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&out, nil)))
	defer slog.SetDefault(previous)

	h := newTestServer()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/chats/top-secret/messages/7", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))

	var line struct {
		Route  string `json:"route"`
		Status int    `json:"status"`
	}
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatalf("want exactly one JSON line, got %q", out.String())
	}
	if line.Route != "/chats/{chatID}/messages/{sequence}" || line.Status != http.StatusNotFound {
		t.Fatalf("unexpected line: %+v", line)
	}
	if strings.Contains(out.String(), "top-secret") {
		t.Fatal("chat ID leaked into the log")
	}
}
