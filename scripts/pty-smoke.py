#!/usr/bin/env python3
"""Exercise Bubble Tea through an actual controlling PTY, using stdlib only.

Run empty mode before installing, installed mode while the dedicated test service
is running. This is separate from Go model tests and never uses a real user home.
"""
import argparse
import json
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import time

from pty_driver import ANSI, PROFILE_UPDATE_ICON, Screen, Terminal, cell_width, char_width

LOG_FOLLOWING = "Live · Following"


def wait_log_subscription(terminal):
    live_states = ("Waiting for new logs", LOG_FOLLOWING, "Connection restored")
    terminal.wait_until(lambda: any(state in terminal.screen.text() for state in live_states),
                        "Log subscription did not become ready", timeout=20)


def start_with_port_conflict(terminal, instance, occupied_port, manual_port):
    def status():
        return json.loads(subprocess.check_output(instance.product("status", "--json"), timeout=15))

    terminal.click_text("Start core")
    terminal.wait("Start port conflict")
    terminal.wait(str(occupied_port))
    terminal.wait("Use this port and start")
    terminal.settle()
    if not re.search(r"›\s*(?:\[\s*)?Cancel\b", terminal.screen.text()):
        raise AssertionError("Start conflict did not focus Cancel\n" + terminal.screen.text())
    terminal.key(b"\r")
    terminal.wait_absent("Start port conflict")
    observed = status()
    if observed["MixedPort"] != occupied_port or observed["Service"]["Active"]:
        raise AssertionError("Cancel changed the stored port or started the service")

    # The CLI remains non-interactive while the operator has made no choice.
    blocked = subprocess.run(instance.product("core", "start"), capture_output=True, timeout=30)
    if not blocked.returncode or str(occupied_port).encode() not in blocked.stderr:
        raise AssertionError("CLI start did not report the occupied port")

    terminal.click_text("Start core")
    terminal.wait("Use this port and start")
    if manual_port:
        terminal.click_text("Edit manually")
        terminal.wait("Save and start")
        terminal.key(b"\x05\x15" + str(manual_port).encode("ascii"))
        terminal.wait(str(manual_port))
        expected = manual_port
        terminal.click_text("Save and start")
    else:
        screen = terminal.screen.text()
        match = re.search(r"Available port:[ \t]*(\d+)", screen)
        if not match:
            raise AssertionError("Missing port recommendation\n" + screen)
        expected = int(match.group(1))
        terminal.click_text("Use this port and start")
    terminal.wait("Running", timeout=30)
    observed = status()
    if (not observed["Service"]["Active"] or observed["Service"]["PID"] <= 0
            or observed["MixedPort"] != expected or expected == occupied_port):
        raise AssertionError("Started service or stored port did not match the selected port")


