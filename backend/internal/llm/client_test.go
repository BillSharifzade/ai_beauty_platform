package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// The second attempt fixes what a second attempt can fix — a 5xx, a 429 —
// and the client gives up on what it cannot: a 4xx that is our own request.
func TestSendRetriesServerErrorsOnly(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := New(Config{APIKey: "k", Model: "m", Endpoint: srv.URL, Timeout: 5 * time.Second})
	status, raw, err := c.send(context.Background(), srv.URL, []byte(`{}`), 1<<20, "test")
	if err != nil || status != http.StatusOK || string(raw) != `{"ok":true}` {
		t.Fatalf("status %d raw %q err %v after %d calls", status, raw, err, calls)
	}
	if calls != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls)
	}

	atomic.StoreInt32(&calls, 0)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"bad schema"}}`))
	}))
	defer bad.Close()
	status, _, err = c.send(context.Background(), bad.URL, []byte(`{}`), 1<<20, "test")
	if err != nil || status != http.StatusBadRequest {
		t.Fatalf("a 400 is returned, not retried: status %d err %v", status, err)
	}
	if calls != 1 {
		t.Fatalf("a 400 must not be retried, got %d attempts", calls)
	}
}

// A connection that never opens is tried again; the error names the cause.
func TestSendRetriesConnectionFailures(t *testing.T) {
	c := New(Config{APIKey: "k", Model: "m", Endpoint: "http://127.0.0.1:1", Timeout: 2 * time.Second})
	start := time.Now()
	_, _, err := c.send(context.Background(), "http://127.0.0.1:1", []byte(`{}`), 1<<20, "call model")
	if err == nil {
		t.Fatal("expected a connection error")
	}
	// Three attempts with 400 ms and 800 ms between them.
	if took := time.Since(start); took < 1100*time.Millisecond {
		t.Fatalf("attempts were not spaced out: %s", took)
	}
}
