#!/usr/bin/env bash
set -Eeuo pipefail

# Starts a disposable OpenManage + PostgreSQL stack next to a real OpenWrt rootfs
# container (procd, ubus, dropbear), then exercises SSH enrollment, health checks,
# and persistent monitoring against it, including failure scenarios. Everything,
# including generated keys, is removed on exit. Nothing here touches real devices.
#
# Two suites, chosen with OPENMANAGE_LAB_SUITE:
#   essential (default): the fast path. Stack and router start, enrollment and its quick
#     failure cases, read-only health, config snapshot/drift/redaction, controlled changes
#     (stale preview, pending-apply refusal, forced rollback), DHCP reservations, settings
#     batches (apply and forced rollback), Wi-Fi client tracking and naming, read-only IPAM,
#     password bootstrap, user management and the monitoring outcomes.
#   full: everything above plus the slow or heavy checks: firmware inventory, upgrade plan,
#     prepare and flash scenarios (including the three-minute wait), scheduled snapshots,
#     Wi-Fi client disconnect and history, device backups and restore, built-in RADIUS and
#     EAP-TTLS, and the browser checks (OPENMANAGE_LAB_BROWSER=1; Playwright).
# Sections guarded by lab_full are self-contained; anything the essential path needs from
# them (for example the hostname that the controlled change previews against) is set in an
# else branch next to the guarded block.
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

lab_suite="${OPENMANAGE_LAB_SUITE:-essential}"
case "$lab_suite" in
  essential|full) ;;
  *) echo "ERROR: OPENMANAGE_LAB_SUITE must be 'essential' or 'full' (got '$lab_suite')" >&2; exit 2 ;;
esac
lab_full() { [[ "$lab_suite" == full ]]; }
echo "OpenWrt lab suite: $lab_suite"

required_tools=(docker curl python3 ssh-keygen)
# go builds the RADIUS probe; openssl and eapol_test are used by the RADIUS checks.
if lab_full; then required_tools+=(go openssl eapol_test); fi
for tool in "${required_tools[@]}"; do
  command -v "$tool" >/dev/null || { echo "ERROR: $tool is required" >&2; exit 2; }
done
docker compose version >/dev/null

# OpenWrt 25.12 (apk) is the default; 24.10 (opkg) still works: the package database
# steps below detect the package manager inside the container.
openwrt_image="${OPENWRT_IMAGE:-openwrt/rootfs:x86-64-25.12.6}"
project="openmanage-openwrt-${GITHUB_RUN_ID:-local}-$$"
port="${OPENMANAGE_LAB_PORT:-18081}"
base_url="http://127.0.0.1:${port}"
router="${project}-router"
work="$(mktemp -d)"
env_file="$work/env"
cookie_jar="$work/cookies"
body="$work/body"

# The override gives the app container a hosts entry that stands in for a home DNS record:
# reverse DNS of 192.168.1.50 answers lab-ipad.lan (the container's /etc/hosts is read-only).
override="$work/lab-override.yaml"
compose() { docker compose --project-name "$project" --env-file "$env_file" -f compose.yaml -f "$override" "$@"; }
cleanup() {
  docker rm -f "$router" >/dev/null 2>&1 || true
  compose down --volumes --remove-orphans >/dev/null 2>&1 || true
  rm -rf "$work"
}
printf 'services:\n  app:\n    extra_hosts:\n      - "lab-ipad.lan:192.168.1.50"\n' > "$override"
trap cleanup EXIT
fail() { echo "ERROR: $*" >&2; exit 1; }
json() { python3 -c "import json,sys; d=json.load(sys.stdin); $1" "${@:2}"; }

# Generated, throwaway credentials only.
ssh-keygen -q -t ed25519 -N '' -C openmanage-lab -f "$work/mgmt_key"
ssh-keygen -q -t ed25519 -N '' -C openmanage-lab-other -f "$work/other_key"
cat > "$env_file" <<EOF
POSTGRES_PASSWORD=lab-db-password
OPENMANAGE_ADMIN_USERNAME=admin
OPENMANAGE_ADMIN_PASSWORD=lab-admin-password-123
OPENMANAGE_COOKIE_SECURE=false
OPENMANAGE_ENCRYPTION_KEY=$(python3 -c 'import base64,secrets; print(base64.b64encode(secrets.token_bytes(32)).decode())')
OPENMANAGE_PORT=127.0.0.1:$port
OPENMANAGE_RADIUS_LISTEN=:1812
EOF

echo "Starting disposable OpenManage stack on 127.0.0.1:$port ..."
# OPENMANAGE_LAB_SKIP_BUILD=1 reuses an existing openmanage:local image (for hosts whose
# Docker builds cannot reach package mirrors).
if [[ "${OPENMANAGE_LAB_SKIP_BUILD:-0}" == 1 ]]; then compose up -d; else compose up -d --build; fi
for attempt in $(seq 1 60); do
  curl --silent --fail "$base_url/api/healthz" >/dev/null 2>&1 && break
  [[ "$attempt" == 60 ]] && { compose logs --no-color; fail "OpenManage did not become healthy"; }
  sleep 2
done

network="${project}_default"
echo "Starting OpenWrt container ($openwrt_image) on $network ..."
docker run -d --name "$router" --network "$network" "$openwrt_image" /sbin/init >/dev/null
for attempt in $(seq 1 30); do
  # dropbear can be running before its init script has written the host key.
  docker exec "$router" sh -c 'pgrep dropbear >/dev/null && test -s /etc/dropbear/dropbear_ed25519_host_key && ubus call system board >/dev/null' 2>/dev/null && break
  [[ "$attempt" == 30 ]] && { docker logs "$router" | tail -20; fail "OpenWrt did not start dropbear (with its host key) and ubus"; }
  sleep 1
done
# docker cp keeps the host file owner (uid 1001 on GitHub runners); dropbear ignores
# an authorized_keys file that root does not own.
docker cp "$work/mgmt_key.pub" "$router:/etc/dropbear/authorized_keys"
docker exec "$router" sh -c "chown root:root /etc/dropbear/authorized_keys && chmod 600 /etc/dropbear/authorized_keys"
router_ip="$(docker inspect -f "{{(index .NetworkSettings.Networks \"$network\").IPAddress}}" "$router")"
[[ -n "$router_ip" ]] || fail "could not determine OpenWrt container address"

# Fingerprint taken from the router itself (the trusted-console path), not from the network.
host_fp="$(docker exec "$router" dropbearkey -y -f /etc/dropbear/dropbear_ed25519_host_key | grep '^ssh-ed25519' | ssh-keygen -lf - | awk '{print $2}')"
[[ "$host_fp" == SHA256:* ]] || fail "could not read OpenWrt host-key fingerprint"
device_release="$(docker exec "$router" sh -c '. /etc/openwrt_release; echo $DISTRIB_RELEASE')"
pkg_mgr="$(docker exec "$router" sh -c 'if command -v apk >/dev/null; then echo apk; elif command -v opkg >/dev/null; then echo opkg; fi')"
case "$device_release:$pkg_mgr" in
  24.10.*:opkg|25.12.*:apk) ;;
  *) fail "unsupported lab image: OpenWrt '$device_release' with package manager '$pkg_mgr' (expected 24.10.x with opkg or 25.12.x with apk)" ;;
esac
# The upgrade tests need a target one patch release above what the container runs (a
# 24.10 device moves to the next branch), so the plan has no downgrade warning.
case "$device_release" in
  24.10.*) upgrade_to=25.12.2 ;;
  *) upgrade_to="25.12.$(( ${device_release##*.} + 1 ))" ;;
esac
upgrade_body="{\"version\":\"$upgrade_to\"}"
echo "PASS: OpenWrt $device_release ($pkg_mgr) running at $router_ip"

status="$(curl --silent -o "$body" -w '%{http_code}' -c "$cookie_jar" -H 'Content-Type: application/json' \
  --data '{"username":"admin","password":"lab-admin-password-123"}' "$base_url/api/auth/login")"
[[ "$status" == 200 ]] || fail "login returned HTTP $status"
csrf="$(json 'print(d["csrf_token"])' < "$body")"

api() { # method path [json-body] -> sets $status, response in $body
  local args=(--silent -o "$body" -w '%{http_code}' -X "$1" -b "$cookie_jar" -H "X-CSRF-Token: $csrf")
  [[ $# -ge 3 ]] && args+=(-H 'Content-Type: application/json' --data "$3")
  status="$(curl "${args[@]}" "$base_url$2")"
}
enroll_body() { # key-file fingerprint
  python3 -c 'import json,sys; print(json.dumps({"username":"root","private_key":open(sys.argv[1]).read(),"expected_fingerprint":sys.argv[2],"admin_password":sys.argv[3]}))' "$1" "$2" lab-admin-password-123
}
expect_code() { # http-status error-code label
  [[ "$status" == "$1" ]] || { cat "$body" >&2; fail "$3: HTTP $status (expected $1)"; }
  json 'assert d.get("code")==sys.argv[1], d' "$2" < "$body"
  ! grep -q "PRIVATE KEY" "$body" || fail "$3: response echoed key material"
  echo "PASS: $3"
}

api POST /api/devices "{\"name\":\"lab-router\",\"address\":\"$router_ip\",\"model\":\"x86-64\",\"firmware\":\"OpenWrt\"}"
[[ "$status" == 201 ]] || fail "device creation returned HTTP $status"
device_id="$(json 'assert d["enrollable"] is True, d; print(d["id"])' < "$body")"

# Fresh OpenWrt has no root password, so dropbear accepts SSH "none" authentication.
# That must not be mistaken for proof that a key works.
api POST "/api/devices/$device_id/enroll" "$(enroll_body "$work/other_key" "$host_fp")"
expect_code 422 key_not_verified "enrollment refuses a router that skips key authentication (blank root password)"
root_password="$(python3 -c 'import secrets; print(secrets.token_urlsafe(18))')"
docker exec "$router" sh -c "printf '%s\n%s\n' '$root_password' '$root_password' | passwd root >/dev/null 2>&1"

api POST "/api/devices/$device_id/enroll" "$(enroll_body "$work/mgmt_key" "SHA256:$(printf 'A%.0s' $(seq 43))")"
expect_code 422 host_key_mismatch "enrollment rejects a wrong host-key fingerprint"
api POST "/api/devices/$device_id/enroll" "$(enroll_body "$work/other_key" "$host_fp")"
expect_code 422 ssh_auth_failed "enrollment rejects a key the router does not authorize"

api POST "/api/devices/$device_id/enroll" "$(enroll_body "$work/mgmt_key" "$host_fp")"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "enrollment returned HTTP $status"; }
json 'assert d["host_key_fingerprint"]==sys.argv[1], d' "$host_fp" < "$body"
! grep -q "PRIVATE KEY" "$body" || fail "enrollment response echoed key material"
echo "PASS: enrollment with pinned host key and authorized key"

api POST "/api/devices/$device_id/health-check"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "health check returned HTTP $status"; }
json '
assert d["status"]=="online", d
failed=[r["name"] for r in d["results"] if r["status"]!="ok"]
assert not failed, ("failed diagnostics", failed, d)
board=[r for r in d["results"] if r["name"]=="system_board"][0]
assert "OpenWrt" in board["output"], board' < "$body"
echo "PASS: read-only health checks succeed on real OpenWrt"
api GET "/api/devices/$device_id"
json 'assert d["firmware"].startswith("OpenWrt "+sys.argv[1]), d' "$device_release" < "$body"
echo "PASS: health check records the firmware the router reports"

api POST "/api/devices/$device_id/config-snapshots"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "first config snapshot returned HTTP $status"; }
first_snapshot="$(json 'assert d["first"] and not d["changed"] and d["snapshot"]["option_count"]>50, d; print(d["snapshot"]["id"])' < "$body")"
api POST "/api/devices/$device_id/config-snapshots"
json 'assert not d["first"] and not d["changed"] and d["snapshot"]["id"]==int(sys.argv[1]), d' "$first_snapshot" < "$body"
echo "PASS: config snapshot captured; an unchanged config is not stored twice"
snapshot_secret="lab-secret-$RANDOM$RANDOM"
docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-router && uci set system.@system[0].api_key='$snapshot_secret' && uci commit system"
api POST "/api/devices/$device_id/config-snapshots"
second_snapshot="$(json 'assert d["changed"] and d["change_count"]==2, d; print(d["snapshot"]["id"])' < "$body")"
api GET "/api/devices/$device_id/config-snapshots/$second_snapshot/changes"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "snapshot changes returned HTTP $status"; }
! grep -q "$snapshot_secret" "$body" || fail "snapshot diff leaked a secret value"
json '
c={x["path"]:x for x in d["changes"]}
assert c["system.@system[0].hostname"]=={"path":"system.@system[0].hostname","kind":"changed","old":"OpenWrt","new":"lab-router"}, c
assert c["system.@system[0].api_key"]["redacted"] and "new" not in c["system.@system[0].api_key"], c
assert len(c)==2, c' < "$body"
api GET "/api/devices/$device_id/config-snapshots"
json 'assert len(d)==2, d' < "$body"
leaks="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM config_snapshots WHERE position(convert_to('$snapshot_secret','UTF8') in ciphertext)>0 OR position(convert_to('lab-router','UTF8') in ciphertext)>0")"
[[ "$leaks" == 0 ]] || fail "config snapshot plaintext found in PostgreSQL"
echo "PASS: config drift is detected, secrets are redacted, and snapshots are encrypted at rest"
api GET "/api/devices/$device_id"; json 'assert d["config_drift"], d' < "$body"
api POST "/api/devices/$device_id/config-snapshots/$second_snapshot/acknowledge"
json 'assert d["acknowledged"]==1, d' < "$body"
api GET "/api/devices/$device_id"; json 'assert not d["config_drift"], d' < "$body"
echo "PASS: drift counts for the device until an administrator acknowledges it"

if lab_full; then
# Firmware inventory (read-only). The container has no /rom, so fake an image package
# list with one default the owner "removed", mark one package as installed by hand, and
# add a custom feed carrying credentials. Everything is put back afterwards.
api GET "/api/devices/$device_id/firmware-inventory"
json 'assert d["inventory"] is None, d' < "$body"
# Package database helpers. opkg (24.10) keeps /usr/lib/opkg/status; apk (25.12) keeps
# /lib/apk/db/installed plus the /etc/apk/world list of explicitly installed packages.
lab_pkgdb_fake() { # fakes an image package list (/rom) with one removed default, one hand-installed package and a credentialed custom feed
  if [[ "$pkg_mgr" == apk ]]; then
    docker exec "$router" sh -c 'cp /lib/apk/db/installed /tmp/apk-installed.lab && cp /etc/apk/world /tmp/apk-world.lab &&
      mkdir -p /etc/apk/repositories.d /rom/etc/apk /rom/lib/apk/db &&
      if [ -f /etc/apk/repositories.d/customfeeds.list ]; then cp /etc/apk/repositories.d/customfeeds.list /tmp/customfeeds.lab; else : > /tmp/customfeeds.lab.absent; fi &&
      cp /lib/apk/db/installed /rom/lib/apk/db/installed && cp /etc/apk/world /rom/etc/apk/world &&
      printf "\nP:wpad-basic-mbedtls\nV:2025.09.15-r1\n\n" >> /rom/lib/apk/db/installed &&
      printf "\nwpad-basic-mbedtls\n" >> /rom/etc/apk/world &&
      printf "\nP:luci-theme-lab\nV:1.0-r1\n\n" >> /lib/apk/db/installed && printf "\nluci-theme-lab\n" >> /etc/apk/world &&
      echo "https://lab:labtoken@feeds.example.invalid/lab/packages.adb?key=labsecret" >> /etc/apk/repositories.d/customfeeds.list'
    expected_feed="https://redacted@feeds.example.invalid/lab/packages.adb?redacted"
  else
    docker exec "$router" sh -c 'cp /usr/lib/opkg/status /tmp/opkg-status.lab && cp /etc/opkg/customfeeds.conf /tmp/customfeeds.lab &&
      mkdir -p /rom/etc /rom/usr/lib/opkg && cp /usr/lib/opkg/status /rom/usr/lib/opkg/status &&
      printf "\nPackage: wpad-basic-mbedtls\nVersion: 2024.09.15-r1\nStatus: install ok installed\n\n" >> /rom/usr/lib/opkg/status &&
      printf "\nPackage: luci-theme-lab\nVersion: 1.0-r1\nStatus: install user installed\nArchitecture: all\n\n" >> /usr/lib/opkg/status &&
      echo "src/gz lab https://lab:labtoken@feeds.example.invalid/lab?key=labsecret" >> /etc/opkg/customfeeds.conf'
    expected_feed="src/gz lab https://redacted@feeds.example.invalid/lab?redacted"
  fi
}
lab_pkgdb_add_user() { # name: records one more hand-installed package
  if [[ "$pkg_mgr" == apk ]]; then
    docker exec "$router" sh -c "printf '\nP:$1\nV:1.0-r1\n\n' >> /lib/apk/db/installed && printf '\n$1\n' >> /etc/apk/world"
  else
    docker exec "$router" sh -c "printf '\nPackage: $1\nVersion: 1.0-r1\nStatus: install user installed\nArchitecture: all\n\n' >> /usr/lib/opkg/status"
  fi
}
lab_pkgdb_restore() { # puts the package databases and feed list back
  if [[ "$pkg_mgr" == apk ]]; then
    docker exec "$router" sh -c 'mv /tmp/apk-installed.lab /lib/apk/db/installed && mv /tmp/apk-world.lab /etc/apk/world &&
      if [ -f /tmp/customfeeds.lab.absent ]; then rm -f /etc/apk/repositories.d/customfeeds.list /tmp/customfeeds.lab.absent; else mv /tmp/customfeeds.lab /etc/apk/repositories.d/customfeeds.list; fi'
  else
    docker exec "$router" sh -c 'mv /tmp/opkg-status.lab /usr/lib/opkg/status && mv /tmp/customfeeds.lab /etc/opkg/customfeeds.conf'
  fi
}
lab_pkgdb_fake
api POST "/api/devices/$device_id/firmware-inventory"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "firmware inventory returned HTTP $status"; }
inventory_id="$(json '
m=d["inventory"]["manifest"]
assert d["first"] and m["release"]==sys.argv[1] and m["package_manager"]==sys.argv[2] and m["arch"]=="x86_64", m
assert m["rom_known"] and m["user_installed"]==["luci-theme-lab"] and m["removed_defaults"]==["wpad-basic-mbedtls"], m
assert m["custom_feeds"]==[sys.argv[3]], m["custom_feeds"]
assert m["overlay_free_kb"]>0 and m["mem_available_kb"]>0 and not m["extroot"], m
print(d["inventory"]["id"])' "$device_release" "$pkg_mgr" "$expected_feed" < "$body")"
api POST "/api/devices/$device_id/firmware-inventory"
json 'assert not d["first"] and not d["changed"] and d["inventory"]["id"]==int(sys.argv[1]), d' "$inventory_id" < "$body"
leaks="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM firmware_inventories WHERE manifest::text LIKE '%labtoken%' OR manifest::text LIKE '%labsecret%'")"
[[ "$leaks" == 0 ]] || fail "feed credentials stored in the firmware inventory"
echo "PASS: firmware inventory lists hand-installed and removed packages, strips feed credentials, and stores only changes"

