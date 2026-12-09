#!/usr/bin/env bash
# Fresh OpenManage stack plus virtual OpenWrt devices for UI e2e suites A-C.
# Usage: scripts/ui-e2e/stack.sh up <suite> <port> | down <suite>
# Needs docker. Image: OPENMANAGE_IMAGE (default: build ./Dockerfile as openmanage:e2e-<suite>).
# Prints one KEY=value line per fact (setup code, device IPs). Only POSTGRES_PASSWORD is set.
set -Eeuo pipefail
export MSYS_NO_PATHCONV=1
cmd="${1:?up|down}"; suite="${2:?suite letter}"; port="${3:-18101}"
proj="om-e2e-$suite"; lan="$proj-lan"; nonet="$proj-nonet"
rootpw="${OM_E2E_ROOT_PW:-pw-e2e-root1}"
case "$cmd" in
down)
  docker compose -p "$proj" down -v >/dev/null 2>&1 || true
  for n in r25 r25nonet r25pw r24; do docker rm -f "$proj-$n" >/dev/null 2>&1 || true; done
  docker network rm "$lan" "$nonet" >/dev/null 2>&1 || true
  ;;
up)
  cd "$(dirname "$0")/../.."
  img="${OPENMANAGE_IMAGE:-openmanage:e2e-$suite}"
  [[ -n "${OPENMANAGE_IMAGE:-}" ]] || docker build -q -t "$img" . >/dev/null
  export OPENMANAGE_IMAGE="$img" POSTGRES_PASSWORD="e2e-$(date +%s)-pg" OPENMANAGE_PORT="127.0.0.1:$port"
  docker compose -p "$proj" up -d >/dev/null
  docker network create "$lan" >/dev/null
  docker network create --internal "$nonet" >/dev/null   # no internet
  docker network connect "$lan" "$proj-app-1"; docker network connect "$nonet" "$proj-app-1"
  r25img="openwrt/rootfs:x86-64-25.12.6"; r24img="openwrt/rootfs:x86-64-24.10.4"
  docker run -d --name "$proj-r25" --network "$lan" "$r25img" /sbin/init >/dev/null       # no root password, 25.12 apk
  docker run -d --name "$proj-r25pw" --network "$lan" "$r25img" /sbin/init >/dev/null     # root password set
  docker run -d --name "$proj-r25nonet" --network "$nonet" "$r25img" /sbin/init >/dev/null # no internet
  docker run -d --name "$proj-r24" --network "$lan" "$r24img" /sbin/init >/dev/null       # 24.10 opkg
  sleep 15
  for n in r25pw r24 r25nonet; do printf '%s\n%s\n' "$rootpw" "$rootpw" | docker exec -i "$proj-$n" passwd root >/dev/null 2>&1; done
  code=""
  for i in $(seq 1 30); do code=$(docker compose -p "$proj" logs app 2>&1 | grep -o 'setup code [0-9a-f]*' | head -1 | cut -d' ' -f3 || true); [[ -n "$code" ]] && break; sleep 1; done
  echo "OM_BASE=http://127.0.0.1:$port"; echo "OM_SETUP_CODE=$code"; echo "OM_ROOT_PW=$rootpw"
  for n in r25 r25pw r25nonet r24; do echo "DEV_${n^^}=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}' "$proj-$n" | awk '{print $1}')"; done
  ;;
esac
