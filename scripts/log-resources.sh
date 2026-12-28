#!/usr/bin/env bash
# Logs one line of host and model server health per interval, to tell apart memory
# pressure, a busy or slow runner, and slow inference. Diagnostics only, so
# nothing here may fail the job.
set -u

container=${1:?container ID required}
out=${2:?log file required}
interval=${3:-60}

mkdir -p "$(dirname "$out")"

meminfo() { awk -v key="$1:" '$1 == key { printf "%d", $2 / 1024 }' /proc/meminfo; }
pressure() { awk '$1 == "some" { sub("avg60=", "", $3); print $3 }' "/proc/pressure/$1" 2>/dev/null; }
major_faults() { awk '$1 == "pgmajfault" { print $2 }' /proc/vmstat; }
# total, iowait and steal ticks
cpu_ticks() { awk '$1 == "cpu" { for (i = 2; i <= 9; i++) total += $i; print total, $6, $9 }' /proc/stat; }
emit() { printf '%s\n' "$*" | tee -a "$out"; }

emit "resources host cpu=\"$(awk -F': ' '/^model name/ { print $2; exit }' /proc/cpuinfo)\"" \
  "cores=$(nproc) mem_total_mb=$(meminfo MemTotal) swap_total_mb=$(meminfo SwapTotal)"

sleeper=
trap '[ -n "$sleeper" ] && kill "$sleeper" 2>/dev/null; exit 0' TERM INT

faults=$(major_faults)
read -r total iowait steal <<<"$(cpu_ticks)"
while true; do
  sleep "$interval" &
  sleeper=$!
  wait "$sleeper"

  now_faults=$(major_faults)
  read -r now_total now_iowait now_steal <<<"$(cpu_ticks)"
  ticks=$((now_total - total))
  [ "$ticks" -gt 0 ] || ticks=1

  # Latest speeds llama-server reported during this interval, if any.
  recent=$(docker logs --since "$((${interval%.*} + 5))s" "$container" 2>&1)
  write_tps=$(grep -oE 'tg = +[0-9.]+' <<<"$recent" | tail -n 1 | grep -oE '[0-9.]+$')
  read_tps=$(grep -E 'prompt (processing|eval)' <<<"$recent" | tail -n 1 |
    grep -oE '[0-9.]+ tokens per second' | grep -oE '^[0-9.]+')
  read -r model_mem model_cpu <<<"$(docker stats --no-stream \
    --format '{{.MemUsage}} {{.CPUPerc}}' "$container" 2>/dev/null |
    awk '{ print $1, $NF }')"

  emit "resources time=$(date -u +%H:%M:%S)" \
    "mem_avail_mb=$(meminfo MemAvailable) file_cache_mb=$(meminfo Cached)" \
    "swap_used_mb=$(($(meminfo SwapTotal) - $(meminfo SwapFree)))" \
    "major_faults=$((now_faults - faults))" \
    "psi_mem=$(pressure memory) psi_io=$(pressure io) psi_cpu=$(pressure cpu)" \
    "iowait_pct=$((100 * (now_iowait - iowait) / ticks)) steal_pct=$((100 * (now_steal - steal) / ticks))" \
    "load=$(cut -d' ' -f1 /proc/loadavg)" \
    "model_mem=${model_mem:-?} model_cpu=${model_cpu:-?}" \
    "read_tps=${read_tps:--} write_tps=${write_tps:--}"

  faults=$now_faults total=$now_total iowait=$now_iowait steal=$now_steal
done
