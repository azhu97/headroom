# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Status

As of 2026-12-30 the repo contains only `README.md`, which is the design doc and 5-week plan. There is no Go module, manifests, or tests yet, so there are no build/lint/test commands. Add them here (including how to run a single test) once the code exists.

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

```bash
kind create cluster --name headroom
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml
kubectl patch deployment metrics-server -n kube-system --type=json \
  -p '[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]'
```

Requires Docker, Go, kubectl, kind, and k6. The baseline app deployment uses CPU requests, a readiness probe, and 2 replicas; the baseline HPA is 60% CPU, 2-20 replicas.

## Experiment constraints

Breaking any of these invalidates results:

- Never let an HPA (including one created by KEDA) and Headroom control the same deployment. Remove one before running the other.
- Run k6 inside the cluster; `kubectl port-forward` sends all traffic to one pod.
- Disable k6 connection reuse so new pods receive traffic.
- Use a constant-arrival-rate executor so a slow app doesn't reduce the offered load.
- Size the load to the host machine, or the test measures the laptop's limits.

Five cases are compared: default CPU HPA, tuned CPU HPA, request-rate HPA (KEDA or Prometheus Adapter), Headroom, and fixed replicas sized for the peak. Traffic patterns are a 10x spike, a gradual ramp, and repeated bursts. Run each case at least 5 times and report median and range for failed requests, p99 latency, time to enough ready pods, and pod-seconds.
