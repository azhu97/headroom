#!/usr/bin/env bash
# Run the 10x spike against the default CPU HPA. Usage: scripts/spike.sh [BASE_RPS]
# Writes the k6 summary and a per-second pod timeline to results/.
source "$(dirname "$0")/lib.sh"
need kubectl

out=results/hpa-default-$(date +%Y%m%d-%H%M%S)
mkdir -p "$out"

reset_app 2
# The HPA controller remembers recent recommendations by HPA name. Recreated too
# soon, the HPA scales up before the spike using the previous run's peak.
echo "waiting for the HPA controller to forget the previous run"
sleep 40
k apply -f deploy/hpa-default.yaml
echo "waiting for the HPA to read CPU metrics"
k wait --for=condition=ScalingActive hpa/app --timeout=180s

sample_pods() {
  while :; do
    k get deployment app \
      -o jsonpath='{.spec.replicas},{.status.readyReplicas}' 2>/dev/null |
      awk -F, -v now="$(date +%s)" '{print now "," $1 "," $2 + 0}' || true
    sleep 1
  done
}
sample_pods >"$out/pods.raw" &
sampler=$!
trap 'kill "$sampler" 2>/dev/null || true' EXIT

echo "running k6 (about 5 minutes)"
run_k6 k6/spike.js "$out/k6.log" "BASE_RPS=${1:-40}"

kill "$sampler" 2>/dev/null || true
wait "$sampler" 2>/dev/null || true

spike_at=$(sed -n 's/.*SPIKE_AT=\([0-9]*\).*/\1/p' "$out/k6.log" | head -1)
[ -n "$spike_at" ] || { echo "no SPIKE_AT line in $out/k6.log" >&2; exit 1; }
{
  echo "seconds_since_spike,desired,ready"
  awk -F, -v t0="$spike_at" -v OFS=, '{print $1 - t0, $2, $3}' "$out/pods.raw"
} >"$out/pods.csv"
rm "$out/pods.raw"

k6_summary "$out/k6.log" | tee "$out/summary.json"
echo "ready-pod changes (seconds since spike, desired, ready):"
awk -F, 'NR > 1 && $3 != last {print "  " $0; last = $3}' "$out/pods.csv"
echo "saved to $out"

at_spike=$(awk -F, 'NR > 1 && $1 <= 0 {n = $2} END {print n}' "$out/pods.csv")
if [ "$at_spike" != 2 ]; then
  echo "INVALID: $at_spike pods desired when the spike began, expected 2; discard this run" >&2
  exit 1
fi
