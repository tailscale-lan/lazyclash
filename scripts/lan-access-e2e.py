#!/usr/bin/env python3
"""Save LAN settings in the real TUI and probe the guest's proxy from macOS."""
import argparse
from contextlib import closing
import json
from pathlib import Path
import socket
import subprocess

from e2e_instance import UnixHTTPConnection, UserInstance
from geodata_e2e import accepted, geosite, local_sources
from pty_driver import Terminal


DOMAIN = "lan-probe.fixture.invalid"
# SD_MESSAGE_UNIT_STOPPED and SD_MESSAGE_UNIT_STARTED from systemd/sd-messages.h.
STOPPED = "9d1aaa27d60140bd96365438aad20286"
STARTED = "39f53479d3a045ac8e11786248231fbf"


def guest_lan_address():
    # A lookup for host.orb.internal can follow the user's TUN policy and
    # return a tunnel address also used by macOS. Read the main table directly.
    routes = json.loads(subprocess.check_output(
        ["ip", "-j", "-4", "route", "show", "table", "main", "default"], timeout=5))
    for route in sorted(routes, key=lambda r: r.get("metric", 0)):
        if not route.get("dev") or "linkdown" in route.get("flags", []):
            continue
        if route.get("prefsrc"):
            return route["prefsrc"]
        # Static routes can omit the preferred source.
        links = json.loads(subprocess.check_output(
            ["ip", "-j", "-4", "address", "show", "dev", route["dev"], "scope", "global"], timeout=5))
        for link in links:
            for addr in link.get("addr_info", []):
                if addr.get("local") and not addr.get("secondary"):
                    return addr["local"]
    raise RuntimeError("No LAN IPv4 address on a default route in the guest's main routing table")


def lifecycle_events(unit):
    journal = subprocess.check_output(
        ["journalctl", "--no-pager", "--user-unit=" + unit, "-o", "json",
         "--output-fields=MESSAGE_ID,USER_UNIT"], text=True, timeout=10)
    entries = (json.loads(line) for line in journal.splitlines() if line.startswith("{"))
    return [entry["MESSAGE_ID"] for entry in entries
            if entry.get("USER_UNIT") == unit and entry.get("MESSAGE_ID") in {STOPPED, STARTED}]


def check_listeners(port, address, pid):
    hosts = {"*", "[::]", "0.0.0.0"} if address == "*" else {address}
    for flags in ("-lntp", "-lnup"):
        rows = subprocess.check_output(["ss", "-H", flags, f"sport = :{port}"],
                                       text=True, timeout=5).splitlines()
        assert rows, f"missing {flags} listener on port {port}"
        for row in rows:
            host = row.split()[3].rsplit(":", 1)[0]
            assert host in hosts and f"pid={pid}," in row, f"expected {address}:{port} owned by {pid}: {row}"


def check_mac_proxy(address, port, origin, reachable):
    previous = origin.requests.count("/routed")
    # OrbStack executes curl on macOS. Ignore curlrc and proxy bypass variables.
    result = subprocess.run(
        ["mac", "curl", "--disable", "--silent", "--show-error", "--noproxy", "",
         "--proxy", f"http://{address}:{port}", "--max-time", "6", "--write-out", "|%{http_code}",
         f"http://{DOMAIN}:{origin.server_port}/routed"], capture_output=True, timeout=10)
    if reachable:
        assert result.returncode == 0, f"host proxy request failed: {result.stderr!r}"
        assert result.stdout == origin.content["/routed"] + b"|200", "host did not receive the VM origin's response"
    else:
        assert result.returncode == 7, f"expected the host connection to be refused, got curl {result.returncode}"
    assert origin.requests.count("/routed") == previous + int(reachable), "unexpected host traffic at VM origin"