# Upgrade plan (read-only). The router's own web server stands in for the ASU build
# server and the download server, with the JSON shapes ASU serves. The board name is
# set for this test only, since the container reports none.
api GET /api/firmware/releases
[[ "$status" == 409 ]] || { cat "$body" >&2; fail "releases must be refused while the build server is off (HTTP $status)"; }
api PUT /api/firmware/settings '{"build_server_enabled":true,"build_server_url":"http://8.8.8.8"}'
[[ "$status" == 400 ]] || fail "a public plain-http build server must be refused (HTTP $status)"
docker exec -i "$router" sh -c 'mkdir -p /tmp/sysinfo "/www/json/v1/releases/$1/targets/x86/64" "/www/json/v1/releases/$1/packages" "/www/releases/$1/targets/x86/64" &&
  { [ -e /bin/ubus.real ] || { mv /bin/ubus /bin/ubus.real && cat > /bin/ubus <<"UB" && chmod 755 /bin/ubus
#!/bin/sh
# A container has no root filesystem of its own; report one, as a flashed device does.
if [ "$*" = "call system board" ]; then /bin/ubus.real "$@" | sed "s/\"release\": {/\"rootfs_type\": \"squashfs\", \"release\": {/"; else exec /bin/ubus.real "$@"; fi
UB
  }; } &&
  echo lab,router > /tmp/sysinfo/board_name && echo "Lab Router" > /tmp/sysinfo/model &&
  cat > /www/json/v1/overview.json && /etc/init.d/uhttpd start' sh "$upgrade_to" <<EOF
{"latest":["$upgrade_to"],"upstream_url":"http://$router_ip","branches":{
 "25.12":{"enabled":true,"path":"releases/{version}","versions":["$upgrade_to","25.12.0-rc1"],"targets":{"x86/64":"x86_64"},"package_changes":[]},
 "24.10":{"enabled":true,"path":"releases/{version}","versions":["24.10.4"],"targets":{"x86/64":"x86_64"},"package_changes":[]}}}
EOF
docker exec "$router" sh -c 'echo "{\"version_code\":\"r32400-lab\",\"arch_packages\":\"x86_64\",\"default_packages\":[\"busybox\",\"wpad-basic-mbedtls\"],\"linux_kernel\":{\"version\":\"6.12.74\"},\"profiles\":{\"generic\":{\"device_packages\":[],\"supported_devices\":[],\"titles\":[{\"vendor\":\"\",\"model\":\"Generic x86/64\"}]}}}" > /www/releases/'"$upgrade_to"'/targets/x86/64/profiles.json &&
  echo "{\"packages\":{\"kmod-e1000\":\"6.12\"}}" > /www/json/v1/releases/'"$upgrade_to"'/targets/x86/64/index.json &&
  echo "{\"tcpdump\":\"4.99\"}" > /www/json/v1/releases/'"$upgrade_to"'/packages/x86_64-index.json'
api PUT /api/firmware/settings "{\"build_server_enabled\":true,\"build_server_url\":\"http://$router_ip\"}"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "firmware settings returned HTTP $status"; }
api GET /api/firmware/releases
json 'assert [r["version"] for r in d["releases"]]==[sys.argv[1],"25.12.0-rc1","24.10.4"], d; assert d["releases"][1]["release_candidate"], d' "$upgrade_to" < "$body"
api POST "/api/devices/$device_id/firmware-inventory"
json 'assert d["changed"] and d["inventory"]["manifest"]["board_name"]=="lab,router", d' < "$body"
api GET "/api/devices/$device_id/firmware-plan?version=$upgrade_to"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "upgrade plan returned HTTP $status"; }
json '
p=d["plan"]
assert p["profile"]=="generic" and p["version_code"]=="r32400-lab" and p["package_manager"]=="apk" and not p["blockers"], p
assert p["packages"]==["-wpad-basic-mbedtls"] and p["unavailable"]==["luci-theme-lab"], p
assert any("opkg to apk" in w for w in p["warnings"])==(sys.argv[1]=="opkg"), p["warnings"]' "$pkg_mgr" < "$body"
api GET "/api/devices/$device_id/firmware-plan?version=..%2F..%2Fetc"
[[ "$status" == 400 ]] || fail "a malformed release must be refused (HTTP $status)"
echo "PASS: the upgrade plan lists releases from the build server, maps the image profile and flags packages the official feeds lack"

# Prepare a firmware upgrade (no flash). The router's web server also stands in for ASU's
# build API through a CGI script: the first poll says "started", the second returns a
# finished build whose image is random bytes. A container cannot flash, so the
# device-side checks stop at sysupgrade -T: with the real tool the random image must be
# rejected; with a stub that approves -T (and passes -b through to the real tool, which
# the backup needs), the job becomes ready and can be cancelled.
docker exec -i "$router" sh -c 'mkdir -p /www/api/v1 /www/store/abcdef0123456789 && cat > /www/api/v1/build && chmod 755 /www/api/v1/build &&
  head -c 300000 /dev/urandom > /www/store/abcdef0123456789/img-sysupgrade.bin && cp /www/store/abcdef0123456789/img-sysupgrade.bin /www/store/abcdef0123456789/img-efi.bin &&
  uci set uhttpd.main.cgi_prefix=/api && uci commit uhttpd && /etc/init.d/uhttpd restart' <<'EOS'
#!/bin/sh
img=/www/store/abcdef0123456789/img-sysupgrade.bin
if [ "$REQUEST_METHOD" = POST ]; then
  cat > /dev/null
  rm -f /tmp/build-polls
  printf 'Status: 202 Accepted\r\nContent-Type: application/json\r\n\r\n{"status":202,"detail":"queued","request_hash":"abcdef0123456789"}'
  exit 0
fi
n=$(cat /tmp/build-polls 2>/dev/null || echo 0); n=$((n+1)); echo $n > /tmp/build-polls
if [ "$n" -lt 2 ]; then
  printf 'Status: 202 Accepted\r\nContent-Type: application/json\r\n\r\n{"status":202,"detail":"started","request_hash":"abcdef0123456789"}'
else
  sum=$(sha256sum $img | cut -d' ' -f1)
  # The image's package list: what this device has, as ASU's manifest would say.
  pk=$( (opkg list-installed 2>/dev/null | cut -d' ' -f1; apk info 2>/dev/null) | sort -u | awk 'NF{printf "%s\"%s\":\"1\"", (n++?",":""), $1}')
  printf 'Content-Type: application/json\r\n\r\n{"status":200,"detail":"done","bin_dir":"abcdef0123456789","images":[{"name":"img-sysupgrade.bin","type":"combined","filesystem":"squashfs","sha256":"%s"},{"name":"img-efi.bin","type":"combined-efi","filesystem":"squashfs","sha256":"%s"}],"manifest":{%s}}' "$sum" "$sum" "$pk"
fi
EOS
image_sum="$(docker exec "$router" sh -c 'sha256sum /www/store/abcdef0123456789/img-sysupgrade.bin | cut -d" " -f1')"
wait_upgrade() { # [rounds]: waits until the newest upgrade job is neither preparing, flashing nor verifying; leaves the list in $body
  for _ in $(seq 1 "${1:-40}"); do
    api GET "/api/devices/$device_id/firmware-upgrades"
    [[ "$status" == 200 ]] || { cat "$body" >&2; fail "listing firmware upgrades returned HTTP $status"; }
    case "$(json 'print(d[0]["status"])' < "$body")" in preparing|flashing|verifying) ;; *) return 0 ;; esac
    sleep 3
  done
  cat "$body" >&2; fail "the firmware upgrade did not settle"
}
prepare_upgrade() { # starts an upgrade to $upgrade_to and waits until it is ready; sets $upgrade_id
  api POST "/api/devices/$device_id/firmware-upgrades" "$upgrade_body"
  [[ "$status" == 202 ]] || { cat "$body" >&2; fail "starting a firmware upgrade returned HTTP $status"; }
  upgrade_id="$(json 'print(d["id"])' < "$body")"
  wait_upgrade
  json 'assert d[0]["status"]=="ready", d[0]' < "$body"
}
pinned_backups() { compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM device_backups WHERE pinned"; }

api POST "/api/devices/$device_id/firmware-upgrades" "$upgrade_body"
[[ "$status" == 202 ]] || { cat "$body" >&2; fail "starting a firmware upgrade returned HTTP $status"; }
api POST "/api/devices/$device_id/firmware-upgrades" "$upgrade_body"
[[ "$status" == 409 ]] || fail "a second open upgrade on the same device must be refused (HTTP $status)"
api POST "/api/devices/$device_id/firmware-upgrades" '{"version":"../x"}'
[[ "$status" == 400 || "$status" == 409 ]] || fail "a malformed release must be refused (HTTP $status)"
wait_upgrade
json 'u=d[0]; assert u["status"]=="stopped" and "sysupgrade -T" in u["detail"], u; assert u["plan"]["packages"]==["-wpad-basic-mbedtls"], u["plan"]' < "$body"
[[ "$(pinned_backups)" == 0 ]] || fail "a stopped upgrade left a backup pinned"
docker exec "$router" test ! -e /tmp/.om-firmware || fail "a stopped upgrade left its image on the device"
echo "PASS: preparing builds and verifies the image, takes a backup, stages it, and the device's own check rejects a bad image, which unpins the backup and removes the file"

docker exec "$router" sh -c 'mkdir -p /tmp/lab-aside && mv /sbin/sysupgrade /tmp/lab-aside/sysupgrade.real &&
  printf "#!/bin/sh\ncase \" \$* \" in *\" -T \"*) exit 0;; esac\nexec /tmp/lab-aside/sysupgrade.real \"\$@\"\n" > /sbin/sysupgrade && chmod 755 /sbin/sysupgrade'
api POST "/api/devices/$device_id/firmware-upgrades" "$upgrade_body"
[[ "$status" == 202 ]] || { cat "$body" >&2; fail "starting a firmware upgrade returned HTTP $status"; }
upgrade_id="$(json 'print(d["id"])' < "$body")"
wait_upgrade
json '
u=d[0]
assert u["status"]=="ready" and u["image_sha256"]==sys.argv[1] and u["image_size"]==300000 and u["backup_id"], u
assert u["expires_at"] and u["image_name"]=="img-sysupgrade.bin", u' "$image_sum" < "$body"
[[ "$(pinned_backups)" == 1 ]] || fail "a ready upgrade must hold exactly one pinned backup"
[[ "$(docker exec "$router" sh -c 'sha256sum /tmp/.om-firmware/image.bin | cut -d" " -f1; ls -ld /tmp/.om-firmware | cut -c1-10')" == "$image_sum"$'\n'drwx------ ]] || fail "the staged image is missing, altered, or its directory is not mode 700"
api POST "/api/devices/$device_id/firmware-upgrades" "$upgrade_body"
[[ "$status" == 409 ]] || fail "a ready upgrade must block another one (HTTP $status)"
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/cancel"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "cancel returned HTTP $status"; }
json 'assert d["status"]=="stopped" and d["detail"]=="cancelled", d' < "$body"
[[ "$(pinned_backups)" == 0 ]] || fail "cancelling left a backup pinned"
docker exec "$router" test ! -e /tmp/.om-firmware || fail "cancelling left the image on the device"
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/cancel"
[[ "$status" == 409 ]] || fail "a finished upgrade cannot be cancelled again (HTTP $status)"
# Flash checks. A container cannot flash or restart, so these cover the claim and the
# re-checks, the one flash command, and the "device did not restart" outcome; the
# post-reboot checks need the VM test.
prepare_upgrade
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/flash" '{"confirm_name":"wrong","acknowledge_warnings":true}'
[[ "$status" == 400 ]] || fail "flashing needs the exact device name (HTTP $status)"
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/flash" '{"confirm_name":"lab-router"}'
[[ "$status" == 400 ]] || fail "flashing needs every warning acknowledged (HTTP $status)"
api GET "/api/devices/$device_id/firmware-upgrades"
json 'assert d[0]["status"]=="ready", d[0]' < "$body"
# Scenario A: a package changes after the image was prepared, so the re-check stops the flash.
lab_pkgdb_add_user luci-theme-lab2
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/flash" '{"confirm_name":"lab-router","acknowledge_warnings":true}'
[[ "$status" == 202 ]] || { cat "$body" >&2; fail "flash claim returned HTTP $status"; }
wait_upgrade
json 'u=d[0]; assert u["status"]=="stopped" and u["detail"].startswith("not flashed:") and "changed after the image was prepared" in u["detail"] and not u["flash_sent_at"], u' < "$body"
[[ "$(pinned_backups)" == 0 ]] || fail "an upgrade stopped before flashing left a backup pinned"
docker exec "$router" test ! -e /tmp/.om-firmware || fail "an upgrade stopped before flashing left its image on the device"
echo "PASS: the flash re-checks the device and stops with nothing flashed when its packages changed after preparation"

# Scenario B: everything checks out, the flash command is sent, and the device never
# restarts (the container's sysupgrade rejects a random image), so after three minutes the
# job needs attention, says so plainly, and keeps the backup pinned until acknowledged.
prepare_upgrade
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/flash" '{"confirm_name":"lab-router","acknowledge_warnings":true}'
[[ "$status" == 202 ]] || { cat "$body" >&2; fail "flash claim returned HTTP $status"; }
wait_upgrade 90
json '
u=d[0]
assert u["status"]=="needs_attention" and u["flash_sent_at"] and "did not restart" in u["detail"], u
assert [c["name"] for c in u["result"] if c["status"]=="failed"]==["Went down"], u["result"]' < "$body"
[[ "$(pinned_backups)" == 1 ]] || fail "an upgrade that needs attention must keep its backup pinned"
docker exec "$router" test ! -e /tmp/.om-firmware || fail "an image that was not written was left staged"
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/flash" '{"confirm_name":"lab-router","acknowledge_warnings":true}'
[[ "$status" == 409 ]] || fail "a finished upgrade cannot be flashed again (HTTP $status)"
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/acknowledge"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "acknowledge returned HTTP $status"; }
[[ "$(pinned_backups)" == 0 ]] || fail "acknowledging left the backup pinned"
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/acknowledge"
[[ "$status" == 409 ]] || fail "a second acknowledge must be refused (HTTP $status)"
audited="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM audit_events WHERE action LIKE 'device.firmware_upgrade%'")"
[[ "$audited" == 14 ]] || fail "firmware upgrade steps were not all audited ($audited)"
echo "PASS: a flash that never restarts the device ends as needs attention with the backup pinned, and acknowledging releases it"

