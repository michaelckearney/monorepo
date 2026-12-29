package backend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	desktop "github.com/michaelckearney/monorepo/framework"
)

type testEngine struct {
	fixtureEngine
	starts, stops atomic.Int32
	startGate     chan struct{}
	fail          bool
}

func (e *testEngine) start(ctx context.Context, v Model) (string, error) {
	e.starts.Add(1)
	if e.startGate != nil {
		select {
		case <-e.startGate:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if e.fail {
		return "", errors.New("failed to load")
	}
	return e.address, nil
}

func (e *testEngine) stop(context.Context, string) error {
	e.stops.Add(1)
	return nil
}

func library(t *testing.T) (*Library, *testEngine) {
	t.Helper()
	m := newManager(desktop.TestDB(t))
	t.Cleanup(func() { m.ServiceShutdown() })
	e := &testEngine{fixtureEngine: fixtureEngine{address: "http://127.0.0.1:1"}}
	m.engine = e
	m.endpoint = "http://127.0.0.1:8000/v1"
	for _, id := range []string{"test/A", "test/B"} {
		v := &Model{Config: Config{ID: id, Name: "Default", Engine: "vLLM", Devices: "0", Revision: "main", Image: "vllm/test:1", Context: 8192, Memory: 40, Policy: "On demand"}, Commit: strings.Repeat("a", 40), Enabled: true, Tested: true, Status: "Unloaded"}
		if err := m.store(v); err != nil {
			t.Fatal(err)
		}
	}
	return m, e
}

func awaitQueue(t *testing.T, m *Library, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for {
		m.mu.Lock()
		length, changed := len(m.queue), m.changed
		m.mu.Unlock()
		if length == n {
			return
		}
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatalf("queue length %d, want %d", length, n)
		}
	}
}

func TestSharedStartup(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("failure=%v", fail), func(t *testing.T) {
			m, e := library(t)
			e.startGate = make(chan struct{})
			e.fail = fail
			results := make(chan error, 3)
			for i := 0; i < 3; i++ {
				go func() {
					_, release, err := m.acquire(t.Context(), "test/A", "")
					if err == nil {
						release()
					}
					results <- err
				}()
			}
			awaitQueue(t, m, 3)
			close(e.startGate)
			for i := 0; i < 3; i++ {
				if err := <-results; (err != nil) != fail {
					t.Fatalf("unexpected startup: %v", err)
				}
			}
			if e.starts.Load() != 1 || !m.idle() {
				t.Fatal("expected exactly one load and no outstanding requests")
			}
		})
	}
}

func TestStreamBlocksSwitch(t *testing.T) {
	m, e := library(t)
	finish := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("credentials forwarded")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: hello\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-finish:
		case <-r.Context().Done():
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer upstream.Close()
	e.address = upstream.URL
	gateway := httptest.NewServer(m)
	defer gateway.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest("POST", gateway.URL+"/v1/chat/completions", strings.NewReader(`{"model":"test/A","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	chunk := make([]byte, len("data: hello\n\n"))
	if _, err := io.ReadFull(resp.Body, chunk); err != nil || string(chunk) != "data: hello\n\n" {
		t.Fatalf("stream: %q %v", chunk, err)
	}
	done := make(chan error, 1)
	go func() {
		_, release, err := m.acquire(t.Context(), "test/B", "")
		if err == nil {
			release()
		}
		done <- err
	}()
	awaitQueue(t, m, 1)
	if e.stops.Load() != 0 || m.idle() {
		t.Fatal("active stream was evicted")
	}
	close(finish)
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "data: [DONE]\n\n" {
		t.Fatalf("last event: %q %v", body, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if e.stops.Load() != 1 || e.starts.Load() != 2 {
		t.Fatal("expected one switch")
	}
	m.drain()
	if _, _, err := m.acquire(t.Context(), "test/A", ""); err == nil {
		t.Fatal("accepted work while draining")
	}
}

func TestCatalogueAndExclusiveScheduling(t *testing.T) {
	m, e := library(t)
	for _, v := range m.models {
		v.Policy = "Shared"
		if err := m.store(v); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Enable("test/B", false); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	m.ServeHTTP(response, httptest.NewRequest("GET", "/v1/models", nil))
	if !strings.Contains(response.Body.String(), "test/A") || strings.Contains(response.Body.String(), "test/B") {
		t.Fatal(response.Body.String())
	}
	if err := m.Enable("test/B", true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"test/A", "test/B"} {
		_, release, err := m.acquire(t.Context(), id, "")
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	if len(m.running) != 1 || m.running["test/B"] == "" || e.stops.Load() != 1 {
		t.Fatal("only the last requested recipe should be loaded")
	}
	restored := newManager(m.db)
	defer restored.ServiceShutdown()
	if !restored.models["test/B"].Enabled || restored.models["test/B"].Policy != "On demand" {
		t.Fatal("settings did not survive restart")
	}
}
