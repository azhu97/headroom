#!/usr/bin/env bash
# Measure rate_per_pod by overloading one pod. Usage: scripts/capacity.sh [RPS]
source "$(dirname "$0")/lib.sh"
need kubectl

out=results/capacity-$(date +%Y%m%d-%H%M%S)
mkdir -p "$out"
reset_app 1
run_k6 k6/capacity.js "$out/k6.log" "RPS=${1:-60}"
k6_summary "$out/k6.log" | tee "$out/summary.json"
reset_app 2