docker exec "$router" sh -c 'mv /tmp/lab-aside/sysupgrade.real /sbin/sysupgrade &&
  uci delete uhttpd.main.cgi_prefix && uci commit uhttpd && mv /www/api /www/store /tmp/lab-aside/'
echo "PASS: a prepared upgrade pins one backup, stages a mode-700 image with the expected hash, blocks a second upgrade, and cancelling removes the image and unpins the backup"

# Put the router back as it was (moved aside, not deleted) and turn the build server off.
docker exec "$router" sh -c '/etc/init.d/uhttpd stop; mkdir -p /tmp/lab-aside && mv /rom /tmp/sysinfo /www/json /www/releases /tmp/lab-aside/'
lab_pkgdb_restore
api PUT /api/firmware/settings '{"build_server_enabled":false}'
api POST "/api/devices/$device_id/firmware-inventory"
# Without /rom, opkg still marks hand-installed packages itself (none here), while apk cannot
# tell image packages from added ones and keeps every world entry, so an upgrade never drops one.
json 'm=d["inventory"]["manifest"]; assert d["changed"] and not m["rom_known"] and m["custom_feeds"]==[] and m["board_name"]=="", m; assert (m["user_installed"]==[]) if m["package_manager"]=="opkg" else (len(m["user_installed"])>0), m["user_installed"]' < "$body"
api GET "/api/devices/$device_id/firmware-inventory"
json 'assert d["inventory"]["id"]!=int(sys.argv[1]), d' "$inventory_id" < "$body"
echo "PASS: firmware test changes are undone on the router"

# Scheduled snapshots: backdating the newest snapshot makes the device due on the
# next 15-second scheduler poll.
api PUT /api/monitoring/settings '{"enabled":false,"interval_seconds":300,"snapshots_enabled":true,"snapshot_interval_seconds":900}'
json 'assert d["snapshots_enabled"] and d["snapshot_interval_seconds"]==900 and not d["enabled"], d' < "$body"
docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-scheduled && uci commit system"
compose exec -T db psql -q -U openmanage -d openmanage -c "UPDATE config_snapshots SET last_verified_at=NOW()-INTERVAL '1 hour' WHERE device_id='$device_id'" >/dev/null
for attempt in $(seq 1 30); do
  api GET "/api/devices/$device_id/config-snapshots"
  json 'assert len(d)==3 and d[0]["drift"] and d[0]["acknowledged_at"] is None, d' < "$body" 2>/dev/null && break
  [[ "$attempt" == 30 ]] && { cat "$body" >&2; fail "scheduled snapshot did not record drift"; }
  sleep 2
done
api GET "/api/devices/$device_id"; json 'assert d["config_drift"], d' < "$body"
scheduled_audit="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM audit_events WHERE action='device.config_snapshot' AND user_id IS NULL AND details->>'scheduled'='true' AND details->>'changed'='true'")"
[[ "$scheduled_audit" == 1 ]] || fail "scheduled drift was not audited as a system action"
echo "PASS: scheduled snapshots notice drift without a manual capture"
else
  # The scheduled-snapshot step (full suite) leaves this hostname on the router and the
  # controlled-change step below previews against it, so set it here without a snapshot.
  docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-scheduled && uci commit system"
fi

# Wi-Fi client tracking. The OpenWrt rootfs container has no radio, so a ubus shim
# answers only the hostapd calls with a fixture file; every other call reaches the real
# ubus. This exercises the SSH operation, the parser and the PostgreSQL paths, but not
# real hostapd output.
fake_mac="aa:bb:cc:11:22:33"
docker exec "$router" sh -c 'ubus_bin="$(command -v ubus)" && mv "$ubus_bin" "$ubus_bin.real" && cat > "$ubus_bin" <<SHIM
#!/bin/sh
if [ "\$1" = list ] && [ "\$2" = "hostapd.*" ]; then echo hostapd.phy0-ap0; exit 0; fi
if [ "\$1" = call ] && [ "\$2" = hostapd.phy0-ap0 ] && [ "\$3" = get_clients ]; then cat /tmp/fake-clients.json; exit 0; fi
if [ "\$1" = call ] && [ "\$2" = usteer ] && [ "\$3" = get_clients ]; then cat /tmp/fake-usteer.json; exit 0; fi
exec "$ubus_bin.real" "\$@"
SHIM
chmod +x "$ubus_bin"'
# The same trick for the neighbour table (`ip -4 neigh show`), which the AP reads to learn
# a client's IP for reverse DNS. If the image has no ip binary the shim stands alone.
docker exec "$router" sh -c '
ip_bin="$(command -v ip || true)"
if [ -n "$ip_bin" ]; then ip_target="$(readlink -f "$ip_bin")"; mv "$ip_bin" "$ip_bin.real"; else ip_bin=/usr/sbin/ip; ip_target=; fi
cat > "$ip_bin" <<SHIM
#!/bin/sh
if [ "\$1 \$2 \$3" = "-4 neigh show" ]; then cat /tmp/fake-neigh; exit 0; fi
case "$ip_target" in
  "") exit 1;;
  *busybox*) exec "$ip_target" ip "\$@";;
  *) exec "$ip_target" "\$@";;
esac
SHIM
chmod +x "$ip_bin"; echo "$ip_bin" > /tmp/ip-shim-path'
docker exec -i "$router" sh -c "cat > /tmp/fake-neigh" <<< "192.168.1.50 dev eth0 lladdr $fake_mac REACHABLE
192.168.1.99 dev eth0  FAILED"
# Reverse DNS for 192.168.1.50 comes from the app container's hosts entry (see the override).
set_fake_clients() { docker exec -i "$router" sh -c "cat > /tmp/fake-clients.json" <<< "$1"; }
# usteer answers with one local node (this AP) and one node learned from another AP.
docker exec -i "$router" sh -c "cat > /tmp/fake-usteer.json" <<< "{\"$fake_mac\":{\"hostapd.phy0-ap0\":{\"connected\":true,\"signal\":-58},\"192.168.1.3#hostapd.phy0-ap0\":{\"connected\":false,\"signal\":-70}}}"
set_fake_clients "{\"freq\":5180,\"clients\":{\"$fake_mac\":{\"auth\":true,\"assoc\":true,\"authorized\":true,\"signal\":-58}}}"
# dnsmasq lease line: expiry mac ip hostname client-id. The second line has no hostname.
# The router is not marked as the DHCP host yet, so this file must be ignored for now.
docker exec -i "$router" sh -c "cat > /tmp/dhcp.leases" <<< "4102444800 $fake_mac 192.168.1.50 lab-iphone 01:$fake_mac
4102444800 de:ad:be:ef:00:09 192.168.1.51 * 01:de:ad:be:ef:00:09"
api PUT /api/monitoring/settings '{"enabled":false,"interval_seconds":3600,"client_tracking_enabled":true,"client_poll_interval_seconds":30}'
[[ "$status" == 400 ]] || fail "a 30 s client poll interval was accepted (HTTP $status)"
api PUT /api/monitoring/settings '{"enabled":false,"interval_seconds":3600,"client_tracking_enabled":true,"client_poll_interval_seconds":60}'
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "enabling client tracking returned HTTP $status"; }
for attempt in $(seq 1 40); do
  api GET /api/wifi-clients
  [[ "$(json 'print(len(d)==1 and d[0]["name"]=="lab-ipad")' < "$body")" == True ]] && break
  [[ "$attempt" == 40 ]] && { cat "$body" >&2; fail "client tracking did not record the fixture client with its reverse DNS name"; }
  sleep 1
done
json 'c=d[0]; assert c["connected"] and c["signal_dbm"]==-58 and c["interface"]=="phy0-ap0" and c["device_id"]==sys.argv[1], c; assert c["mac_hint"]=="aa:bb:cc:••:••:••" and c["label"]=="" and c["name"]=="lab-ipad" and not c["hidden"], c' "$device_id" < "$body"
! grep -q "11:22:33" "$body" || fail "client list leaked the full MAC address"
client_id="$(json 'print(d[0]["id"])' < "$body")"
mac_leaks="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM wifi_clients WHERE position(convert_to('$fake_mac','UTF8') in mac_ciphertext)>0 OR mac_hint LIKE '%11:22:33%'")"
[[ "$mac_leaks" == 0 ]] || fail "client MAC found in plaintext in PostgreSQL"
echo "PASS: a client associated to the AP is tracked and named by reverse DNS, with its MAC masked and encrypted at rest"
# Multi-AP placement: with a single AP there is no second opinion, so the estimate is the
# connected AP, and usteer is reported as present on it. The signals carry no MAC.
json 'c=d[0]; assert c["estimated_device_id"]==sys.argv[1] and c["placement_confidence"]=="associated-only", c; assert len(c["signals"])==1 and c["signals"][0]["connected"] and c["signals"][0]["smoothed_dbm"]==-58, c' "$device_id" < "$body"
api GET /api/wifi-clients/status
json 'assert [s for s in d if s["device_id"]==sys.argv[1] and s["usteer"] and s["usteer_clients"]==1], d' "$device_id" < "$body"
echo "PASS: usteer data is read from the AP and a client's signals and placement are reported without its MAC"
# Device roles: an AP by default; the lease file counts only once the device is the DHCP host.
api GET "/api/devices/$device_id"
json 'assert d["role"]=="access_point" and d["dhcp_host"] is False, d' < "$body"
api PATCH "/api/devices/$device_id" '{"role":"switch"}'
[[ "$status" == 400 ]] || fail "an invalid device role was accepted (HTTP $status)"
api PATCH "/api/devices/$device_id" '{"role":"router","dhcp_host":true}'
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "setting the device role returned HTTP $status"; }
json 'assert d["role"]=="router" and d["dhcp_host"] is True, d' < "$body"
for attempt in $(seq 1 100); do
  api GET /api/wifi-clients
  [[ "$(json 'print(d[0]["name"])' < "$body")" == lab-iphone ]] && break
  [[ "$attempt" == 100 ]] && { cat "$body" >&2; fail "the DHCP host's lease name did not replace the reverse DNS name"; }
  sleep 1
done
echo "PASS: the DHCP host's lease names a client, and its lease file was ignored until it was marked as the DHCP host"
# A static host configured on the router beats the name the client last sent.
docker exec "$router" sh -c "uci add dhcp host >/dev/null && uci set dhcp.@host[-1].name=lab-static && uci set dhcp.@host[-1].mac=$fake_mac && uci commit dhcp"
for attempt in $(seq 1 100); do
  api GET /api/wifi-clients
  [[ "$(json 'print(d[0]["name"])' < "$body")" == lab-static ]] && break
  [[ "$attempt" == 100 ]] && { cat "$body" >&2; fail "the router's static host name did not replace the lease name"; }
  sleep 1
done
docker exec "$router" sh -c "uci delete dhcp.@host[-1] && uci commit dhcp"
echo "PASS: a static host configured on the DHCP host names a client ahead of the name in its lease file"
# Read-only IPAM: the router's subnet comes from its saved snapshot and the fixture lease from the live poll.
api GET /api/ipam
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "address list returned HTTP $status"; }
json 'assert d["subnets"], d; r={a["ip"]:a for a in d["addresses"]}["192.168.1.50"]; assert "lease" in r["sources"] and r["mac_hint"]=="aa:bb:cc:••:••:••" and isinstance(d["conflicts"],list), r' < "$body"
# Administrators get the full MACs only in the "macs" field (docs/api.md); everywhere else they stay masked.
json 'import json as j; t=j.dumps([{k:v for k,v in a.items() if k!="macs"} for a in d["addresses"]]); assert "11:22:33" not in t, t' < "$body" || fail "address list leaked the full MAC address outside macs"
ipam_subnet="$(json 'print(d["subnets"][0]["cidr"])' < "$body")"
api GET "/api/ipam/free?subnet=$ipam_subnet"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "free address hint returned HTTP $status"; }
json 'assert d["ip"] is None or d["ip"].count(".")==3, d' < "$body"
echo "PASS: the address list shows the router's subnet and the live lease with the MAC masked, and the free-address hint answers"
if lab_full; then
api PATCH "/api/wifi-clients/$client_id" '{"label":"lab phone"}'
[[ "$status" == 204 ]] || fail "labelling a client returned HTTP $status"
# The client leaves: the next poll (one interval later) records a disconnect.
set_fake_clients '{"freq":5180,"clients":{}}'
# The router also renames the device in its leases. The client is no longer on the AP, so
# the new name can only arrive through the lease path, not through the hostapd list.
docker exec -i "$router" sh -c "cat > /tmp/dhcp.leases" <<< "4102444800 $fake_mac 192.168.1.50 lab-iphone-renamed 01:$fake_mac"
for attempt in $(seq 1 100); do
  api GET /api/wifi-clients
  [[ "$(json 'print(d[0]["connected"])' < "$body")" == False ]] && break
  [[ "$attempt" == 100 ]] && { cat "$body" >&2; fail "client tracking did not notice the client leaving"; }
  sleep 1
done
json 'assert d[0]["label"]=="lab phone", d' < "$body"
for attempt in $(seq 1 100); do
  api GET /api/wifi-clients
  [[ "$(json 'print(d[0]["name"])' < "$body")" == lab-iphone-renamed ]] && break
  [[ "$attempt" == 100 ]] && { cat "$body" >&2; fail "a changed DHCP lease name did not reach a tracked client"; }
  sleep 1
done
api GET "/api/wifi-client-events?client=$client_id"
json 'assert [e["kind"] for e in d]==["disconnect","connect"] and d[1]["signal_dbm"]==-58 and d[0]["from_device_id"]==sys.argv[1], d' "$device_id" < "$body"
! grep -q "11:22:33" "$body" || fail "client history leaked the full MAC address"
echo "PASS: a client leaving the AP shows as disconnected (red) and the history records connect and disconnect"
api DELETE /api/wifi-clients
[[ "$status" == 204 ]] || fail "clearing client data returned HTTP $status"
api GET /api/wifi-clients
json 'assert d==[], d' < "$body"
api GET /api/wifi-client-events
json 'assert d==[], d' < "$body"
echo "PASS: clearing client data removes clients and history"
fi
api PUT /api/monitoring/settings '{"enabled":false,"interval_seconds":3600,"client_tracking_enabled":false}'
[[ "$status" == 200 ]] || fail "disabling client tracking returned HTTP $status"
# Remove the shim so later sections (the forced-rollback wrapper) see the real ubus.
docker exec "$router" sh -c 'ubus_bin="$(command -v ubus)" && mv "$ubus_bin.real" "$ubus_bin" && rm -f /tmp/fake-clients.json'
docker exec "$router" sh -c 'p="$(cat /tmp/ip-shim-path)"; if [ -e "$p.real" ]; then mv "$p.real" "$p"; else rm -f "$p"; fi; rm -f /tmp/ip-shim-path /tmp/fake-neigh /tmp/dhcp.leases'

# Controlled configuration change: preview, apply with rpcd rollback armed, verify
# over a fresh connection, confirm.
router_hostname() { docker exec "$router" uci get system.@system[0].hostname; }
router_ssid() { docker exec "$router" uci get wireless.@wifi-iface[0].ssid; }
batch_wifi_key="$(python3 -c 'import secrets; print(secrets.token_urlsafe(24))')"
docker exec -i "$router" sh -c 'cat > /etc/config/wireless' <<'WIFI'
config wifi-device 'radio0'
	option type 'mac80211'
	option band '2g'
	option channel '1'

config wifi-iface
	option device 'radio0'
	option mode 'ap'
	option network 'lan'
	option ssid 'Home'
	option encryption 'psk2'
	option key '$batch_wifi_key'
