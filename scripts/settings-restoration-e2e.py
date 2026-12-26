#!/usr/bin/env python3
"""Exercise dependent settings through the TUI of a dedicated Linux Mihomo instance."""
import argparse
import base64
from contextlib import closing, contextmanager, ExitStack
from http.client import HTTPConnection, HTTPSConnection
import json
from pathlib import Path
import secrets
import socket
import socketserver
import ssl
import subprocess
import threading
import time

from e2e_instance import UserInstance, UnixHTTPConnection, accepted_mixed_connection, inbound_keepalive_timer
from geodata_e2e import local_sources
from pty_driver import Terminal


ORIGIN = "https://panel.fixture.invalid"
EXEMPT = "127.0.0.2"
NETWORK = EXEMPT + "/32"
IDLE, INTERVAL = 3, 11
PROFILE_DNS, OVERRIDE_DNS = "192.0.2.72", "192.0.2.73"


@contextmanager
def settings_page(instance):
    terminal = Terminal(instance.product("--lang", "en"), columns=180, rows=60)
    try:
        terminal.wait("Overview")
        terminal.key(b"7")
        terminal.wait("Proxy Ports")
        yield terminal
        terminal.exit()
    except AssertionError as exc:
        # PTY timeouts include the screen, which can contain a credential.
        exc.args = (str(exc).partition("\n")[0],)
        raise
    finally:
        terminal.cleanup()


def set_field(terminal, label, value):
    terminal.wait(label)
    terminal.settle()
    x, y = terminal.screen.require_text(label)
    terminal.click(x + 1, y + 2)
    terminal.key(b"\x05\x15" + value.encode())


def saved_settings(instance):
    return json.loads(subprocess.check_output(instance.fixture("settings", "show")))


def check_timers(port, enabled):
    with accepted_mixed_connection(port) as client:
        first = inbound_keepalive_timer(client)
        if not enabled:
            assert first is None, f"disabled connection has a keepalive timer of {first}s"
            return
        assert first is not None and abs(first - IDLE) < 1, f"expected {IDLE}s idle, got {first}s"
        # A longer interval makes the kernel's rearm after the first probe
        # distinguishable from any remaining portion of the idle countdown.
        deadline = time.monotonic() + IDLE + 3
        while time.monotonic() < deadline:
            timer = inbound_keepalive_timer(client)
            if timer is not None and abs(timer - INTERVAL) < 1:
                return
            time.sleep(0.05)
        raise AssertionError(f"accepted socket did not rearm with a {INTERVAL}s probe interval")


def wait_setting_control(terminal, label, value):
    terminal.wait_until(lambda: terminal.screen.setting_control(label, value),
                        f"Missing {label} control: {value}", timeout=30)
    return terminal.screen.setting_control(label, value)


def click_save(terminal):
    # The dialog description can also start with “Save”.
    terminal.click(*wait_setting_control(terminal, "Cancel", "Save"))


def wait_keepalive_control(terminal, enabled, *, editor=False):
    if editor:
        return wait_setting_control(terminal, "Enable TCP Keep Alive", "░░██" if enabled else "██░░")
    return wait_setting_control(terminal, "TCP Keep Alive", "On ❯" if enabled else "Off ❯")


def open_keepalive(terminal, enabled):
    # A notification can name the same setting. Click the row's saved value.
    terminal.click(*wait_keepalive_control(terminal, enabled))
    terminal.wait("Enable TCP Keep Alive")
    if enabled:
        terminal.wait("Idle before first probe")
        terminal.wait("Probe interval")
    else:
        # Read-only labels wrap; verify that both retained values are visible.
        wait_setting_control(terminal, "Idle before first", f"{IDLE} s")
        wait_setting_control(terminal, "Probe interval", f"{INTERVAL} s")
    return wait_keepalive_control(terminal, enabled, editor=True)


def check_saved_keepalive(instance, enabled):
    status = json.loads(subprocess.check_output(instance.product("status", "--json")))
    current = status["CoreSettings"]
    assert current["disable_keep_alive"] == ("off" if enabled else "on"), "saved keepalive switch mismatch"
    assert (int(current["keep_alive_idle"]), int(current["keep_alive_interval"])) == (IDLE, INTERVAL)
    return status["Service"]


