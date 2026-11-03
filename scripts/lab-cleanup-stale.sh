#!/usr/bin/env bash
set -Euo pipefail

# Removes disposable OpenWrt lab stacks left behind by a run that was cancelled or killed
# before its own EXIT trap ran (for example a held 127.0.0.1:18081 port). It touches only
# resources whose names start with the lab prefix that scripts/openwrt-lab-test.sh uses,
# so it is safe on the dedicated runner, where lab runs never overlap (shared concurrency
# group). Prints what it removes; removes nothing else.
prefix="openmanage-openwrt-"

mapfile -t projects < <(docker ps -a --format '{{.Label "com.docker.compose.project"}}' | grep "^${prefix}" | sort -u)
for p in "${projects[@]}"; do
  [[ -n "$p" ]] || continue
  echo "Removing stale lab stack: $p"
  mapfile -t ids < <(docker ps -aq --filter "label=com.docker.compose.project=$p")
  [[ ${#ids[@]} -gt 0 ]] && docker rm -f "${ids[@]}" >/dev/null
  mapfile -t vols < <(docker volume ls -q --filter "label=com.docker.compose.project=$p")
  [[ ${#vols[@]} -gt 0 ]] && docker volume rm "${vols[@]}" >/dev/null
  mapfile -t nets < <(docker network ls -q --filter "label=com.docker.compose.project=$p")
  [[ ${#nets[@]} -gt 0 ]] && docker network rm "${nets[@]}" >/dev/null
done

# The OpenWrt router container is started with plain `docker run`, outside compose.
mapfile -t routers < <(docker ps -a --format '{{.Names}}' | grep "^${prefix}.*-router$")
for r in "${routers[@]}"; do
  [[ -n "$r" ]] || continue
  echo "Removing stale lab router: $r"
  docker rm -f "$r" >/dev/null
done
exit 0