WIFI
docker exec "$router" uci commit wireless
batch_versions() { json 'print(json.dumps({name:pkg["version"] for name,pkg in d["packages"].items()}))' < "$body"; }
make_batch_body() { # complete version map, optional hostname, target SSID
  python3 - "$1" "$2" "$3" <<'PY'
import json, sys
changes = [{"setting": "wireless.@wifi-iface[0].ssid", "value": sys.argv[3], "unlock_existing": True}]
if sys.argv[2]:
    changes.insert(0, {"setting": "system.hostname", "value": sys.argv[2]})
print(json.dumps({"base_versions": json.loads(sys.argv[1]), "changes": changes, "acknowledge_disruption": True}))
PY
}
# Single-change routes retired in L6; hostname edits flow through the settings batch engine.
api GET /api/config-settings
[[ "$status" == 404 || "$status" == 405 ]] || fail "retired /api/config-settings returned HTTP $status"
api GET "/api/devices/$device_id/settings"
[[ "$status" == 200 ]] || fail "settings GET returned HTTP $status"
versions="$(batch_versions)"
host_batch_body() {
  python3 - "$1" "$2" <<'PY'
import json, sys
print(json.dumps({"base_versions": json.loads(sys.argv[1]), "changes": [{"setting": "system.hostname", "value": sys.argv[2]}]}))
PY
}
api POST "/api/devices/$device_id/config-change-batches" "$(host_batch_body "$versions" "bad name")"
[[ "$status" == 400 ]] || fail "invalid hostname batch preview returned HTTP $status"
api POST "/api/devices/$device_id/config-change-batches" "$(host_batch_body "$versions" "lab-applied")"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "hostname batch preview returned HTTP $status"; }
change_id="$(json 'assert d["status"]=="previewed" and d["changes"][0]["new_value"]=="lab-applied", d; print(d["id"])' < "$body")"
[[ "$(router_hostname)" == lab-scheduled ]] || fail "preview changed the device"
api POST "/api/devices/$device_id/config-change-batches/$change_id/apply" '{}'
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "hostname batch apply returned HTTP $status"; }
json 'assert d["status"]=="applied" and "confirmed" in d["detail"], d' < "$body"
sleep 1
[[ "$(router_hostname)" == lab-applied ]] || fail "applied hostname is not on the device"
api POST "/api/devices/$device_id/config-change-batches/$change_id/apply" '{}'
[[ "$status" == 409 ]] || fail "a used preview was applied twice (HTTP $status)"
api GET "/api/devices/$device_id/config-snapshots"
json 'assert not d[0]["drift"], d[0]' < "$body"
echo "PASS: a hostname batch change is previewed, applied, verified and confirmed, and is not reported as drift"

# The confirm must arrive: after the rollback window the change is still there.
sleep 62
[[ "$(router_hostname)" == lab-applied ]] || fail "confirmed change was rolled back by the rpcd timer"
echo "PASS: a confirmed change survives the rollback window"

api GET "/api/devices/$device_id/refresh" >/dev/null 2>&1 || api POST "/api/devices/$device_id/refresh" >/dev/null 2>&1 || true
api GET "/api/devices/$device_id/settings"
versions="$(batch_versions)"
api POST "/api/devices/$device_id/config-change-batches" "$(host_batch_body "$versions" "lab-stale")"
stale_id="$(json 'print(d["id"])' < "$body")"
docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-outside && uci commit system"
api POST "/api/devices/$device_id/config-change-batches/$stale_id/apply" '{}'
json 'assert d["status"]=="failed" and "changed" in d["detail"], d' < "$body"
[[ "$(router_hostname)" == lab-outside ]] || fail "a stale change touched the device"
echo "PASS: a change whose preview is stale is refused without touching the device"

# A pending apply from someone else (for example LuCI) blocks ours; nothing is applied.
api POST "/api/devices/$device_id/refresh" >/dev/null 2>&1 || true
api GET "/api/devices/$device_id/settings"
versions="$(batch_versions)"
api POST "/api/devices/$device_id/config-change-batches" "$(host_batch_body "$versions" "lab-blocked")"
blocked_id="$(json 'print(d["id"])' < "$body")"
docker exec "$router" sh -c '
  sid=$(ubus call session create "{\"timeout\":300}" | jsonfilter -e @.ubus_rpc_session)
  ubus call session grant "{\"ubus_rpc_session\":\"$sid\",\"scope\":\"uci\",\"objects\":[[\"system\",\"read\"],[\"system\",\"write\"]]}"
  ubus call uci set "{\"ubus_rpc_session\":\"$sid\",\"config\":\"system\",\"section\":\"@system[0]\",\"values\":{\"description\":\"lab-pending\"}}"
  ubus call uci apply "{\"ubus_rpc_session\":\"$sid\",\"rollback\":true,\"timeout\":15}"' >/dev/null
api POST "/api/devices/$device_id/config-change-batches/$blocked_id/apply" '{}'
json 'assert d["status"]=="failed" and "refused to apply" in d["detail"], d' < "$body"
[[ "$(router_hostname)" == lab-outside ]] || fail "a blocked change touched the device"
sleep 17
echo "PASS: a change is refused while another apply is pending on the device"

# Forced rollback: a lab-only ubus/uci wrapper reports a wrong value once a change has been
# applied, so verification fails and OpenManage must roll the device back.
docker exec "$router" sh -c 'mv /bin/ubus /bin/ubus.real && cat > /bin/ubus <<"W"
#!/bin/sh
[ "$1 $2 $3" = "call uci apply" ] && touch /tmp/om-lab-applied
exec /bin/ubus.real "$@"
W
chmod +x /bin/ubus'
api POST "/api/devices/$device_id/refresh" >/dev/null 2>&1 || true
api GET "/api/devices/$device_id/settings"
versions="$(batch_versions)"
api POST "/api/devices/$device_id/config-change-batches" "$(host_batch_body "$versions" "lab-rollback")"
rollback_id="$(json 'print(d["id"])' < "$body")"
uci_bin="$(docker exec "$router" which uci)"
docker exec "$router" sh -c "cp '$uci_bin' '$uci_bin.real' && cat > '$uci_bin' <<'UCI'
#!/bin/sh
out=\$(\"$uci_bin.real\" \"\$@\")
if [ \"\$1\" = export ] && [ -f /tmp/om-lab-applied ]; then
  printf '%s\n' \"\$out\" | sed \"s/'lab-rollback'/'tampered'/g\"
  exit 0
fi
printf '%s\n' \"\$out\"
UCI
chmod +x '$uci_bin'"
api POST "/api/devices/$device_id/config-change-batches/$rollback_id/apply" '{}'
docker exec "$router" sh -c "mv /bin/ubus.real /bin/ubus && mv '$uci_bin.real' '$uci_bin' && rm -f /tmp/om-lab-applied"
json 'assert d["status"]=="rolled_back" and "previous configuration was restored" in d["detail"], d' < "$body"
sleep 1
[[ "$(router_hostname)" == lab-outside ]] || fail "a failed verification did not roll the device back"
echo "PASS: a change that fails verification is rolled back"

# DHCP reservations (IPAM phase I3): add, edit and remove a host section through the same
# controlled workflow, a change that would move the fixture lease client is refused without
# the client-impact opt-in, and a forced read-back failure rolls back. The router's observation
# cache still holds the fixture lease and neighbour entry from the client poll above.
reservation_mac="aa:bb:cc:44:55:66"
reserve_preview() { api POST "/api/devices/$device_id/dhcp-reservations/preview" "$1"; }
reserve_apply() { api POST "/api/dhcp-reservation-changes/$1/apply"; }
router_host_value() { docker exec "$router" uci -q get "dhcp.$1.$2"; }
dnsmasq_running() { docker exec "$router" sh -c 'ubus call service list "{\"name\":\"dnsmasq\"}" 2>/dev/null | grep -q "\"running\": true"'; }
# Recorded before any reservation change: on some images (the 25.12 rootfs in Docker) procd cannot
# set up dnsmasq's jail, so dnsmasq is already crash-looping and its config is never refreshed.
dnsmasq_was_running=0; dnsmasq_running && dnsmasq_was_running=1
dnsmasq_has_host() { # pattern -> succeeds when the running dnsmasq's generated config carries it
  docker exec "$router" sh -c 'ls /var/etc/dnsmasq.conf* >/dev/null 2>&1' || return 0
  if [[ "$dnsmasq_was_running" == 0 ]]; then
    echo "SKIP: dnsmasq was not running before the reservation tests (procd jail unavailable in this container); the reservation was verified in UCI only" >&2
    return 0
  fi
  dnsmasq_running || { echo "dnsmasq stopped running after the reservation change" >&2; return 1; }
  # procd runs the dnsmasq reload trigger asynchronously after the apply, so allow it up to 20 s.
  local i
  for i in $(seq 1 20); do
    docker exec "$router" sh -c "grep -h '^dhcp-host=' /var/etc/dnsmasq.conf* 2>/dev/null | grep -q -- '$1'" && return 0
    sleep 1
  done
  echo "dnsmasq dhcp-host lines: $(docker exec "$router" sh -c "grep -h '^dhcp-host=' /var/etc/dnsmasq.conf* 2>/dev/null | wc -l")" >&2
  docker exec "$router" sh -c 'ls -l --full-time /var/etc/dnsmasq.conf* 2>&1; logread 2>/dev/null | grep -i -e dnsmasq -e procd | tail -10' >&2 || true
  return 1
}
# Moving the live fixture client (192.168.1.50) to a new reserved address needs the opt-in.
reserve_preview "{\"op\":\"add\",\"ip\":\"192.168.1.62\",\"from_ip\":\"192.168.1.50\",\"name\":\"lab-moved\"}"
[[ "$status" == 409 ]] || { cat "$body" >&2; fail "a reservation that moves a live client was previewed without the opt-in (HTTP $status)"; }
json 'assert d["code"]=="client_impact_ack_required" and d["client_impact"] and "192.168.1.50" in d["client_impact"][0], d' < "$body"
! grep -qi "11:22:33" "$body" || fail "client impact response leaked the full MAC address"
[[ "$(docker exec "$router" sh -c 'uci -q show dhcp | grep -c "^dhcp.om_"')" == 0 ]] || fail "a refused preview touched the router"
# Add.
reserve_preview "{\"op\":\"add\",\"ip\":\"192.168.1.60\",\"macs\":[\"$reservation_mac\"],\"name\":\"lab-reserved\"}"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "reservation preview returned HTTP $status"; }
reservation_id="$(json 'assert d["status"]=="previewed" and d["op"]=="add" and d["new"]["mac_hints"]==["aa:bb:cc:••:••:••"] and not d["client_impact"], d; print(d["id"])' < "$body")"
reservation_section="$(json 'print(d["section"])' < "$body")"
[[ "$reservation_section" =~ ^om_[0-9a-f]{10}$ ]] || fail "unexpected reservation section name"
! grep -q "44:55:66" "$body" || fail "reservation preview leaked the full MAC address"
[[ "$(docker exec "$router" sh -c 'uci -q show dhcp | grep -c "^dhcp.om_"')" == 0 ]] || fail "a reservation preview changed the router"
reserve_apply "$reservation_id"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "reservation apply returned HTTP $status"; }
json 'assert d["status"]=="applied" and "new connection" in d["detail"], d' < "$body"
[[ "$(docker exec "$router" uci -q get "dhcp.$reservation_section")" == host ]] || fail "the reservation is not a named host section"
[[ "$(router_host_value "$reservation_section" ip)" == 192.168.1.60 && "$(router_host_value "$reservation_section" name)" == lab-reserved ]] || fail "reservation values differ from the preview"
[[ "$(router_host_value "$reservation_section" mac)" == "$reservation_mac" ]] || fail "reservation MAC differs from the preview"
dnsmasq_has_host "192.168.1.60" || fail "dnsmasq did not pick up the new reservation"
reserve_apply "$reservation_id"
[[ "$status" == 409 ]] || fail "a reservation preview was applied twice (HTTP $status)"
# Duplicates are refused (one MAC, one reservation; one address, one reservation).
reserve_preview "{\"op\":\"add\",\"ip\":\"192.168.1.60\",\"macs\":[\"aa:bb:cc:44:55:77\"]}"
[[ "$status" == 409 ]] || fail "a duplicate address was previewed (HTTP $status)"
reserve_preview "{\"op\":\"add\",\"ip\":\"192.168.1.63\",\"macs\":[\"$reservation_mac\"]}"
[[ "$status" == 409 ]] || fail "a duplicate MAC was previewed (HTTP $status)"
echo "PASS: a DHCP reservation is added as a named host section, read back, picked up, and duplicates are refused"
# Edit.
reserve_preview "{\"op\":\"edit\",\"section\":\"$reservation_section\",\"ip\":\"192.168.1.61\",\"name\":\"lab-reserved-2\"}"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "reservation edit preview returned HTTP $status"; }
reservation_id="$(json 'assert d["op"]=="edit" and d["old"]["ip"]=="192.168.1.60" and d["new"]["ip"]=="192.168.1.61", d; print(d["id"])' < "$body")"
reserve_apply "$reservation_id"
json 'assert d["status"]=="applied", d' < "$body"
[[ "$(router_host_value "$reservation_section" ip)" == 192.168.1.61 && "$(router_host_value "$reservation_section" name)" == lab-reserved-2 && "$(router_host_value "$reservation_section" mac)" == "$reservation_mac" ]] || fail "reservation edit values differ from the preview"
dnsmasq_has_host "192.168.1.61" || fail "dnsmasq did not pick up the edited reservation"
echo "PASS: a DHCP reservation is edited in place by its section id"
# A preview that went stale (changed through LuCI after the preview) is refused with nothing staged.
reserve_preview "{\"op\":\"remove\",\"section\":\"$reservation_section\"}"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "reservation remove preview returned HTTP $status"; }
stale_reservation_id="$(json 'print(d["id"])' < "$body")"
docker exec "$router" sh -c "uci set dhcp.$reservation_section.ip=192.168.1.64 && uci commit dhcp"
reserve_apply "$stale_reservation_id"
json 'assert d["status"]=="failed" and "changed since the preview" in d["detail"], d' < "$body"
[[ "$(router_host_value "$reservation_section" ip)" == 192.168.1.64 ]] || fail "a stale reservation apply changed the router"
docker exec "$router" sh -c "uci set dhcp.$reservation_section.ip=192.168.1.61 && uci commit dhcp"
# Forced read-back failure: the lab-only ubus wrapper hides every uci get once an apply
# happened, so the new reservation cannot be verified and must be rolled back.
reserve_preview "{\"op\":\"add\",\"ip\":\"192.168.1.65\",\"macs\":[\"aa:bb:cc:44:55:88\"],\"name\":\"lab-rolled-back\"}"
rollback_reservation_id="$(json 'print(d["id"])' < "$body")"
rollback_reservation_section="$(json 'print(d["section"])' < "$body")"
docker exec "$router" sh -c 'mv /bin/ubus /bin/ubus.real && cat > /bin/ubus <<"W"
#!/bin/sh
[ "$1 $2 $3" = "call uci apply" ] && touch /tmp/om-lab-applied
if [ "$1 $2 $3" = "call uci get" ] && [ -f /tmp/om-lab-applied ]; then echo "{\"value\":\"tampered\"}"; exit 0; fi
exec /bin/ubus.real "$@"
W
chmod +x /bin/ubus'
reserve_apply "$rollback_reservation_id"
docker exec "$router" sh -c 'mv /bin/ubus.real /bin/ubus && rm -f /tmp/om-lab-applied'
json 'assert d["status"]=="rolled_back" and "previous configuration was restored" in d["detail"], d' < "$body"
sleep 1
! docker exec "$router" uci -q get "dhcp.$rollback_reservation_section" >/dev/null || fail "a reservation that failed verification was not rolled back"
echo "PASS: a stale reservation preview is refused and a reservation that fails read-back is rolled back, leaving no section"
# Remove.
reserve_preview "{\"op\":\"remove\",\"target_ip\":\"192.168.1.61\"}"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "reservation remove preview returned HTTP $status"; }
reservation_id="$(json 'assert d["op"]=="remove" and d["section"]==sys.argv[1], d; print(d["id"])' "$reservation_section" < "$body")"
reserve_apply "$reservation_id"
json 'assert d["status"]=="applied", d' < "$body"
! docker exec "$router" uci -q get "dhcp.$reservation_section" >/dev/null || fail "the removed reservation is still on the router"
[[ "$(docker exec "$router" sh -c 'uci -q show dhcp | grep -c "^dhcp.om_"')" == 0 ]] || fail "reservation sections were left behind"
api GET "/api/devices/$device_id/dhcp-reservation-changes"
json 'assert [c["status"] for c in d].count("applied")==3 and any(c["status"]=="rolled_back" for c in d), d' < "$body"
! grep -qi "44:55:66" "$body" || fail "reservation history leaked the full MAC address"
reservation_leaks="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT (SELECT count(*) FROM config_changes WHERE reservation_change::text ILIKE '%44:55:66%' OR reservation_change::text LIKE '%lab-reserved%') + (SELECT count(*) FROM audit_events WHERE action LIKE 'device.dhcp_reservation.%' AND (details::text ILIKE '%44:55:66%' OR details::text LIKE '%lab-reserved%'))")"
[[ "$reservation_leaks" == 0 ]] || fail "a reservation MAC or name reached the database or audit log in plain text"
echo "PASS: a DHCP reservation is removed, and no full MAC or name is stored in plain text"