def configure_keepalive(terminal, instance):
    terminal.click_text("Connections & DNS")
    open_keepalive(terminal, True)
    for value in (IDLE, INTERVAL):
        terminal.key(b"\t\x05\x15" + str(value).encode("ascii"))
    click_save(terminal)
    terminal.wait_absent("Enable TCP Keep Alive")
    terminal.wait("Enter Edit TCP Keep Alive")  # The summary stays On while the save runs.
    wait_keepalive_control(terminal, True)
    assert not check_saved_keepalive(instance, True)["Active"], "saving both timers started the stopped service"


def check_keepalive(terminal, instance, port):
    terminal.click_text("Connections & DNS")
    check_timers(port, True)
    for enabled in (False, True):
        pid = check_saved_keepalive(instance, not enabled)["PID"]
        switch = open_keepalive(terminal, not enabled)
        terminal.click(*switch)
        wait_keepalive_control(terminal, enabled, editor=True)
        click_save(terminal)
        terminal.wait("Change TCP Keep Alive?")
        terminal.wait("Back to edit")
        terminal.wait("Apply & restart")
        terminal.key(b"\r")  # Safe default returns to the same draft.
        terminal.wait_absent("Change TCP Keep Alive?")
        wait_keepalive_control(terminal, enabled, editor=True)
        assert check_saved_keepalive(instance, not enabled)["PID"] == pid, "review restarted the core"
        click_save(terminal)
        terminal.wait("Change TCP Keep Alive?")
        terminal.click_text("Apply & restart")
        terminal.wait_absent("Change TCP Keep Alive?", timeout=30)
        wait_keepalive_control(terminal, enabled)
        service = check_saved_keepalive(instance, enabled)
        assert service["Active"] and service["PID"] != pid, "keepalive change did not restart the core"
        check_timers(port, enabled)
    print(f"TCP Keep Alive off and on: no timer while off, restored {IDLE}s idle and {INTERVAL}s probe interval", flush=True)


def configure_controller(terminal, instance, tls_port):
    initial = saved_settings(instance)
    terminal.click_settings_gear("HTTP(S) Listener")
    terminal.wait("Enable HTTP(S) API listeners")
    terminal.click_text("HTTPS-API")
    set_field(terminal, "HTTPS-API listening address", f"127.0.0.1:{tls_port}")
    set_field(terminal, "Certificate file path", "test.crt")
    set_field(terminal, "Private key file path", "test.key")
    terminal.click_text("API CORS Header Configuration")
    set_field(terminal, "Allowed origins", ORIGIN)
    if not initial.get("allow_private_network"):
        terminal.click_text("Allow private network access")
    terminal.click_text("Routing mark and DoH")
    set_field(terminal, "Listener routing mark", "23")
    set_field(terminal, "DoH server path", "/fixture-dns")
    click_save(terminal)
    terminal.wait_absent("Edit External Control (API)")
    expected = dict(initial, https_address=f"127.0.0.1:{tls_port}", certificate_path="test.crt",
                    private_key_path="test.key", allowed_origins=ORIGIN, allow_private_network=True,
                    routing_mark=23, doh_path="/fixture-dns")
    assert saved_settings(instance) == expected, "controller fixture settings were not saved"
    # A nonzero Linux socket mark needs capabilities the user service lacks.
    # Round-trip that value while stopped, then start the real listeners with mark 0.
    for paused in (True, False):
        toggle_controller(terminal, paused, running=False)
        assert saved_settings(instance) == (dict(expected, external_control_paused=True) if paused else expected)
    terminal.click_settings_gear("HTTP(S) Listener")
    terminal.wait("Enable HTTP(S) API listeners")
    terminal.click_text("Routing mark and DoH")
    set_field(terminal, "Listener routing mark", "0")
    click_save(terminal)
    terminal.wait_absent("Edit External Control (API)")
    del expected["routing_mark"]
    assert saved_settings(instance) == expected
    return expected


