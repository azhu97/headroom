# Shared helpers; sourced by the other scripts.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

CLUSTER=headroom
K6_IMAGE=grafana/k6:2.4.0

# Always name the context so these scripts can never touch another cluster.
k() { kubectl --context "kind-$CLUSTER" "$@"; }

need() {
  local tool missing=0
  for tool in "$@"; do
    command -v "$tool" >/dev/null || { echo "missing tool: $tool" >&2; missing=1; }
  done
  [ "$missing" = 0 ] || exit 1
}

# reset_app N: remove any HPA and wait until exactly N fresh pods are running.
reset_app() {
  k delete hpa app --ignore-not-found
  k apply -f deploy/app.yaml
  k scale deployment/app --replicas="$1"
  k rollout restart deployment/app
  k rollout status deployment/app --timeout=180s
  local tries=0
  until [ "$(k get pods -l app=app --no-headers | wc -l | tr -d ' ')" = "$1" ]; do
    tries=$((tries + 1))
    [ "$tries" -lt 60 ] || { echo "old pods did not terminate" >&2; return 1; }
    sleep 2
  done
}

# run_k6 SCRIPT LOGFILE NAME=VALUE...: run a k6 script as an in-cluster Job.
run_k6() {
  local script=$1 log=$2 env="" kv ok bad
  shift 2
  for kv in "$@"; do
    env="$env
            - {name: ${kv%%=*}, value: \"${kv#*=}\"}"
  done
  k delete job k6 --ignore-not-found
  k create configmap k6-script --from-file=script.js="$script" --dry-run=client -o yaml | k apply -f -
  k apply -f - <<YAML
apiVersion: batch/v1
kind: Job
metadata:
  name: k6
spec:
  backoffLimit: 0
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: k6
          image: $K6_IMAGE
          args: [run, --quiet, /scripts/script.js]
          env:
            - {name: K6_NO_USAGE_REPORT, value: "true"}
            - {name: TARGET, value: "http://app/work"}$env
          volumeMounts:
            - {name: script, mountPath: /scripts}
      volumes:
        - name: script
          configMap: {name: k6-script}
YAML
  local deadline=$((SECONDS + 900))
  while :; do
    ok=$(k get job k6 -o jsonpath='{.status.succeeded}')
    bad=$(k get job k6 -o jsonpath='{.status.failed}')
    [ -z "$ok$bad" ] || break
    [ "$SECONDS" -lt "$deadline" ] || { echo "k6 did not finish in 15 minutes" >&2; return 1; }
    sleep 3
  done
  k logs job/k6 >"$log"
  if [ -n "$bad" ]; then
    echo "k6 failed; see $log" >&2
    return 1
  fi
}

# k6_summary LOGFILE: print the JSON written by a script's handleSummary.
k6_summary() { sed -n 's/^SUMMARY //p' "$1"; }
