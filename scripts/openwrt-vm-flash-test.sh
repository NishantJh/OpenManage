#!/usr/bin/env bash
set -Eeuo pipefail

# Flashes a real OpenWrt x86-64 VM (QEMU) through OpenManage's firmware upgrade and checks
# the post-reboot results, which a container cannot show. OpenManage and PostgreSQL run in
# Docker as in scripts/openwrt-lab-test.sh. The VM boots OLD_VERSION and is upgraded to
# NEW_VERSION with the official image from downloads.openwrt.org; scripts/openwrt-vm/asu.py
# stands in for the ASU build server and hands that image out. Needs sudo (tap device),
# qemu-system-x86_64, docker and internet access. Nothing here touches real devices.
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

for tool in docker curl python3 ssh-keygen ssh-keyscan qemu-system-x86_64 sudo gunzip sha256sum; do
  command -v "$tool" >/dev/null || { echo "ERROR: $tool is required" >&2; exit 2; }
done
docker compose version >/dev/null
test -x /usr/local/sbin/openmanage-vm-net || { echo "ERROR: /usr/local/sbin/openmanage-vm-net is not installed" >&2; exit 2; }

old_version="${OPENWRT_OLD_VERSION:-24.10.3}"
new_version="${OPENWRT_NEW_VERSION:-24.10.4}"
mirror="${OPENWRT_MIRROR:-https://downloads.openwrt.org}"
image_suffix="x86-64-generic-squashfs-combined.img.gz"
project="openmanage-vm-${GITHUB_RUN_ID:-local}-$$"
port="${OPENMANAGE_LAB_PORT:-18082}"
asu_port=18090
serial_port=14555
vm_ip="192.168.1.1"
tap="om-vmtap" # Must match TAP in scripts/openmanage-vm-net-helper.sh.
base_url="http://127.0.0.1:${port}"
work="$(mktemp -d)"
env_file="$work/env"
cookie_jar="$work/cookies"
body="$work/body"
qemu_pid=""
asu_pid=""
compose() { docker compose --project-name "$project" --env-file "$env_file" -f compose.yaml "$@"; }
fail() { echo "ERROR: $*" >&2; exit 1; }

# These values are interpolated into download paths and filenames below. Accept only
# stable numeric release versions so workflow_dispatch inputs cannot escape $work.
release_version_re='^[0-9]+\.[0-9]+(\.[0-9]+)?json() { python3 -c "import json,sys; d=json.load(sys.stdin); $1" "${@:2}"; }
cleanup() {
  status=$?
  if [[ $status != 0 ]]; then
    echo "---- VM console ----"; tail -n 60 "$work/serial.log" 2>/dev/null || true
    echo "---- stand-in build server ----"; tail -n 30 "$work/asu.log" 2>/dev/null || true
    echo "---- OpenManage ----"; compose logs --no-color --tail 80 app 2>/dev/null || true
  fi
  [[ -n "$qemu_pid" ]] && kill "$qemu_pid" 2>/dev/null || true
  [[ -n "$asu_pid" ]] && kill "$asu_pid" 2>/dev/null || true
  compose down --volumes --remove-orphans >/dev/null 2>&1 || true
  sudo /usr/local/sbin/openmanage-vm-net cleanup || true
  rm -rf "$work"
}
trap cleanup EXIT

# --- Images -------------------------------------------------------------------------------
fetch_image() { # version -> path of the verified .img.gz
  local version="$1" dir="$work/dl-$1" name="openwrt-$1-$image_suffix"
  mkdir -p "$dir"
  local url="$mirror/releases/$version/targets/x86/64"
  curl --silent --show-error --fail --location -o "$dir/$name" "$url/$name" || fail "could not download $url/$name"
  curl --silent --show-error --fail --location -o "$dir/sha256sums" "$url/sha256sums" || fail "could not download $url/sha256sums"
  (cd "$dir" && grep " \*\?$name\$" sha256sums | sed 's/ \*/  /' | sha256sum -c --status) || fail "$name does not match the published sha256sums"
  echo "$dir/$name"
}
echo "Downloading OpenWrt $old_version and $new_version ..."
old_gz="$(fetch_image "$old_version")"
new_gz="$(fetch_image "$new_version")"
disk="$work/disk.img"
gunzip -c "$old_gz" > "$disk" || [[ $? == 2 ]] # gzip warns about trailing zeros in OpenWrt images
echo "PASS: both images match the published checksums"

# --- Network and VM -----------------------------------------------------------------------
sudo /usr/local/sbin/openmanage-vm-net setup

# Use KVM only when the runner account already has access. Never chmod /dev/kvm
# world-writable from CI; TCG remains the safe, slower fallback.
accel=(-machine accel=tcg -cpu max)
if [[ -w /dev/kvm ]]; then
  accel=(-machine accel=kvm -cpu host)
fi
echo "Booting OpenWrt $old_version (${accel[*]}) ..."
qemu-system-x86_64 "${accel[@]}" -m 1024 -smp 2 -display none \
  -drive "file=$disk,format=raw,if=virtio" \
  -netdev "tap,id=n0,ifname=$tap,script=no,downscript=no" -device virtio-net-pci,netdev=n0 \
  -serial "tcp:127.0.0.1:$serial_port,server=on,wait=off" > "$work/qemu.log" 2>&1 &