def toggle_controller(terminal, paused, *, running):
    terminal.click_settings_gear("HTTP(S) Listener")
    terminal.wait("Enable HTTP(S) API listeners")
    terminal.key(b" ")
    # The editor changes height when the listeners are enabled. Wait for the
    # new frame before looking up the Save button's position.
    read_only = "Enable the listeners to edit these settings."
    if paused:
        terminal.wait(read_only)
    else:
        terminal.wait_absent(read_only)
    click_save(terminal)
    if running:
        terminal.wait("Apply & restart")
        terminal.click_text("Apply & restart")
    terminal.wait_absent("Edit External Control (API)", timeout=30)


def check_controller(terminal, instance, settings, tls_port, certificate):
    http_port = settings["controller_port"]
    secret = json.loads((instance.home / "installation/current/manifest.json").read_text())["secret"]
    tls = ssl.create_default_context(cafile=str(certificate))

    def check_endpoints():
        for connection in (HTTPConnection("127.0.0.1", http_port, timeout=5),
                           HTTPSConnection("127.0.0.1", tls_port, timeout=5, context=tls)):
            with closing(connection):
                connection.request("GET", "/version")
                response = connection.getresponse()
                assert response.status == 401, "controller accepted a request without its key"
                response.read()
                connection.request("GET", "/version", headers={"Authorization": "Bearer " + secret})
                response = connection.getresponse()
                assert response.status == 200 and json.load(response).get("version")
                connection.request("OPTIONS", "/version", headers={
                    "Origin": ORIGIN, "Access-Control-Request-Method": "GET",
                    "Access-Control-Request-Private-Network": "true",
                })
                response = connection.getresponse()
                assert response.status in (200, 204) and response.getheader("Access-Control-Allow-Origin") == ORIGIN
                assert response.getheader("Access-Control-Allow-Private-Network") == "true"
                response.read()
                # An A query for probe.fixture.invalid, answered by the local profile.
                question = bytes.fromhex("123401000001000000000000") + b"\x05probe\x07fixture\x07invalid\0\0\1\0\1"
                connection.request("POST", settings["doh_path"], question, {"Content-Type": "application/dns-message"})
                response = connection.getresponse()
                answer = response.read()
                assert response.status == 200 and response.getheader("Content-Type") == "application/dns-message"
                assert answer[:2] == question[:2] and answer[2] & 0x80 and answer[3] & 0x0f == 0
                assert answer.endswith(socket.inet_aton("192.0.2.71")), "unexpected DoH answer"

    check_endpoints()
    for paused in (True, False):
        toggle_controller(terminal, paused, running=True)
        expected = dict(settings, external_control_paused=True) if paused else settings
        assert saved_settings(instance) == expected, "toggling the listeners changed a saved field"
        if paused:
            for port in (http_port, tls_port):
                try:
                    with socket.create_connection(("127.0.0.1", port), timeout=3):
                        raise AssertionError(f"paused listener still accepts TCP on {port}")
                except ConnectionRefusedError:
                    pass
            with closing(UnixHTTPConnection(str(instance.home / "installation/runtime/control.sock"))) as private:
                private.request("GET", "/version")
                response = private.getresponse()
                assert response.status == 200 and json.load(response).get("version")
        else:
            check_endpoints()
    print("Controller HTTP and HTTPS refused connections while paused. TLS, original key, CORS and DoH restored", flush=True)


