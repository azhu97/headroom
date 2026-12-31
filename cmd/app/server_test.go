package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func get(h http.Handler, ctx context.Context, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil))
	return rec
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// Fill 1 worker and 2 queue slots, then check that the next request is rejected
// but still counted as demand, and that everything admitted finishes.
func TestRejectsWhenQueueFull(t *testing.T) {
	release := make(chan struct{})
	s := newServer(1, 2, func() { <-release })
	h := s.handler()

	codes := make(chan int, 3)
	for range 3 {
		go func() { codes <- get(h, context.Background(), "/work").Code }()
	}
	waitFor(t, "1 running and 2 queued", func() bool {
		return testutil.ToFloat64(s.inflight) == 1 && testutil.ToFloat64(s.queued) == 2
	})

	if code := get(h, context.Background(), "/work").Code; code != http.StatusServiceUnavailable {
		t.Errorf("over capacity: got %d, want 503", code)
	}
	if n := testutil.ToFloat64(s.requests); n != 4 {
		t.Errorf("app_requests_total = %v, want 4 including the rejected request", n)
	}

	close(release)
	for range 3 {
		if code := <-codes; code != http.StatusOK {
			t.Errorf("admitted request: got %d, want 200", code)
		}
	}
	if q, i := testutil.ToFloat64(s.queued), testutil.ToFloat64(s.inflight); q != 0 || i != 0 {
		t.Errorf("after drain: queued=%v inflight=%v, want 0 and 0", q, i)
	}
}

func TestCanceledRequestLeavesQueue(t *testing.T) {
	release := make(chan struct{})
	s := newServer(1, 1, func() { <-release })
	h := s.handler()

	var wg sync.WaitGroup
	wg.Go(func() { get(h, context.Background(), "/work") })
	waitFor(t, "1 running", func() bool { return testutil.ToFloat64(s.inflight) == 1 })

	ctx, cancel := context.WithCancel(context.Background())
	wg.Go(func() { get(h, ctx, "/work") })
	waitFor(t, "1 queued", func() bool { return testutil.ToFloat64(s.queued) == 1 })
	cancel()
	waitFor(t, "canceled request to finish", func() bool {
		return testutil.ToFloat64(s.responses.WithLabelValues("499")) == 1 && len(s.admitted) == 1
	})
	if q := testutil.ToFloat64(s.queued); q != 0 {
		t.Errorf("queued = %v after cancel, want 0", q)
	}

	close(release)
	wg.Wait()
}

func TestMetricsAndHealthz(t *testing.T) {
	h := newServer(1, 1, func() {}).handler()
	if code := get(h, context.Background(), "/healthz").Code; code != http.StatusOK {
		t.Errorf("/healthz: got %d, want 200", code)
	}
	body := get(h, context.Background(), "/metrics").Body.String()
	for _, want := range []string{
		"app_requests_total 0", "app_queued_requests 0", `app_responses_total{code="503"} 0`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics before any traffic is missing %q", want)
		}
	}
}
