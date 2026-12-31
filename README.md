# Headroom: Burst-Aware Kubernetes Autoscaler

## Overview

Kubernetes' Horizontal Pod Autoscaler (HPA) usually scales on CPU, a delayed
signal. In a sudden spike, requests can queue or fail before new pods are ready.

Headroom is a Go controller that scales on demand (request rate and queued
requests) instead of CPU.

**Question:** How much can demand-based scaling reduce failures and tail latency
during a 10x spike, and what does it cost in extra pods?

## Architecture

    k6 load -> Service -> Go app pods -> /metrics -> Prometheus
                               ^                         |
                               +--- Headroom (Go) <------+

- **App:** does fixed CPU work, limits concurrency, has a bounded queue, and
  returns 503 when the queue is full
- **Headroom:** reads metrics every few seconds and updates the replica count
- **Stack:** Go, Kubernetes, kind, Prometheus, Grafana, k6

## Scaling rule (v1)

    demand  = request_rate + queued_requests / drain_target_seconds
    desired = ceil(demand / (rate_per_pod * 0.7))

- `rate_per_pod`: measured by load-testing one pod
- `0.7`: leaves 30% spare capacity
- Count rejected requests in the request rate, or demand looks too low
- Scale up immediately; scale down slowly to avoid flapping
- Enforce min/max replicas; hold steady if metrics are missing

## Experiments

**Compare**

1. HPA on CPU, default behavior
2. HPA on CPU, tuned
3. HPA on request rate (via KEDA or Prometheus Adapter)
4. Headroom
5. Fixed replicas sized for the peak (best case, highest cost)

**Traffic:** 10x spike, gradual ramp, repeated bursts

**Measure:** failed requests, p99 latency, time to enough ready pods, and
pod-seconds used (cost)

Run each case at least 5 times. Report the median and range.

## Plan

| Week | Goal | Done when |
| --- | --- | --- |
| 1 | App, cluster, HPA, load test | One script reproduces the spike problem |
| 2 | Dashboards and HPA baselines | Baseline graphs are saved |
| 3 | Headroom v1 | It scales the app up and down safely |
| 4 | Full experiments, failure tests | Every case has 5 runs |
| 5 | Write-up and demo | A stranger can reproduce the results |

## Getting started

Install Docker, Go, kubectl, and kind (`brew install kind`), and start Docker.
k6 runs inside the cluster, so it does not need to be installed.

```bash
make check     # vet and test
make cluster   # create the cluster, deploy the app with 2 replicas
make capacity  # overload one pod to measure rate_per_pod
make spike     # steady load, then 10x, against the default CPU HPA
make clean     # delete the cluster
```

`make capacity` and `make spike` save their output to `results/`. To change the
load, run `scripts/capacity.sh RPS` or `scripts/spike.sh BASE_RPS`. Discard any
run where `dropped_iterations` is above 0: k6 could not offer the full load.

## Pitfalls

- Run k6 inside the cluster. `kubectl port-forward` sends traffic to one pod.
- Disable k6 connection reuse so new pods receive traffic.
- Use a constant-arrival-rate test so a slow app doesn't reduce the load.
- Size the test to your machine, or you'll measure your laptop's limits.
- Never let HPA and Headroom control the same deployment.

## Limits

- No autoscaler can beat pod startup time; spare capacity covers that gap.
- A local cluster does not test adding new nodes.
