// Command app is the scaling target: it does fixed CPU work per request with
// limited concurrency and a bounded queue.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

const (
	// After SIGTERM, keep serving while the pod is removed from the Service.
	// Without this, scaling down would itself cause failed requests.
	drainDelay      = 5 * time.Second
	shutdownTimeout = 15 * time.Second
)

func main() {
	concurrency := envInt("CONCURRENCY", 2, 1)
	queueSize := envInt("QUEUE_SIZE", 50, 0)
	iterations := envInt("WORK_ITERATIONS", 125_000, 1)

	s := newServer(concurrency, queueSize, func() { burnCPU(iterations) })
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           s.handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	log.Printf("listening on %s: concurrency=%d queue=%d iterations=%d",
		srv.Addr, concurrency, queueSize, iterations)

	select {
	case err := <-serveErr:
		log.Fatal(err)
	case <-ctx.Done():
	}
	stop() // a second signal kills the process immediately

	log.Print("draining")
	time.Sleep(drainDelay)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("shutdown: %v", err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func envInt(name string, def, min int) int {
	v, ok := os.LookupEnv(name)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min {
		log.Fatalf("%s must be an integer >= %d, got %q", name, min, v)
	}
	return n
}
