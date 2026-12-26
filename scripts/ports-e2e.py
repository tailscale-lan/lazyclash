#!/usr/bin/env python3
"""Runtime port checks inside an existing, explicitly isolated Linux E2E run.

Use through scripts/e2e.sh. This helper never creates a VM, chooses a real user
installation, or frees occupied ports by stopping their owner.
"""
import argparse
import base64
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import socket
import subprocess
import time
from http.client import HTTPConnection

from e2e_instance import UnixHTTPConnection, UserInstance


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def without_ports(config):
    return b"".join(line for line in config.splitlines(keepends=True)
                    if not line.startswith((b"mixed-port:", b"external-controller:")))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--home", type=Path, required=True)
    parser.add_argument("--service-name", required=True)
    parser.add_argument("--unit", type=Path, required=True)
    parser.add_argument("--fixture-port", type=int, required=True)
    parser.add_argument("--pty-script", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if not args.home.is_absolute() or not (args.home.parent / ".resources-started").is_file():
        parser.error("requires the temporary home and resource marker created by e2e.sh")
    if not re.fullmatch(r"lazyclash-e2e-[a-f0-9]{12}", args.service_name):
        parser.error("requires e2e.sh's randomized dedicated service namespace")
    if args.unit.is_symlink() or str(args.home / "installation" / "mihomo") not in args.unit.read_text():
        parser.error("dedicated test service ownership could not be established")
    instance = UserInstance(args.binary, args.home, args.service_name)

    def cli(*arguments, success=True, body=None):
        result = subprocess.run(instance.command(*arguments), stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, input=body, timeout=60)
        if (result.returncode == 0) != success:
            raise AssertionError("Dedicated port-test command returned unexpected status: " + " ".join(arguments[:2]))
        return result.stdout

    def settings():
        return json.loads(cli("settings", "show"))

    def status():
        return json.loads(cli("status", "--json"))

    def manifest():
        return json.loads((args.home / "installation" / "current" / "manifest.json").read_text())

    control_socket = args.home / "installation" / "runtime" / "control.sock"

    def api(path):
        connection = UnixHTTPConnection(str(control_socket))
        try:
            connection.request("GET", path)
            response = connection.getresponse()
            if response.status != 200:
                raise AssertionError("Private control socket returned HTTP %s" % response.status)
            return json.load(response)
        finally:
            connection.close()

    def check_external_controller(port):
        connection = HTTPConnection("127.0.0.1", port, timeout=5)
        try:
            connection.request("GET", "/version")
            response = connection.getresponse()
            assert response.status == 401, response.status
            response.read()
            connection.request("GET", "/version", headers={"Authorization": "Bearer " + manifest()["secret"]})
            response = connection.getresponse()
            assert response.status == 200 and json.load(response).get("version")
        finally:
            connection.close()

    def proxy_request(port, credentials=None, expected=200, host="127.0.0.1"):
        connection = HTTPConnection(host, port, timeout=5)
        try:
            headers = {}
            if credentials:
                headers["Proxy-Authorization"] = "Basic " + base64.b64encode(credentials.encode()).decode()
            connection.request("GET", "http://127.0.0.1:%d/port-check" % args.fixture_port, headers=headers)
            response = connection.getresponse()
            if response.status != expected:
                current = status()
                selections = [(group["name"], group["now"]) for group in current["Groups"]]
                raise AssertionError("Dedicated loopback proxy request failed: HTTP=%s mode=%s selections=%s" %
                                     (response.status, current["Mode"]["actual"], selections))
            response.read()
        finally:
            connection.close()

    def free_after_move(port, host="127.0.0.1"):
        for kind in (socket.SOCK_STREAM, socket.SOCK_DGRAM):
            with socket.socket(socket.AF_INET, kind) as sock:
                if kind == socket.SOCK_STREAM:
                    sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
                sock.bind((host, port))

    selected = []
    held = []
    record = args.home.parent / "runtime-ports.json"

    def allocate(keep=None):
        # Hold TCP and UDP until a complete choice has been made, and remember
        # every selected port before an application operation can bind it.
        for _ in range(100):
            tcp = socket.socket()
            tcp.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            tcp.bind(("127.0.0.1", 0))
            port = tcp.getsockname()[1]
            udp = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
            try:
                udp.bind(("127.0.0.1", port))
            except OSError:
                tcp.close()
                udp.close()
                continue
            if port in selected or port in (7897, args.fixture_port):
                tcp.close()
                udp.close()
                continue
            selected.append(port)
            record.write_text(json.dumps(selected))
            if keep == "tcp":
                tcp.listen(1)
                udp.close()
                held.append(tcp)
            elif keep == "udp":
                tcp.close()
                held.append(udp)
            else:
                tcp.close()
                udp.close()
            return port
        raise AssertionError("Could not allocate a dedicated unprivileged test port")

    def change(mixed, controller, *extra, success=True):
        return cli("settings", "ports", "--mixed-port", str(mixed),
                   "--controller-port", str(controller), *extra, success=success)

    initial = settings()
    if (initial["mixed_port"], initial["controller_port"]) != (7897, 0):
        raise AssertionError("Unexpected baseline settings in the dedicated test home")
    if status()["ControlSocket"] != str(control_socket) or not api("/version").get("version"):
        raise AssertionError("Default managed controller did not answer via the instance socket")
    baseline_manifest = manifest()
    config_path = args.home / "installation" / "current" / "config.yaml"
    baseline_config = config_path.read_bytes()
    baseline_other = without_ports(baseline_config)
    original_other = baseline_other
    profile_index = args.home / "profiles.json"
    fixture_id = json.loads(cli("profile", "show", "fixture"))["id"]
    profile_dir = args.home / "profiles" / fixture_id
    rules_document = profile_dir / "rules.yaml"

    def saved_profile_state():
        documents = ("source.yaml", "rules.yaml", "proxies.yaml", "groups.yaml", "overrides/default.yaml")
        return profile_index.read_bytes(), tuple(
            path.read_bytes() if path.exists() else None for path in (profile_dir / name for name in documents)
        )

    saved_profile = saved_profile_state()
    if rules_document.exists():
        raise AssertionError("The dedicated port profile must start without incremental edits")
    unit_hash = digest(args.unit)
    pointer = os.readlink(args.home / "installation" / "current")
    pid = status()["Service"]["PID"]

    def invariant(expected_profile):
        current = manifest()
        if current["secret"] != baseline_manifest["secret"] or current["id"] != baseline_manifest["id"]:
            raise AssertionError("Port changes replaced the managed credential or installation identity")
        if digest(args.unit) != unit_hash or saved_profile_state() != expected_profile:
            raise AssertionError("Port changes modified the unit or saved profile")
        if without_ports(config_path.read_bytes()) != baseline_other:
            raise AssertionError("Port changes regenerated or changed unrelated effective configuration")

    try:
        mixed_a, control_a, mixed_b, control_b = (allocate() for _ in range(4))
        tcp_conflict, udp_conflict = allocate("tcp"), allocate("udp")
        for port in (tcp_conflict, udp_conflict):
            change(port, control_a, "--dry-run", success=False)
            if os.readlink(args.home / "installation" / "current") != pointer or status()["Service"]["PID"] != pid:
                raise AssertionError("Preflight conflict mutated installation or stopped the running core")
            if config_path.read_bytes() != baseline_config:
                raise AssertionError("Preflight conflict changed the active configuration")
        change(mixed_a, tcp_conflict, "--dry-run", success=False)
        if os.readlink(args.home / "installation" / "current") != pointer or status()["Service"]["PID"] != pid:
            raise AssertionError("Controller TCP conflict changed the running core")
        print("TCP/UDP conflict preflights preserved active process and configuration")

        # Complete an actual proxy request over a TCP tunnel established before PATCH.
        tunnel = HTTPConnection("127.0.0.1", 7897, timeout=5)
        try:
            tunnel.set_tunnel("127.0.0.1", args.fixture_port)
            tunnel.connect()
            moved = json.loads(change(mixed_a, 0))
            assert moved["hot_applied"] and not moved["restarted"]
            assert status()["Service"]["PID"] == pid and api("/configs")["mixed-port"] == mixed_a
            proxy_request(mixed_a)
            tunnel.request("GET", "/port-check")
            response = tunnel.getresponse()
            assert response.status == 200 and response.read()
        finally:
            tunnel.close()
        free_after_move(7897)
        print("Proxy-only change moved the listener in the same PID and kept an established CONNECT tunnel usable")

        for enabled, address, old_host, live_host in (
                ("true", "127.0.0.2", "127.0.0.1", "127.0.0.2"),
                ("false", "*", "127.0.0.2", "127.0.0.1")):
            rebound = json.loads(change(mixed_a, 0, "--allow-lan=" + enabled, "--bind-address", address))
            assert rebound["hot_applied"] and not rebound["restarted"]
            assert status()["Service"]["PID"] == pid
            actual = api("/configs")
            assert actual["allow-lan"] == (enabled == "true") and actual["bind-address"] == address
            free_after_move(mixed_a, old_host)
            proxy_request(mixed_a, host=live_host)
        print("Changing LAN access and binding moved the proxy between two loopback addresses in the same PID")

        # After preflight, take the pending port while this specific core cannot
        # process the PATCH. Mihomo v1.19.33 can return 204 despite losing its
        # mixed listener. Recovery must rebind the old one before reporting failure.
        previous = os.readlink(config_path.parent)
        race_port = allocate()
        with socket.socket() as occupant, ExitStack() as processes:
            with instance.paused_core(pid):
                changing = processes.enter_context(subprocess.Popen(
                    instance.fixture("settings", "ports", "--mixed-port", str(race_port)),
                    stdout=subprocess.PIPE, stderr=subprocess.PIPE))
                deadline = time.monotonic() + 12
                journal = args.home / "apply-pending.json"
                while not (journal.exists() and json.loads(journal.read_bytes()).get("reloading")):
                    if changing.poll() is not None or time.monotonic() >= deadline:
                        raise AssertionError("Settings transaction did not dispatch its listener update")
                    time.sleep(.015)
                occupant.bind(("127.0.0.1", race_port))
                occupant.listen()
            changing.communicate(timeout=45)
            assert changing.returncode != 0, "Accepted a proxy port held by another process"
            assert os.readlink(config_path.parent) == previous and status()["Service"]["PID"] == pid
            assert api("/configs")["mixed-port"] == mixed_a
            proxy_request(mixed_a)
            assert not (args.home / "apply-pending.json").exists()
        print("Post-preflight conflict restored the previous generation and working proxy listener in the same process")

        change(7897, 0)
        pointer = os.readlink(config_path.parent)
        change(7897, 0)  # No-op requires no restart acknowledgement.
        if os.readlink(args.home / "installation" / "current") != pointer or status()["Service"]["PID"] != pid:
            raise AssertionError("An unchanged port request restarted or replaced the installation")
        change(mixed_a, control_a, "--dry-run")
        change(mixed_a, control_a, success=False)  # Running service requires explicit restart consent.
        if os.readlink(args.home / "installation" / "current") != pointer or status()["Service"]["PID"] != pid:
            raise AssertionError("Dry run or missing restart acknowledgment changed the core")

        # Editing the selected profile hot-reloads it. The following port moves
        # must preserve both the live rule and the saved profile.
        cli("profile", "edit-rules", fixture_id, body=json.dumps(["DOMAIN,pending-config.invalid,REJECT"]).encode())
        edited_profile = saved_profile_state()
        if edited_profile == saved_profile or status()["ProfilePending"] or status()["Service"]["PID"] != pid:
            raise AssertionError("Editing a selected profile did not hot reload it in place")
        live_rules = api("/rules")["rules"]
        if live_rules[0]["payload"] != "pending-config.invalid":
            raise AssertionError("The live controller did not observe the saved rule edit")
        if live_rules[-1]["type"] != "Match":
            raise AssertionError("Editing a rule displaced the fixture's terminal MATCH rule")
        baseline_other = without_ports(config_path.read_bytes())
        change(mixed_a, control_a, "--restart")
        if settings() != dict(initial, mixed_port=mixed_a, controller_port=control_a) or not status()["Service"]["Active"]:
            raise AssertionError("External controller change did not commit and restart successfully")
        if status()["Service"]["PID"] == pid:
            raise AssertionError("Running port move did not replace the old process")
        invariant(edited_profile)
        api("/version")
        check_external_controller(control_a)
        proxy_request(mixed_a)
        free_after_move(7897)
        print("Port change through the shared application use case preserved effective YAML, identity, secret, unit and saved-profile edits")

        change(control_a, mixed_a, "--restart")  # Both desired TCP endpoints belonged to this core.
        invariant(edited_profile)
        api("/version")
        proxy_request(control_a)
        change(mixed_a, control_a, "--restart")
        invariant(edited_profile)
        print("Running core can safely swap its own proxy/controller endpoints")

        subprocess.run(["python3", str(args.pty_script), "--binary", str(args.binary),
                        "--home", str(args.home), "--service-name", args.service_name,
                        "--mode", "runtime-settings", "--mixed-port", str(mixed_b),
                        "--controller-port", str(control_b), "--fixture-port", str(args.fixture_port),
                        "--conflict-port", str(tcp_conflict), "--output", str(args.output)], check=True)
        if settings() != dict(initial, mixed_port=mixed_b, controller_port=control_b) or not status()["Service"]["Active"]:
            raise AssertionError("Real TUI port move did not commit or preserve active service state")
        invariant(edited_profile)
        api("/version")
        proxy_request(mixed_b)
        free_after_move(mixed_a)
        free_after_move(control_a)

        cli("core", "stop")
        change(mixed_a, control_a)
        if status()["Service"]["Active"]:
            raise AssertionError("Changing stopped-core settings started the service")
        invariant(edited_profile)
        free_after_move(mixed_b)
        free_after_move(control_b)
        cli("profile", "edit-rules", fixture_id, body=b"[]")
        cli("profile", "apply", "fixture")
        if settings() != dict(initial, mixed_port=mixed_a, controller_port=control_a) or status()["Service"]["Active"]:
            raise AssertionError("Profile application discarded the new ports or started the stopped core")
        baseline_other = original_other
        invariant(saved_profile)
        cli("core", "start")
        api("/version")
        proxy_request(mixed_a)
        change(7897, 0, "--restart")
        if settings() != initial or not status()["Service"]["Active"]:
            raise AssertionError("Test could not restore its original dedicated ports")
        api("/version")
        invariant(saved_profile)
        for port in (mixed_a, control_a, mixed_b, control_b):
            free_after_move(port)
        print("Stopped settings stayed stopped; profile application kept settings; baseline restored")

        password = secrets.token_urlsafe(24)
        before_auth = status()["Service"]["PID"]
        accounts = {"test-user": password}
        result = json.loads(cli("settings", "proxy-auth", body=json.dumps(accounts).encode()))
        assert result["hot_applied"] and not result["restarted"]
        assert status()["Service"]["PID"] == before_auth
        proxy_request(7897, expected=407)
        proxy_request(7897, credentials="test-user:" + password)
        cli("settings", "proxy-auth", body=b"{}")
        proxy_request(7897)
        assert status()["Service"]["PID"] == before_auth
        print("Full reload applied and cleared proxy authentication in the same process, verified with live HTTP traffic")
    finally:
        for sock in held:
            sock.close()


if __name__ == "__main__":
    main()
