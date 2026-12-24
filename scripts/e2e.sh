#!/usr/bin/env bash
# Opt-in real Mihomo + systemd + controlling-PTY checks. Never run by go test.
set -euo pipefail
if [[ ${1:-} != --linux ]]; then
  if [[ $# != 1 && $# != 3 ]]; then
    printf 'Usage: %s ORBSTACK_VM [--download-method direct|environment]\n' "$0" >&2
    exit 2
  fi
  vm=$1
  download_method=direct
  if [[ $# == 3 ]]; then
    [[ $2 == --download-method && ($3 == direct || $3 == environment) ]] || { printf 'Expected --download-method direct|environment\n' >&2; exit 2; }
    download_method=$3
  fi
  root=$(cd "$(dirname "$0")/.." && pwd)
  if [[ -z ${LAZYCLASH_TEST_OUTPUT:-} ]]; then
    exec python3 "$root/scripts/test_artifacts.py" e2e -- "$0" "$@"
  fi
  cd "$root"
  arch=$(orb -m "$vm" uname -m)
  case "$arch" in
    aarch64|arm64) goarch=arm64 ;;
    x86_64) goarch=amd64 ;;
    *) printf 'Unsupported VM architecture: %s\n' "$arch" >&2; exit 1 ;;
  esac
  host_stage=$(mktemp -d "${TMPDIR:-/tmp}/lazyclash-e2e.XXXXXX")
  linux_stage=
  log_file="$LAZYCLASH_TEST_OUTPUT/e2e.log"
  cleanup_host() {
    result=$?
    trap - EXIT
    if [[ -n $linux_stage ]]; then
    for file in pty-empty.txt pty-download-network.txt pty-install-local.txt pty-no-profile.txt pty-installed.txt pty-runtime.txt pty-rules.txt pty-logs.txt pty-runtime-settings.txt pty-lan-access.txt uninstalled-core-check.json pinned-dry-run.json update-result.json core-check.json core-upgrade.json download-audit.json cleanup.txt; do
      if orb -m "$vm" test -f "$linux_stage/$file"; then
        orb -m "$vm" cat "$linux_stage/$file" > "$LAZYCLASH_TEST_OUTPUT/$file" || result=1
      fi
    done
    if orb -m "$vm" test -f "$linux_stage/.resources-started" && ! orb -m "$vm" test -f "$linux_stage/.cleanup-complete"; then
      printf 'Linux cleanup needs inspection; preserving temporary files in VM %s: %s\n' "$vm" "$linux_stage" >&2
      result=1
    else
      orb -m "$vm" rm -rf -- "$linux_stage" || result=1
    fi
    fi
    rm -rf -- "$host_stage"
    exit "$result"
  }
  trap cleanup_host EXIT
  linux_stage=$(orb -m "$vm" mktemp -d /tmp/lazyclash-e2e.XXXXXX)
  CGO_ENABLED=0 GOOS=linux GOARCH="$goarch" ./scripts/project-go build -o "$host_stage/lazyclash" .
  CGO_ENABLED=0 GOOS=linux GOARCH="$goarch" ./scripts/project-go build -o "$host_stage/lazyclash-fixture" ./scripts/fixture
  scripts=(e2e_instance.py e2e.sh pty-smoke.py pty_driver.py pty_capture.py pty_checks.py download-audit.py ports-e2e.py lifecycle-e2e.py configuration-e2e.py lan-access-e2e.py settings-restoration-e2e.py geodata_e2e.py)
  COPYFILE_DISABLE=1 tar --no-xattrs -C "$host_stage" -cf - lazyclash lazyclash-fixture -C "$root/scripts" "${scripts[@]}" | orb -m "$vm" tar -xf - -C "$linux_stage"
  # Captured output deliberately excludes raw configuration, journal and URLs.
  if orb -m "$vm" bash "$linux_stage/e2e.sh" --linux "$linux_stage" "$download_method" > "$log_file" 2>&1; then
    sed '/^download: [0-9]/d' "$log_file"
  else
    result=$?
    sed '/^download: [0-9]/d' "$log_file" >&2
    exit "$result"
  fi
  exit 0
fi

work=$2
download_method=${3:-direct}
cd "$work"
test "$(uname -s)" = Linux
test "$(id -u)" != 0
command -v python3 >/dev/null
command -v systemctl >/dev/null
systemctl --user show --property=SystemState --value
service_name="lazyclash-e2e-$(python3 -c 'import uuid; print(uuid.uuid4().hex[:12])')"
e2e_home="$work/home"
app="$work/lazyclash"
unit_dir="${XDG_CONFIG_HOME:-$(getent passwd "$(id -u)" | cut -d: -f6)/.config}/systemd/user"
unit="$unit_dir/$service_name.service"
fixture_pid=
traffic_pid=
port_blocker_pid=
audit_pid=
audit_port=
owned=no
local_owned=no
local_home=
local_unit=
cleanup_linux() {
  result=$?
  trap - EXIT
  cleanup_failed=0
  if [[ -n "$port_blocker_pid" ]]; then
    kill "$port_blocker_pid" 2>/dev/null || true
    wait "$port_blocker_pid" 2>/dev/null || true
  fi
  if [[ -n "$traffic_pid" ]]; then
    kill "$traffic_pid" 2>/dev/null || true
    wait "$traffic_pid" 2>/dev/null || true
  fi
  # Preflight proves absence, then the unit must refer to this run's private
  # temporary installation. Never touch a pre-existing or replaced unit.
  if [[ $owned == yes && -f "$unit" && ! -L "$unit" ]] && grep -Fq "$e2e_home/installation/mihomo" "$unit"; then
    systemctl --user stop "$service_name.service" || cleanup_failed=1
    systemctl --user disable "$service_name.service" || cleanup_failed=1
    systemctl --user show "$service_name.service" --property=LoadState,ActiveState,SubState,Result,ExecMainStatus > "$work/cleanup.txt" || true
    state=$(systemctl --user show "$service_name.service" --property=ActiveState --value) || cleanup_failed=1
    if [[ $state == inactive || $state == failed ]]; then
      rm -- "$unit" || cleanup_failed=1
      systemctl --user daemon-reload || cleanup_failed=1
      systemctl --user reset-failed "$service_name.service" 2>/dev/null || true
      state=$(systemctl --user show "$service_name.service" --property=LoadState --value) || cleanup_failed=1
      [[ $state == not-found ]] || cleanup_failed=1
      printf 'Dedicated unit removed; manager LoadState=%s\n' "$state" >> "$work/cleanup.txt"
    else
      cleanup_failed=1
    fi
  elif [[ $owned == yes ]]; then
    [[ $(systemctl --user show "$service_name.service" --property=LoadState --value) == not-found ]] || cleanup_failed=1
  fi
  if [[ $local_owned == yes && -f "$local_unit" && ! -L "$local_unit" ]] && grep -Fq "$local_home/installation/mihomo" "$local_unit"; then
    systemctl --user stop "$service_name-local.service" || cleanup_failed=1
    systemctl --user disable "$service_name-local.service" || cleanup_failed=1
    state=$(systemctl --user show "$service_name-local.service" --property=ActiveState --value) || cleanup_failed=1
    if [[ $state == inactive || $state == failed ]]; then
      rm -- "$local_unit" || cleanup_failed=1
      systemctl --user daemon-reload || cleanup_failed=1
      systemctl --user reset-failed "$service_name-local.service" 2>/dev/null || true
    else
      cleanup_failed=1
    fi
  elif [[ $local_owned == yes ]]; then
    [[ $(systemctl --user show "$service_name-local.service" --property=LoadState --value) == not-found ]] || cleanup_failed=1
  fi
  if [[ -n "$fixture_pid" ]]; then
    kill "$fixture_pid" 2>/dev/null || true
    wait "$fixture_pid" 2>/dev/null || true
  fi
  if [[ -n "$audit_pid" ]]; then
    kill "$audit_pid" 2>/dev/null || true
    wait "$audit_pid" 2>/dev/null || true
  fi
  # Check listener ownership through process termination, never free a conflict
  # by stopping somebody else's service.
  python3 - "$work/runtime-ports.json" "$audit_port" <<'PY' >> "$work/cleanup.txt" || cleanup_failed=1
import json, socket, sys
from pathlib import Path
extra = Path(sys.argv[1])
ports = {7897}
if extra.exists():
    ports.update(json.loads(extra.read_text()))
if sys.argv[2]:
    ports.add(int(sys.argv[2]))
for port in ports:
    for kind in (socket.SOCK_STREAM, socket.SOCK_DGRAM):
        s = socket.socket(socket.AF_INET, kind)
        # Match Go's TCP listener: TIME_WAIT from a closed fixture is harmless,
        # while an existing listener still prevents this bind (no SO_REUSEPORT).
        if kind == socket.SOCK_STREAM:
            s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        s.bind(("127.0.0.1", port))
        s.close()
print("All dedicated default, runtime-setting and download-audit TCP/UDP listeners are released")
PY
  if [[ $cleanup_failed == 0 ]]; then
    touch "$work/.cleanup-complete"
  else
    result=1
  fi
  printf 'Cleanup resources released=%s\n' "$((1 - cleanup_failed))" >> "$work/cleanup.txt"
  printf 'Cleanup exit=%s\n' "$result" >> "$work/cleanup.txt"
  exit "$result"
}

# Check all conflicts before registering a cleanup which touches test resources.
[[ ! -e "$unit" && ! -L "$unit" ]]
[[ $(systemctl --user show "$service_name.service" --property=LoadState --value) == not-found ]]
python3 - <<'PY'
import socket
port = 7897
for kind in (socket.SOCK_STREAM, socket.SOCK_DGRAM):
    with socket.socket(socket.AF_INET, kind) as sock:
        if kind == socket.SOCK_STREAM:
            sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        try:
            sock.bind(("127.0.0.1", port))
        except OSError:
            raise SystemExit("Test port conflict: %d; no process was stopped" % port)
print("Port and unit conflict preflight passed")
PY
trap cleanup_linux EXIT
touch "$work/.resources-started"
fixture() { "$work/lazyclash-fixture" --home "$e2e_home" --service-name "$service_name" "$@"; }
lp() { fixture cli "$@"; }
local_cli() { "$work/lazyclash-fixture" --home "$local_home" --service-name "$local_name" cli "$@"; }

non_tty_exit=0
lp </dev/null > "$work/non-tty.out" 2>"$work/non-tty.err" || non_tty_exit=$?
[[ $non_tty_exit == 2 && ! -s "$work/non-tty.out" && -s "$work/non-tty.err" ]]

# The environment route keeps the VM's existing explicit HTTPS proxy upstream.
# This isolated CONNECT observer cannot decrypt TLS and refuses GitHub API
# requests. Unsupported upstream schemes fail instead of silently bypassing it.
if [[ $download_method == environment ]]; then
  python3 "$work/download-audit.py" --ready "$work/download-audit-port" --report "$work/download-audit.json" &
  audit_pid=$!
  for ((attempt=0; attempt<50; attempt++)); do
    [[ -s "$work/download-audit-port" ]] && break
    kill -0 "$audit_pid" 2>/dev/null || { printf 'Explicit environment audit could not start\n' >&2; exit 1; }
    sleep 0.1
  done
  [[ -s "$work/download-audit-port" ]]
  audit_port=$(cat "$work/download-audit-port")
  export HTTPS_PROXY="http://127.0.0.1:$audit_port" https_proxy="http://127.0.0.1:$audit_port"
  export HTTP_PROXY="http://127.0.0.1:$audit_port" http_proxy="http://127.0.0.1:$audit_port"
  export NO_PROXY=127.0.0.1,localhost,::1 no_proxy=127.0.0.1,localhost,::1
fi
audit_phase() {
  [[ $download_method == environment ]] || return 0
  python3 - "$work/download-audit.json" "$work/download-audit-previous" "$1" <<'PY'
import json, sys
from pathlib import Path
report = json.loads(Path(sys.argv[1]).read_text())
previous = Path(sys.argv[2])
count = report["github"] + report["release_cdn"]
before = int(previous.read_text()) if previous.exists() else 0
assert report["rejected_api"] == 0, "product attempted the prohibited GitHub API"
assert report["upstream_failures"] == 0, "explicit environment upstream failed"
assert report["other"] == 0, "download used an unexpected destination category"
assert count > before, "remote phase did not traverse the selected environment route"
previous.write_text(str(count))
print("Download audit %s: official CONNECTs=%d; API attempts=0" % (sys.argv[3], count - before))
PY
}
python3 "$work/pty-smoke.py" --binary "$app" --home "$e2e_home" --service-name "$service_name" --mode empty --output "$work/pty-empty.txt"
[[ ! -e "$e2e_home/installation" && ! -e "$unit" && ! -L "$unit" ]]

# Exercise actual checksums.txt and the package probe through the TUI's draft.
# These are production network requests, without a fake download backend.
python3 "$work/pty-smoke.py" --binary "$app" --home "$e2e_home" --service-name "$service_name" --mode download-network --download-method "$download_method" --output "$work/pty-download-network.txt"
[[ ! -e "$e2e_home/installation" && ! -e "$unit" && ! -L "$unit" ]]
audit_phase tui-connection-test

# The separate read-only check must not create storage. Dry-run may create its
# normal lock directory, but must never stage a binary or register a service.
"$work/lazyclash-fixture" --home "$work/remote-check-home" --service-name "$service_name-check" cli core upgrade --check --download-method "$download_method" > "$work/uninstalled-core-check.json"
[[ ! -e "$work/remote-check-home" ]]
python3 - "$work/uninstalled-core-check.json" <<'PY'
import json, re, sys
result = json.load(open(sys.argv[1]))
assert result["status"] == "not-installed" and re.fullmatch(r"v\d+\.\d+\.\d+", result["latestVersion"]), result
print("Real uninstalled version check left storage absent")
PY
audit_phase uninstalled-version-check
lp core install --core-version v1.19.32 --dry-run --download-method "$download_method" > "$work/pinned-dry-run.json"
python3 - "$work/pinned-dry-run.json" "$e2e_home" <<'PY'
import json, sys
from pathlib import Path
result = json.load(open(sys.argv[1]))
assert result["Version"] == "v1.19.32" and result["Operation"] == "install", result
e2e_home = Path(sys.argv[2])
assert not (e2e_home / "installation").exists() and not list(e2e_home.glob(".install-*")) and not list(e2e_home.glob(".core-stage-*"))
print("Real pinned release dry-run resolved without deployment")
PY
[[ ! -e "$unit" && ! -L "$unit" ]]
audit_phase pinned-dry-run
printf 'Install official pinned Mihomo release (TLS, size, gzip and executable version verified by application)\n'
printf 'Explicit download method: %s\n' "$download_method"
owned=yes
lp core install --core-version v1.19.32 --download-method "$download_method"
audit_phase pinned-remote-install
# CONNECT counts establish the selected transport. Check actual installed
# assets separately: TLS intentionally hides request paths from the observer.
geo_runtime="$e2e_home/installation/runtime"
geo_files=(geoip.metadb GeoSite.dat GeoIP.dat ASN.mmdb)
(
  cd "$geo_runtime"
  for file in "${geo_files[@]}"; do test -s "$file"; done
  sha256sum "${geo_files[@]}" > "$work/prepared-geo.sha256"
)
lp status --json > "$work/status.json"
python3 - "$work/status.json" <<'PY'
import json, sys
s = json.load(open(sys.argv[1]))
assert s["Installed"] and s["Applied"] == "", s
assert s["Version"] == "v1.19.32", s["Version"]
assert not s["ProfileDetails"] and not s["UnvalidatedProfiles"], s["Profiles"]
print("Pinned Mihomo installed with an empty subscription library")
PY
printf "rules: ['MATCH,DIRECT']\n" > "$work/stopped-import.yaml"
fixture profile add "$work/stopped-import.yaml" --name stopped-import
lp status --json > "$work/status.json"
python3 - "$work/status.json" <<'PY'
import json, sys
s = json.load(open(sys.argv[1]))
profile, = s["ProfileDetails"]
assert profile["name"] == "stopped-import" and profile["validated"], profile
assert not s["Service"]["Active"] and s["Applied"] == profile["id"] and not s["UnvalidatedProfiles"]
print("First import selected for the next start; the core stayed stopped")
PY
# Keep the following no-profile startup and PTY checks on their original baseline.
fixture profile deactivate
# A second --bin install uses a separate unit while both services are stopped.
# Explicit removal must preserve raw profiles and user preferences.
local_name="$service_name-local"
local_home="$work/local-home"
local_unit="$unit_dir/$local_name.service"
[[ ! -e "$local_unit" && ! -L "$local_unit" ]]
[[ $(systemctl --user show "$local_name.service" --property=LoadState --value) == not-found ]]
local_owned=yes
# The second installation must remain possible when default ports are occupied:
# installation does not listen. The first explicit start offers a usable
# replacement without taking over the original fixture's listeners.
python3 - "$work/default-ports-blocked" <<'PY' &
from pathlib import Path
import signal, socket, sys
held = []
for port, kind in ((7897, socket.SOCK_STREAM), (7897, socket.SOCK_DGRAM)):
    sock = socket.socket(socket.AF_INET, kind)
    if kind == socket.SOCK_STREAM:
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    sock.bind(("127.0.0.1", port))
    if kind == socket.SOCK_STREAM:
        sock.listen(1)
    held.append(sock)
Path(sys.argv[1]).write_text("ready")
signal.pause()
PY
port_blocker_pid=$!
for ((attempt=0; attempt<50; attempt++)); do
  [[ -f "$work/default-ports-blocked" ]] && break
  kill -0 "$port_blocker_pid" 2>/dev/null || { printf 'Dedicated default-port fixture exited early\n' >&2; exit 1; }
  sleep 0.1
done
[[ -f "$work/default-ports-blocked" ]]
python3 "$work/pty-smoke.py" --binary "$app" --home "$local_home" --service-name "$local_name" --mode install-local-start --conflict-port 7897 --mihomo-bin "$e2e_home/installation/mihomo" --output "$work/pty-install-local.txt"
for file in "${geo_files[@]}"; do test ! -e "$local_home/installation/runtime/$file"; done
local_cli core stop
kill -0 "$port_blocker_pid"
kill "$port_blocker_pid"
wait "$port_blocker_pid" 2>/dev/null || true
port_blocker_pid=
printf 'First installation kept the configured port; explicit start accepted the suggested replacement\n'
local_cli core install --bin "$e2e_home/installation/mihomo" > "$work/local-result.json"
python3 - "$work/local-result.json" <<'PY'
import json, sys
assert json.load(open(sys.argv[1]))["Operation"] == "use existing"
print("TUI local installation and CLI same-version reuse passed")
PY
local_cli core enable
[[ $(systemctl --user show "$local_name.service" --property=ActiveState --value) == inactive ]]
local_cli core start
local_pid=$(systemctl --user show "$local_name.service" --property=MainPID --value)
non_tty_exit=0
local_cli core uninstall <<<y 2>"$work/uninstall-confirmation.err" || non_tty_exit=$?
[[ $non_tty_exit == 2 && $local_pid != 0 ]]
grep -Fq -- '--yes' "$work/uninstall-confirmation.err"
[[ $(systemctl --user show "$local_name.service" --property=MainPID --value) == "$local_pid" ]]
systemctl --user is-enabled --quiet "$local_name.service"
local_cli core uninstall --yes
for file in installation runtime-state.json stop-intent.json remove-pending.json; do
  test ! -e "$local_home/$file"
done
local_owned=no
[[ $(systemctl --user show "$local_name.service" --property=LoadState --value) == not-found ]]
printf 'Local --bin installation passed and dedicated unit cleaned\n'

lp core start
fixture nodes > "$work/nodes.json"
python3 - "$work/nodes.json" <<'PY'
import json, sys
groups = json.load(open(sys.argv[1]))
assert all(g["name"] == "GLOBAL" for g in groups), groups
print("No profile-defined groups before activating a subscription")
PY
python3 "$work/pty-smoke.py" --binary "$app" --home "$e2e_home" --service-name "$service_name" --mode no-profile --output "$work/pty-no-profile.txt"

# Update the installed path while the old inode remains an actual running
# Mihomo process. Installation must leave its PID, API version and config alone.
old_pid=$(systemctl --user show "$service_name.service" --property=MainPID --value)
cp "$e2e_home/installation/mihomo" "$work/mihomo-old"
config_hash=$(python3 - "$e2e_home/installation/current/config.yaml" <<'PY'
import hashlib, sys
print(hashlib.sha256(open(sys.argv[1], "rb").read()).hexdigest())
PY
)
lp core install --core-version v1.19.33 --download-method "$download_method" > "$work/update-result.json"
audit_phase pinned-remote-update
[[ $(systemctl --user show "$service_name.service" --property=MainPID --value) == "$old_pid" ]]
lp status --json > "$work/update-status.json"
python3 - "$work/update-result.json" "$work/update-status.json" "$e2e_home/installation/current/config.yaml" "$config_hash" <<'PY'
import hashlib, json, sys
r=json.load(open(sys.argv[1])); s=json.load(open(sys.argv[2]))
assert r["Operation"] == "update" and r["InstalledVersion"] == "v1.19.33" and r["RunningVersion"] == "v1.19.32" and r["RestartRequired"], r
assert s["Version"] == "v1.19.33" and s["RunningVersion"] == "v1.19.32" and s["Service"]["Active"], s
assert hashlib.sha256(open(sys.argv[3], "rb").read()).hexdigest() == sys.argv[4]
print("Real update preserved running PID, old API version and complete config bytes")
PY
# Reuse the released secondary service name with fresh storage and the pinned v1.19.33 core.
local_home="$work/lan-home"
local_owned=yes
python3 "$work/lan-access-e2e.py" --binary "$app" --home "$local_home" --service-name "$local_name" \
  --mihomo "$e2e_home/installation/mihomo" --output "$work/pty-lan-access.txt"
[[ $(systemctl --user show "$local_name.service" --property=LoadState --value) == not-found ]]
local_home="$work/settings-home"
python3 "$work/settings-restoration-e2e.py" --binary "$app" --home "$local_home" --service-name "$local_name" \
  --mihomo "$e2e_home/installation/mihomo"
[[ $(systemctl --user show "$local_name.service" --property=LoadState --value) == not-found ]]
local_owned=no
lp core install --bin "$e2e_home/installation/mihomo" > "$work/reuse-result.json"
lp core install --bin "$e2e_home/installation/mihomo" --reinstall > "$work/reinstall-result.json"
[[ $(systemctl --user show "$service_name.service" --property=MainPID --value) == "$old_pid" ]]
python3 - "$work/reuse-result.json" "$work/reinstall-result.json" <<'PY'
import json, sys
assert json.load(open(sys.argv[1]))["Operation"] == "use existing"
r=json.load(open(sys.argv[2])); assert r["Operation"] == "reinstall" and r["RestartRequired"], r
print("Same-version reuse and explicit reinstall preserved the running process")
PY

# Exercise the separate read-only check and restarting upgrade against official
# checksums.txt, release files and real systemd. Restore the fixture's old disk
# binary explicitly; the still-running process already uses that version.
lp core install --bin "$work/mihomo-old" > /dev/null
lp core upgrade --check --download-method "$download_method" > "$work/core-check.json"
audit_phase installed-version-check
[[ $(systemctl --user show "$service_name.service" --property=MainPID --value) == "$old_pid" ]]
lp core upgrade --yes --download-method "$download_method" > "$work/core-upgrade.json"
audit_phase confirmed-remote-upgrade
(cd "$geo_runtime" && sha256sum --check "$work/prepared-geo.sha256")
lp status --json > "$work/core-upgraded-status.json"
python3 - "$work/core-check.json" "$work/core-upgrade.json" "$work/core-upgraded-status.json" "$old_pid" "$e2e_home/installation/current/config.yaml" "$config_hash" <<'PY'
import hashlib, json, sys
check, result, status = (json.load(open(path)) for path in sys.argv[1:4])
assert check["installedVersion"] == "v1.19.32" and check["status"] == "available", check
assert result["previousVersion"] == "v1.19.32" and result["installedVersion"] == check["latestVersion"] and result["restarted"], result
assert status["Version"] == status["RunningVersion"] == result["installedVersion"] and status["Service"]["Active"], status
assert status["Service"]["PID"] != int(sys.argv[4]), "upgrade did not replace the real process"
assert hashlib.sha256(open(sys.argv[5], "rb").read()).hexdigest() == sys.argv[6], "upgrade changed configuration"
print("Read-only check preserved PID; confirmed upgrade restarted into the reviewed official version")
PY
[[ ! -e "$e2e_home/core-pending.json" ]]
rm "$work/mihomo-old"

# Local HTTP fixture exercises subscriptions without private data or live URLs.
cat > "$work/fixture.py" <<'PY'
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import sys, time
class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        if self.path.startswith("/invalid"):
            self.wfile.write(b"proxies: [broken yaml\n")
        else:
            self.wfile.write(b'mode: rule\nlog-level: info\nproxies: []\nproxy-groups:\n - name: PROXY\n   type: select\n   proxies: [DIRECT, REJECT]\nrules:\n - DOMAIN-SUFFIX,example.invalid,PROXY\n - DOMAIN,needle.example.invalid,REJECT\n - MATCH,PROXY\n')
    def do_POST(self):
        if self.path != "/stream":
            self.send_error(404)
            return
        length = int(self.headers.get("Content-Length", "0"))
        if not 0 < length <= 1024 * 1024 or len(self.rfile.read(length)) != length:
            self.send_error(400)
            return
        self.send_response(200)
        self.send_header("Content-Type", "application/octet-stream")
        self.send_header("Content-Length", str(8192 * 1200))
        self.end_headers()
        try:
            for _ in range(1200):
                self.wfile.write(b"x" * 8192)
                self.wfile.flush()
                time.sleep(0.1)
        except (BrokenPipeError, ConnectionResetError):
            pass
    def log_message(self, *args): pass
server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
Path(sys.argv[1]).write_text(str(server.server_port))
server.serve_forever()
PY
python3 "$work/fixture.py" "$work/fixture-port" &
fixture_pid=$!
for ((attempt=0; attempt<50; attempt++)); do
  [[ -f "$work/fixture-port" ]] && break
  sleep 0.1
done
fixture_port=$(cat "$work/fixture-port")
fixture profile add --name fixture "http://127.0.0.1:$fixture_port/config?token=fixture-private-token"
before=$(readlink "$e2e_home/installation/current")
if fixture profile add --name invalid "http://127.0.0.1:$fixture_port/invalid?token=fixture-private-token" > "$work/invalid.log" 2>&1; then
  printf 'Invalid YAML was accepted\n' >&2
  exit 1
fi
fixture profile list > "$work/profiles-after-invalid.json"
python3 - "$work/profiles-after-invalid.json" <<'PY'
import json, sys
assert all(profile["name"] != "invalid" for profile in json.load(open(sys.argv[1]))), "rejected profile entered the library"
PY
[[ $(readlink "$e2e_home/installation/current") == "$before" ]]
if grep -Fq fixture-private-token "$work/invalid.log"; then
  printf 'Subscription credential appeared in diagnostics\n' >&2
  exit 1
fi
refresh_pid=$(systemctl --user show "$service_name.service" --property=MainPID --value)
fixture profile refresh fixture
[[ $(readlink "$e2e_home/installation/current") == "$before" ]]
[[ $(systemctl --user show "$service_name.service" --property=MainPID --value) == "$refresh_pid" ]]
fixture profile apply fixture
python3 "$work/pty-smoke.py" --binary "$app" --home "$e2e_home" --service-name "$service_name" --mode installed --output "$work/pty-installed.txt"
fixture select PROXY REJECT
fixture nodes > "$work/nodes.json"
python3 - "$work/nodes.json" <<'PY'
import json, sys
assert any(g["name"] == "PROXY" and g["now"] == "REJECT" for g in json.load(open(sys.argv[1])))
print("Subscription validate/save/apply and real API node selection passed")
PY
fixture select PROXY DIRECT
python3 "$work/configuration-e2e.py" --binary "$app" --home "$e2e_home" --service-name "$service_name"

# Read the core's actual ordered rules, then exercise the read-only page in a
# controlling terminal. The domains are reserved fixtures and are never fetched.
fixture rules > "$work/rules.json"
python3 - "$work/rules.json" <<'PY'
import json, sys
rules = json.load(open(sys.argv[1]))
assert [(r["index"], r["type"], r["payload"], r["proxy"]) for r in rules] == [
    (0, "DomainSuffix", "example.invalid", "PROXY"),
    (1, "Domain", "needle.example.invalid", "REJECT"),
    (2, "Match", "", "PROXY"),
], "effective rules lost matching order, original indexes or empty MATCH payload"
assert all(r["size"] == -1 for r in rules), "non-group rule size was changed"
print("Real rule snapshot preserved matching order and MATCH payload")
PY
rules_config_hash=$(python3 - "$e2e_home/installation/current/config.yaml" <<'PY'
import hashlib, sys
print(hashlib.sha256(open(sys.argv[1], "rb").read()).hexdigest())
PY
)
python3 "$work/pty-smoke.py" --binary "$app" --home "$e2e_home" --service-name "$service_name" --mode rules --output "$work/pty-rules.txt"
python3 - "$e2e_home/installation/current/config.yaml" "$rules_config_hash" <<'PY'
import hashlib, sys
assert hashlib.sha256(open(sys.argv[1], "rb").read()).hexdigest() == sys.argv[2], "read-only rule inspection changed configuration"
print("Rule inspection left configuration bytes unchanged")
PY

# Collect real live logs through the shared application use case. The selected fixture
# profile enables info events only for this private installation; the product's
# default log level and service stdout policy are left unchanged.
python3 - "$work/lazyclash-fixture" "$e2e_home" "$service_name" "$fixture_port" <<'PY'
from http.client import HTTPConnection
import json, subprocess, sys, time
command = [sys.argv[1], "--home", sys.argv[2], "--service-name", sys.argv[3],
           "logs", "--lines", "3", "--duration", "4s"]
process = subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
try:
    for _ in range(12):
        if process.poll() is not None:
            break
        connection = HTTPConnection("127.0.0.1", 7897, timeout=5)
        try:
            connection.request("GET", "http://127.0.0.1:%s/log-event" % sys.argv[4])
            response = connection.getresponse()
            assert response.status == 200, "dedicated log traffic fixture failed"
            response.read()
        finally:
            connection.close()
        time.sleep(.15)
    output, error = process.communicate(timeout=10)
    assert process.returncode == 0, "live-log fixture observation failed"
    entries = json.loads(output)
    assert 0 < len(entries) <= 3, "bounded live-log observation was empty or exceeded its limit"
    assert any("[TCP]" in entry["message"] for entry in entries), "actual Mihomo traffic event was not captured"
    assert all(entry["time"] and entry["level"] and len(entry["message"].encode()) < 4200 for entry in entries)
    assert b"fixture-private-token" not in output, "subscription credential appeared in logs"
    print("Real live-log fixture collected bounded, timestamped Mihomo events")
finally:
    if process.poll() is None:
        process.kill()
        process.communicate()
PY
python3 "$work/pty-smoke.py" --binary "$app" --home "$e2e_home" --service-name "$service_name" --mode logs --fixture-port "$fixture_port" --output "$work/pty-logs.txt"
python3 - "$e2e_home/installation/current/config.yaml" "$rules_config_hash" <<'PY'
import hashlib, sys
assert hashlib.sha256(open(sys.argv[1], "rb").read()).hexdigest() == sys.argv[2], "read-only log viewing changed configuration"
print("Log inspection left configuration bytes unchanged")
PY

# Generate actual proxy traffic against our own loopback fixture. Two active
# connections prove that the shared use case and TUI each close only their requested UUID.
fixture stats > "$work/stats-before.json"
cat > "$work/traffic.py" <<'PY'
from http.client import HTTPConnection, IncompleteRead
from pathlib import Path
import json, sys, threading, time

ready = [threading.Event(), threading.Event()]
ports = [None, None]
errors = []
def transfer(index):
    client = HTTPConnection("127.0.0.1", 7897, timeout=10)
    try:
        client.connect()
        ports[index] = str(client.sock.getsockname()[1])
        # Explicit absolute-form HTTP through Mihomo; environment proxy and
        # localhost bypass settings cannot silently turn this into a direct test.
        client.request("POST", "http://127.0.0.1:%s/stream" % sys.argv[1], b"u" * (256 * 1024))
        response = client.getresponse()
        if response.status != 200 or not response.read(32768):
            raise RuntimeError("stream fixture did not return proxy data")
        ready[index].set()
        while response.read(8192):
            pass
    except (IncompleteRead, ConnectionResetError, BrokenPipeError):
        if not ready[index].is_set():
            errors.append("connection failed before transferring fixture bytes")
    except Exception:
        errors.append("proxy traffic fixture failed")
    finally:
        client.close()
        ready[index].set()

threads = [threading.Thread(target=transfer, args=(i,), daemon=True) for i in range(2)]
for thread in threads: thread.start()
for event in ready:
    if not event.wait(20):
        raise SystemExit("proxy traffic fixture did not become ready")
if errors or any(port is None for port in ports):
    raise SystemExit("proxy traffic fixture could not establish both connections")
path = Path(sys.argv[2])
temporary = path.with_suffix(".tmp")
temporary.write_text(json.dumps(ports))
temporary.replace(path)
for thread in threads: thread.join(120)
if any(thread.is_alive() for thread in threads) or errors:
    raise SystemExit("proxy traffic fixture did not finish cleanly")
PY
python3 "$work/traffic.py" "$fixture_port" "$work/traffic-ready.json" &
traffic_pid=$!
for ((attempt=0; attempt<200; attempt++)); do
  [[ -f "$work/traffic-ready.json" ]] && break
  kill -0 "$traffic_pid" 2>/dev/null || { printf 'Proxy traffic fixture exited early\n' >&2; exit 1; }
  sleep 0.1
done
[[ -f "$work/traffic-ready.json" ]]
fixture connections > "$work/connections-before.json"
fixture stats > "$work/stats-live.json"
python3 - "$work/traffic-ready.json" "$work/connections-before.json" "$work/stats-before.json" "$work/stats-live.json" "$work/connection-ids" <<'PY'
import json, sys
ports = json.load(open(sys.argv[1]))
connections = json.load(open(sys.argv[2]))
before = json.load(open(sys.argv[3]))
live = json.load(open(sys.argv[4]))
assert live["State"] == "ready" and live["Memory"] > 0, "runtime sample lacks a running core and real RSS"
assert live["Traffic"]["down"] > 0, "real proxy transfer produced no sampled download rate"
assert live["Connections"]["uploadTotal"] > before["Connections"]["uploadTotal"], "uploaded bytes did not increase the core counter"
assert live["Connections"]["downloadTotal"] > before["Connections"]["downloadTotal"], "downloaded bytes did not increase the core counter"
ids = []
for port in ports:
    matches = [c["id"] for c in connections["connections"] if c["metadata"]["sourcePort"] == port]
    assert len(matches) == 1, "fixture connection was not uniquely visible through the real API"
    ids.append(matches[0])
with open(sys.argv[5], "w") as output:
    output.write("\n".join(ids) + "\n")
print("Real runtime API reports positive traffic rates, cumulative bytes and RSS")
PY
mapfile -t connection_ids < "$work/connection-ids"
fixture connections close "${connection_ids[0]}"
fixture connections > "$work/connections-after-close.json"
python3 - "$work/connections-after-close.json" "${connection_ids[0]}" "${connection_ids[1]}" <<'PY'
import json, sys
ids = {c["id"] for c in json.load(open(sys.argv[1]))["connections"]}
assert sys.argv[2] not in ids and sys.argv[3] in ids, "shared use case did not close exactly the selected connection"
print("The shared application use case closed exactly the requested connection")
PY
python3 "$work/pty-smoke.py" --binary "$app" --home "$e2e_home" --service-name "$service_name" --mode runtime --connection-id "${connection_ids[1]}" --output "$work/pty-runtime.txt"
wait "$traffic_pid"
traffic_pid=
fixture stats > "$work/stats-restarted.json"
python3 - "$work/stats-restarted.json" <<'PY'
import json, sys
sample = json.load(open(sys.argv[1]))
assert sample["State"] == "ready" and sample["Memory"] > 0
assert sample["Connections"]["uploadTotal"] == 0 and sample["Connections"]["downloadTotal"] == 0, "core restart did not reset its counters"
print("Core restart resets in-memory cumulative counters and monitoring reconnects")
PY
python3 "$work/ports-e2e.py" --binary "$app" --home "$e2e_home" --service-name "$service_name" \
  --unit "$unit" --fixture-port "$fixture_port" --pty-script "$work/pty-smoke.py" \
  --output "$work/pty-runtime-settings.txt"
lp core restart
lp core stop
lp status
fixture profile deactivate
lp core start
fixture rules > "$work/default-rules.json"
python3 - "$work/default-rules.json" <<'PY'
import json, sys
rules = json.load(open(sys.argv[1]))
assert rules == [], "deactivating the subscription left routing rules in the core"
print("Deactivating the subscription cleared its routing rules")
PY
lp doctor
lp core stop
python3 "$work/lifecycle-e2e.py" --binary "$app" --home "$e2e_home" --service-name "$service_name"
printf 'Real Mihomo + systemd + PTY end-to-end scenarios passed\n'