def check_auth(terminal, instance, port, origin):
    password = secrets.token_urlsafe(24)

    def request(source, expected, username=None):
        with closing(HTTPConnection("127.0.0.1", port, timeout=5, source_address=(source, 0))) as link:
            headers = {}
            if username:
                credentials = base64.b64encode((username + ":" + password).encode()).decode()
                headers["Proxy-Authorization"] = "Basic " + credentials
            link.request("GET", f"http://127.0.0.1:{origin.server_port}/routed", headers=headers)
            response = link.getresponse()
            assert response.status == expected, f"proxy from {source}: HTTP {response.status}, expected {expected}"
            if expected == 200:
                assert response.read() == origin.content["/routed"], "proxy did not reach the local origin"

    def open_auth():
        terminal.click_text("User Authentication")
        terminal.wait("Add user")
        terminal.settle()

    def save_accounts(warning, count):
        click_save(terminal)
        terminal.wait(warning)
        terminal.click_text("Apply settings")
        terminal.wait(("1 user" if count else "Not configured") + " ❯", timeout=30)
        saved = saved_settings(instance)
        assert saved.get("proxy_user_count", 0) == count and saved["skip_auth_prefixes"] == NETWORK

    def check_policy(username):
        request(EXEMPT, 200)
        request("127.0.0.1", 407)
        request("127.0.0.1", 200, username)

    open_auth()
    terminal.key(b"first\t" + password.encode())
    terminal.click_text("Exceptions")
    terminal.wait("skip-auth-prefixes")
    terminal.key(b"\t" + NETWORK.encode())
    terminal.wait(NETWORK)
    save_accounts("will need a username and password", 1)
    check_policy("first")

    open_auth()
    terminal.click_text("Remove")
    terminal.click_text("Exceptions")
    terminal.wait("Enter a valid account to edit these networks.")
    terminal.wait(NETWORK)
    save_accounts("Removing the last account", 0)
    request(EXEMPT, 200)
    request("127.0.0.1", 200)

    open_auth()
    terminal.click_text("Exceptions")
    terminal.wait("Enter a valid account to edit these networks.")
    terminal.wait(NETWORK)
    terminal.key(b"\x1b")
    terminal.wait_absent("Add user")
    open_auth()
    terminal.key(b"replacement")
    terminal.key(b"\t" + password.encode())
    save_accounts("will need a username and password", 1)
    check_policy("replacement")
    request("127.0.0.1", 403, "first")
    print(f"Proxy auth retained {NETWORK}: exempt source HTTP 200, other source 407 or 200 with the replacement account", flush=True)


@contextmanager
def dns_resolver(address):
    """Answer only the fixture's A questions, without forwarding any traffic."""
    questions = tuple(b"\x06" + label + b"\x07fixture\x07invalid\0\0\1\0\1"
                      for label in (b"before", b"during", b"return"))

    class Resolver(socketserver.BaseRequestHandler):
        def handle(self):
            packet, sock = self.request
            question = packet[12:12 + len(questions[0])]
            if question.lower() not in questions:
                return
            # Echo the ID and question, omit EDNS and point the A record at offset 12.
            reply = packet[:2] + bytes.fromhex("81800001000100000000") + question
            reply += bytes.fromhex("c00c000100010000000a0004") + socket.inet_aton(address)
            sock.sendto(reply, self.client_address)

    with socketserver.UDPServer(("127.0.0.1", 0), Resolver) as server:
        worker = threading.Thread(target=server.serve_forever, args=(0.05,), daemon=True)
        worker.start()
        try:
            yield f"udp://127.0.0.1:{server.server_address[1]}"
        finally:
            server.shutdown()
            worker.join()