# Batch settings: one preview snapshots every package token, explicitly unlocks
# the existing SSID, and applies hostname + wireless SSID in one rpcd apply.
api GET "/api/devices/$device_id/settings"
versions="$(batch_versions)"
api POST "/api/devices/$device_id/config-change-batches" "$(make_batch_body "$versions" lab-batch 'Lab Guest')"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "settings batch preview returned HTTP $status"; }
batch_id="$(json 'assert d["status"]=="previewed" and d["disruption_acknowledged"], d; c={x["setting"]:x for x in d["changes"]}; assert c["wireless.@wifi-iface[0].ssid"]["old_value"]=="Home" and c["wireless.@wifi-iface[0].ssid"]["unlock_existing"], c; print(d["id"])' < "$body")"
! grep -q "$batch_wifi_key" "$body" || fail "settings batch preview exposed the Wi-Fi passphrase"
[[ "$(router_ssid)" == Home && "$(router_hostname)" == lab-outside ]] || fail "settings batch preview changed the device"
api POST "/api/devices/$device_id/config-change-batches/$batch_id/apply"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "settings batch apply returned HTTP $status"; }
json 'assert d["status"]=="applied" and "fresh connection" in d["detail"], d' < "$body"
[[ "$(router_ssid)" == "Lab Guest" && "$(router_hostname)" == lab-batch ]] || fail "settings batch values were not applied together"
api POST "/api/devices/$device_id/config-change-batches/$batch_id/apply"
[[ "$status" == 409 ]] || fail "a settings batch preview was applied twice (HTTP $status)"
batch_secrets="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM config_changes WHERE batch_changes::text LIKE '%$batch_wifi_key%'")"
[[ "$batch_secrets" == 0 ]] || fail "settings batch persisted a Wi-Fi passphrase"
echo "PASS: a multi-setting UCI batch unlocks an existing SSID explicitly, applies once, verifies, and does not persist its passphrase"

# Editing after page load makes preview fail; editing after preview makes apply fail.
api GET "/api/devices/$device_id/settings"
versions="$(batch_versions)"
docker exec "$router" sh -c "uci set wireless.@wifi-iface[0].ssid=lab-luci-page && uci commit wireless"
api POST "/api/devices/$device_id/config-change-batches" "$(make_batch_body "$versions" '' 'Lab stale page')"
[[ "$status" == 409 ]] || fail "a batch preview from a stale settings page returned HTTP $status"
[[ "$(router_ssid)" == lab-luci-page ]] || fail "stale-page preview changed the router"
api GET "/api/devices/$device_id/settings"
versions="$(batch_versions)"
api POST "/api/devices/$device_id/config-change-batches" "$(make_batch_body "$versions" lab-not-applied 'Lab stale apply')"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "fresh settings batch preview returned HTTP $status"; }
stale_batch_id="$(json 'print(d["id"])' < "$body")"
docker exec "$router" sh -c "uci set wireless.@wifi-iface[0].ssid=lab-luci-apply && uci commit wireless"
api POST "/api/devices/$device_id/config-change-batches/$stale_batch_id/apply"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "stale batch apply returned HTTP $status"; }
json 'assert d["status"]=="failed" and "changed after preview" in d["detail"], d' < "$body"
[[ "$(router_ssid)" == lab-luci-apply && "$(router_hostname)" == lab-batch ]] || fail "stale batch apply changed the router"
echo "PASS: settings batches reject stale page tokens and refuse to apply if UCI changes after preview"

# List settings: NTP servers travel to rpcd as an array, read back as the same list.
make_ntp_body() { # complete version map, newline-separated servers
  python3 - "$1" "$2" <<'PY'
import json, sys
print(json.dumps({"base_versions": json.loads(sys.argv[1]), "changes": [{"setting": "system.ntp.server", "value": sys.argv[2]}], "acknowledge_disruption": False}))
PY
}
docker exec "$router" sh -c "uci -q get system.ntp >/dev/null || { uci set system.ntp=timeserver && uci commit system; }"
api POST "/api/devices/$device_id/refresh"  # settings pages read the store, so re-read the device first
api GET "/api/devices/$device_id/settings"
versions="$(batch_versions)"
api POST "/api/devices/$device_id/config-change-batches" "$(make_ntp_body "$versions" $'0.lab.example\n')"
[[ "$status" == 400 ]] || fail "an NTP list with a blank line returned HTTP $status"
api POST "/api/devices/$device_id/config-change-batches" "$(make_ntp_body "$versions" $'0.lab.example\n192.0.2.123')"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "NTP list preview returned HTTP $status"; }
ntp_batch_id="$(json 'assert d["status"]=="previewed" and not d["disruption_acknowledged"], d; print(d["id"])' < "$body")"
api POST "/api/devices/$device_id/config-change-batches/$ntp_batch_id/apply"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "NTP list apply returned HTTP $status"; }
json 'assert d["status"]=="applied" and "fresh connection" in d["detail"], d' < "$body"
[[ "$(docker exec "$router" uci -q get system.ntp.server)" == "0.lab.example 192.0.2.123" ]] || fail "the NTP list was not applied as a list"
[[ "$(router_ssid)" == lab-luci-apply && "$(router_hostname)" == lab-batch ]] || fail "the NTP batch changed other settings"
echo "PASS: an NTP server list is validated, applied as a UCI list, and read back"

# Best-practice one-click fix (plan pillar 7, C1c): the fix re-reads the device, previews a normal
# settings batch, and the existing apply path confirms it. A finding with no fix is refused.
docker exec "$router" sh -c "uci set system.ntp.enabled=0 && uci commit system"
api POST /api/settings/best-practice/fix "{\"device_id\":\"$device_id\",\"code\":\"upnp_on\"}"
[[ "$status" == 409 ]] || fail "a fix for a finding the device does not have returned HTTP $status"
api POST /api/settings/best-practice/fix "{\"device_id\":\"$device_id\",\"code\":\"ntp_off\"}"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "best-practice fix preview returned HTTP $status"; }
fix_id="$(json 'assert d["status"]=="previewed" and d["changes"][0]["setting"]=="system.ntp.enabled" and d["changes"][0]["new_value"]=="1", d; print(d["id"])' < "$body")"
[[ "$(docker exec "$router" uci -q get system.ntp.enabled)" == 0 ]] || fail "best-practice fix preview changed the device"
api POST "/api/devices/$device_id/config-change-batches/$fix_id/apply"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "best-practice fix apply returned HTTP $status"; }
json 'assert d["status"]=="applied" and "fresh connection" in d["detail"], d' < "$body"
[[ "$(docker exec "$router" uci -q get system.ntp.enabled)" == 1 ]] || fail "best-practice fix was not applied"
api POST /api/settings/best-practice/fix "{\"device_id\":\"$device_id\",\"code\":\"ntp_off\"}"
[[ "$status" == 409 ]] || fail "fixing an already-fixed finding returned HTTP $status"
echo "PASS: a best-practice finding is fixed through the preview, rollback and confirm workflow"

# Wi-Fi roaming profile (plan.md Section 12, R1): one combined preview, one acknowledged apply,
# one-click undo. The lab router has a single access-point wifi-iface; a stored firmware
# inventory row naming a full wpad package stands in for the package inventory capture.
roam_key="$(python3 -c 'import secrets; print(secrets.token_urlsafe(24))')"
docker exec "$router" sh -c "uci set wireless.@wifi-iface[0].ssid=LabRoam && uci set wireless.@wifi-iface[0].encryption=psk2 && uci set wireless.@wifi-iface[0].key='$roam_key' && uci set wireless.@wifi-iface[0].ieee80211r=0 && uci commit wireless"
api POST "/api/devices/$device_id/config-snapshots" '{}'
[[ "$status" == 201 || "$status" == 200 ]] || { cat "$body" >&2; fail "roaming snapshot returned HTTP $status"; }
compose exec -T db psql -U openmanage -d openmanage -c "INSERT INTO firmware_inventories(device_id,digest,manifest) VALUES('$device_id','lab-roaming','{\"packages\":[{\"name\":\"wpad-mbedtls\",\"version\":\"1\",\"user_installed\":false}],\"overlay_total_kb\":100000,\"overlay_free_kb\":50000,\"mem_total_kb\":200000,\"mem_available_kb\":100000}'::jsonb)" >/dev/null
roam_wait() { # run-id -> waits for the background run to leave "applying"
  local i
  for i in $(seq 1 90); do
    api GET /api/wifi/roaming-profile/runs
    case "$(json 'print([r["status"] for r in d if r["id"]==int(sys.argv[1])][0])' "$1" < "$body")" in
      applying|previewing|preparing) ;;
      *) return 0 ;;
    esac
    sleep 2
  done
  fail "roaming profile run $1 did not finish"
}
api POST /api/wifi/roaming-profile/preview '{"ssid":"LabRoam"}'
[[ "$status" == 202 ]] || { cat "$body" >&2; fail "roaming preview returned HTTP $status"; }
roam_run="$(json 'assert d["status"]=="previewing", d; print(d["id"])' < "$body")"
roam_wait "$roam_run"
! grep -q "$roam_key" "$body" || fail "roaming preview exposed the Wi-Fi passphrase"
json 'r=[x for x in d if x["id"]==int(sys.argv[1])][0]; e=r["entries"][0]; assert r["status"]=="previewed" and e["status"]=="ready" and e["variant"]=="full", r' "$roam_run" < "$body"
[[ "$(docker exec "$router" uci -q get wireless.@wifi-iface[0].ieee80211r)" == 0 ]] || fail "roaming preview changed the router"
api POST "/api/wifi/roaming-profile/$roam_run/apply" '{"acknowledge_reconnect":false}'
[[ "$status" == 400 ]] || fail "roaming apply without the reconnect tickbox returned HTTP $status"
api POST "/api/wifi/roaming-profile/$roam_run/apply" '{"acknowledge_reconnect":true}'
[[ "$status" == 202 ]] || { cat "$body" >&2; fail "roaming apply returned HTTP $status"; }
roam_wait "$roam_run"
json 'r=[x for x in d if x["id"]==int(sys.argv[1])][0]; assert r["status"]=="applied" and r["can_undo"], r' "$roam_run" < "$body"
[[ "$(docker exec "$router" uci -q get wireless.@wifi-iface[0].ieee80211r)" == 1 && "$(docker exec "$router" uci -q get wireless.@wifi-iface[0].ieee80211k)" == 1 && -n "$(docker exec "$router" uci -q get wireless.@wifi-iface[0].mobility_domain)" ]] || fail "the roaming profile was not applied to the router"
api POST "/api/wifi/roaming-profile/$roam_run/undo" '{"acknowledge_reconnect":true}'
[[ "$status" == 202 ]] || { cat "$body" >&2; fail "roaming undo returned HTTP $status"; }
roam_undo="$(json 'print(d["id"])' < "$body")"
roam_wait "$roam_undo"
[[ "$(docker exec "$router" uci -q get wireless.@wifi-iface[0].ieee80211r)" == 0 ]] || fail "undo did not restore ieee80211r"
! docker exec "$router" uci -q get wireless.@wifi-iface[0].ieee80211k >/dev/null || fail "undo did not remove an option that was absent"
! docker exec "$router" uci -q get wireless.@wifi-iface[0].mobility_domain >/dev/null || fail "undo did not remove the mobility domain"
roam_leaks="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT (SELECT count(*) FROM roaming_profile_runs WHERE entries::text LIKE '%$roam_key%')+(SELECT count(*) FROM audit_events WHERE details::text LIKE '%$roam_key%')+(SELECT count(*) FROM config_changes WHERE batch_changes::text LIKE '%$roam_key%')")"
[[ "$roam_leaks" == 0 ]] || fail "a Wi-Fi passphrase reached a roaming profile table or the audit log"
docker exec "$router" sh -c "uci set wireless.@wifi-iface[0].ssid=lab-luci-apply && uci delete wireless.@wifi-iface[0].ieee80211r && uci commit wireless"
echo "PASS: the roaming profile previews without changes, applies after the tickbox, undoes to the exact original options, and stores no passphrase"

# A lab-only `uci export` shim corrupts read-back after UCI apply. The real rpcd
# rollback must restore both old values when any member of a batch fails verification.
api GET "/api/devices/$device_id/settings"
versions="$(batch_versions)"
api POST "/api/devices/$device_id/config-change-batches" "$(make_batch_body "$versions" lab-should-rollback 'Lab Rollback')"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "rollback batch preview returned HTTP $status"; }
rollback_batch_id="$(json 'print(d["id"])' < "$body")"
uci_bin="$(docker exec "$router" sh -c 'command -v uci')"
docker exec -i "$router" sh -c 'mv /bin/ubus /bin/ubus.real && cat > /bin/ubus && chmod +x /bin/ubus' <<'UBUS'
#!/bin/sh
if [ "$1 $2 $3" = "call uci apply" ]; then
  /bin/ubus.real "$@"
  result=$?
  [ "$result" = 0 ] && touch /tmp/om-batch-applied
  exit "$result"
fi
exec /bin/ubus.real "$@"
UBUS
docker exec -i "$router" sh -c "mv '$uci_bin' '$uci_bin.real' && cat > '$uci_bin' && chmod +x '$uci_bin'" <<'UCI'
#!/bin/sh
if [ "$1" = export ] && [ -f /tmp/om-batch-applied ]; then
  "$0.real" "$@" | sed "s/option ssid 'Lab Rollback'/option ssid 'tampered'/"
else
  exec "$0.real" "$@"
fi
UCI
api POST "/api/devices/$device_id/config-change-batches/$rollback_batch_id/apply"
docker exec "$router" sh -c "mv /bin/ubus.real /bin/ubus && mv '$uci_bin.real' '$uci_bin' && rm -f /tmp/om-batch-applied"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "rollback batch apply returned HTTP $status"; }
json 'assert d["status"]=="rolled_back" and "previous configuration was restored" in d["detail"], d' < "$body"
[[ "$(router_ssid)" == lab-luci-apply && "$(router_hostname)" == lab-batch ]] || fail "failed batch verification did not restore every old UCI value"
echo "PASS: a failed batch read-back rolls back all selected UCI settings"

applied_audit="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM audit_events WHERE action IN ('device.config_change.applied','device.config_change.failed','device.config_change.rolled_back','device.config_batch.applied','device.config_batch.failed','device.config_batch.rolled_back')")"
[[ "$applied_audit" == 11 ]] || fail "config change audit events: $applied_audit (expected 11)"

# A spare address in the same private subnet has no SSH listener.
unreachable_ip="$(python3 -c 'import ipaddress,sys; n=ipaddress.ip_interface(sys.argv[1]+"/16").network; print(n.broadcast_address-2)' "$router_ip")"
api POST /api/devices "{\"name\":\"lab-missing\",\"address\":\"$unreachable_ip\"}"
missing_id="$(json 'print(d["id"])' < "$body")"
api POST "/api/devices/$missing_id/enroll" "$(enroll_body "$work/mgmt_key" "$host_fp")"
expect_code 502 device_unreachable "enrollment reports an unreachable device"
api DELETE "/api/devices/$missing_id"

# Password bootstrap: the wizard path. The root password is used once to install a
# generated key and must never be stored or logged.
# Bootstrap refuses an address that is already in the inventory, so move the enrolled
# lab device aside until the bootstrap checks are done.
api POST /api/device-bootstrap "$(python3 -c 'import json,sys; print(json.dumps({"address":sys.argv[1],"password":"x","expected_fingerprint":"SHA256:x"}))' "$router_ip")"
expect_code 409 device_exists "bootstrap refuses an address that is already in the inventory"
compose exec -T db psql -q -U openmanage -d openmanage -c "UPDATE devices SET address='10.255.255.1' WHERE id='$device_id'" >/dev/null
boot_body() { # password fingerprint
  python3 -c 'import json,sys; print(json.dumps({"name":"lab-boot","address":sys.argv[1],"password":sys.argv[2],"expected_fingerprint":sys.argv[3]}))' "$router_ip" "$1" "$2"
}
api POST /api/device-bootstrap/probe "{\"address\":\"$router_ip\"}"
[[ "$status" == 200 ]] || fail "bootstrap probe returned HTTP $status"
json 'assert d["host_key_fingerprint"]==sys.argv[1], d' "$host_fp" < "$body"
echo "PASS: bootstrap probe reports the router host-key fingerprint"
api POST /api/device-bootstrap "$(boot_body wrong-password-xyz "$host_fp")"
expect_code 422 ssh_password_rejected "bootstrap rejects a wrong root password"
api POST /api/device-bootstrap "$(boot_body "$root_password" "SHA256:$(printf 'A%.0s' $(seq 43))")"
expect_code 422 host_key_mismatch "bootstrap rejects a host key that differs from the confirmed fingerprint"
docker exec "$router" sh -c "passwd -d root >/dev/null 2>&1"
api POST /api/device-bootstrap "$(boot_body anything "$host_fp")"
expect_code 422 no_root_password "bootstrap refuses a router with a blank root password"
docker exec "$router" sh -c "printf '%s\n%s\n' '$root_password' '$root_password' | passwd root >/dev/null 2>&1"
keys_before="$(docker exec "$router" sh -c 'wc -l < /etc/dropbear/authorized_keys')"
api POST /api/device-bootstrap "$(boot_body "$root_password" "$host_fp")"
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "bootstrap returned HTTP $status"; }
boot_id="$(json 'print(d["id"])' < "$body")"
! grep -q -e "PRIVATE KEY" -e "$root_password" "$body" || fail "bootstrap response echoed a secret"
keys_after="$(docker exec "$router" sh -c 'wc -l < /etc/dropbear/authorized_keys')"
[[ "$keys_after" == "$((keys_before + 1))" ]] || fail "authorized_keys has $keys_after lines (expected $((keys_before + 1)))"
key_mode="$(docker exec "$router" ls -l /etc/dropbear/authorized_keys | cut -c1-10)"
[[ "$key_mode" == "-rw-------" ]] || fail "authorized_keys mode is '$key_mode' (expected -rw-------)"
api POST "/api/devices/$boot_id/health-check"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "bootstrapped device health check returned HTTP $status"; }
json 'assert d["status"]=="online", d' < "$body"
echo "PASS: bootstrap installs a generated key and the device is immediately manageable"
pw_leaks="$(compose exec -T db pg_dump -U openmanage openmanage | grep -c -F -e "$root_password" || true)"
[[ "$pw_leaks" == 0 ]] || fail "the root password reached the database"
! compose logs --no-color app | grep -q -F "$root_password" || fail "the root password reached the app log"
echo "PASS: the root password is not in the database or the app log"
api DELETE "/api/devices/$boot_id"