def main():
    from e2e_instance import UserInstance

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True)
    parser.add_argument("--home", required=True)
    parser.add_argument("--service-name", required=True)
    parser.add_argument("--mode", choices=["empty", "download-network", "installed", "install-local", "install-local-start", "no-profile", "runtime", "rules", "logs", "runtime-settings"], required=True)
    parser.add_argument("--download-method", choices=["direct", "environment"], default="direct",
                        help="Explicit real download route for download-network mode; never retries another route")
    parser.add_argument("--mihomo-bin")
    parser.add_argument("--fixture-port", type=int, help="Dedicated loopback HTTP fixture port for live log events")
    parser.add_argument("--connection-id", help="Dedicated active fixture connection UUID for runtime mode")
    parser.add_argument("--mixed-port", type=int, help="Dedicated free proxy port for manual start or runtime settings")
    parser.add_argument("--controller-port", type=int, help="Dedicated free replacement API port for runtime-settings mode")
    parser.add_argument("--conflict-port", type=int, help="Occupied fixture port for installation or runtime-settings checks")
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    home = Path(args.home)
    if not home.is_absolute():
        parser.error("--home must be an absolute, dedicated temporary path")
    instance = UserInstance(args.binary, home, args.service_name)
    # The runtime settings editor intentionally displays the managed API key.
    controller_secret = None
    runtime_frame = "Runtime settings scenario did not reach the final overview."
    runtime_stage = "proxy ports"
    if args.mode == "runtime-settings":
        controller_secret = json.loads((home / "installation/current/manifest.json").read_text())["secret"]
    command = instance.product()
    terminal = Terminal(command)
    terminals = [terminal]
    try:
        terminal.wait("Overview")
        terminal.wait_absent("Loading state")
        terminal.wait("q Quit")
        if args.mode == "empty":
            terminal.wait("Download and install")
            terminal.key(b"3")
            terminal.wait("Go to installation")
            for columns, rows in [(80, 24), (120, 32)]:
                terminal.resize(columns, rows)
                terminal.wait("Go to installation")
                terminal.settle()
                if "Subscription URL or config path" in terminal.screen.text():
                    raise AssertionError("uninstalled profile page exposed a source input")
            terminal.click_text("Go to installation")
            terminal.wait("Download and install")
            terminal.key(b"a")
            terminal.settle()
            if "Subscription URL or local YAML path" in terminal.screen.text():
                raise AssertionError("overview shortcut opened import without a core")
            if (home / "profiles.json").exists() or (home / "installation").exists():
                raise AssertionError("installation navigation created a subscription or installed Mihomo")

            # Download method is one choice. The acceleration prefix is visible
            # and does not permit embedded credentials; Esc discards the draft.
            terminal.key(b"n")
            terminal.wait("Resource Downloads")
            for label in ("Direct", "GitHub acceleration", "Custom proxy"):
                terminal.wait(label)
            terminal.key(b"\x1b[C")  # Direct -> GitHub acceleration
            terminal.wait("Acceleration URL")
            terminal.enter_acceleration_url("https://accelerator.example.invalid/")
            terminal.key(b"\x1b")
            terminal.wait_absent("Acceleration URL")

            terminal.key(b"i")
            terminal.resize(24, 8)
            terminal.wait("[Overview ▾]")
            terminal.resize(80, 24)
            terminal.wait("Download and install")
            terminal.key(b"\x1b")
            terminal.wait("q Quit")
            terminal.resize(120, 40)

            # First two version checks pass (preflight and recheck), while the
            # staged executable's third -v blocks inside the real install job.
            slow = home.parent / ("slow-" + args.service_name)
            counter = home.parent / ("counter-" + args.service_name)
            slow.write_text("#!/usr/bin/python3\nfrom pathlib import Path\nimport sys,time\np=Path(" + repr(str(counter)) + ")\nif '-v' in sys.argv:\n n=int(p.read_text())+1 if p.exists() else 1\n p.write_text(str(n))\n if n>=3: time.sleep(60)\n print('Mihomo Meta v1.19.33 linux arm64')\n")
            slow.chmod(0o700)
            terminal.local_ready(slow)
            mark = len(terminal.text())
            terminal.key(b"\r")  # preflight and install, without another page
            terminal.wait("Verify Mihomo", after=mark)
            terminal.key(b"\x1b")
            terminal.wait("Installation canceled", after=mark)
            if (home / "installation").exists():
                raise AssertionError("canceled install left a half installation")
            # Canceling keeps the local executable path as an unsaved draft.
            terminal.key(b"\x03")
            terminal.wait("Press Ctrl+C again to discard changes and quit")
            terminal.exit(b"\x03")
            # SIGTERM must propagate through the application's cancellation
            # context and let rollback finish before Bubble Tea tears down.
            signal_terminal = Terminal(command)
            terminals.append(signal_terminal)
            signal_terminal.wait("Overview")
            signal_terminal.wait_absent("Loading state")
            signal_terminal.wait("q Quit")
            counter.unlink()
            signal_terminal.local_ready(slow)
            signal_terminal.key(b"\r")
            signal_terminal.wait("Verify Mihomo")
            os.kill(signal_terminal.pid, signal.SIGTERM)
            signal_terminal.wait_exit(expected=143)
            if (home / "installation").exists() or list(home.glob(".install-*")) or list(home.glob(".core-stage-*")):
                raise AssertionError("SIGTERM left a half installation or staging directory")
            slow.unlink()
            counter.unlink()
        elif args.mode == "download-network":
            terminal.wait("Download and install")
            terminal.key(b"n")  # Cancel the automatic lookup and open its draft.
            terminal.wait("Resource Downloads")
            terminal.wait("Direct")
            if args.download_method == "environment":
                terminal.click_text("Environment proxy")
            terminal.click_text("Test connection")
            terminal.wait("Mihomo connection tests passed", timeout=90)
            terminal.click_text("Mihomo connection tests passed")
            terminal.wait("Version information")
            terminal.wait("Package connection")
            terminal.wait("Passed")
            terminal.settle()
            if "Package connection: Failed" in terminal.screen.text():
                raise AssertionError("Real remote package connection failed")
            # Testing a draft may query checksums.txt and probe an official file,
            # but cannot deploy files, install a unit or start the core.
            if (home / "installation").exists() or list(home.glob(".install-*")) or list(home.glob(".core-stage-*")):
                raise AssertionError("Connection testing created installation files")
            terminal.key(b"\x1b")
            terminal.wait_absent("Package connection")
            terminal.exit()
        elif args.mode in ("install-local", "install-local-start"):
            if not args.mihomo_bin:
                parser.error("--mihomo-bin is required for a local installation")
            if args.mode == "install-local-start" and not (args.conflict_port or args.mixed_port):
                parser.error("install-local-start requires --conflict-port or --mixed-port")
            if args.mixed_port is not None and not 1024 <= args.mixed_port <= 65535:
                parser.error("--mixed-port must be a dedicated port between 1024 and 65535")
            terminal.local_ready(args.mihomo_bin)
            mark = len(terminal.text())
            terminal.key(b"\r")
            terminal.wait("is installed and verified", after=mark)
            terminal.wait("Import subscription")
            terminal.wait("Start core")
            if args.conflict_port:
                for unexpected in (f"127.0.0.1:{args.conflict_port} is unavailable", "Start port conflict", "Change port"):
                    if unexpected in terminal.text():
                        raise AssertionError("Installation reported a port issue before explicit Start: " + unexpected)
            terminal.key(b"3")
            terminal.wait_absent("Import subscription")
            terminal.key(b"1")
            terminal.wait("Start core")
            if args.mode == "install-local-start" and args.conflict_port:
                start_with_port_conflict(terminal, instance, args.conflict_port, args.mixed_port)
            elif args.mode == "install-local-start":
                subprocess.run(instance.fixture("settings", "ports", "--mixed-port", str(args.mixed_port)), check=True,
                               capture_output=True, timeout=30)

                def service_status():
                    result = subprocess.run(instance.product("status", "--json"), check=True, capture_output=True, timeout=15)
                    return json.loads(result.stdout)["Service"]

                if service_status()["Active"]:
                    raise AssertionError("Installation started the service before the explicit Start core action")
                terminal.click_text("Start core")
                terminal.wait("Running", timeout=30)
                active = service_status()
                if not active["Active"] or active["PID"] <= 0:
                    raise AssertionError("Start core did not start the dedicated service")
            else:
                terminal.key(b"\x1b")
                terminal.wait("Stopped")
            terminal.wait_absent("Import subscription")
            terminal.exit()
        elif args.mode == "no-profile":
            terminal.wait("Running")
            terminal.key(b"2")
            terminal.wait("No subscription selected")
            terminal.exit()
        elif args.mode == "runtime-settings":
            import socket
            from http.client import HTTPConnection
            from e2e_instance import UnixHTTPConnection

            if not all(value and 1024 <= value <= 65535 for value in
                       (args.mixed_port, args.controller_port, args.conflict_port, args.fixture_port)):
                parser.error("runtime-settings requires explicit unprivileged test/fixture ports")

            def cli(*arguments):
                completed = subprocess.run(instance.command(*arguments), stdout=subprocess.PIPE,
                                           stderr=subprocess.PIPE, timeout=60)
                if completed.returncode:
                    raise AssertionError("Dedicated settings test invocation failed: " + " ".join(arguments[:2]))
                return completed.stdout

            initial = json.loads(cli("settings", "show"))
            initial_status = json.loads(cli("status", "--json"))
            initial_pointer = os.readlink(home / "installation" / "current")

            def open_editor(row, title, first_field, value):
                terminal.click_text(row)
                terminal.wait(title)
                terminal.wait(first_field)
                # The card behind the dialog also shows the saved mixed port.
                _, y = terminal.screen.require_text(first_field)
                terminal.click(*terminal.screen.require_text(str(value), first_row=y, last_row=y + 1))
                terminal.settle()

            def replace_input(value):
                terminal.key(b"\x05\x15" + str(value).encode("ascii"))

            def confirm_restart(before):
                terminal.wait("Apply & restart")
                terminal.wait("active connections will be interrupted")
                if json.loads(cli("settings", "show")) != before:
                    raise AssertionError("Settings changed before restart confirmation")
                terminal.click_text("Apply & restart")
                terminal.wait_absent("Edit External Control (API)")

            terminal.resize(160, 45)
            terminal.key(b"7")
            terminal.wait("Proxy Ports")
            terminal.settle()
            open_editor("Proxy Ports", "Edit Proxy Ports", "Mixed Port", initial["mixed_port"])
            replace_input("123q7")
            terminal.wait("123q7")
            terminal.key(b"\x1b")
            terminal.wait_absent("Edit Proxy Ports")
            if json.loads(cli("settings", "show")) != initial or os.readlink(home / "installation" / "current") != initial_pointer:
                raise AssertionError("Canceling a proxy draft changed the installation")

            open_editor("Proxy Ports", "Edit Proxy Ports", "Mixed Port", initial["mixed_port"])
            replace_input(args.conflict_port)
            terminal.key(b"\r")
            terminal.wait("unavailable")
            if json.loads(cli("status", "--json"))["Service"]["PID"] != initial_status["Service"]["PID"]:
                raise AssertionError("Checking an occupied port stopped the running core")
            if json.loads(cli("settings", "show")) != initial:
                raise AssertionError("Checking an occupied port changed the configuration")
            replace_input(args.mixed_port)
            terminal.wait(str(args.mixed_port))
            terminal.wait_absent("unavailable")
            for columns, rows in ((120, 32), (80, 24), (60, 20), (120, 18), (120, 40)):
                terminal.resize(columns, rows)
                terminal.wait("Mixed Port")
                terminal.wait(str(args.mixed_port))
            terminal.key(b"\r")
            terminal.wait_absent("Edit Proxy Ports")
            proxy_applied = dict(initial, mixed_port=args.mixed_port)
            if json.loads(cli("settings", "show")) != proxy_applied:
                raise AssertionError("Applying proxy ports also changed the controller")
            if json.loads(cli("status", "--json"))["Service"]["PID"] != initial_status["Service"]["PID"]:
                raise AssertionError("The proxy-port-only edit replaced Mihomo")

            runtime_stage = "editing the HTTP listener"
            terminal.click_settings_gear("HTTP(S) Listener")
            terminal.wait("Edit External Control (API)")
            terminal.wait("API listening address")
            has_address = bool(initial["controller_port"] or initial.get("https_address"))
            if not has_address or initial.get("external_control_paused"):
                terminal.click_text("Enable HTTP(S) API listeners")
            terminal.wait("API access key")
            # The label can arrive before its value and the rest of the editor.
            terminal.settle()
            if not any(part in terminal.screen.text() for part in (controller_secret[:16], controller_secret[-16:])):
                raise AssertionError("The API access key was not visible in its editor")
            if "Local control socket" in terminal.screen.text() or "control.sock" in terminal.screen.text():
                raise AssertionError("External control exposed the private management socket")
            x, y = terminal.screen.require_text("API listening address")
            terminal.click(x+4, y+2)
            address = "127.0.0.1:%d" % args.controller_port
            replace_input(address)
            terminal.wait(address)
            terminal.key(b"\r")
            confirm_restart(proxy_applied)
            expected = dict(proxy_applied, controller_port=args.controller_port)
            expected.pop("external_control_paused", None)
            if json.loads(cli("settings", "show")) != expected:
                raise AssertionError("External control did not commit the reviewed address")
            if json.loads(cli("status", "--json"))["Service"]["PID"] == initial_status["Service"]["PID"]:
                raise AssertionError("The external controller change did not restart Mihomo")

            # Pause and resume the network listeners through the same switch.
            # Check real requests while keeping the installation credential out of PTY output.
            if json.loads(cli("status", "--json"))["ControlSocket"] != initial_status["ControlSocket"]:
                raise AssertionError("Changing optional HTTP moved the managed control socket")
            def check_version(connection, headers=None):
                try:
                    connection.request("GET", "/version", headers=headers or {})
                    response = connection.getresponse()
                    if response.status != 200 or not json.load(response).get("version"):
                        raise AssertionError("Mihomo controller did not return its version")
                finally:
                    connection.close()

            paused = dict(expected, external_control_paused=True)
            for before, after in ((expected, paused), (paused, expected)):
                runtime_stage = "pausing the listeners" if after.get("external_control_paused") else "resuming the listeners"
                terminal.click_settings_gear("HTTP(S) Listener")
                terminal.wait("Edit External Control (API)")
                terminal.wait("Enable HTTP(S) API listeners")
                terminal.wait(address)
                terminal.settle()
                # The switch is the first tab stop and Save is the last.
                terminal.key(b" ")
                terminal.key(b"\x1b[Z\r")
                confirm_restart(before)
                if json.loads(cli("settings", "show")) != after:
                    raise AssertionError("Toggling external control lost the saved listener configuration")
                check_version(UnixHTTPConnection(initial_status["ControlSocket"]))
                if after.get("external_control_paused"):
                    try:
                        with socket.create_connection(("127.0.0.1", args.controller_port), timeout=5):
                            raise AssertionError("Paused HTTP listener still accepts connections")
                    except ConnectionRefusedError:
                        pass
                else:
                    check_version(HTTPConnection("127.0.0.1", args.controller_port, timeout=5),
                                  {"Authorization": "Bearer " + controller_secret})

            terminal.key(b"2")
            terminal.wait("Proxy providers")
            terminal.wait("PROXY")
            terminal.key(b"5")
            terminal.wait("All remaining traffic")
            terminal.key(b"6")
            wait_log_subscription(terminal)
            connection = HTTPConnection("127.0.0.1", args.mixed_port, timeout=5)
            try:
                connection.connect()
                source_port = connection.sock.getsockname()[1]
                connection.request("GET", "http://127.0.0.1:%d/runtime-settings" % args.fixture_port)
                response = connection.getresponse()
                if response.status != 200:
                    raise AssertionError("New TUI proxy port could not reach its dedicated fixture")
                response.read()
            finally:
                connection.close()
            terminal.wait("127.0.0.1:%s" % source_port)
            terminal.key(b"1")
            # The traffic readings follow the core, profile and network cards.
            terminal.resize(160, 60)
            terminal.wait("Live Traffic")
            terminal.wait("↑ Upload")
            terminal.wait("Session upload")
            terminal.wait("● Running")
            runtime_frame = terminal.screen.text()
            terminal.exit()
        elif args.mode == "rules":
            def cli(*arguments, success=True):
                completed = subprocess.run(instance.command(*arguments), stdout=subprocess.PIPE,
                                           stderr=subprocess.PIPE, timeout=20)
                if (completed.returncode == 0) != success:
                    raise AssertionError("Dedicated rule test invocation returned unexpected status: " + " ".join(arguments[:2]))
                return completed.stdout

            terminal.key(b"5")
            terminal.wait("needle.example.invalid")
            terminal.wait("All remaining traffic")
            terminal.key(b"/")
            terminal.key(b"needle")
            terminal.key(b"\r")  # Commit the filter and focus its first match.
            terminal.wait("1 / 3")
            terminal.wait("REJECT")
            terminal.wait_absent("All remaining traffic")
            # The current viewer expands a truncated value in its own row.
            terminal.resize(24, 25)
            terminal.wait("needle.exampl…")
            terminal.key(b"\r")
            terminal.wait(".invalid")
            terminal.key(b"\x1b")
            terminal.wait_absent(".invalid")
            terminal.resize(60, 20)
            terminal.wait("needle.example.invalid")
            terminal.wait("REJECT")
            terminal.resize(120, 40)
            terminal.key(b"g")
            terminal.wait("1 / 3")

            # Clear the query before checking that unavailable data is hidden.
            terminal.key(b"/")
            terminal.key(b"\x05\x15")
            terminal.key(b"\r")
            terminal.wait("All remaining traffic")
            cli("core", "stop")
            cli("rules", success=False)
            terminal.key(b"g")
            terminal.wait("Rules appear after the core starts")
            terminal.wait_absent("needle.example.invalid")
            cli("core", "start")
            terminal.key(b"g")
            terminal.wait("needle.example.invalid")
            terminal.wait("All remaining traffic")
            terminal.exit()
        elif args.mode == "logs":
            if not args.fixture_port or not 1024 <= args.fixture_port <= 65535:
                parser.error("--fixture-port must be the dedicated loopback fixture's unprivileged port")

            def cli(*arguments, success=True):
                completed = subprocess.run(instance.command(*arguments), stdout=subprocess.PIPE,
                                           stderr=subprocess.PIPE, timeout=20)
                if (completed.returncode == 0) != success:
                    raise AssertionError("Dedicated log test invocation returned unexpected status: " + " ".join(arguments[:2]))
                return completed.stdout

            def log_event():
                # Explicit HTTP proxy traffic to our own fixture emits a real
                # Mihomo TCP event; no external DNS or private URL is involved.
                from http.client import HTTPConnection
                connection = HTTPConnection("127.0.0.1", 7897, timeout=5)
                try:
                    connection.connect()
                    source_port = connection.sock.getsockname()[1]
                    connection.request("GET", "http://127.0.0.1:%d/log-event" % args.fixture_port)
                    response = connection.getresponse()
                    if response.status != 200:
                        raise AssertionError("Dedicated log traffic fixture returned an unexpected status")
                    response.read()
                    return source_port
                finally:
                    connection.close()

            terminal.key(b"6")
            terminal.wait("Search logs")
            # The button reserves room for the longer Resume label. Match
            # the actual button, not the Pause shortcut in the footer.
            terminal.wait_until(lambda: re.search(r"\[ *Pause *\]", terminal.screen.text()),
                                "Logs did not show the Pause button")
            wait_log_subscription(terminal)
            source_port = log_event()
            terminal.wait("127.0.0.1:%s" % source_port)
            # Numeric page navigation already enters the page content.
            terminal.key(b"f")
            terminal.wait("Resume")
            paused_source = log_event()
            terminal.read(0.2)
            if "127.0.0.1:%s" % paused_source in terminal.screen.text():
                raise AssertionError("Paused display showed a newly collected log")
            mark = len(terminal.text())
            terminal.resize(60, 20)
            terminal.wait("Search logs", after=mark)
            mark = len(terminal.text())
            terminal.resize(120, 40)
            terminal.wait("Resume", after=mark)

            terminal.key(b"/")
            terminal.wait("Search logs")
            terminal.key(b"123?q7")
            terminal.wait("123?q7")
            terminal.key(b"\x05\x15")
            terminal.key(b"\r")
            terminal.wait("Search logs")
            terminal.wait("[TCP]")
            terminal.key(b"\x14")
            terminal.wait_absent("q Quit")
            terminal.wait("[TCP]")
            terminal.key(b"\x14")
            terminal.wait("q Quit")
            terminal.key(b"\x1b[F")  # End: reveal cached entries without reconnecting.
            terminal.wait(LOG_FOLLOWING)
            terminal.wait("127.0.0.1:%s" % paused_source)
            if re.search(r"\bGAP\b", terminal.screen.text()):
                raise AssertionError("Display resume invented a GAP log entry")

            cli("core", "stop")
            cli("logs", "--lines", "1", "--duration", "1s", success=False)
            terminal.wait("Capture ended")
            stopped = json.loads(cli("status", "--json"))["Service"]
            if stopped["Active"] or stopped["State"] != "inactive":
                raise AssertionError("Log capture ended without the dedicated service stopping")
            cli("core", "start")
            started = json.loads(cli("status", "--json"))["Service"]
            if not started["Active"] or started["State"] != "active":
                raise AssertionError("Dedicated log-test service did not restart")
            wait_log_subscription(terminal)
            recovered_source = log_event()
            terminal.wait("127.0.0.1:%s" % recovered_source)
            terminal.wait(LOG_FOLLOWING)
            if re.search(r"\bGAP\b", terminal.screen.text()):
                raise AssertionError("Automatic recovery invented a GAP log entry")
            terminal.exit()
        elif args.mode == "runtime":
            if not args.connection_id:
                parser.error("--connection-id is required for runtime mode")

            def cli(*arguments):
                completed = subprocess.run(instance.command(*arguments), stdout=subprocess.PIPE,
                                           stderr=subprocess.PIPE, timeout=20)
                if completed.returncode:
                    raise AssertionError("Dedicated test invocation failed: " + " ".join(arguments[:2]))
                return completed.stdout

            terminal.resize(160, 60)
            terminal.wait("Live Traffic")
            terminal.wait("↑ Upload")
            terminal.wait("Session upload")
            terminal.key(b"4")
            terminal.wait("Close all")
            terminal.key(b"/")
            terminal.paste(args.connection_id)
            # The toolbar renders before the first live connection sample.
            # Wait for the complete query and its unique match before selecting it.
            match_count = re.compile(re.escape(args.connection_id) + r"[^\n]*\b1 / [1-9]\d*\b")
            terminal.wait_until(lambda: match_count.search(terminal.screen.text()),
                                "Connection ID search did not show one live match")
            terminal.key(b"\r")  # finish search and focus its exact match
            terminal.key(b"x")
            terminal.wait("Connection details")
            detail_id = re.compile(r"\bID[ \t]+" + re.escape(args.connection_id) + r"\b")
            terminal.wait_until(lambda: detail_id.search(terminal.screen.text()),
                                "Connection details did not show the reviewed ID")
            terminal.resize(60, 20)
            terminal.wait("Connection details")
            terminal.resize(120, 40)
            terminal.settle()
            terminal.click_text("Close this connection")
            terminal.wait_absent("Close this connection")
            deadline = time.monotonic() + 8
            while any(item["id"] == args.connection_id for item in (json.loads(cli("connections"))["connections"] or [])):
                if time.monotonic() >= deadline:
                    raise AssertionError("The reviewed connection is still present after clicking Close")
                terminal.read(0.1)
            # Closing the final fixture connection must retain already counted
            # bytes; the active list is not a substitute for cumulative totals.
            closed = json.loads(cli("stats"))
            if closed["Connections"]["uploadTotal"] <= 0 or closed["Connections"]["downloadTotal"] <= 0:
                raise AssertionError("Closing connections lost their cumulative bytes")

            terminal.wait("Esc Dismiss")
            terminal.key(b"\x1b")
            terminal.wait_absent("Connection details")
            terminal.key(b"1")
            terminal.resize(160, 60)
            terminal.wait("Live Traffic")
            cli("core", "stop")
            terminal.wait("Stopped")
            stopped = json.loads(cli("stats"))
            if stopped["State"] != "stopped" or stopped["Traffic"] is not None:
                raise AssertionError("Stopped core retained live telemetry")
            cli("core", "start")
            terminal.wait("● Running")
            terminal.wait("↑ Upload")
            terminal.wait("Session upload")
            terminal.exit()
        else:
            def cli(*arguments):
                result = subprocess.run(instance.command(*arguments), check=True,
                                        capture_output=True, timeout=20)
                return json.loads(result.stdout)

            def check_proxy_selection(expected):
                groups = cli("nodes")
                selected = next(group for group in groups if group["name"] == "PROXY")
                if selected["now"] != expected:
                    raise AssertionError("TUI selection was not confirmed by the real API")

            terminal.wait("Running")
            # Locate the sidebar entry so mouse coverage follows its spacing.
            terminal.wait("Settings")
            proxies_row = next(row for row, line in enumerate(terminal.screen.text().splitlines(), 1)
                               if re.match(r"^[ ›]*Proxies\b", line))
            terminal.key(f"\x1b[<0;5;{proxies_row}M\x1b[<0;5;{proxies_row}m".encode("ascii"))
            terminal.wait("Proxy providers")
            terminal.wait("PROXY")
            # Clicking the sidebar already focuses the group heading.
            # Open it once and move to the first member.
            terminal.wait("Enter/o Expand")
            terminal.key(b"o")
            terminal.key(b"\x1b[B")
            terminal.wait_selected_proxy("DIRECT")
            terminal.wait("REJECT")
            # Leave the freshly opened group untouched across the one-second
            # runtime observations and their follow-up core status refresh.
            deadline = time.monotonic() + 2
            while time.monotonic() < deadline:
                terminal.read()
                if terminal.closed:
                    raise AssertionError("The TUI exited with the proxy group open")
                if terminal.screen.synchronized or terminal.screen.state != "text":
                    continue
                if any("PROXY" in line and line.endswith("⌄") for line in terminal.screen.text().splitlines()):
                    raise AssertionError("Startup refresh collapsed the open proxy group\n" + terminal.screen.text())
            for name, delay in (("DIRECT", r"⚡[\ufe0e\ufe0f]?"), ("REJECT", "—")):
                label = re.compile(r"(?<!\w)" + name + r"[ \t]+" + delay + r"(?:[ \t]|$)")
                if not any(label.search(line) for line in terminal.screen.text().splitlines()):
                    raise AssertionError("Missing delay label for " + name + "\n" + terminal.screen.text())
            terminal.key(b"\x1b[C")  # REJECT in the second column
            terminal.wait("Enter Switch node")
            terminal.key(b"\r")
            terminal.wait_selected_proxy("REJECT")
            if "Node selected" in terminal.screen.text():
                raise AssertionError("Confirmed node selection displayed a redundant notification")
            check_proxy_selection("REJECT")

            # Exercise a real candidate click as well as the sidebar click.
            terminal.click_text("DIRECT")
            terminal.wait_selected_proxy("DIRECT")
            check_proxy_selection("DIRECT")
            terminal.key(b"\x1b[C")
            terminal.wait("Enter Switch node")
            terminal.key(b"\r")
            terminal.wait_selected_proxy("REJECT")
            check_proxy_selection("REJECT")

            # An unbound letter in the page must never restart the service.
            pid = cli("status", "--json")["Service"]["PID"]
            terminal.key(b"r")
            terminal.settle()
            terminal.wait_selected_proxy("REJECT")
            if cli("status", "--json")["Service"]["PID"] != pid:
                raise AssertionError("Pressing r in Proxies restarted the running core")
            terminal.key(b"3")
            terminal.wait("Subscription URL or config path")
            terminal.resize(20, 5)
            time.sleep(0.1)
            terminal.resize(120, 40)
            terminal.key(b"1")
            terminal.wait("Running")
            terminal.exit()
        print("Real PTY scenarios passed: " + args.mode)
    except AssertionError as exc:
        if controller_secret:
            # PTY waits include the screen. Emit only known public labels for diagnostics.
            labels = ("Confirm changes", "Changes to apply", "Save", "Apply settings",
                      "Apply & restart", "reopen the editor", "unavailable", "API access key", "Back to Settings")
            visible = ", ".join(label for label in labels if terminal.screen.find_text(label))
            raise AssertionError(f"{runtime_stage}: {str(exc).splitlines()[0]} (visible: {visible})") from None
        raise
    finally:
        try:
            Path(args.output).parent.mkdir(parents=True, exist_ok=True)
            if controller_secret:
                # Earlier frames can include partially painted credentials.
                transcript = runtime_frame
            else:
                transcript = "\n--- next PTY session ---\n".join(t.text() for t in terminals)
            Path(args.output).write_text(transcript)
        finally:
            for item in terminals:
                item.cleanup()


if __name__ == "__main__":
    try:
        main()
    except (AssertionError, OSError) as exc:
        print(str(exc), file=sys.stderr)
        sys.exit(1)