qemu_pid=$!

ssh-keygen -q -t ed25519 -N '' -C openmanage-vm -f "$work/mgmt_key"
root_password="$(python3 -c 'import secrets; print(secrets.token_urlsafe(18))')"
cat > "$work/setup.sh" <<EOF
printf '%s\n%s\n' '$root_password' '$root_password' | passwd root
mkdir -p /etc/dropbear && echo '$(cat "$work/mgmt_key.pub")' > /etc/dropbear/authorized_keys && chmod 600 /etc/dropbear/authorized_keys
EOF
python3 scripts/openwrt-vm/console.py "$serial_port" "$work/setup.sh" > "$work/serial.log" || { tail -n 40 "$work/serial.log"; fail "could not set up the VM through its console"; }
for attempt in $(seq 1 60); do
  host_fp="$(ssh-keyscan -T 3 -t ed25519 "$vm_ip" 2>/dev/null | ssh-keygen -lf - 2>/dev/null | awk '{print $2}')" || true
  [[ "$host_fp" == SHA256:* ]] && break
  [[ "$attempt" == 60 ]] && fail "the VM does not answer SSH at $vm_ip"
  sleep 2
done
vm_ssh() { ssh -i "$work/mgmt_key" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 "root@$vm_ip" "$@"; }
[[ "$(vm_ssh '. /etc/openwrt_release; echo $DISTRIB_RELEASE')" == "$old_version" ]] || fail "the VM does not run OpenWrt $old_version"
echo "PASS: OpenWrt $old_version is running at $vm_ip and reachable over SSH"

# --- Stand-in build server ----------------------------------------------------------------
# The image handed out is the official one. Reachable from the app container through the
# gateway of the compose network, which only exists once the stack is up.
cat > "$env_file" <<EOF
POSTGRES_PASSWORD=lab-db-password
OPENMANAGE_ADMIN_USERNAME=admin
OPENMANAGE_ADMIN_PASSWORD=lab-admin-password-123
OPENMANAGE_COOKIE_SECURE=false
OPENMANAGE_ENCRYPTION_KEY=$(python3 -c 'import base64,secrets; print(base64.b64encode(secrets.token_bytes(32)).decode())')
OPENMANAGE_PORT=127.0.0.1:$port
EOF
echo "Starting disposable OpenManage stack on 127.0.0.1:$port ..."
if [[ "${OPENMANAGE_LAB_SKIP_BUILD:-0}" == 1 ]]; then compose up -d; else compose up -d --build; fi
for attempt in $(seq 1 60); do
  curl --silent --fail "$base_url/api/healthz" >/dev/null 2>&1 && break
  [[ "$attempt" == 60 ]] && fail "OpenManage did not become healthy"
  sleep 2
done
gateway="$(docker network inspect "${project}_default" -f '{{(index .IPAM.Config 0).Gateway}}')"
[[ -n "$gateway" ]] || fail "could not determine the compose network gateway"
python3 scripts/openwrt-vm/asu.py "$asu_port" "$new_gz" "$new_version" "$old_version" "http://$gateway:$asu_port" 2> "$work/asu.log" &
asu_pid=$!
for attempt in $(seq 1 20); do curl --silent --fail "http://127.0.0.1:$asu_port/json/v1/overview.json" >/dev/null && break; sleep 0.5; done

# --- OpenManage ---------------------------------------------------------------------------
status="$(curl --silent -o "$body" -w '%{http_code}' -c "$cookie_jar" -H 'Content-Type: application/json' \
  --data '{"username":"admin","password":"lab-admin-password-123"}' "$base_url/api/auth/login")"