# seed_wifi gives the lab router two existing access-point networks and a client
# interface, as on a real AP, so the RADIUS steps are run against existing networks.
seed_wifi() {
  docker exec -i "$router" sh -c 'cat > /etc/config/wireless' <<'WIFI'
config wifi-device 'radio0'
	option type 'mac80211'

config wifi-iface 'default_radio0'
	option device 'radio0'
	option mode 'ap'
	option network 'lan'
	option ssid 'Home'
	option encryption 'psk2'
	option key 'lab-home-psk'

config wifi-iface 'iot'
	option device 'radio0'
	option mode 'ap'
	option network 'lan'
	option ssid 'IoT'
	option encryption 'psk2'
	option key 'lab-iot-psk'

config wifi-iface 'uplink'
	option device 'radio0'
	option mode 'sta'
	option ssid 'Upstream'
	option encryption 'psk2'
WIFI
}
# Playwright's --with-deps needs passwordless sudo. The self-hosted runner has none (its
# browser libraries are installed ahead of time), so only ask for the dependencies when sudo works.
playwright_deps=""
if [[ "$(id -u)" == 0 ]] || sudo -n true 2>/dev/null; then playwright_deps="--with-deps"; fi
# Browser check of the add-AP wizard against this stack and the real OpenWrt router.
if lab_full && [[ "${OPENMANAGE_LAB_BROWSER:-0}" == 1 ]]; then
  ui_dir="$(mktemp -d)"
  ui_script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/ui-add-ap-test.mjs"
  (cd "$ui_dir" && npm init -y >/dev/null && npm install --no-audit --no-fund --silent playwright@1.63.0 && npx playwright install $playwright_deps chromium >/dev/null)
  (cd "$ui_dir" && OPENMANAGE_TEST_ROOT_PASSWORD="$root_password" node "$ui_script" "$base_url" admin lab-admin-password-123 "$router_ip") || fail "add-AP wizard browser check"
  remove_ui_devices() {
    api GET /api/devices
    ui_added="$(json 'print(*[x["id"] for x in d if x["address"]==sys.argv[1] and x["name"]!="lab-router"])' "$router_ip" < "$body")"
    for id in $ui_added; do api DELETE "/api/devices/$id"; done
  }
  remove_ui_devices
  existing_script="$(dirname "$ui_script")/ui-existing-device-test.mjs"
  ui_cmds="$work/ui-radius-commands.json"
  (cd "$ui_dir" && OPENMANAGE_UI_COMMANDS_OUT="$ui_cmds" OPENMANAGE_TEST_ROOT_PASSWORD="$root_password" node "$existing_script" "$base_url" admin lab-admin-password-123 "$router_ip") || fail "existing-device setup browser check"
  # Run the backup, setup and undo commands exactly as the page showed them. The lab
  # router has no radio, so wifi reload is left out and the section is only checked.
  ui_cmd() { json 'print("\n".join(l for l in d[sys.argv[1]].splitlines() if l.strip()!="wifi reload"))' "$1" < "$ui_cmds"; }
  ui_secret="$(json 'print(d["secret"])' < "$ui_cmds")"
  seed_wifi
  docker exec "$router" sh -c "set -e; $(ui_cmd backup); $(ui_cmd setup)" || fail "the page's AP commands failed on OpenWrt"
  [[ "$(docker exec "$router" uci get wireless.default_radio0.auth_secret)" == "$ui_secret" ]] || fail "the page's AP commands did not set the shown secret on the existing network"
  [[ "$(docker exec "$router" uci get wireless.default_radio0.auth_server)" == 192.168.1.10 ]] || fail "the page's AP commands did not set the OpenManage address"
  [[ "$(docker exec "$router" uci get wireless.default_radio0.encryption)" == wpa2 ]] || fail "the page's AP commands did not switch the existing network to WPA2-Enterprise"
  [[ "$(docker exec "$router" uci get wireless.iot.encryption)" == psk2 ]] || fail "the page's AP commands changed a network that was not named"
  [[ "$(docker exec "$router" uci show wireless | grep -c =wifi-iface)" == 3 ]] || fail "the page's AP commands created a new network"
  docker exec "$router" sh -c "set -e; $(ui_cmd undo)" || fail "the page's undo commands failed on OpenWrt"
  [[ "$(docker exec "$router" uci get wireless.default_radio0.encryption)" == psk2 ]] || fail "the page's undo commands did not restore the network"
  ! docker exec "$router" uci -q get wireless.default_radio0.auth_secret >/dev/null || fail "the page's undo commands left the RADIUS secret"
  docker exec "$router" rm -f /root/wireless.before-radius
  echo "PASS: the backup, AP setup and undo commands shown on the page run on OpenWrt"
  api GET /api/radius
  json 'assert d["server_address"]=="192.168.1.10", d' < "$body" || fail "the OpenManage address typed on the page was not saved"
  api PUT /api/radius/settings '{"server_address":"8.8.8.8"}'
  [[ "$status" == 400 ]] || fail "a public OpenManage address was accepted (HTTP $status)"
  echo "PASS: the OpenManage address is saved once and a public address is refused"
  remove_ui_devices
  rm -rf "$ui_dir"
fi
compose exec -T db psql -q -U openmanage -d openmanage -c "UPDATE devices SET address='$router_ip' WHERE id='$device_id'" >/dev/null

