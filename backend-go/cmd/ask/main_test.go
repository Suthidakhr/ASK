package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRunFailsOnInvalidConfig(t *testing.T) {
	t.Setenv("PORT", "abc")
	var out bytes.Buffer
	err := run(context.Background(), &out)
	if err == nil {
		t.Fatal("run() error = nil, want an error naming PORT")
	}
	if !strings.Contains(err.Error(), "PORT") {
		t.Errorf("run() error = %q, want it to name PORT", err)
	}
}

func TestRunFailsWhenPortIsTaken(t *testing.T) {
	// Same all-interfaces address run() binds, so the second bind fails on every OS.
	ln, err := net.Listen("tcp", net.JoinHostPort("", "0"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("ALLOWED_ORIGINS", "")

	var out bytes.Buffer
	err = run(context.Background(), &out)
	if err == nil || !strings.Contains(err.Error(), "listen") {
		t.Errorf("run() error = %v, want a listen error", err)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func getHealth(url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestRunServesUntilCancelled(t *testing.T) {
	port := freePort(t)
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("ALLOWED_ORIGINS", "")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- run(ctx, &out) }()

	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/health"
	deadline := time.Now().Add(5 * time.Second)
	var resp *http.Response
	for {
		var err error
		resp, err = getHealth(url)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not answer within 5s: %v", err)
		}
		select {
		case err := <-done:
			t.Fatalf("run() returned early: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Request-ID") == "" {
		t.Errorf("GET /health: status %d, X-Request-ID %q", resp.StatusCode, resp.Header.Get("X-Request-ID"))
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() = %v, want nil after cancel", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run() did not return after cancel")
	}

	counts := map[string]int{}
	for _, line := range strings.Split(strings.TrimRight(out.String(), "\n"), "\n") {
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("log line is not JSON: %v\n%s", err, line)
		}
		msg, _ := e["msg"].(string)
		counts[msg]++
		if msg == "service configured" && (e["port"] != float64(port) || e["log_level"] != "info") {
			t.Errorf("unexpected boot line: %s", line)
		}
		if msg == "http request" && (e["path"] != "/health" || e["status"] != float64(http.StatusOK)) {
			t.Errorf("unexpected access line: %s", line)
		}
	}
	for _, msg := range []string{"service configured", "http server started", "http request", "shutting down", "server stopped"} {
		if counts[msg] != 1 {
			t.Errorf("log has %d %q lines, want 1:\n%s", counts[msg], msg, out.String())
		}
	}
}
