#!/usr/bin/env bash
set -Euo pipefail

# Removes disposable OpenManage smoke stacks left behind by a CI run that was
# cancelled or killed before scripts/smoke-test.sh could run its EXIT trap.
# It touches only Docker resources whose compose project starts with the smoke
# prefix that scripts/smoke-test.sh uses. Lab stacks, Immich and user data never
# match, so they are always left alone.
#
# A project with a container or volume created or started less than
# OPENMANAGE_SMOKE_ACTIVE_MINUTES ago is skipped, so a cleanup in one job cannot
# delete a smoke stack that another job on the same Docker host is still using.
#
# Usage: ci-volume-cleanup.sh [--dry-run]
prefix="openmanage-smoke-"
active_minutes="${OPENMANAGE_SMOKE_ACTIVE_MINUTES:-30}"
dry_run=0
for arg in "$@"; do
  case "$arg" in
    --dry-run) dry_run=1 ;;
    *) echo "usage: $0 [--dry-run]" >&2; exit 2 ;;
  esac
done

now="$(date +%s)"
cleaned=0
skipped=0

mapfile -t projects < <(docker volume ls --format '{{.Label "com.docker.compose.project"}}' | grep "^${prefix}" | sort -u)
for p in "${projects[@]}"; do
  [[ -n "$p" ]] || continue

  # Skip a stack that another job is still using. A stack that is still starting has
  # containers that are not running yet, so look at every container and volume.
  active=0
  mapfile -t times < <(
    docker ps -aq --filter "label=com.docker.compose.project=$p" |
      xargs -r docker inspect --format '{{.Created}}{{"\n"}}{{.State.StartedAt}}' 2>/dev/null
    docker volume ls -q --filter "label=com.docker.compose.project=$p" |
      xargs -r docker volume inspect --format '{{.CreatedAt}}' 2>/dev/null
  )
  for t in "${times[@]}"; do
    [[ -n "$t" ]] || continue
    epoch="$(date -d "$t" +%s 2>/dev/null || echo 0)"
    if (( now - epoch < active_minutes * 60 )); then
      active=1
    fi
  done
  if (( active )); then
    echo "skip (active): $p"
    skipped=$((skipped + 1))
    continue
  fi

  mapfile -t ids < <(docker ps -aq --filter "label=com.docker.compose.project=$p")
  mapfile -t vols < <(docker volume ls -q --filter "label=com.docker.compose.project=$p")
  mapfile -t nets < <(docker network ls -q --filter "label=com.docker.compose.project=$p")

  if (( dry_run )); then
    echo "would remove project: $p"
    for v in "${vols[@]}"; do echo "  volume: $v"; done
    for c in "${ids[@]}"; do echo "  container: $c"; done
    for n in "${nets[@]}"; do echo "  network: $n"; done
    cleaned=$((cleaned + 1))
    continue
  fi

  echo "Removing stale smoke stack: $p"
  [[ ${#ids[@]} -gt 0 ]] && docker rm -f "${ids[@]}" >/dev/null
  [[ ${#vols[@]} -gt 0 ]] && docker volume rm "${vols[@]}" >/dev/null
  [[ ${#nets[@]} -gt 0 ]] && docker network rm "${nets[@]}" >/dev/null
  cleaned=$((cleaned + 1))
done

# A dry run also lists every volume it deliberately left alone, so the filter
# can be checked against real data before the step runs for real.
if (( dry_run )); then
  mapfile -t others < <(docker volume ls --format '{{.Name}}|{{.Label "com.docker.compose.project"}}' | grep -v "^[^|]*|${prefix}" || true)
  for row in "${others[@]}"; do
    echo "skip (not a smoke project): ${row%%|*}"
  done
fi

echo "Smoke projects cleaned: $cleaned; active skipped: $skipped"