# User management: a second user, role changes and disabling revoke sessions, and the
# last active administrator cannot be removed.
login_as() { # username password jar -> sets $status, $csrf_other
  status="$(curl --silent -o "$body" -w '%{http_code}' -c "$3" -H 'Content-Type: application/json' \
    --data "{\"username\":\"$1\",\"password\":\"$2\"}" "$base_url/api/auth/login")"
  [[ "$status" != 200 ]] || csrf_other="$(json 'print(d["csrf_token"])' < "$body")"
}
api_as() { # jar csrf method path [json-body]
  local args=(--silent -o "$body" -w '%{http_code}' -X "$3" -b "$1" -H "X-CSRF-Token: $2")
  [[ $# -ge 5 ]] && args+=(-H 'Content-Type: application/json' --data "$5")
  status="$(curl "${args[@]}" "$base_url$4")"
}
op_jar="$work/operator.cookies"
api POST /api/users '{"username":"lab-operator","role":"operator","password":"lab-operator-pass-1"}'
[[ "$status" == 201 ]] || { cat "$body" >&2; fail "creating a user returned HTTP $status"; }
op_id="$(json 'assert d["role"]=="operator" and not d["disabled"], d; print(d["id"])' < "$body")"
api POST /api/users '{"username":"lab-operator","role":"readonly","password":"lab-operator-pass-1"}'
[[ "$status" == 409 ]] || fail "duplicate username returned HTTP $status"
login_as lab-operator lab-operator-pass-1 "$op_jar"; [[ "$status" == 200 ]] || fail "new operator could not log in"
api_as "$op_jar" "$csrf_other" GET /api/users; [[ "$status" == 403 ]] || fail "operator listed users (HTTP $status)"
api_as "$op_jar" "$csrf_other" POST /api/auth/password '{"current_password":"wrong-password-000","new_password":"lab-operator-pass-2"}'
[[ "$status" == 403 ]] || fail "wrong current password returned HTTP $status"
api_as "$op_jar" "$csrf_other" POST /api/auth/password '{"current_password":"lab-operator-pass-1","new_password":"lab-operator-pass-2"}'
[[ "$status" == 200 ]] || fail "changing own password returned HTTP $status"
api_as "$op_jar" "$csrf_other" GET /api/auth/me; [[ "$status" == 200 ]] || fail "password change ended the caller's own session"
api PATCH "/api/users/$op_id" '{"role":"readonly"}'
json 'assert d["role"]=="readonly", d' < "$body"
api_as "$op_jar" "$csrf_other" GET /api/auth/me; [[ "$status" == 401 ]] || fail "role change did not revoke sessions (HTTP $status)"
login_as lab-operator lab-operator-pass-2 "$op_jar"; [[ "$status" == 200 ]] || fail "login with the new password failed"
api PATCH "/api/users/$op_id" '{"disabled":true}'
json 'assert d["disabled"], d' < "$body"
api_as "$op_jar" "$csrf_other" GET /api/auth/me; [[ "$status" == 401 ]] || fail "disabling did not revoke sessions"
login_as lab-operator lab-operator-pass-2 "$op_jar"; [[ "$status" == 401 ]] || fail "disabled user could log in (HTTP $status)"
api GET /api/users
admin_id="$(json 'print([u["id"] for u in d if u["username"]=="admin"][0])' < "$body")"
api PATCH "/api/users/$admin_id" '{"role":"operator"}'
[[ "$status" == 409 ]] || fail "last administrator could be demoted (HTTP $status)"
api PATCH "/api/users/$admin_id" '{"disabled":true}'
[[ "$status" == 409 ]] || fail "last administrator could be disabled (HTTP $status)"
api GET /api/auth/me; [[ "$status" == 200 ]] || fail "administrator session was lost"
users_audit="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM audit_events WHERE action IN ('user.create','user.update','user.password_change')")"
[[ "$users_audit" == 4 ]] || fail "user management audit events: $users_audit (expected 4)"
! compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT details::text FROM audit_events WHERE resource_type='user'" | grep -q "lab-operator-pass" \
  || fail "a password reached the audit log"
echo "PASS: user management creates, demotes and disables users, revokes their sessions, and keeps one administrator"

if lab_full; then
# Device configuration backups (sysupgrade -b archives): capture, unchanged detection,
# encryption at rest, role limits, password-gated download, retention, pinning, binding
# of ciphertext to its row, and the daily schedule.
psql_om() { compose exec -T db psql -U openmanage -d openmanage -tAc "$1"; }
shadow_hash="$(docker exec "$router" sh -c "grep '^root:' /etc/shadow | cut -d: -f2")"
[[ ${#shadow_hash} -gt 10 ]] || fail "lab router has no root password hash to look for"
# The router's own current host key, read on the router, is what the archive must hold.
backup_host_fp="$(docker exec "$router" dropbearkey -y -f /etc/dropbear/dropbear_ed25519_host_key | grep '^ssh-ed25519' | ssh-keygen -lf - | awk '{print $2}')"
api POST "/api/devices/$device_id/backups"
[[ "$status" == 200 ]] || { cat "$body" >&2; fail "first backup returned HTTP $status"; }
first_backup="$(json 'b=d["backup"]; assert not d["unchanged"] and b["size_bytes"]>1000 and b["file_count"]>10 and not b["scheduled"] and not b["pinned"], d
assert b["host_key_fingerprint"]==sys.argv[1], b
assert b["release"]==sys.argv[2] and b["hardware_id"], b
print(b["id"])' "$backup_host_fp" "$device_release" < "$body")"
! grep -q "$shadow_hash" "$body" || fail "backup response leaked archive content"
api POST "/api/devices/$device_id/backups"
json 'assert d["unchanged"] and d["backup"]["id"]==sys.argv[1], d' "$first_backup" < "$body"
[[ "$(psql_om "SELECT count(*) FROM device_backups WHERE device_id='$device_id'")" == 1 ]] || fail "an unchanged device stored a second backup"
echo "PASS: a backup is captured with its board and host-key identity; an unchanged device is not stored twice"
leaks="$(psql_om "SELECT count(*) FROM device_backups WHERE position(convert_to('$shadow_hash','UTF8') in ciphertext)>0 OR position(convert_to('config system','UTF8') in ciphertext)>0")"
[[ "$leaks" == 0 ]] || fail "backup plaintext found in PostgreSQL"
[[ "$(psql_om "SELECT key_version FROM device_backups WHERE id='$first_backup'")" == 1 ]] || fail "backup has no key version"
echo "PASS: backups are encrypted at rest"

# Roles: operators may create but not download or delete; read-only users may only list.
# api_as's response body is reused, so the checks below read $status only.
api POST /api/users '{"username":"lab-bk-operator","role":"operator","password":"lab-operator-pass-1"}'
api POST /api/users '{"username":"lab-bk-viewer","role":"readonly","password":"lab-viewer-pass-1"}'
bk_op_jar="$work/bk-operator.cookies"; bk_ro_jar="$work/bk-viewer.cookies"
login_as lab-bk-operator lab-operator-pass-1 "$bk_op_jar"; bk_op_csrf="$csrf_other"
login_as lab-bk-viewer lab-viewer-pass-1 "$bk_ro_jar"; bk_ro_csrf="$csrf_other"
api_as "$bk_ro_jar" "$bk_ro_csrf" GET "/api/devices/$device_id/backups"; [[ "$status" == 200 ]] || fail "read-only user could not list backups (HTTP $status)"
! grep -q "$shadow_hash" "$body" || fail "backup list leaked archive content"
api_as "$bk_ro_jar" "$bk_ro_csrf" POST "/api/devices/$device_id/backups"; [[ "$status" == 403 ]] || fail "read-only user created a backup (HTTP $status)"
api_as "$bk_op_jar" "$bk_op_csrf" POST "/api/devices/$device_id/backups"; [[ "$status" == 200 ]] || fail "operator could not create a backup (HTTP $status)"
api_as "$bk_op_jar" "$bk_op_csrf" POST "/api/devices/$device_id/backups/$first_backup/download" '{"password":"lab-operator-pass-1"}'
[[ "$status" == 403 ]] || fail "operator downloaded a backup (HTTP $status)"
api_as "$bk_op_jar" "$bk_op_csrf" DELETE "/api/devices/$device_id/backups/$first_backup"; [[ "$status" == 403 ]] || fail "operator deleted a backup (HTTP $status)"
echo "PASS: backup roles: operators create, only administrators download or delete, read-only users list metadata"

# Download needs the administrator's password and is audited without content.
api POST "/api/devices/$device_id/backups/$first_backup/download" '{}'
[[ "$status" == 400 ]] || fail "download without a password returned HTTP $status"
api POST "/api/devices/$device_id/backups/$first_backup/download" '{"password":"not-the-password"}'
[[ "$status" == 403 ]] || fail "download with a wrong password returned HTTP $status"
[[ "$(psql_om "SELECT count(*) FROM audit_events WHERE action='device.backup_download'")" == 0 ]] || fail "a refused download was audited as a download"
download="$work/backup-download.tar.gz"; headers="$work/backup-headers"
status="$(curl --silent -D "$headers" -o "$download" -w '%{http_code}' -X POST -b "$cookie_jar" -H "X-CSRF-Token: $csrf" \
  -H 'Content-Type: application/json' --data '{"password":"lab-admin-password-123"}' "$base_url/api/devices/$device_id/backups/$first_backup/download")"
[[ "$status" == 200 ]] || fail "download returned HTTP $status"
tr -d '\r' < "$headers" | grep -qi '^cache-control: no-store$' || fail "download is cacheable"
tr -d '\r' < "$headers" | grep -qi '^content-disposition: attachment' || fail "download is not an attachment"
tr -d '\r' < "$headers" | grep -qi '^x-content-type-options: nosniff$' || fail "download lacks nosniff"
tar tzf "$download" | grep -qx 'etc/config/system' || fail "downloaded archive is not a sysupgrade backup"
tar xzOf "$download" etc/shadow | grep -q "$shadow_hash" || fail "downloaded archive does not hold the router's shadow file"
[[ "$(psql_om "SELECT count(*) FROM audit_events WHERE action='device.backup_download' AND details->>'backup_id'='$first_backup'")" == 1 ]] || fail "download was not audited"
! psql_om "SELECT details::text FROM audit_events WHERE action LIKE 'device.backup%'" | grep -q 'etc/\|shadow' || fail "an audit event names archive files"
echo "PASS: download needs the administrator's password, is a no-store attachment holding the real archive, and is audited without content"

# Retention keeps the newest five and never prunes a pinned backup.
psql_om "UPDATE device_backups SET pinned=TRUE WHERE id='$first_backup'" >/dev/null
for n in 1 2 3 4 5 6 7; do
  docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-backup-$n && uci commit system"
  api POST "/api/devices/$device_id/backups"
  json 'assert not d["unchanged"], d' < "$body"
done
[[ "$(psql_om "SELECT count(*) FROM device_backups WHERE device_id='$device_id' AND NOT pinned")" == 5 ]] || fail "retention did not keep exactly five unpinned backups"
[[ "$(psql_om "SELECT count(*) FROM device_backups WHERE id='$first_backup'")" == 1 ]] || fail "retention pruned a pinned backup"
api DELETE "/api/devices/$device_id/backups/$first_backup"; [[ "$status" == 409 ]] || fail "a pinned backup was deletable (HTTP $status)"
echo "PASS: retention keeps the newest five and a pinned backup survives pruning and deletion"

# The retention count is the administrator's choice, within 1 to 20.
# Each source (scheduled, manual, before a change) has its own limit; backups taken by hand
# here count against backup_retention_manual.
for field in backup_retention backup_retention_manual backup_retention_change; do
  for bad in 0 21; do
    api PUT /api/monitoring/settings "{\"enabled\":false,\"interval_seconds\":300,\"$field\":$bad}"
    [[ "$status" == 400 ]] || fail "$field $bad was accepted (HTTP $status)"
  done
done
api GET /api/monitoring/settings; json 'assert d["backup_retention"]==5 and d["backup_retention_manual"]==5 and d["backup_retention_change"]==5, d' < "$body"
[[ "$(psql_om "SELECT count(*) FROM device_backups WHERE device_id='$device_id' AND source<>'manual'")" == 0 ]] || fail "a backup taken by hand was not stored as manual"
api PUT /api/monitoring/settings '{"enabled":false,"interval_seconds":300,"backup_retention_manual":2}'
json 'assert d["backup_retention_manual"]==2 and d["backup_retention"]==5, d' < "$body"
docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-backup-keep2 && uci commit system"
api POST "/api/devices/$device_id/backups"; json 'assert not d["unchanged"], d' < "$body"
[[ "$(psql_om "SELECT count(*) FROM device_backups WHERE device_id='$device_id' AND NOT pinned")" == 2 ]] || fail "a retention of 2 did not prune to two unpinned backups"
[[ "$(psql_om "SELECT count(*) FROM device_backups WHERE id='$first_backup'")" == 1 ]] || fail "lowering retention pruned a pinned backup"
api PUT /api/monitoring/settings '{"enabled":false,"interval_seconds":300,"backup_retention_manual":5}'
echo "PASS: backup retention is set per source by the administrator within bounds, and the pinned backup is never counted or pruned"

# A ciphertext moved to another backup row must not decrypt (AAD binds device and backup).
api GET "/api/devices/$device_id/backups"
newest="$(json 'print(d[0]["id"])' < "$body")"; older="$(json 'print(d[1]["id"])' < "$body")"
psql_om "UPDATE device_backups SET ciphertext=(SELECT ciphertext FROM device_backups WHERE id='$older') WHERE id='$newest'" >/dev/null
api POST "/api/devices/$device_id/backups/$newest/download" '{"password":"lab-admin-password-123"}'
[[ "$status" == 500 ]] || fail "a swapped ciphertext was served (HTTP $status)"
api DELETE "/api/devices/$device_id/backups/$newest"; [[ "$status" == 200 ]] || fail "deleting a backup returned HTTP $status"
[[ "$(psql_om "SELECT count(*) FROM audit_events WHERE action='device.backup_delete' AND details->>'backup_id'='$newest'")" == 1 ]] || fail "delete was not audited"
echo "PASS: a ciphertext moved to another backup does not decrypt; deleting a backup is audited"

# Scheduled backups: opt-in, never more often than daily.
api PUT /api/monitoring/settings '{"enabled":false,"interval_seconds":300,"backups_enabled":true,"backup_interval_seconds":3600}'
[[ "$status" == 400 ]] || fail "a backup interval under a day was accepted (HTTP $status)"
api PUT /api/monitoring/settings '{"enabled":false,"interval_seconds":300,"backups_enabled":true,"backup_interval_seconds":86400}'
json 'assert d["backups_enabled"] and d["backup_interval_seconds"]==86400, d' < "$body"
api POST "/api/devices/$device_id/backups"; [[ "$status" == 200 ]] || fail "backup before the schedule test returned HTTP $status"
before_audit="$(psql_om "SELECT count(*) FROM audit_events WHERE action='device.backup_create'")"
psql_om "UPDATE device_backups SET last_verified_at=NOW()-INTERVAL '2 days' WHERE device_id='$device_id'" >/dev/null
for attempt in $(seq 1 30); do
  [[ "$(psql_om "SELECT count(*) FROM device_backups WHERE device_id='$device_id' AND last_verified_at > NOW()-INTERVAL '1 hour'")" -ge 1 ]] && break
  [[ "$attempt" == 30 ]] && fail "scheduled backup did not run"
  sleep 2
done
[[ "$(psql_om "SELECT count(*) FROM audit_events WHERE action='device.backup_create'")" == "$before_audit" ]] || fail "an unchanged scheduled backup was audited"
docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-backup-scheduled && uci commit system"
psql_om "UPDATE device_backups SET last_verified_at=NOW()-INTERVAL '2 days' WHERE device_id='$device_id'" >/dev/null
for attempt in $(seq 1 30); do
  [[ "$(psql_om "SELECT count(*) FROM device_backups WHERE device_id='$device_id' AND scheduled")" -ge 1 ]] && break
  [[ "$attempt" == 30 ]] && fail "scheduled backup did not store a changed configuration"
  sleep 2
done
[[ "$(psql_om "SELECT count(*) FROM audit_events WHERE action='device.backup_create' AND user_id IS NULL AND details->>'scheduled'='true'")" == 1 ]] || fail "scheduled backup was not audited as a system action"
[[ "$(psql_om "SELECT count(*) FROM device_backups WHERE device_id='$device_id' AND source='scheduled' AND scheduled")" == 1 ]] || fail "the scheduled backup was not stored with source scheduled"
[[ "$(psql_om "SELECT count(*) FROM device_backups WHERE device_id='$device_id' AND source='manual' AND NOT pinned")" -ge 2 ]] || fail "a scheduled backup pushed out manual backups"
api PUT /api/monitoring/settings '{"enabled":false,"interval_seconds":300,"backups_enabled":false}'
echo "PASS: scheduled backups are opt-in and at most daily, store only changes, and audit them as the system"

# Restore a stored backup onto the same device: confirmation and refusals first, then a
# real restore that reboots the OpenWrt container and is verified over a fresh SSH
# connection. The container stops on `reboot`, so the lab starts it again, as a
# power-cycled device would come back.
# Docker bind-mounts /etc/hosts into the container, so `sysupgrade -r` cannot replace it
# ("Resource busy"); real hardware has no such file lock. The lab's tar skips that one file.
docker exec "$router" sh -c 'echo etc/hosts > /usr/share/om-lab-tar-exclude && cat > /usr/bin/tar <<"SHIM"
#!/bin/sh
case " $* " in *" -x"*) exec /bin/busybox tar -X /usr/share/om-lab-tar-exclude "$@";; esac
exec /bin/busybox tar "$@"
SHIM
chmod +x /usr/bin/tar'
docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-restore-A && uci commit system"
api POST "/api/devices/$device_id/backups"
[[ "$status" == 200 ]] || fail "backup before restore returned HTTP $status"
restore_backup="$(json 'assert not d["unchanged"], d; print(d["backup"]["id"])' < "$body")"
docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-restore-B && uci commit system"
restore_url="/api/devices/$device_id/backups/$restore_backup/restore"
api POST "$restore_url" '{"confirm_name":"lab-router"}'
[[ "$status" == 400 ]] || fail "restore without a password returned HTTP $status"
api POST "$restore_url" '{"confirm_name":"lab-router","password":"not-the-password"}'
[[ "$status" == 403 ]] || fail "restore with a wrong password returned HTTP $status"
api POST "$restore_url" '{"confirm_name":"wrong-name","password":"lab-admin-password-123"}'
[[ "$status" == 400 ]] || fail "restore without the device name returned HTTP $status"
api POST "$restore_url" '{"unknown":true}'
[[ "$status" == 400 ]] || fail "restore with an unknown field returned HTTP $status"
api_as "$bk_op_jar" "$bk_op_csrf" POST "$restore_url" '{"confirm_name":"lab-router","password":"lab-operator-pass-1"}'
[[ "$status" == 403 ]] || fail "operator started a restore (HTTP $status)"
api_as "$bk_ro_jar" "$bk_ro_csrf" POST "$restore_url" '{"confirm_name":"lab-router","password":"lab-viewer-pass-1"}'
[[ "$status" == 403 ]] || fail "read-only user started a restore (HTTP $status)"
psql_om "UPDATE device_backups SET board_name='some,other-board' WHERE id='$restore_backup'" >/dev/null
api POST "$restore_url" '{"confirm_name":"lab-router","password":"lab-admin-password-123"}'
expect_code 409 board_mismatch "restore refuses a backup from a different board"
psql_om "UPDATE device_backups SET board_name='' WHERE id='$restore_backup'" >/dev/null
psql_om "UPDATE device_backups SET release='23.05.5' WHERE id='$restore_backup'" >/dev/null
api POST "$restore_url" '{"confirm_name":"lab-router","password":"lab-admin-password-123"}'
expect_code 409 release_mismatch "restore asks for a second confirmation when the OpenWrt release differs"
psql_om "UPDATE device_backups SET release='$device_release' WHERE id='$restore_backup'" >/dev/null
[[ "$(docker exec "$router" uci get system.@system[0].hostname)" == lab-restore-B ]] || fail "a refused restore changed the device"
[[ "$(psql_om "SELECT count(*) FROM audit_events WHERE action='device.backup_restore'")" == 0 ]] || fail "a refused restore was audited as started"
echo "PASS: restore needs the device name and an administrator, and refuses other boards and release mismatches without touching the device"

# A stale or squatted upload directory must not block or hijack the restore.
docker exec "$router" sh -c 'mkdir -m 777 /tmp/.om-restore && echo stale > /tmp/.om-restore/backup.tar.gz'
api POST "$restore_url" '{"confirm_name":"lab-router","password":"lab-admin-password-123"}'
[[ "$status" == 202 ]] || { cat "$body" >&2; fail "restore returned HTTP $status"; }
json 'assert d["status"]=="running" and d["backup_id"]==sys.argv[1], d' "$restore_backup" < "$body"
api POST "$restore_url" '{"confirm_name":"lab-router","password":"lab-admin-password-123"}'
[[ "$status" == 409 ]] || fail "a second restore was accepted while one was running (HTTP $status)"
[[ "$(psql_om "SELECT count(*) FROM audit_events WHERE action='device.backup_restore' AND details->>'backup_id'='$restore_backup'")" == 1 ]] || fail "restore start was not audited"
for attempt in $(seq 1 60); do
  [[ "$(docker inspect -f '{{.State.Running}}' "$router")" == false ]] && break
  [[ "$attempt" == 60 ]] && { api GET "/api/devices/$device_id/restores"; cat "$body" >&2; fail "the device did not reboot after the restore"; }
  sleep 1
done
# A real device takes tens of seconds to restart; the app only trusts a restore after
# seeing the device go away (the lab kernel's boot id is the host's, so it cannot differ).
sleep 30
docker start "$router" >/dev/null
for attempt in $(seq 1 120); do
  api GET "/api/devices/$device_id/restores"
  restore_state="$(json 'print(d[0]["status"])' < "$body")"
  [[ "$restore_state" != running ]] && break
  [[ "$attempt" == 120 ]] && fail "restore did not finish"
  sleep 3
done
[[ "$restore_state" == done ]] || { cat "$body" >&2; fail "restore finished as $restore_state"; }
[[ "$(docker exec "$router" uci get system.@system[0].hostname)" == lab-restore-A ]] || fail "restore did not bring back the backed-up configuration"
docker exec "$router" test ! -e /tmp/.om-restore || fail "the uploaded archive was left on the device"
[[ "$(psql_om "SELECT count(*) FROM audit_events WHERE action='device.backup_restore.done' AND details->>'backup_id'='$restore_backup'")" == 1 ]] || fail "restore outcome was not audited"
! psql_om "SELECT details::text FROM audit_events WHERE action LIKE 'device.backup_restore%'" | grep -q 'etc/\|shadow' || fail "a restore audit event names archive files"
echo "PASS: a stored backup is restored onto the same device, the device reboots, comes back under the pinned host key, and the restore is audited without content"

# Browser check of the Backups page: back up, download with the password, retention, and a restore
# (with the release-mismatch confirmation) that the page follows while the lab reboots the device.
if lab_full && [[ "${OPENMANAGE_LAB_BROWSER:-0}" == 1 ]]; then
  ui_dir="$(mktemp -d)"
  ui_script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/ui-backups-test.mjs"
  (cd "$ui_dir" && npm init -y >/dev/null && npm install --no-audit --no-fund --silent playwright@1.63.0 && npx playwright install $playwright_deps chromium >/dev/null)
  docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-ui-A && uci commit system"
  api POST "/api/devices/$device_id/backups"
  ui_backup="$(json 'print(d["backup"]["id"])' < "$body")"
  psql_om "UPDATE device_backups SET release='23.05.5' WHERE id='$ui_backup'" >/dev/null
  docker exec "$router" sh -c "uci set system.@system[0].hostname=lab-ui-B && uci commit system"
  (cd "$ui_dir" && OPENMANAGE_TEST_MISMATCH_RELEASE=23.05.5 node "$ui_script" "$base_url" admin lab-admin-password-123 lab-router) &
  ui_pid=$!
  for attempt in $(seq 1 300); do
    [[ "$(docker inspect -f '{{.State.Running}}' "$router")" == false ]] && break
    kill -0 "$ui_pid" 2>/dev/null || break
    sleep 1
  done
  if kill -0 "$ui_pid" 2>/dev/null; then sleep 30; docker start "$router" >/dev/null; fi
  wait "$ui_pid" || fail "backups page browser check"
  [[ "$(docker exec "$router" uci get system.@system[0].hostname)" == lab-ui-A ]] || fail "the browser restore did not bring back the backed-up configuration"
  rm -rf "$ui_dir"
  echo "PASS: the Backups page restored the device through the browser"
fi
fi

if lab_full; then
# Built-in RADIUS (PAP lab listener). The probe runs inside the router container so
# requests come from the enrolled device's address.
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$work/radius-probe" ./scripts/radius-probe
docker cp "$work/radius-probe" "$router:/tmp/radius-probe"
app_ip="$(docker inspect -f "{{(index .NetworkSettings.Networks \"$network\").IPAddress}}" "$(compose ps -q app)")"
probe() { # secret user password [flags...] -> prints accept/reject/timeout
  docker exec "$router" /tmp/radius-probe -server "$app_ip:1812" -secret "$1" -user "$2" -password "$3" "${@:4}"
}
expect_probe() { # expected label secret user password [flags...]
  local got; got="$(probe "${@:3}")"
  [[ "$got" == "$1" ]] || fail "$2: RADIUS probe got '$got' (expected $1)"
  echo "PASS: RADIUS $2"
}
api GET /api/radius
json 'assert d["enabled"] and d["listen_addr"]==":1812" and d["clients"]==[], d' < "$body"
ca_fp="$(json 'c=d["certificate"]; assert c["server_name"]=="radius.openmanage.home.arpa", c; print(c["ca_fingerprint_sha256"])' < "$body")"
curl --silent --fail -o "$work/radius-ca.pem" -b "$cookie_jar" "$base_url/api/radius/ca.pem" || fail "CA certificate download failed"
[[ "$(openssl x509 -in "$work/radius-ca.pem" -noout -fingerprint -sha256 | cut -d= -f2)" == "$ca_fp" ]] \
  || fail "downloaded CA certificate does not match the reported fingerprint"
! compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT encode(ca_key_ciphertext,'escape') || encode(server_key_ciphertext,'escape') FROM radius_certificate" | grep -q "PRIVATE KEY" \
  || fail "RADIUS certificate keys are stored unencrypted"
echo "PASS: RADIUS generates a CA and server certificate and offers the CA for download"
curl --silent --fail -o "$work/wifi.mobileconfig" -b "$cookie_jar" "$base_url/api/radius/apple-profile?ssid=Lab%20%26%20Home&username=lab-wifi" \
  || fail "Apple profile download failed"
python3 - "$work/wifi.mobileconfig" "$work/radius-ca.pem" <<'PY' || fail "Apple profile is malformed"
import base64, plistlib, ssl, sys
p = plistlib.load(open(sys.argv[1], "rb"))
ca, wifi = p["PayloadContent"]
assert ca["PayloadContent"] == ssl.PEM_cert_to_DER_cert(open(sys.argv[2]).read())
eap = wifi["EAPClientConfiguration"]
assert wifi["SSID_STR"] == "Lab & Home" and eap["AcceptEAPTypes"] == [21] and eap["TTLSInnerAuthentication"] == "PAP"
assert eap["TLSTrustedServerNames"] == ["radius.openmanage.home.arpa"] and eap["PayloadCertificateAnchorUUID"] == [ca["PayloadUUID"]]
assert eap["UserName"] == "lab-wifi" and "UserPassword" not in eap
PY
curl --silent -o /dev/null -w '%{http_code}' -b "$cookie_jar" "$base_url/api/radius/apple-profile?ssid=Lab&username=bad%20name" | grep -qx 400 \
  || fail "Apple profile accepted an invalid username"
echo "PASS: RADIUS offers an Apple setup profile that trusts only this CA and server name"
expect_probe timeout "ignores a device without a secret" not-a-secret lab-wifi lab-wifi-password-1
api POST /api/network-users '{"username":"lab-wifi","password":"lab-wifi-password-1"}'
[[ "$status" == 201 ]] || fail "creating a network user returned HTTP $status"
wifi_id="$(json 'print(d["id"])' < "$body")"
api POST /api/network-users '{"username":"lab-locked","password":"lab-locked-password-1"}'
[[ "$status" == 201 ]] || fail "creating a second network user returned HTTP $status"
locked_id="$(json 'print(d["id"])' < "$body")"
api POST "/api/auth/login" '{"username":"lab-wifi","password":"lab-wifi-password-1"}'
[[ "$status" == 401 ]] || fail "a network user signed in to OpenManage (HTTP $status)"
api POST "/api/devices/$device_id/radius-secret"
[[ "$status" == 200 ]] || fail "creating a RADIUS secret returned HTTP $status"
radius_secret="$(json 'print(d["secret"])' < "$body")"
[[ ${#radius_secret} == 64 ]] || fail "unexpected RADIUS secret length"
expect_probe accept "accepts a valid network user" "$radius_secret" lab-wifi lab-wifi-password-1
expect_probe accept "answers a retransmission with the same reply" "$radius_secret" lab-wifi lab-wifi-password-1 -repeat 3
expect_probe reject "rejects a wrong password" "$radius_secret" lab-wifi wrong-password-123
expect_probe reject "rejects an unknown user" "$radius_secret" lab-nobody lab-wifi-password-1
expect_probe challenge "answers an EAP identity with an EAP-TTLS challenge" "$radius_secret" lab-wifi lab-wifi-password-1 -eap
expect_probe timeout "drops a request without Message-Authenticator" "$radius_secret" lab-wifi lab-wifi-password-1 -no-message-authenticator
expect_probe timeout "drops a request signed with the wrong secret" "wrong-$radius_secret" lab-wifi lab-wifi-password-1
api PATCH "/api/network-users/$wifi_id" '{"disabled":true}'
[[ "$status" == 200 ]] || fail "disabling a network user returned HTTP $status"
expect_probe reject "rejects a disabled network user" "$radius_secret" lab-wifi lab-wifi-password-1
# A phone keeps retrying while its user is disabled; re-enabling must let it back in.
for attempt in $(seq 1 10); do probe "$radius_secret" lab-wifi lab-wifi-password-1 >/dev/null; done
api PATCH "/api/network-users/$wifi_id" '{"disabled":false}'
expect_probe accept "accepts a re-enabled user after rejections while disabled" "$radius_secret" lab-wifi lab-wifi-password-1
for attempt in $(seq 1 10); do probe "$radius_secret" lab-locked wrong-password-123 >/dev/null; done
expect_probe reject "blocks a user after repeated failures" "$radius_secret" lab-locked lab-locked-password-1
api POST "/api/network-users/$locked_id/password" '{"password":"lab-locked-password-2"}'
[[ "$status" == 200 ]] || fail "resetting a network user's password returned HTTP $status"
expect_probe accept "accepts a blocked user right after a password reset" "$radius_secret" lab-locked lab-locked-password-2
# Phones of disabled users retrying must not lock the AP out for everyone: 50
# rejections of disabled users would reach the per-AP limit if they counted there.
for n in 1 2 3 4 5; do
  api POST /api/network-users "{\"username\":\"lab-off-$n\",\"password\":\"lab-off-password-$n\"}"
  off_id="$(json 'print(d["id"])' < "$body")"
  api PATCH "/api/network-users/$off_id" '{"disabled":true}'
  for attempt in $(seq 1 10); do probe "$radius_secret" "lab-off-$n" "lab-off-password-$n" >/dev/null; done
done
expect_probe accept "keeps the AP open after many rejections of disabled users" "$radius_secret" lab-wifi lab-wifi-password-1
api POST "/api/devices/$device_id/radius-secret"
new_secret="$(json 'print(d["secret"])' < "$body")"
expect_probe timeout "stops accepting a rotated-out secret" "$radius_secret" lab-wifi lab-wifi-password-1
expect_probe accept "accepts the rotated secret" "$new_secret" lab-wifi lab-wifi-password-1
api GET /api/radius
json 'assert len(d["clients"])==1 and d["dropped_packets"]>=4, d' < "$body"
! grep -q "$new_secret" "$body" || fail "RADIUS status returned the shared secret"
# Run the AP commands from docs/radius.md step 3 as written, so a guide
# step that uci rejects fails here first. The lab router has no radio, so the
# section is only checked, not brought up (no wifi reload).
guide_ap_cmds="$(python3 - docs/radius.md <<'PY'
import re, sys
text = open(sys.argv[1]).read()
section = text.split("## 3. Configure the AP", 1)[1].split("\n## ", 1)[0]
block = re.search(r"```sh\n(.*?)```", section, re.S).group(1)
print("\n".join(l for l in block.splitlines() if l.strip() != "wifi reload"))
PY
)"
[[ "$guide_ap_cmds" == *"uci commit wireless"* ]] || fail "could not read the AP commands from the setup guide"
guide_ap_cmds="${guide_ap_cmds//<secret from step 2>/$new_secret}"
seed_wifi
docker exec "$router" sh -c "set -e; cp /etc/config/wireless /root/wireless.before-radius; $guide_ap_cmds" || fail "the setup guide's AP commands failed on OpenWrt"
for sec in default_radio0 iot; do
  [[ "$(docker exec "$router" uci get wireless.$sec.encryption)" == wpa2 ]] || fail "the setup guide's AP commands did not switch $sec to WPA2-Enterprise"
  [[ "$(docker exec "$router" uci get wireless.$sec.auth_secret)" == "$new_secret" ]] || fail "the setup guide's AP commands did not set the secret on $sec"
done
[[ "$(docker exec "$router" uci get wireless.uplink.encryption)" == psk2 ]] || fail "the setup guide's AP commands changed a client interface"
docker exec "$router" sh -c "cp /root/wireless.before-radius /etc/config/wireless && rm /root/wireless.before-radius" || fail "the setup guide's undo command failed"
[[ "$(docker exec "$router" uci get wireless.default_radio0.encryption)" == psk2 ]] || fail "the setup guide's undo did not restore the network"
echo "PASS: the setup guide's AP commands run on OpenWrt"
radius_audit="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM audit_events WHERE action='radius.auth_accept'")"
[[ "$radius_audit" == 6 ]] || fail "RADIUS accept audit events: $radius_audit (expected 6)"
leaks="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT details::text FROM audit_events" | grep -c -e lab-wifi-password -e lab-locked-password -e "$new_secret" -e "$radius_secret" || true)"
[[ "$leaks" == 0 ]] || fail "a RADIUS password or secret reached the audit log"
! compose logs --no-color app | grep -q -e lab-wifi-password -e "$new_secret" || fail "a RADIUS password or secret reached the app log"

# EAP-TTLS/PAP with wpa_supplicant's eapol_test, run on the host: requests come from
# the Docker network gateway, so that address is enrolled as a second RADIUS client.
gateway="$(docker network inspect "$network" -f '{{(index .IPAM.Config 0).Gateway}}')"
api POST /api/devices "{\"name\":\"lab-eapol\",\"address\":\"$gateway\"}"
[[ "$status" == 201 ]] || fail "adding the eapol_test client returned HTTP $status"
eapol_device="$(json 'print(d["id"])' < "$body")"
api POST "/api/devices/$eapol_device/radius-secret"
eapol_secret="$(json 'print(d["secret"])' < "$body")"
ttls_conf() { # identity password phase2 domain
  cat > "$work/ttls.conf" <<CONF
network={
  key_mgmt=WPA-EAP
  eap=TTLS
  identity="$1"
  anonymous_identity="anonymous"
  password="$2"
  phase2="$3"
  ca_cert="$work/radius-ca.pem"
  domain_match="$4"
}
CONF
}
expect_ttls() { # success|failure label identity password phase2 [domain]
  ttls_conf "$3" "$4" "$5" "${6:-radius.openmanage.home.arpa}"
  if eapol_test -c "$work/ttls.conf" -a "$app_ip" -s "$eapol_secret" -t 15 > "$work/eapol.log" 2>&1; then
    [[ "$1" == success ]] || fail "EAP-TTLS $2: authentication succeeded unexpectedly"
    grep -q "MPPE keys OK: 1  mismatch: 0" "$work/eapol.log" || fail "EAP-TTLS $2: MPPE keys missing or wrong"
  else
    [[ "$1" == failure ]] || { tail -30 "$work/eapol.log" >&2; fail "EAP-TTLS $2: authentication failed"; }
    grep -q "CTRL-EVENT-EAP-FAILURE" "$work/eapol.log" || fail "EAP-TTLS $2: no EAP failure (timeout?)"
  fi
  echo "PASS: EAP-TTLS $2"
}
expect_ttls success "authenticates a network user and delivers matching MPPE keys" lab-wifi lab-wifi-password-1 "auth=PAP"
expect_ttls failure "rejects a wrong inner password" lab-wifi wrong-password-123 "auth=PAP"
expect_ttls failure "rejects an inner method other than PAP" lab-wifi lab-wifi-password-1 "autheap=MSCHAPV2"
expect_ttls failure "is refused by a client expecting another server name" lab-wifi lab-wifi-password-1 "auth=PAP" other.example
ttls_audit="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT string_agg(details->>'reason', ',' ORDER BY id) FROM audit_events WHERE action='radius.auth_reject' AND details->>'method'='eap-ttls'")"
[[ "$ttls_audit" == "bad_credentials,inner_method_not_pap,tls_failed" ]] || fail "EAP-TTLS reject audit: $ttls_audit"
! compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT details::text FROM audit_events" | grep -q -e lab-wifi-password -e "$eapol_secret" \
  || fail "an EAP-TTLS password or secret reached the audit log"
echo "PASS: EAP-TTLS failures are audited with a reason and no secrets"

# The phone-side checklist, simulated: rejoin, repeated joins, abandoned handshakes
# (a phone toggling Wi-Fi), disable and re-enable, and a password reset.
ttls_conf lab-wifi lab-wifi-password-1 "auth=PAP" radius.openmanage.home.arpa
eapol_test -c "$work/ttls.conf" -a "$app_ip" -s "$eapol_secret" -t 15 -r 3 > "$work/eapol.log" 2>&1 \
  || { tail -30 "$work/eapol.log" >&2; fail "EAP-TTLS reauthentication failed"; }
grep -q "MPPE keys OK: 4  mismatch: 0" "$work/eapol.log" || fail "EAP-TTLS reauthentication: expected 4 joins with matching keys"
echo "PASS: EAP-TTLS rejoins three more times in one run"
for n in $(seq 1 10); do expect_ttls success "join $n of 10 in a row" lab-wifi lab-wifi-password-1 "auth=PAP" >/dev/null; done
echo "PASS: EAP-TTLS accepts 10 joins in a row"
# eapol_test's Calling-Station-Id is its default MAC 02:00:00:00:00:01.
for n in $(seq 1 12); do "$work/radius-probe" -server "$app_ip:1812" -secret "$eapol_secret" -user anonymous -password x -eap -station 02-00-00-00-00-01 >/dev/null; done
expect_ttls success "joins after 12 abandoned handshakes from the same phone" lab-wifi lab-wifi-password-1 "auth=PAP"
for n in $(seq 1 12); do "$work/radius-probe" -server "$app_ip:1812" -secret "$eapol_secret" -user anonymous -password x -eap >/dev/null; done
expect_ttls success "joins after 12 abandoned handshakes without a station id" lab-wifi lab-wifi-password-1 "auth=PAP"
api PATCH "/api/network-users/$wifi_id" '{"disabled":true}'
[[ "$status" == 200 ]] || fail "disabling the network user returned HTTP $status"
for n in $(seq 1 12); do expect_ttls failure "disabled user attempt $n" lab-wifi lab-wifi-password-1 "auth=PAP" >/dev/null; done
echo "PASS: EAP-TTLS rejects a disabled user"
api PATCH "/api/network-users/$wifi_id" '{"disabled":false}'
expect_ttls success "accepts a re-enabled user after 12 rejections" lab-wifi lab-wifi-password-1 "auth=PAP"
api POST "/api/network-users/$wifi_id/password" '{"password":"lab-wifi-password-2"}'
[[ "$status" == 200 ]] || fail "resetting the network user's password returned HTTP $status"
expect_ttls failure "rejects the old password after a reset" lab-wifi lab-wifi-password-1 "auth=PAP"
expect_ttls success "accepts the new password after a reset" lab-wifi lab-wifi-password-2 "auth=PAP"
ttls_reasons="$(compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT string_agg(DISTINCT details->>'reason', ',') FROM audit_events WHERE action='radius.auth_reject' AND details->>'method'='eap-ttls'")"
[[ "$ttls_reasons" == "bad_credentials,disabled,inner_method_not_pap,tls_failed" ]] || fail "EAP-TTLS reject reasons after the checklist: $ttls_reasons"
echo "PASS: EAP-TTLS checklist rejects were audited as disabled or bad_credentials, never eap_session_limit"

api DELETE "/api/devices/$device_id/radius-secret"
[[ "$status" == 200 ]] || fail "removing the RADIUS secret returned HTTP $status"
expect_probe timeout "ignores a device whose secret was removed" "$new_secret" lab-wifi lab-wifi-password-1
fi

# Monitoring scenarios. Clearing this device's history makes it due on the next
# 15-second scheduler poll instead of waiting a full interval.
make_due() { compose exec -T db psql -q -U openmanage -d openmanage -c "DELETE FROM monitoring_checks WHERE device_id='$device_id'" >/dev/null; }
wait_check() { # expected-status label [reason-substring]
  for attempt in $(seq 1 45); do
    api GET "/api/monitoring/history?limit=20"
    if json 'cs=[c for c in d if c["device_id"]==sys.argv[1]]; assert cs and cs[0]["status"]==sys.argv[2] and sys.argv[3].lower() in cs[0]["reason"].lower()' \
        "$device_id" "$1" "${3:-}" < "$body" 2>/dev/null; then
      echo "PASS: monitoring records $2"; return 0
    fi
    sleep 2
  done
  cat "$body" >&2; fail "monitoring did not record '$1' for: $2"
}
api PUT /api/monitoring/settings '{"enabled":true,"interval_seconds":3600}'
[[ "$status" == 200 ]] || fail "enabling monitoring returned HTTP $status"
make_due; wait_check online "a healthy device as online"

if lab_full; then
docker compose --project-name "$project" --env-file "$env_file" restart app >/dev/null
for attempt in $(seq 1 30); do curl --silent --fail "$base_url/api/healthz" >/dev/null 2>&1 && break; sleep 1; done
make_due; wait_check online "checks again after an app restart"
api GET /api/radius
json 'assert d["certificate"]["ca_fingerprint_sha256"]==sys.argv[1], d' "$ca_fp" < "$body"
echo "PASS: RADIUS keeps its certificate across an app restart"
fi

docker exec "$router" rm /etc/dropbear/authorized_keys
make_due; wait_check error "a revoked credential as an error, not offline"
api GET "/api/devices/$device_id"; json 'assert d["status"]!="offline", d' < "$body"
docker cp "$work/mgmt_key.pub" "$router:/etc/dropbear/authorized_keys"
docker exec "$router" sh -c "chown root:root /etc/dropbear/authorized_keys && chmod 600 /etc/dropbear/authorized_keys"

docker exec "$router" sh -c 'rm -f /etc/dropbear/dropbear_ed25519_host_key && dropbearkey -t ed25519 -f /etc/dropbear/dropbear_ed25519_host_key >/dev/null && /etc/init.d/dropbear restart'
sleep 2
make_due; wait_check error "a changed host key as an error" "host-key"

docker stop "$router" >/dev/null
make_due; wait_check offline "an outage as offline"

echo "All OpenWrt lab tests passed ($lab_suite suite)."
