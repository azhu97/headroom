#!/usr/bin/env bash
# Create the kind cluster, install metrics-server, build and deploy the app.
# Safe to re-run; re-run it after changing the app.
source "$(dirname "$0")/lib.sh"
need docker kubectl kind

METRICS_SERVER=v0.9.2

kind get clusters 2>/dev/null | grep -qx "$CLUSTER" || kind create cluster --name "$CLUSTER"

if ! k get deployment metrics-server -n kube-system >/dev/null 2>&1; then
  k apply -f "https://github.com/kubernetes-sigs/metrics-server/releases/download/$METRICS_SERVER/components.yaml"
fi
# kind's kubelets use self-signed certificates.
if ! k get deployment metrics-server -n kube-system -o yaml | grep -q -- --kubelet-insecure-tls; then
  k patch deployment metrics-server -n kube-system --type=json \
    -p '[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]'
fi
k rollout status deployment/metrics-server -n kube-system --timeout=180s

docker build -t headroom-app:dev .
kind load docker-image headroom-app:dev --name "$CLUSTER"
reset_app 2
