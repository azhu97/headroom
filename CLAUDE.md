# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Status

Week 1 of the plan in `README.md` is scaffolded: the app, manifests, default CPU HPA, and k6 spike test. Headroom itself (the controller), Prometheus, and Grafana do not exist yet.

## Commands

```bash
make check                                             # gofmt, vet, tests with -race
go test ./cmd/app -run TestRejectsWhenQueueFull        # a single test
make cluster                                           # create cluster, build and deploy; re-run after app changes
make capacity                                          # measure rate_per_pod (scripts/capacity.sh [RPS])
make spike                                             # 10x spike vs. default HPA (scripts/spike.sh [BASE_RPS])
make clean                                             # delete the cluster
```

## Commits and pull requests

Work on `main`. Do not create a branch unless asked to.

Do not credit Claude as an author. Leave out `Co-Authored-By: Claude` lines in commit messages and "Generated with Claude Code" lines in PR descriptions.

## Layout

- `cmd/app`: the scaling target. `app_requests_total` counts arrivals, including rejected requests; use it for `request_rate`. `app_queued_requests` is the queue gauge.
- `deploy/`: app Deployment and Service, plus one file per autoscaler.
- `k6/`: load scripts, run as in-cluster Jobs by `scripts/lib.sh`.
- `scripts/`: must work with macOS's bash 3.2, and must call kubectl through `k` in `lib.sh`, which pins the `kind-headroom` context.

## What this is

Headroom is a Go Kubernetes controller that scales on demand (request rate + queued requests) instead of CPU. The project is an experiment: how much does demand-based scaling reduce failures and tail latency during a 10x spike, and what does it cost in extra pods?

## Architecture

Control loop: k6 load → Service → Go app pods → `/metrics` → Prometheus → Headroom → updates the app's replica count.

There are two separate Go programs:

- **App** (the scaling target): exposes `/work`, `/healthz`, `/metrics`. Does fixed CPU work with limited concurrency and a bounded queue; returns 503 when the queue is full.
- **Headroom** (the controller): reads metrics every few seconds and sets replicas.

## Scaling rule (v1)

    demand  = request_rate + queued_requests / drain_target_seconds
    desired = ceil(demand / (rate_per_pod * 0.7))

- `rate_per_pod` is measured by load-testing a single pod, not guessed; `0.7` leaves 30% spare capacity.
- `request_rate` must include rejected (503) requests, or demand is underestimated exactly when it matters. The app's metrics have to make this possible.
- Scale up immediately, scale down slowly; enforce min/max replicas.
- If metrics are missing, hold the current replica count; do not treat missing as zero.

## Local cluster

Requires Docker, Go, kubectl, and kind; k6 runs from its image. The baseline app deployment uses a readiness probe, 2 replicas, and a CPU limit equal to its request so that `rate_per_pod` is the same for every pod. The baseline HPA is 60% CPU, 2-20 replicas.

## Experiment constraints

Breaking any of these invalidates results:

- Never let an HPA (including one created by KEDA) and Headroom control the same deployment. Remove one before running the other.
- Run k6 inside the cluster; `kubectl port-forward` sends all traffic to one pod.
- Disable k6 connection reuse so new pods receive traffic.
- Use a constant-arrival-rate executor so a slow app doesn't reduce the offered load.
- Size the load to the host machine, or the test measures the laptop's limits.

Five cases are compared: default CPU HPA, tuned CPU HPA, request-rate HPA (KEDA or Prometheus Adapter), Headroom, and fixed replicas sized for the peak. Traffic patterns are a 10x spike, a gradual ramp, and repeated bursts. Run each case at least 5 times and report median and range for failed requests, p99 latency, time to enough ready pods, and pod-seconds.