def verify(instance, origin, output):
    runtime = instance.home / "installation/runtime"
    unit = instance.name + ".service"
    address = guest_lan_address()
    with socket.socket() as reservation:
        reservation.bind(("", 0))
        port = reservation.getsockname()[1]
    subprocess.run(instance.fixture("settings", "ports", "--mixed-port", str(port)), check=True, stdout=subprocess.DEVNULL)

    # The wildcard listener may forward only to this guest's loopback fixture.
    origin.content["/geosite"] = geosite(DOMAIN)
    source = f"http://127.0.0.1:{origin.server_port}"
    origin.content["/profile"] = (
        f'geox-url: {{geosite: "{source}/geosite"}}\n'
        f'hosts: {{"{DOMAIN}": 127.0.0.1}}\n'
        f'rules: ["IN-TYPE,INNER,DIRECT", "AND,((GEOSITE,cn),(DST-PORT,{origin.server_port})),DIRECT", "MATCH,REJECT"]\n'
    ).encode()
    subprocess.run(instance.fixture("profile", "add", source + "/profile", "--name", "lan-probe"), check=True)
    subprocess.run(instance.product("core", "start"), check=True)
    geo, = (p for p in runtime.iterdir() if p.name.lower() == "geosite.dat")
    assert geo.read_bytes() == origin.content["/geosite"]
    initial = lifecycle_events(unit)
    assert initial and initial[-1] == STARTED, "user journal did not record this core starting"

    def check_state(enabled, configured, events):
        pid = int(subprocess.check_output(["systemctl", "--user", "show", unit, "-p", "MainPID", "--value"]))
        assert Path(f"/proc/{pid}/exe").samefile(instance.home / "installation/mihomo")
        with closing(UnixHTTPConnection(str(runtime / "control.sock"))) as api:
            api.request("GET", "/configs")
            response = api.getresponse()
            assert response.status == 200
            config = json.load(response)
        assert config["allow-lan"] is enabled and (config["bind-address"] or "*") == configured
        effective = configured if enabled else "127.0.0.1"
        check_listeners(port, effective, pid)
        assert accepted(port, origin.server_port, DOMAIN) == (effective in {"*", "127.0.0.1"}), "loopback proxy mismatch"
        check_mac_proxy(address, port, origin, enabled)
        assert lifecycle_events(unit) == initial + events, f"unexpected service lifecycle during LAN save to {effective}"
        print(f"LAN {effective}:{port} (TCP/UDP), host {'HTTP 200' if enabled else 'refused'}, PID {pid}", flush=True)
        return pid

    original_pid = check_state(False, "*", [])
    terminal = Terminal(instance.product("--lang", "en"), columns=160, rows=45)
    try:
        terminal.wait("● Running")
        terminal.key(b"7")
        terminal.wait("Allow LAN")

        def toggle(bind=None):
            terminal.click_settings_gear("Allow LAN")
            terminal.wait("Binding address")
            terminal.key(b" ")
            if bind is not None:
                terminal.key(b"\t")
                terminal.key(b"\x05\x15" + bind.encode())
            terminal.settle()
            terminal.click_text("Save")

        def returned(enabled):
            terminal.wait_absent("Binding address", timeout=30)
            face = "░░██" if enabled else "██░░"
            terminal.wait_until(lambda: terminal.screen.setting_control("Allow LAN", face),
                                "LAN switch did not reflect the saved state", timeout=30)
            terminal.settle()

        toggle(address)
        returned(True)
        assert check_state(True, address, []) == original_pid
        toggle()
        returned(False)
        assert check_state(False, address, []) == original_pid

        # The running core keeps its rules in memory. On the next edit the real
        # validator must fetch and publish the missing GeoSite, requiring a restart.
        geo.unlink()
        toggle("*")
        terminal.wait("Apply & restart")
        terminal.wait("active connections will be interrupted")
        terminal.wait("No account required")
        terminal.settle()
        output.write_text(terminal.screen.text())
        terminal.key(b"\r")  # Safe default returns to the draft without restarting.
        terminal.wait_absent("Apply & restart")
        terminal.wait("Binding address")
        assert not geo.exists() and lifecycle_events(unit) == initial
        terminal.click_text("Save")
        terminal.click_text("Apply & restart")
        returned(True)
        assert geo.read_bytes() == origin.content["/geosite"]
        restarted_pid = check_state(True, "*", [STOPPED, STARTED])
        assert restarted_pid != original_pid, "confirmed restart kept the original process"
        toggle()
        returned(False)
        assert check_state(False, "*", [STOPPED, STARTED]) == restarted_pid
        terminal.exit()
    except Exception:
        output.write_text(terminal.screen.text())
        raise
    finally:
        terminal.cleanup()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True)
    parser.add_argument("--home", required=True)
    parser.add_argument("--service-name", required=True)
    parser.add_argument("--mihomo", required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    instance = UserInstance(args.binary, args.home, args.service_name)
    with instance.stopped_core(args.mihomo), local_sources() as origin:
        try:
            verify(instance, origin, args.output)
        finally:
            subprocess.run(instance.product("core", "stop"), check=True)
    print("LAN settings saved through the TUI with exactly one confirmed restart")


if __name__ == "__main__":
    main()