[[ "$status" == 200 ]] || fail "login returned HTTP $status"
csrf="$(json 'print(d["csrf_token"])' < "$body")"
api() { # method path [json-body] -> sets $status, response in $body
  local args=(--silent -o "$body" -w '%{http_code}' -X "$1" -b "$cookie_jar" -H "X-CSRF-Token: $csrf")
  [[ $# -ge 3 ]] && args+=(-H 'Content-Type: application/json' --data "$3")
  status="$(curl "${args[@]}" "$base_url$2")"
}
expect() { # http-status label
  [[ "$status" == "$1" ]] || { cat "$body" >&2; fail "$2: HTTP $status (expected $1)"; }
}
pinned_backups() { compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM device_backups WHERE pinned"; }

api POST /api/devices "{\"name\":\"vm-ap\",\"address\":\"$vm_ip\",\"model\":\"x86-64\",\"firmware\":\"OpenWrt\"}"
expect 201 "device creation"
device_id="$(json 'print(d["id"])' < "$body")"
api POST "/api/devices/$device_id/enroll" "$(python3 -c 'import json,sys; print(json.dumps({"username":"root","private_key":open(sys.argv[1]).read(),"expected_fingerprint":sys.argv[2]}))' "$work/mgmt_key" "$host_fp")"
expect 200 "enrollment"
api POST "/api/devices/$device_id/firmware-inventory"
expect 200 "firmware inventory"
json 'm=d["inventory"]["manifest"]; assert m["release"]==sys.argv[1] and m["rom_known"] and m["package_manager"]=="opkg", m' "$old_version" < "$body"
echo "PASS: the VM is enrolled and its inventory reads OpenWrt $old_version"

# --- Package install ----------------------------------------------------------------------
# A small third-party package, as a theme would be: registered, reviewed, confirmed and
# installed from the app BEFORE the flash, so the upgrade has a third-party package to report on.
python3 - "$work/om-test.ipk" <<'PY'
import gzip, io, sys, tarfile

def tgz(entries):
    raw = io.BytesIO()
    with tarfile.open(fileobj=raw, mode="w", format=tarfile.USTAR_FORMAT) as t:
        for name, data, mode in entries:
            info = tarfile.TarInfo(name)
            if data is None:  # a directory entry, as in real packages
                info.type, info.mode, info.mtime = tarfile.DIRTYPE, mode, 0
                t.addfile(info)
                continue
            info.size, info.mode, info.mtime = len(data), mode, 0
            t.addfile(info, io.BytesIO(data))
    return gzip.compress(raw.getvalue(), mtime=0)

control = b"Package: om-test-pkg\nVersion: 1.0-r1\nArchitecture: all\nDescription: OpenManage install test\nDepends: libc\n"
postinst = b"#!/bin/sh\ntouch /etc/om-test-pkg.installed\nexit 0\n"
outer = tgz([
    ("./debian-binary", b"2.0\n", 0o644),
    ("./data.tar.gz", tgz([("./", None, 0o755), ("./usr/", None, 0o755), ("./usr/share/", None, 0o755), ("./usr/share/om-test/", None, 0o755), ("./usr/share/om-test/hello", b"hello\n", 0o644)]), 0o644),
    ("./control.tar.gz", tgz([("./control", control, 0o644), ("./postinst", postinst, 0o755)]), 0o644),
])
open(sys.argv[1], "wb").write(outer)
PY
pkg_hash="$(sha256sum "$work/om-test.ipk" | cut -d' ' -f1)"
status="$(curl --silent -o "$body" -w '%{http_code}' -X POST -b "$cookie_jar" -H "X-CSRF-Token: $csrf" -F "file=@$work/om-test.ipk" "$base_url/api/package-sources")"
expect 201 "registering the package"
source_id="$(json 'print(d["id"])' < "$body")"
json 'assert d["status"]=="pending" and d["name"]=="om-test-pkg" and d["sha256"]==sys.argv[1] and [s["name"] for s in d["info"]["scripts"]]==["postinst"], d' "$pkg_hash" < "$body"
api POST "/api/devices/$device_id/package-installs" "{\"source_id\":$source_id,\"confirm_name\":\"vm-ap\",\"acknowledge_scripts\":true}"
expect 404 "an unconfirmed package must not install"
api POST "/api/package-sources/$source_id/confirm" "{\"sha256\":\"$pkg_hash\"}"
expect 200 "confirming the package"
api POST "/api/devices/$device_id/package-installs" "{\"source_id\":$source_id,\"confirm_name\":\"wrong\",\"acknowledge_scripts\":true}"
expect 400 "a wrong device name must not install"
vm_ssh 'test ! -e /etc/om-test-pkg.installed' || fail "the package was installed before it was asked for"
api POST "/api/devices/$device_id/package-installs" "{\"source_id\":$source_id,\"confirm_name\":\"vm-ap\",\"acknowledge_scripts\":true}"
expect 202 "installing the package"
wait_install() { # waits until the newest install is no longer running; leaves the list in $body
  for _ in $(seq 1 60); do
    api GET "/api/devices/$device_id/package-installs"
    [[ "$status" == 200 ]] || { cat "$body" >&2; fail "listing package installs returned HTTP $status"; }
    [[ "$(json 'print(d[0]["status"])' < "$body")" != running ]] && return 0
    sleep 2
  done
  cat "$body" >&2; fail "the package install did not finish"
}
wait_install
echo "---- install result ----"; json 'import pprint; pprint.pprint(d[0])' < "$body"
json 'assert d[0]["status"]=="done" and all(c["status"]=="ok" for c in d[0]["checks"]), d[0]' < "$body" || fail "the package install did not pass every check"
vm_ssh 'opkg list-installed om-test-pkg | grep -q "om-test-pkg - 1.0-r1"' || fail "the VM does not list om-test-pkg 1.0-r1"
vm_ssh 'test -e /usr/share/om-test/hello' || { vm_ssh 'opkg files om-test-pkg; ls -la /usr/share/om-test /etc/om-test-pkg.installed 2>&1; cat /usr/lib/opkg/info/om-test-pkg.control /usr/lib/opkg/info/om-test-pkg.list 2>&1' >&2; fail "the package's data file was not installed"; }
vm_ssh 'test -e /etc/om-test-pkg.installed' || { vm_ssh 'ls -la /usr/lib/opkg/info/ | grep om-test; cat /usr/lib/opkg/info/om-test-pkg.postinst 2>&1' >&2; fail "the package's postinst did not run"; }
vm_ssh 'test ! -e /tmp/.om-pkg' || fail "the staged package file was left on the VM"
echo "PASS: a confirmed package was installed from the app and verified on the VM"
api POST "/api/devices/$device_id/package-installs" "{\"source_id\":$source_id,\"confirm_name\":\"vm-ap\",\"acknowledge_scripts\":true}"
expect 202 "installing the same version again"
wait_install
json 'assert d[0]["status"]=="failed" and any(c["name"]=="already installed" and c["status"]=="failed" for c in d[0]["checks"]), d[0]' < "$body" || fail "installing the same version again must be refused by the pre-checks"
echo "PASS: the same version is refused by the pre-checks"

api PUT /api/firmware/settings "{\"build_server_enabled\":true,\"build_server_url\":\"http://$gateway:$asu_port\"}"
expect 200 "firmware settings"
api GET "/api/devices/$device_id/firmware-plan?version=$new_version"
expect 200 "upgrade plan"
json 'p=d["plan"]; assert p["profile"]=="generic" and not p["blockers"], p' < "$body"

wait_upgrade() { # [rounds]: waits until the newest job is neither preparing, flashing nor verifying; leaves the list in $body
  for _ in $(seq 1 "${1:-60}"); do
    api GET "/api/devices/$device_id/firmware-upgrades"
    [[ "$status" == 200 ]] || { cat "$body" >&2; fail "listing firmware upgrades returned HTTP $status"; }
    case "$(json 'print(d[0]["status"])' < "$body")" in preparing|flashing|verifying) ;; *) return 0 ;; esac
    sleep 5
  done
  cat "$body" >&2; fail "the firmware upgrade did not settle"
}

api POST "/api/devices/$device_id/firmware-upgrades" "{\"version\":\"$new_version\"}"
expect 202 "preparing the upgrade"
upgrade_id="$(json 'print(d["id"])' < "$body")"
wait_upgrade 120
json 'u=d[0]; assert u["status"]=="ready" and u["backup_id"] and u["image_size"]>1000000, u' < "$body" || { cat "$body" >&2; fail "the upgrade did not become ready"; }
[[ "$(pinned_backups)" == 1 ]] || fail "a ready upgrade must hold exactly one pinned backup"
vm_ssh 'sysupgrade -T /tmp/.om-firmware/image.bin' || fail "the VM's own sysupgrade -T rejects the staged official image"
echo "PASS: the official $new_version image is built, hash-checked, staged, and accepted by the VM's sysupgrade -T"

# --- Flash --------------------------------------------------------------------------------
boot_before="$(vm_ssh 'cat /proc/sys/kernel/random/boot_id')"
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/flash" '{"confirm_name":"vm-ap","acknowledge_warnings":true}'
expect 202 "starting the flash"
echo "Flash sent; waiting for the VM to restart and OpenManage to verify it ..."
wait_upgrade 240
echo "---- result ----"; json 'import pprint; u=d[0]; pprint.pprint({k: u[k] for k in ("status","detail","result")})' < "$body"
# The package from outside the official feeds is not in the new image, so the upgrade ends
# with exactly one warning, which names the confirmed source that could restore it.
json 'u=d[0]; assert u["status"]=="done_with_warnings" and u["flash_sent_at"], u' < "$body" || fail "the upgraded VM did not finish with exactly the expected warning"
json 'u=d[0]; w=[c for c in u["result"] if c["status"]!="ok"]; assert len(w)==1 and w[0]["name"]=="Third-party packages" and "om-test-pkg can be reinstalled from source" in w[0]["detail"] and "Nothing was reinstalled" in w[0]["detail"], u["result"]' < "$body" || fail "the post-reboot checks are not as expected"
boot_after="$(vm_ssh 'cat /proc/sys/kernel/random/boot_id')"
[[ "$boot_before" != "$boot_after" ]] || fail "the VM did not restart"
[[ "$(vm_ssh '. /etc/openwrt_release; echo $DISTRIB_RELEASE')" == "$new_version" ]] || fail "the VM does not run OpenWrt $new_version"
vm_ssh 'test ! -e /tmp/.om-firmware' || fail "the staged image survived the restart"
echo "PASS: the VM restarted into OpenWrt $new_version and every post-reboot check passed"

# --- After ---------------------------------------------------------------------------------
[[ "$(pinned_backups)" == 1 ]] || fail "the backup must stay pinned until the result is acknowledged"
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/acknowledge"
expect 200 "acknowledge"
[[ "$(pinned_backups)" == 0 ]] || fail "acknowledging left the backup pinned"
api POST "/api/devices/$device_id/firmware-inventory"
expect 200 "firmware inventory after the upgrade"
json 'assert d["inventory"]["manifest"]["release"]==sys.argv[1], d["inventory"]["manifest"]["release"]' "$new_version" < "$body"
echo "PASS: the backup is released on acknowledge and the device reads as OpenWrt $new_version"
# --- Reinstall after the flash ---------------------------------------------------------------
# Nothing was reinstalled by the flash; the app only reports, and an administrator installs.
vm_ssh 'test ! -e /etc/om-test-pkg.installed' || fail "the flash must not have reinstalled the package by itself"
api GET "/api/devices/$device_id/package-reinstalls"
expect 200 "package reinstall candidates"
json 'assert len(d)==1 and d[0]["name"]=="om-test-pkg" and d[0]["source_id"]==int(sys.argv[1]) and d[0]["version"]=="1.0-r1", d' "$source_id" < "$body" || fail "the reinstall candidates are not as expected"
api POST "/api/devices/$device_id/package-installs" "{\"source_id\":$source_id,\"confirm_name\":\"vm-ap\",\"acknowledge_scripts\":true}"
expect 202 "reinstalling the package"
wait_install
json 'assert d[0]["status"]=="done" and all(c["status"]=="ok" for c in d[0]["checks"]), d[0]' < "$body" || fail "the reinstall did not pass every check"
vm_ssh 'opkg list-installed om-test-pkg | grep -q "om-test-pkg - 1.0-r1" && test -e /etc/om-test-pkg.installed' || fail "the package is not back on the VM"
echo "PASS: after the flash the package was reported missing with its source, then reinstalled by an administrator"
echo "All VM flash checks passed."

[[ "$old_version" =~ $release_version_re ]] || fail "invalid old_version; use a stable release such as 24.10.3"
[[ "$new_version" =~ $release_version_re ]] || fail "invalid new_version; use a stable release such as 24.10.4"
[[ "$old_version" != "$new_version" ]] || fail "old_version and new_version must be different"
json() { python3 -c "import json,sys; d=json.load(sys.stdin); $1" "${@:2}"; }
cleanup() {
  status=$?
  if [[ $status != 0 ]]; then
    echo "---- VM console ----"; tail -n 60 "$work/serial.log" 2>/dev/null || true
    echo "---- stand-in build server ----"; tail -n 30 "$work/asu.log" 2>/dev/null || true
    echo "---- OpenManage ----"; compose logs --no-color --tail 80 app 2>/dev/null || true
  fi
  [[ -n "$qemu_pid" ]] && kill "$qemu_pid" 2>/dev/null || true
  [[ -n "$asu_pid" ]] && kill "$asu_pid" 2>/dev/null || true
  compose down --volumes --remove-orphans >/dev/null 2>&1 || true
  sudo /usr/local/sbin/openmanage-vm-net cleanup || true
  rm -rf "$work"
}
trap cleanup EXIT

# --- Images -------------------------------------------------------------------------------
fetch_image() { # version -> path of the verified .img.gz
  local version="$1" dir="$work/dl-$1" name="openwrt-$1-$image_suffix"
  mkdir -p "$dir"
  local url="$mirror/releases/$version/targets/x86/64"
  curl --silent --show-error --fail --location -o "$dir/$name" "$url/$name" || fail "could not download $url/$name"
  curl --silent --show-error --fail --location -o "$dir/sha256sums" "$url/sha256sums" || fail "could not download $url/sha256sums"
  (cd "$dir" && grep " \*\?$name\$" sha256sums | sed 's/ \*/  /' | sha256sum -c --status) || fail "$name does not match the published sha256sums"
  echo "$dir/$name"
}
echo "Downloading OpenWrt $old_version and $new_version ..."
old_gz="$(fetch_image "$old_version")"
new_gz="$(fetch_image "$new_version")"
disk="$work/disk.img"
gunzip -c "$old_gz" > "$disk" || [[ $? == 2 ]] # gzip warns about trailing zeros in OpenWrt images
echo "PASS: both images match the published checksums"

# --- Network and VM -----------------------------------------------------------------------
sudo /usr/local/sbin/openmanage-vm-net setup

# Use KVM only when the runner account already has access. Never chmod /dev/kvm
# world-writable from CI; TCG remains the safe, slower fallback.
accel=(-machine accel=tcg -cpu max)
if [[ -w /dev/kvm ]]; then
  accel=(-machine accel=kvm -cpu host)
fi
echo "Booting OpenWrt $old_version (${accel[*]}) ..."
qemu-system-x86_64 "${accel[@]}" -m 1024 -smp 2 -display none \
  -drive "file=$disk,format=raw,if=virtio" \
  -netdev "tap,id=n0,ifname=$tap,script=no,downscript=no" -device virtio-net-pci,netdev=n0 \
  -serial "tcp:127.0.0.1:$serial_port,server=on,wait=off" > "$work/qemu.log" 2>&1 &
qemu_pid=$!

ssh-keygen -q -t ed25519 -N '' -C openmanage-vm -f "$work/mgmt_key"
root_password="$(python3 -c 'import secrets; print(secrets.token_urlsafe(18))')"
cat > "$work/setup.sh" <<EOF
printf '%s\n%s\n' '$root_password' '$root_password' | passwd root
mkdir -p /etc/dropbear && echo '$(cat "$work/mgmt_key.pub")' > /etc/dropbear/authorized_keys && chmod 600 /etc/dropbear/authorized_keys
EOF
python3 scripts/openwrt-vm/console.py "$serial_port" "$work/setup.sh" > "$work/serial.log" || { tail -n 40 "$work/serial.log"; fail "could not set up the VM through its console"; }
for attempt in $(seq 1 60); do
  host_fp="$(ssh-keyscan -T 3 -t ed25519 "$vm_ip" 2>/dev/null | ssh-keygen -lf - 2>/dev/null | awk '{print $2}')" || true
  [[ "$host_fp" == SHA256:* ]] && break
  [[ "$attempt" == 60 ]] && fail "the VM does not answer SSH at $vm_ip"
  sleep 2
done
vm_ssh() { ssh -i "$work/mgmt_key" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 "root@$vm_ip" "$@"; }
[[ "$(vm_ssh '. /etc/openwrt_release; echo $DISTRIB_RELEASE')" == "$old_version" ]] || fail "the VM does not run OpenWrt $old_version"
echo "PASS: OpenWrt $old_version is running at $vm_ip and reachable over SSH"

# --- Stand-in build server ----------------------------------------------------------------
# The image handed out is the official one. Reachable from the app container through the
# gateway of the compose network, which only exists once the stack is up.
cat > "$env_file" <<EOF
POSTGRES_PASSWORD=lab-db-password
OPENMANAGE_ADMIN_USERNAME=admin
OPENMANAGE_ADMIN_PASSWORD=lab-admin-password-123
OPENMANAGE_COOKIE_SECURE=false
OPENMANAGE_ENCRYPTION_KEY=$(python3 -c 'import base64,secrets; print(base64.b64encode(secrets.token_bytes(32)).decode())')
OPENMANAGE_PORT=127.0.0.1:$port
EOF
echo "Starting disposable OpenManage stack on 127.0.0.1:$port ..."
if [[ "${OPENMANAGE_LAB_SKIP_BUILD:-0}" == 1 ]]; then compose up -d; else compose up -d --build; fi
for attempt in $(seq 1 60); do
  curl --silent --fail "$base_url/api/healthz" >/dev/null 2>&1 && break
  [[ "$attempt" == 60 ]] && fail "OpenManage did not become healthy"
  sleep 2
done
gateway="$(docker network inspect "${project}_default" -f '{{(index .IPAM.Config 0).Gateway}}')"
[[ -n "$gateway" ]] || fail "could not determine the compose network gateway"
python3 scripts/openwrt-vm/asu.py "$asu_port" "$new_gz" "$new_version" "$old_version" "http://$gateway:$asu_port" 2> "$work/asu.log" &
asu_pid=$!
for attempt in $(seq 1 20); do curl --silent --fail "http://127.0.0.1:$asu_port/json/v1/overview.json" >/dev/null && break; sleep 0.5; done

# --- OpenManage ---------------------------------------------------------------------------
status="$(curl --silent -o "$body" -w '%{http_code}' -c "$cookie_jar" -H 'Content-Type: application/json' \
  --data '{"username":"admin","password":"lab-admin-password-123"}' "$base_url/api/auth/login")"
[[ "$status" == 200 ]] || fail "login returned HTTP $status"
csrf="$(json 'print(d["csrf_token"])' < "$body")"
api() { # method path [json-body] -> sets $status, response in $body
  local args=(--silent -o "$body" -w '%{http_code}' -X "$1" -b "$cookie_jar" -H "X-CSRF-Token: $csrf")
  [[ $# -ge 3 ]] && args+=(-H 'Content-Type: application/json' --data "$3")
  status="$(curl "${args[@]}" "$base_url$2")"
}
expect() { # http-status label
  [[ "$status" == "$1" ]] || { cat "$body" >&2; fail "$2: HTTP $status (expected $1)"; }
}
pinned_backups() { compose exec -T db psql -U openmanage -d openmanage -tAc "SELECT count(*) FROM device_backups WHERE pinned"; }

api POST /api/devices "{\"name\":\"vm-ap\",\"address\":\"$vm_ip\",\"model\":\"x86-64\",\"firmware\":\"OpenWrt\"}"
expect 201 "device creation"
device_id="$(json 'print(d["id"])' < "$body")"
api POST "/api/devices/$device_id/enroll" "$(python3 -c 'import json,sys; print(json.dumps({"username":"root","private_key":open(sys.argv[1]).read(),"expected_fingerprint":sys.argv[2]}))' "$work/mgmt_key" "$host_fp")"
expect 200 "enrollment"
api POST "/api/devices/$device_id/firmware-inventory"
expect 200 "firmware inventory"
json 'm=d["inventory"]["manifest"]; assert m["release"]==sys.argv[1] and m["rom_known"] and m["package_manager"]=="opkg", m' "$old_version" < "$body"
echo "PASS: the VM is enrolled and its inventory reads OpenWrt $old_version"

# --- Package install ----------------------------------------------------------------------
# A small third-party package, as a theme would be: registered, reviewed, confirmed and
# installed from the app BEFORE the flash, so the upgrade has a third-party package to report on.
python3 - "$work/om-test.ipk" <<'PY'
import gzip, io, sys, tarfile

def tgz(entries):
    raw = io.BytesIO()
    with tarfile.open(fileobj=raw, mode="w", format=tarfile.USTAR_FORMAT) as t:
        for name, data, mode in entries:
            info = tarfile.TarInfo(name)
            if data is None:  # a directory entry, as in real packages
                info.type, info.mode, info.mtime = tarfile.DIRTYPE, mode, 0
                t.addfile(info)
                continue
            info.size, info.mode, info.mtime = len(data), mode, 0
            t.addfile(info, io.BytesIO(data))
    return gzip.compress(raw.getvalue(), mtime=0)

control = b"Package: om-test-pkg\nVersion: 1.0-r1\nArchitecture: all\nDescription: OpenManage install test\nDepends: libc\n"
postinst = b"#!/bin/sh\ntouch /etc/om-test-pkg.installed\nexit 0\n"
outer = tgz([
    ("./debian-binary", b"2.0\n", 0o644),
    ("./data.tar.gz", tgz([("./", None, 0o755), ("./usr/", None, 0o755), ("./usr/share/", None, 0o755), ("./usr/share/om-test/", None, 0o755), ("./usr/share/om-test/hello", b"hello\n", 0o644)]), 0o644),
    ("./control.tar.gz", tgz([("./control", control, 0o644), ("./postinst", postinst, 0o755)]), 0o644),
])
open(sys.argv[1], "wb").write(outer)
PY
pkg_hash="$(sha256sum "$work/om-test.ipk" | cut -d' ' -f1)"
status="$(curl --silent -o "$body" -w '%{http_code}' -X POST -b "$cookie_jar" -H "X-CSRF-Token: $csrf" -F "file=@$work/om-test.ipk" "$base_url/api/package-sources")"
expect 201 "registering the package"
source_id="$(json 'print(d["id"])' < "$body")"
json 'assert d["status"]=="pending" and d["name"]=="om-test-pkg" and d["sha256"]==sys.argv[1] and [s["name"] for s in d["info"]["scripts"]]==["postinst"], d' "$pkg_hash" < "$body"
api POST "/api/devices/$device_id/package-installs" "{\"source_id\":$source_id,\"confirm_name\":\"vm-ap\",\"acknowledge_scripts\":true}"
expect 404 "an unconfirmed package must not install"
api POST "/api/package-sources/$source_id/confirm" "{\"sha256\":\"$pkg_hash\"}"
expect 200 "confirming the package"
api POST "/api/devices/$device_id/package-installs" "{\"source_id\":$source_id,\"confirm_name\":\"wrong\",\"acknowledge_scripts\":true}"
expect 400 "a wrong device name must not install"
vm_ssh 'test ! -e /etc/om-test-pkg.installed' || fail "the package was installed before it was asked for"
api POST "/api/devices/$device_id/package-installs" "{\"source_id\":$source_id,\"confirm_name\":\"vm-ap\",\"acknowledge_scripts\":true}"
expect 202 "installing the package"
wait_install() { # waits until the newest install is no longer running; leaves the list in $body
  for _ in $(seq 1 60); do
    api GET "/api/devices/$device_id/package-installs"
    [[ "$status" == 200 ]] || { cat "$body" >&2; fail "listing package installs returned HTTP $status"; }
    [[ "$(json 'print(d[0]["status"])' < "$body")" != running ]] && return 0
    sleep 2
  done
  cat "$body" >&2; fail "the package install did not finish"
}
wait_install
echo "---- install result ----"; json 'import pprint; pprint.pprint(d[0])' < "$body"
json 'assert d[0]["status"]=="done" and all(c["status"]=="ok" for c in d[0]["checks"]), d[0]' < "$body" || fail "the package install did not pass every check"
vm_ssh 'opkg list-installed om-test-pkg | grep -q "om-test-pkg - 1.0-r1"' || fail "the VM does not list om-test-pkg 1.0-r1"
vm_ssh 'test -e /usr/share/om-test/hello' || { vm_ssh 'opkg files om-test-pkg; ls -la /usr/share/om-test /etc/om-test-pkg.installed 2>&1; cat /usr/lib/opkg/info/om-test-pkg.control /usr/lib/opkg/info/om-test-pkg.list 2>&1' >&2; fail "the package's data file was not installed"; }
vm_ssh 'test -e /etc/om-test-pkg.installed' || { vm_ssh 'ls -la /usr/lib/opkg/info/ | grep om-test; cat /usr/lib/opkg/info/om-test-pkg.postinst 2>&1' >&2; fail "the package's postinst did not run"; }
vm_ssh 'test ! -e /tmp/.om-pkg' || fail "the staged package file was left on the VM"
echo "PASS: a confirmed package was installed from the app and verified on the VM"
api POST "/api/devices/$device_id/package-installs" "{\"source_id\":$source_id,\"confirm_name\":\"vm-ap\",\"acknowledge_scripts\":true}"
expect 202 "installing the same version again"
wait_install
json 'assert d[0]["status"]=="failed" and any(c["name"]=="already installed" and c["status"]=="failed" for c in d[0]["checks"]), d[0]' < "$body" || fail "installing the same version again must be refused by the pre-checks"
echo "PASS: the same version is refused by the pre-checks"

api PUT /api/firmware/settings "{\"build_server_enabled\":true,\"build_server_url\":\"http://$gateway:$asu_port\"}"
expect 200 "firmware settings"
api GET "/api/devices/$device_id/firmware-plan?version=$new_version"
expect 200 "upgrade plan"
json 'p=d["plan"]; assert p["profile"]=="generic" and not p["blockers"], p' < "$body"

wait_upgrade() { # [rounds]: waits until the newest job is neither preparing, flashing nor verifying; leaves the list in $body
  for _ in $(seq 1 "${1:-60}"); do
    api GET "/api/devices/$device_id/firmware-upgrades"
    [[ "$status" == 200 ]] || { cat "$body" >&2; fail "listing firmware upgrades returned HTTP $status"; }
    case "$(json 'print(d[0]["status"])' < "$body")" in preparing|flashing|verifying) ;; *) return 0 ;; esac
    sleep 5
  done
  cat "$body" >&2; fail "the firmware upgrade did not settle"
}

api POST "/api/devices/$device_id/firmware-upgrades" "{\"version\":\"$new_version\"}"
expect 202 "preparing the upgrade"
upgrade_id="$(json 'print(d["id"])' < "$body")"
wait_upgrade 120
json 'u=d[0]; assert u["status"]=="ready" and u["backup_id"] and u["image_size"]>1000000, u' < "$body" || { cat "$body" >&2; fail "the upgrade did not become ready"; }
[[ "$(pinned_backups)" == 1 ]] || fail "a ready upgrade must hold exactly one pinned backup"
vm_ssh 'sysupgrade -T /tmp/.om-firmware/image.bin' || fail "the VM's own sysupgrade -T rejects the staged official image"
echo "PASS: the official $new_version image is built, hash-checked, staged, and accepted by the VM's sysupgrade -T"

# --- Flash --------------------------------------------------------------------------------
boot_before="$(vm_ssh 'cat /proc/sys/kernel/random/boot_id')"
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/flash" '{"confirm_name":"vm-ap","acknowledge_warnings":true}'
expect 202 "starting the flash"
echo "Flash sent; waiting for the VM to restart and OpenManage to verify it ..."
wait_upgrade 240
echo "---- result ----"; json 'import pprint; u=d[0]; pprint.pprint({k: u[k] for k in ("status","detail","result")})' < "$body"
# The package from outside the official feeds is not in the new image, so the upgrade ends
# with exactly one warning, which names the confirmed source that could restore it.
json 'u=d[0]; assert u["status"]=="done_with_warnings" and u["flash_sent_at"], u' < "$body" || fail "the upgraded VM did not finish with exactly the expected warning"
json 'u=d[0]; w=[c for c in u["result"] if c["status"]!="ok"]; assert len(w)==1 and w[0]["name"]=="Third-party packages" and "om-test-pkg can be reinstalled from source" in w[0]["detail"] and "Nothing was reinstalled" in w[0]["detail"], u["result"]' < "$body" || fail "the post-reboot checks are not as expected"
boot_after="$(vm_ssh 'cat /proc/sys/kernel/random/boot_id')"
[[ "$boot_before" != "$boot_after" ]] || fail "the VM did not restart"
[[ "$(vm_ssh '. /etc/openwrt_release; echo $DISTRIB_RELEASE')" == "$new_version" ]] || fail "the VM does not run OpenWrt $new_version"
vm_ssh 'test ! -e /tmp/.om-firmware' || fail "the staged image survived the restart"
echo "PASS: the VM restarted into OpenWrt $new_version and every post-reboot check passed"

# --- After ---------------------------------------------------------------------------------
[[ "$(pinned_backups)" == 1 ]] || fail "the backup must stay pinned until the result is acknowledged"
api POST "/api/devices/$device_id/firmware-upgrades/$upgrade_id/acknowledge"
expect 200 "acknowledge"
[[ "$(pinned_backups)" == 0 ]] || fail "acknowledging left the backup pinned"
api POST "/api/devices/$device_id/firmware-inventory"
expect 200 "firmware inventory after the upgrade"
json 'assert d["inventory"]["manifest"]["release"]==sys.argv[1], d["inventory"]["manifest"]["release"]' "$new_version" < "$body"
echo "PASS: the backup is released on acknowledge and the device reads as OpenWrt $new_version"
# --- Reinstall after the flash ---------------------------------------------------------------
# Nothing was reinstalled by the flash; the app only reports, and an administrator installs.
vm_ssh 'test ! -e /etc/om-test-pkg.installed' || fail "the flash must not have reinstalled the package by itself"
api GET "/api/devices/$device_id/package-reinstalls"
expect 200 "package reinstall candidates"
json 'assert len(d)==1 and d[0]["name"]=="om-test-pkg" and d[0]["source_id"]==int(sys.argv[1]) and d[0]["version"]=="1.0-r1", d' "$source_id" < "$body" || fail "the reinstall candidates are not as expected"
api POST "/api/devices/$device_id/package-installs" "{\"source_id\":$source_id,\"confirm_name\":\"vm-ap\",\"acknowledge_scripts\":true}"
expect 202 "reinstalling the package"
wait_install
json 'assert d[0]["status"]=="done" and all(c["status"]=="ok" for c in d[0]["checks"]), d[0]' < "$body" || fail "the reinstall did not pass every check"
vm_ssh 'opkg list-installed om-test-pkg | grep -q "om-test-pkg - 1.0-r1" && test -e /etc/om-test-pkg.installed' || fail "the package is not back on the VM"
echo "PASS: after the flash the package was reported missing with its source, then reinstalled by an administrator"
echo "All VM flash checks passed."
