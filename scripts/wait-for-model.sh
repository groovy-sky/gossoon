#!/usr/bin/env bash
set -euo pipefail

container=${1:?container ID required}
health_url=${2:-http://127.0.0.1:8080/health}
timeout_seconds=${3:-600}
poll_interval=${GOSSOON_MODEL_POLL_INTERVAL_SECONDS:-2}

if [[ ! "$timeout_seconds" =~ ^[0-9]+$ ]] ||
  [[ ! "$poll_interval" =~ ^[0-9]+([.][0-9]+)?$ ]]; then
  echo "::error::Model readiness timeout and poll interval must be non-negative numbers" >&2
  exit 1
fi

deadline=$(( $(date +%s) + timeout_seconds ))
while true; do
  if ! running=$(docker inspect --format '{{.State.Running}}' "$container" 2>/dev/null) ||
    [[ "$running" != true ]]; then
    echo "::error::Model container exited before becoming healthy" >&2
    docker logs "$container" >&2 || true
    exit 1
  fi

  if curl --fail --silent --max-time 5 --output /dev/null "$health_url"; then
    exit 0
  fi

  if (( $(date +%s) >= deadline )); then
    echo "::error::Model server did not become healthy within ${timeout_seconds}s: $health_url" >&2
    docker logs "$container" >&2 || true
    exit 1
  fi

  sleep "$poll_interval"
done