def check_dns_override(instance, upstream):
    def probe(label, expected):
        raw = subprocess.check_output(instance.product("status", "--json"))
        status = json.loads(raw)
        assert upstream.encode() not in raw and "DNSOverride" not in status, "status exposed private DNS settings"
        service = status["Service"]
        assert service["Active"] and service["PID"] > 0, "expected an active core"
        # Use a fresh name after each edit so a cached response cannot mask a bad reload.
        with closing(UnixHTTPConnection(str(instance.home / "installation/runtime/control.sock"))) as private:
            private.request("GET", f"/dns/query?name={label}.fixture.invalid&type=A")
            response = private.getresponse()
            assert response.status == 200, f"DNS lookup failed ({label}): HTTP {response.status}"
            answers = json.load(response).get("Answer") or []
            assert [answer.get("data") for answer in answers] == [expected], f"wrong DNS upstream ({label})"
        return service["PID"]

    pid = probe("before", PROFILE_DNS)
    inherited, applied = "Inherited ❯", "Redir-Host ❯"
    with settings_page(instance) as terminal:
        terminal.click_text("Connections & DNS")
        terminal.click(*wait_setting_control(terminal, "DNS Override", inherited))
        terminal.wait("Enable instance override")
        terminal.key(b" ")
        terminal.wait("One address per line.")
        terminal.click_text("Redir-Host")
        # The hint is outside the editor and can move below it on narrow screens.
        terminal.key(b"\t\t")  # Selected mode -> IPv6 group -> nameservers.
        terminal.paste(upstream)
        terminal.wait(upstream)
        click_save(terminal)
        terminal.wait_absent("Enable instance override")
        wait_setting_control(terminal, "DNS Override", applied)
        assert probe("during", OVERRIDE_DNS) == pid, "enabling DNS override restarted the core"

    # A new client must load the saved override independently of the draft.
    with settings_page(instance) as terminal:
        terminal.click_text("Connections & DNS")
        control = wait_setting_control(terminal, "DNS Override", applied)
        assert upstream not in terminal.screen.text(), "settings summary exposed the resolver address"
        terminal.click(*control)
        terminal.wait(upstream)
        terminal.key(b" ")
        # The read-only view is shorter, so Save moves after the toggle.
        wait_setting_control(terminal, "Enable instance override", "██░░")
        click_save(terminal)
        terminal.wait_absent("Enable instance override")
        control = wait_setting_control(terminal, "DNS Override", inherited)
        assert probe("return", PROFILE_DNS) == pid, "disabling DNS override restarted the core"
        terminal.click(*control)
        terminal.wait("Enable instance override")
        terminal.wait(upstream)  # Disabled options are retained for the next activation.
        terminal.key(b"\x1b")
        terminal.wait_absent("Enable instance override")
    print("DNS override switched upstream and restored profile answers without restarting the core", flush=True)


def verify(instance, origin, profile_dns):
    # Reserve distinct loopback ports for both controllers and the mixed listener.
    with ExitStack() as held:
        ports = []
        for _ in range(3):
            sock = held.enter_context(socket.socket())
            sock.bind(("127.0.0.1", 0))
            ports.append(sock.getsockname()[1])
        mixed, http, https = ports
        udp = held.enter_context(socket.socket(socket.AF_INET, socket.SOCK_DGRAM))
        udp.bind(("127.0.0.1", mixed))
    subprocess.run(instance.fixture("settings", "ports", "--mixed-port", str(mixed),
                                    "--controller-port", str(http)), check=True, stdout=subprocess.DEVNULL)
    profile = instance.home / "doh-fixture.yaml"
    profile.write_text(f"dns: {{enable: true, use-hosts: true, use-system-hosts: false, nameserver: ['{profile_dns}']}}\n"
                       "hosts: {'probe.fixture.invalid': 192.0.2.71}\nrules: ['MATCH,DIRECT']\n")
    subprocess.run(instance.fixture("profile", "add", str(profile), "--name", "local-doh"), check=True,
                   stdout=subprocess.DEVNULL)
    runtime = instance.home / "installation/runtime"
    certificate = runtime / "test.crt"
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                    "-subj", "/CN=127.0.0.1", "-addext", "subjectAltName=IP:127.0.0.1",
                    "-keyout", str(runtime / "test.key"), "-out", str(certificate)],
                   check=True, capture_output=True)
    with settings_page(instance) as terminal:
        settings = configure_controller(terminal, instance, https)
        configure_keepalive(terminal, instance)
    subprocess.run(instance.product("core", "start"), check=True, stdout=subprocess.DEVNULL)
    with settings_page(instance) as terminal:
        check_controller(terminal, instance, settings, https, certificate)
        check_keepalive(terminal, instance, mixed)
        terminal.click_text("Ports & Access")
        terminal.wait("HTTP(S) Listener")
        check_auth(terminal, instance, mixed, origin)
    with dns_resolver(OVERRIDE_DNS) as upstream:
        check_dns_override(instance, upstream)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--home", type=Path, required=True)
    parser.add_argument("--service-name", required=True)
    parser.add_argument("--mihomo", type=Path, required=True)
    args = parser.parse_args()
    instance = UserInstance(args.binary, args.home, args.service_name)
    with instance.stopped_core(args.mihomo), local_sources() as origin, dns_resolver(PROFILE_DNS) as profile_dns:
        try:
            verify(instance, origin, profile_dns)
        finally:
            subprocess.run(instance.product("core", "stop"), check=True, stdout=subprocess.DEVNULL)


if __name__ == "__main__":
    main()
