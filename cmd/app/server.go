package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// statusClientClosed is recorded when a client gives up while queued. It is
// never sent; the name follows nginx's non-standard 499.
const statusClientClosed = 499

// server runs at most `concurrency` units of work at once and lets at most
// `queueSize` more requests wait. Anything beyond that is rejected with a 503.
type server struct {
	work     func()
	admitted chan struct{} // capacity: concurrency + queueSize
	running  chan struct{} // capacity: concurrency

	registry  *prometheus.Registry
	requests  prometheus.Counter
	responses *prometheus.CounterVec
	queued    prometheus.Gauge
	inflight  prometheus.Gauge
	duration  prometheus.Histogram
}

func newServer(concurrency, queueSize int, work func()) *server {
	s := &server{
		work:     work,
		admitted: make(chan struct{}, concurrency+queueSize),
		running:  make(chan struct{}, concurrency),
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "app_requests_total",
			Help: "Requests to /work, counted on arrival, including ones later rejected.",
		}),
		responses: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "app_responses_total",
			Help: "Finished /work requests by status code.",
		}, []string{"code"}),
		queued: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "app_queued_requests",
			Help: "Requests waiting for a worker.",
		}),
		inflight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "app_inflight_requests",
			Help: "Requests being worked on.",
		}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "app_request_duration_seconds",
			Help:    "Queue plus work time of successful requests.",
			Buckets: prometheus.ExponentialBuckets(0.005, 2, 12),
		}),
	}
	s.registry.MustRegister(s.requests, s.responses, s.queued, s.inflight, s.duration)
	// Export every series from the start so a rate over them is 0, not missing.
	for _, code := range []int{http.StatusOK, http.StatusServiceUnavailable, statusClientClosed} {
		s.responses.WithLabelValues(strconv.Itoa(code))
	}
	return s
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/work", s.handleWork)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	mux.Handle("/metrics", promhttp.HandlerFor(s.registry, promhttp.HandlerOpts{}))
	return mux
}

func (s *server) handleWork(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	// Count before admission: demand has to include rejected requests.
	s.requests.Inc()

	select {
	case s.admitted <- struct{}{}:
		defer func() { <-s.admitted }()
	default:
		s.finish(http.StatusServiceUnavailable)
		http.Error(w, "queue full", http.StatusServiceUnavailable)
		return
	}

	s.queued.Inc()
	select {
	case s.running <- struct{}{}:
		s.queued.Dec()
	case <-r.Context().Done():
		s.queued.Dec()
		s.finish(statusClientClosed)
		return
	}

	s.inflight.Inc()
	s.work()
	s.inflight.Dec()
	<-s.running

	s.duration.Observe(time.Since(start).Seconds())
	s.finish(http.StatusOK)
	fmt.Fprintln(w, "done")
}

func (s *server) finish(code int) {
	s.responses.WithLabelValues(strconv.Itoa(code)).Inc()
}

// burnCPU does a fixed amount of work rather than running for a fixed time, so
// a CPU-starved pod gets slower instead of appearing to keep up.
func burnCPU(iterations int) {
	var sum [sha256.Size]byte
	for range iterations {
		sum = sha256.Sum256(sum[:])
	}
}
