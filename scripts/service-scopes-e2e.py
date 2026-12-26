#!/usr/bin/env python3
"""User and system TUN checks in a dedicated Linux test VM.

Called by service-scopes-e2e.sh with a packaged executable. A dev build uses
only local fixtures for TUN. A release build also verifies its official digest
on the first deployment of the system helper.
"""
import argparse
from contextlib import contextmanager
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import signal
import socket
import socketserver
import struct
import subprocess
import threading
import time
import uuid


def run(command, success=True, timeout=90, env=None):
    result = subprocess.run([str(x) for x in command], stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, timeout=timeout, env=env)
    if success is not None and (result.returncode == 0) != success:
        # Commands print redacted application diagnostics; never print status or
        # profile output, which is retained only in process memory.
        raise AssertionError("Unexpected command result: %s\n%s" %
                             (" ".join(str(x) for x in command[:5]),
                              result.stderr.decode(errors="replace")[-2500:]))
    return result


def wait(predicate, timeout=20):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = predicate()
        if value:
            return value
        time.sleep(0.1)
    raise AssertionError("Timed out waiting for dedicated runtime condition")


def available_port():
    with socket.socket() as tcp, socket.socket(type=socket.SOCK_DGRAM) as udp:
        tcp.bind(("127.0.0.1", 0))
        port = tcp.getsockname()[1]
        udp.bind(("127.0.0.1", port))
        return port


class HTTPFixture(socketserver.StreamRequestHandler):
    def handle(self):
        self.connection.settimeout(5)
        request = self.rfile.readline()
        while self.rfile.readline() not in (b"\r\n", b"\n", b""):
            pass
        if request.startswith(b"CONNECT "):
            self.server.connects.append(request.split()[1].decode())
            self.wfile.write(b"HTTP/1.1 200 Connection Established\r\n\r\n")
            self.wfile.flush()
            request = self.rfile.readline()
            while self.rfile.readline() not in (b"\r\n", b"\n", b""):
                pass
        body = b"lazyclash-scope-fixture\n"
        self.wfile.write(b"HTTP/1.1 200 OK\r\nContent-Length: " +
                         str(len(body)).encode() + b"\r\nConnection: close\r\n\r\n" + body)


class DNSFixture(socketserver.DatagramRequestHandler):
    def handle(self):
        query = self.rfile.read()
        if len(query) < 12:
            return
        offset = 12
        while query[offset]:
            offset += query[offset] + 1
        question = query[12:offset + 5]
        self.server.queries += 1
        response = query[:2] + b"\x81\x80\x00\x01\x00\x01\x00\x00\x00\x00" + question
        response += b"\xc0\x0c\x00\x01\x00\x01\x00\x00\x00\x3c\x00\x04" + socket.inet_aton("203.0.113.77")
        self.wfile.write(response)


class OrbStackServiceDefaults:
    """Temporarily remove OrbStack's global weakening of unit sandbox settings.

    The production ownership check intentionally rejects this drop-in. Existing
    services are never restarted; only the test units are started while absent.
    """
    def __init__(self, token):
        self.path = Path("/run/systemd/system/service.d/zzz-lxc-service.conf")
        self.saved = Path("/run/lazyclash-scopes-env-" + token)
        self.digest = None
        self.generator = Path("/etc/systemd/system-generators/lxc")
        self.generator_digest = None
        self.moved = False

    def suspend(self):
        present = run(["sudo", "-n", "test", "-e", self.path], success=None)
        if present.returncode != 0:
            return
        content = run(["sudo", "-n", "cat", self.path]).stdout
        expected = (b"[Service]\nProcSubset=all\nProtectProc=default\nProtectControlGroups=no\n"
                    b"ProtectKernelTunables=no\nNoNewPrivileges=no\nLoadCredential=\n"
                    b"ProtectHome=no\nProtectSystem=no\nPrivateDevices=no\nPrivateTmp=no\n"
                    b"ProtectKernelLogs=no\nProtectKernelModules=no\nReadWritePaths=\nReadOnlyPaths=\n")
        assert content == expected, "Unknown global service drop-in; test environment was not changed"
        self.digest = hashlib.sha256(content).hexdigest()
        generator = run(["sudo", "-n", "cat", self.generator]).stdout
        assert b"fix_systemd_override_unit" in generator and b"zzz-lxc-service.conf" in generator
        self.generator_digest = hashlib.sha256(generator).hexdigest()
        code = """import os,shutil,stat,sys
p,d,g=sys.argv[1:]
for path in (p,g):
 s=os.lstat(path)
 assert stat.S_ISREG(s.st_mode) and s.st_uid==0 and not s.st_mode&0o022
os.mkdir(d,0o700)
shutil.copy2(g,d+'/lxc-generator')
try:
 os.unlink(g)
 os.rename(p,d+'/saved.conf')
except BaseException:
 if not os.path.lexists(g): shutil.copy2(d+'/lxc-generator',g)
 os.unlink(d+'/lxc-generator')
 os.rmdir(d)
 raise
"""
        run(["sudo", "-n", "python3", "-c", code, self.path, self.saved, self.generator])
        self.moved = True
        run(["sudo", "-n", "systemctl", "daemon-reload"])
        run(["sudo", "-n", "test", "-e", self.path], success=False)
        print("Dedicated VM: saved OrbStack global service drop-in and its generator for strict unit verification", flush=True)

    def restore(self):
        if not self.moved:
            return
        content = run(["sudo", "-n", "cat", self.saved / "saved.conf"]).stdout
        assert hashlib.sha256(content).hexdigest() == self.digest, "Saved VM drop-in changed; refusing to overwrite"
        generator = run(["sudo", "-n", "cat", self.saved / "lxc-generator"]).stdout
        assert hashlib.sha256(generator).hexdigest() == self.generator_digest, "Saved LXC generator changed"
        code = """import os,shutil,sys
p,d,g=sys.argv[1:]
assert not os.path.lexists(g)
if os.path.lexists(p):
 assert open(p,'rb').read()==open(d+'/saved.conf','rb').read()
 os.unlink(p)
os.rename(d+'/saved.conf',p)
shutil.copy2(d+'/lxc-generator',g)
os.unlink(d+'/lxc-generator')
os.rmdir(d)
"""
        run(["sudo", "-n", "python3", "-c", code, self.path, self.saved, self.generator])
        run(["sudo", "-n", "systemctl", "daemon-reload"])
        content = run(["sudo", "-n", "cat", self.path]).stdout
        assert hashlib.sha256(content).hexdigest() == self.digest, "Restored VM drop-in digest differs"
        generator = run(["sudo", "-n", "cat", self.generator]).stdout
        assert hashlib.sha256(generator).hexdigest() == self.generator_digest, "Restored LXC generator digest differs"
        self.moved = False
        print("OrbStack global service drop-in and generator restored with original digests; existing services were not restarted", flush=True)


class Instance:
    def __init__(self, work, name, root=False, home=None, binary="lazyclash"):
        self.root = root
        self.name = name
        self.home = Path(home) if home else Path("/var/lib/lazyclash") / name
        prefix = ["sudo", "-n"] if root else []
        product_env = prefix if root else ["env", f"XDG_DATA_HOME={self.home.parent}"]
        self.fixture = product_env + [str(work / "lazyclash-fixture"), "--home", str(self.home), "--service-name", name, "--product-paths"]
        self.command = product_env + [str(work / binary), "--lang", "en"]
        self.owned = False
        self.account = "lc-" + hashlib.sha256(name.encode()).hexdigest()[:12] if root else None
        self.unit = (Path("/etc/systemd/system") if root else Path.home() / ".config/systemd/user") / (name + ".service")

    def cli(self, *args, success=True):
        return run(self.command + list(args), success=success)

    def use_case(self, *args, success=True):
        return run(self.fixture + list(args), success=success)

    def status(self):
        return json.loads(self.cli("status", "--json").stdout)

    def ctl(self, *args):
        return run((["sudo", "-n"] if self.root else []) + ["systemctl"] + ([] if self.root else ["--user"]) + list(args))

    def install(self, binary):
        assert self.ctl("show", self.name, "--property=LoadState", "--value").stdout.strip() == b"not-found"
        assert run(["sudo", "-n", "test", "-e", self.unit], success=False).returncode != 0
        for path in (self.home, self.unit):
            run(["sudo", "-n", "test", "-L", path], success=False)
        run(["sudo", "-n", "test", "-e", self.home], success=False)
        if self.root:
            run(["getent", "passwd", self.account], success=False)
            run(["getent", "group", self.account], success=False)
        self.owned = True
        self.cli("core", "install", "--bin", binary)

    def ports(self, mixed=None, controller=None):
        mixed = mixed or available_port()
        fields = ["--mixed-port", str(mixed)]
        if controller is not None:
            fields += ["--controller-port", str(controller)]
        self.use_case("settings", "ports", *fields)
        return mixed

    def process(self):
        pid = int(self.ctl("show", self.name, "--property=MainPID", "--value").stdout)
        raw = run(["sudo", "-n", "cat", "/proc/%d/status" % pid]).stdout.decode()
        values = dict(line.split(":", 1) for line in raw.splitlines() if ":" in line)
        return pid, int(values["Uid"].split()[0]), int(values["CapEff"].strip(), 16)

    def cleanup(self):
        if not self.owned:
            return
        present = run(["sudo", "-n", "test", "-f", self.unit], success=None).returncode == 0
        if present:
            unit = run(["sudo", "-n", "cat", self.unit]).stdout.decode()
            assert str(self.home / "installation/mihomo") in unit, "Dedicated unit ownership changed"
            self.ctl("stop", self.name)
            self.ctl("disable", self.name)
            if not self.root and self.status()["Capabilities"]["tun_authorized"]:
                self.use_case("tun", "off")
                self.use_case("tun", "revoke")
            self.cli("core", "uninstall", "--yes")
        assert self.ctl("show", self.name, "--property=LoadState", "--value").stdout.strip() == b"not-found"
        if self.root:
            run(["sudo", "-n", "rm", "-rf", "--", self.home])
            account = run(["getent", "passwd", self.account], success=None)
            if account.returncode == 0:
                run(["sudo", "-n", "/usr/sbin/userdel", self.account])
        else:
            run(["rm", "-rf", "--", self.home])
        self.owned = False


def check_foreign_rule(instance):
    # An empty lookup table is already in use if another policy points to it.
    digest = hashlib.sha256(instance.name.encode()).digest()
    table = 100000 + int.from_bytes(digest[:4], "big") % 1000000
    ip = ["sudo", "-n", "/usr/sbin/ip", "-4", "rule"]
    existing = json.loads(run(["/usr/sbin/ip", "-j", "-N", "-4", "rule", "show"]).stdout)
    assert not any(rule.get("priority") == 9000 for rule in existing)
    selector = ["priority", "9000", "to", "192.0.2.72/32", "lookup", str(table)]
    before = instance.process()
    run([*ip, "add", *selector])
    try:
        conflict = instance.use_case("tun", "on", "--scope", "host", "--confirm-host", success=False)
        assert b"TUN conflict" in conflict.stderr and str(table).encode() in conflict.stderr
        assert instance.process() == before and not instance.status()["TUN"]
    finally:
        run([*ip, "delete", *selector])


def assert_tun_released(instance):
    digest = hashlib.sha256(instance.name.encode()).digest()
    device = "lc" + digest[:6].hex()
    table = 100000 + int.from_bytes(digest[:4], "big") % 1000000
    first = 10000 + (int.from_bytes(digest[4:8], "big") % 1000) * 11
    links = json.loads(run(["/usr/sbin/ip", "-j", "link", "show"]).stdout)
    assert not any(link["ifname"] == device for link in links), "Owned TUN interface survived stop"
    for family in ("-4", "-6"):
        rules = json.loads(run(["/usr/sbin/ip", "-j", family, "rule", "show"]).stdout)
        assert not any(first <= rule.get("priority", -1) <= first + 10 for rule in rules), "Owned TUN rule survived stop"
        routes = json.loads(run(["/usr/sbin/ip", "-j", family, "route", "show", "table", "all"]).stdout)
        assert not any(str(route.get("table", "")) == str(table) for route in routes), "Owned TUN route survived stop"
    if run(["sudo", "-n", "test", "-d", "/run/lazyclash"], success=None).returncode:
        return
    claim_paths = run(["sudo", "-n", "find", "/run/lazyclash", "-maxdepth", "1", "-name", "netns-*.json", "-type", "f"]).stdout.decode().splitlines()
    for path in claim_paths:
        claim = json.loads(run(["sudo", "-n", "cat", path]).stdout)
        assert claim.get("Service") != instance.name, "Owned TUN claim survived stop"


def assert_subscription_generations(instance):
    stats = json.loads(instance.use_case("generation-stats").stdout)
    assert stats["Count"] == stats["SourceCopies"] == 2 and not stats["Incomplete"], stats
    assert stats["Current"] == stats["History"] == 1 and stats["Recovery"] == stats["Unverified"] == 0, stats


def assert_private_controller(instance, mixed):
    status = instance.status()
    path = instance.home / "installation" / "runtime" / "control.sock"
    assert status["ControlSocket"] == str(path)
    assert not status["Controller"] and not status["APIError"]
    assert status["RunningVersion"]
    listen_info = run(["sudo", "-n", "ss", "-ltnpH"]).stdout.decode()
    pid = status["Service"]["PID"]
    owned_tcp_ports = {int(line.split()[3].rsplit(":", 1)[-1])
                       for line in listen_info.splitlines() if f"pid={pid}," in line}
    assert owned_tcp_ports == {mixed}, owned_tcp_ports

    owner = ["sudo", "-n"] if instance.root else []
    mode = run(owner + ["stat", "-c", "%a %u", path.parent]).stdout.split()
    assert mode == [b"700", str(instance.process()[1]).encode()], mode
    request = ["curl", "--noproxy", "*", "-fsS", "--max-time", "5",
               "--unix-socket", str(path), "http://localhost/version"]
    assert json.loads(run(owner + request).stdout)["version"] == status["RunningVersion"]
    outsider = [] if instance.root else ["sudo", "-n", "-u", "nobody"]
    code = """import errno, socket, sys
with socket.socket(socket.AF_UNIX) as conn:
    try:
        conn.connect(sys.argv[1])
    except OSError as error:
        assert error.errno == errno.EACCES, error
    else:
        raise AssertionError("unrelated UID reached the control socket")
"""
    run(outsider + ["python3", "-c", code, path])


def replace_private_bytes(path, content):
    code = "import sys; p=sys.argv[1]; f=open(p,'wb'); f.write(sys.stdin.buffer.read()); f.close()"
    result = subprocess.run(["sudo", "-n", "python3", "-c", code, str(path)], input=content,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=10)
    assert result.returncode == 0, "Could not restore private fixture configuration"


def open_tun_confirmation(terminal, user=False, chinese=False):
    for _ in range(18):
        terminal.settle()
        if "Enter Review enabling TUN" in terminal.screen.text():
            terminal.key(b"\r")
            break
        label = "虚拟网卡" if chinese else ("TUN Mode" if user else "Host TUN")
        point = (terminal.screen.setting_control(label, "██░░") or
                 terminal.screen.setting_control(label, "\ue0b6\ue0b4 \ue0b4"))
        if point is not None:
            x, y = point
            terminal.key(f"\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m".encode())
            break
        terminal.key(b"\x1b[<65;60;12M")
    else:
        raise AssertionError("Overview did not reveal the TUN action\n"+terminal.screen.text())
    if chinese:
        terminal.wait("为当前用户启用虚拟网卡？" if user else "为整台主机启用虚拟网卡？")
        terminal.wait("sudo" if user else "其他用户和服务")
        return
    terminal.wait("Enable TUN Mode for the current user?" if user else "Enable TUN for this host?")
    terminal.wait("sudo" if user else "other users and services")


def check_chinese_tun_confirmation(instance, terminal_class, work):
    from pty_driver import StyledScreen
    role = "root" if instance.root else "user"
    columns, rows = (120, 36) if instance.root else (80, 24)
    terminal = terminal_class([*instance.command[:-1], "zh-Hans"], columns=columns, rows=rows,
                              screen_type=StyledScreen, environment={"NO_COLOR": None, "COLORTERM": "truecolor"})
    try:
        terminal.wait("概览")
        terminal.wait("运行中")
        open_tun_confirmation(terminal, user=not instance.root, chinese=True)
        terminal.settle()
        assert "取消" in terminal.screen.text()
        # The host dialog title also contains the action text.
        action = "启用虚拟网卡" if instance.root else "授权并启用"
        terminal.wait_until(lambda: action in terminal.screen.text().replace(action + "？", ""),
                            "Missing TUN confirmation button")
        # Save only visible fixture cells, never terminal input or sudo output.
        screen = terminal.screen
        path = work / f"pty-{role}-tun-zh-{columns}x{rows}.json"
        path.write_text(json.dumps({"cells": screen.cells, "styles": screen.styles, "columns": columns, "rows": rows}))
        terminal.key(b"\r")
        terminal.wait_absent("为整台主机启用虚拟网卡？" if instance.root else "为当前用户启用虚拟网卡？")
        assert not instance.status()["TUN"]
        terminal.exit()
    finally:
        terminal.cleanup()


def check_tun_dns(dns):
    previous = dns.queries
    question = b"\x09scope-tun\x07invalid\x00\x00\x01\x00\x01"
    packet = b"\x12\x34\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00" + question
    with socket.socket(type=socket.SOCK_DGRAM) as client:
        client.settimeout(10)
        client.sendto(packet, ("203.0.113.53", 53))
        response, _ = client.recvfrom(4096)
    assert response[:2] == packet[:2] and socket.inet_aton("203.0.113.77") in response
    assert dns.queries > previous


def assert_worker_privileges(uid):
    unit = "lazyclash-tun@%d.service" % uid
    pid = int(run(["systemctl", "show", unit, "-p", "MainPID", "--value"]).stdout)
    assert pid > 1
    status = run(["sudo", "-n", "cat", f"/proc/{pid}/status"]).stdout.decode()
    values = dict(line.split(":", 1) for line in status.splitlines() if ":" in line)
    assert all(int(values[key], 16) == 1 << 12 for key in ("CapBnd", "CapEff", "CapPrm")), "Expected CAP_NET_ADMIN only"
    assert int(values["CapInh"], 16) == int(values["CapAmb"], 16) == 0
    assert int(values["NoNewPrivs"]) == 1


@contextmanager
def user_install(work):
    """Exercise the shipped installer in the disposable user's real home."""
    binary = Path.home() / ".local/bin/lazyclash"
    if binary.is_symlink() or binary.exists():
        raise RuntimeError("Use a disposable VM account without an existing user installation")
    subprocess.run(["sh", work / "install.sh"], check=True, stdin=subprocess.DEVNULL)
    original = binary.lstat()
    try:
        assert original.st_uid == os.getuid()
        yield binary
    finally:
        if not os.path.samestat(original, binary.lstat()):
            raise RuntimeError("The user executable changed during scope tests")
        binary.unlink()


def check_user_tun(user, root, profile, fixture, dns, terminal_class, work, mixed):
    user.use_case("profile", "add", profile, "--name", "user-fixture")
    profiles = json.loads(user.use_case("profile", "list").stdout)
    user.use_case("profile", "apply", next(p["id"] for p in profiles if p["name"] == "user-fixture"))
    before = user.process()
    unit = user.unit.read_bytes()
    assert before[1:] == (os.getuid(), 0)
    helper = Path("/usr/local/libexec/lazyclash-tun")
    fresh = not helper.exists() and not any(Path(p).exists() for p in ("/usr/bin/lazyclash", "/usr/local/bin/lazyclash"))
    assert user.status()["Capabilities"].get("tun_needs_install", False) == fresh
    check_chinese_tun_confirmation(user, terminal_class, work)
    for columns, rows in ((80, 24), (120, 36)):
        terminal = terminal_class(user.command)
        try:
            terminal.wait("Overview")
            terminal.wait_absent("Loading state")
            terminal.resize(columns, rows)
            terminal.settle()
            open_tun_confirmation(terminal, user=True)
            assert ("Install, authorize and enable" in terminal.screen.text()) == fresh
            (work / ("pty-user-tun-%dx%d.txt" % (columns, rows))).write_text(terminal.screen.text())
            if columns == 80:
                terminal.key(b"\r")
                terminal.wait_absent("Enable TUN Mode for the current user?")
                assert not user.status()["Capabilities"]["tun_authorized"]
                if fresh:
                    assert not helper.exists(), "Cancel installed a system helper"
            else:
                terminal.key(b"\t\r")
                wait(lambda: user.status()["TUNActual"])
            terminal.exit()
        finally:
            terminal.cleanup()
    capabilities = user.status()["Capabilities"]
    assert capabilities["tun_authorized"] and not capabilities.get("tun_needs_install")
    if fresh:
        assert not helper.is_symlink() and helper.stat().st_uid == 0 and helper.stat().st_mode & 0o7777 == 0o755
        assert helper.read_bytes() == (work / "lazyclash").read_bytes()
        assert not list(helper.parent.glob(".lazyclash-bootstrap.*"))
        print("Home install: cancellation left no helper, first sudo installed and granted the running build", flush=True)
    assert_worker_privileges(os.getuid())
    assert user.process() == before and user.unit.read_bytes() == unit
    dev = "lc" + hashlib.sha256(user.name.encode()).hexdigest()[:12]
    for addr in ("203.0.113.77", "2001:db8::77"):
        for uid in (os.getuid(), 0, 65534):
            route = run(["/usr/sbin/ip", "-j", "route", "get", addr, "uid", uid], success=None)
            if uid == os.getuid():
                assert route.returncode == 0 and json.loads(route.stdout)[0]["dev"] == dev
            else:
                assert route.returncode != 0 or json.loads(route.stdout)[0]["dev"] != dev
    conn = http.client.HTTPConnection("203.0.113.77", 80, timeout=10)
    try:
        conn.request("GET", "/user-tun")
        assert conn.getresponse().read() == b"lazyclash-scope-fixture\n"
        assert "203.0.113.77:80" in fixture.connects
    finally:
        conn.close()
    check_tun_dns(dns)
    root.use_case("tun", "on", "--scope", "host", "--confirm-host", success=False)
    assert user.status()["TUNActual"]
    # Keep a real client, the same HTTP CONNECT tunnel through Mihomo and
    # the same destination socket open across every hot change.
    with socket.create_server(("127.0.0.1", 0)) as target, socket.create_connection(("127.0.0.1", mixed), timeout=5) as client:
        target.settimeout(5)
        addr = "127.0.0.1:%d" % target.getsockname()[1]
        client.sendall(f"CONNECT {addr} HTTP/1.1\r\nHost: {addr}\r\n\r\n".encode())
        response = http.client.HTTPResponse(client, method="CONNECT")
        response.begin()
        assert response.status == 200
        client.sendall(b"A")
        dest, _ = target.accept()
        with dest:
            dest.settimeout(5)
            assert dest.recv(1) == b"A"
            for _ in range(3):
                user.use_case("tun", "off")
                assert_tun_released(user)
                assert user.process() == before
                client.sendall(b"B")
                assert dest.recv(1) == b"B"
                user.use_case("tun", "on", "--scope", "uid", "--confirm-uid")
                assert user.process() == before and user.unit.read_bytes() == unit
                dest.sendall(b"C")
                assert client.recv(1) == b"C"
        response.close()
    # Simulate loss of just our private guard. The worker must notice this
    # even if no client requests a status refresh.
    link = json.loads(run(["/usr/sbin/ip", "-j", "link", "show", "dev", dev]).stdout)[0]
    alias = link["ifalias"]
    assert re.fullmatch(r"lazyclash:[a-f0-9]{24}:[a-f0-9]{32}", alias)
    table = "lc_" + alias.split(":")[-1]
    guard = json.loads(run(["sudo", "-n", "nft", "-j", "list", "table", "inet", table]).stdout)
    assert any(item.get("chain", {}).get("name") == "guard_" + alias.split(":")[1] for item in guard["nftables"])
    run(["sudo", "-n", "nft", "delete", "table", "inet", table])
    wait(lambda: not Path("/sys/class/net", dev).exists())
    worker = "lazyclash-tun@%d.service" % os.getuid()
    wait(lambda: run(["systemctl", "is-active", worker], success=None).stdout.strip() == b"inactive")
    assert_tun_released(user)
    assert user.process() == before
    user.use_case("tun", "off")
    user.use_case("tun", "on", "--scope", "uid", "--confirm-uid")
    run(["sudo", "-n", "systemctl", "kill", "--kill-whom=main", "--signal=SIGKILL", worker])
    wait(lambda: not user.status()["TUNActual"])
    assert_tun_released(user)
    user.use_case("tun", "off")
    user.use_case("tun", "on", "--scope", "uid", "--confirm-uid")
    assert user.process() == before
    user.cli("core", "restart")
    assert user.status()["TUNActual"] and user.process()[0] != before[0]
    user.use_case("tun", "off")
    terminal = terminal_class(user.command)
    try:
        terminal.wait("Overview")
        terminal.wait_absent("Loading state")
        terminal.resize(160, 45)
        terminal.key(b"7")
        terminal.wait("Proxy Settings")
        terminal.wait("TUN Mode")
        terminal.settle()
        terminal.click_settings_gear("TUN Mode")
        terminal.wait("Authorized")
        terminal.click_text("Revoke access")
        terminal.wait("Revoke TUN access for the current user?")
        terminal.key(b"\t\r")
        # The system grant disappears before sudo finishes. Wait for the
        # application to regain its terminal and confirm the new state.
        terminal.wait("TUN access revoked for the current user")
        assert not user.status()["Capabilities"]["tun_authorized"]
        terminal.exit()
    finally:
        terminal.cleanup()
    assert not user.status()["Capabilities"]["tun_authorized"]
    assert not user.status()["Capabilities"].get("tun_needs_install")
    assert_tun_released(user)
    print("User TUN: terminal authorization, dual-stack UID routing, persistent CONNECT, firewall loss, crash cleanup and revocation passed", flush=True)


def root_tun_ui_smoke(root, terminal_class, work):
    check_chinese_tun_confirmation(root, terminal_class, work)
    for columns, rows in ((120, 36), (80, 24)):
        terminal = terminal_class(root.command)
        try:
            terminal.wait("Overview")
            terminal.wait_absent("Loading state")
            terminal.resize(columns, rows)
            terminal.settle()
            terminal.wait("Overview")
            open_tun_confirmation(terminal)
            (work / ("pty-root-tun-%dx%d.txt" % (columns, rows))).write_text(terminal.screen.text())
            terminal.key(b"\r")
            terminal.wait_absent("Enable TUN for this host?")
            assert not root.status()["TUN"], "Default Enter enabled TUN instead of cancelling"
            assert_tun_released(root)
            print("Root TUI host-scope confirmation %dx%d: readable, defaults Cancel, no network changes" % (columns, rows), flush=True)
            if columns == 120:
                open_tun_confirmation(terminal)
                terminal.key(b"\t\r")
                wait(lambda: root.status()["TUNActual"])
                assert root.status()["TUN"]
                print("Root TUI explicit confirmation enabled actual TUN", flush=True)
            terminal.exit()
        finally:
            terminal.cleanup()
            if root.status()["TUN"]:
                root.use_case("tun", "off")
                assert_tun_released(root)
                print("Disabled TUN after PTY confirmation and released all owned network resources", flush=True)


def main():
    def interrupted(_signum, _frame):
        raise KeyboardInterrupt("Scope test interrupted; restoring dedicated resources")
    signal.signal(signal.SIGTERM, interrupted)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--work", type=Path, required=True)
    parser.add_argument("--other-name", required=True)
    parser.add_argument("--proxy-only", action="store_true")
    parser.add_argument("--ui-tun-only", action="store_true")
    parser.add_argument("--geodata-only", action="store_true")
    args = parser.parse_args()
    work = args.work
    assert os.geteuid() != 0 and work.is_absolute() and re.fullmatch(r"lazyclash-scopes\.[A-Za-z0-9]+", work.name)
    run(["sudo", "-n", "true"])
    from e2e_instance import disposable_product_settings
    with disposable_product_settings(), user_install(work) as binary:
        run_scopes(args, work, binary)


def run_scopes(args, work, binary):
    token = uuid.uuid4().hex[:12]
    user = Instance(work, "lazyclash-mihomo", home=work / "user-data/lazyclash", binary=binary)
    assert re.fullmatch(r"lazyclash-scopes-[0-9a-f]{12}", args.other_name)
    root = Instance(work, "lazyclash-mihomo", root=True)
    other = Instance(work, args.other_name, root=True, binary="lazyclash-other")
    environment = OrbStackServiceDefaults(token)
    foreign_tun = "lcf" + token[:10]
    foreign_owned = False
    fixture = socketserver.ThreadingTCPServer(("0.0.0.0", 0), HTTPFixture)
    fixture.daemon_threads = True
    fixture.connects = []
    dns = socketserver.ThreadingUDPServer(("0.0.0.0", 0), DNSFixture)
    dns.daemon_threads = True
    dns.queries = 0
    for server in (fixture, dns):
        threading.Thread(target=server.serve_forever, daemon=True).start()
    address = json.loads(run(["/usr/sbin/ip", "-j", "-4", "addr", "show", "dev", "eth0"]).stdout)[0]["addr_info"][0]["local"]
    ipv6_links = json.loads(run(["/usr/sbin/ip", "-j", "-6", "addr", "show", "scope", "global"]).stdout)
    has_ipv6 = any(link.get("addr_info") for link in ipv6_links)
    failure = None
    try:
        environment.suspend()
        if args.geodata_only:
            from geodata_e2e import verify_geodata
            (work / "resources-started").touch()
            # This scenario never needs a host TUN or the default system instance.
            verify_geodata((user, other), work, run, wait)
            return
        links = json.loads(run(["/usr/sbin/ip", "-j", "-d", "link", "show"]).stdout)
        assert not any(link.get("linkinfo", {}).get("info_kind") == "tun" for link in links), "Dedicated VM already has a TUN owner; no existing service was stopped"
        print("Packaged executable: root/system and ordinary-user/user installation", flush=True)
        (work / "resources-started").touch()
        for instance in (user, root, other):
            instance.install(work / "mihomo")
        user_mixed = user.ports()
        root_mixed = root.ports()
        other.ports()
        user.cli("core", "start")
        original_pid = user.process()[0]
        alternate_xdg = work / "alternate-data"
        changed = run(["env", f"XDG_DATA_HOME={alternate_xdg}", work / "lazyclash",
                       "core", "install", "--bin", work / "mihomo"], success=False)
        assert b"restore the XDG_DATA_HOME" in changed.stderr and not alternate_xdg.exists()
        run(["env", f"XDG_DATA_HOME={user.home.parent}", f"XDG_CONFIG_HOME={work / 'alternate-config'}",
             work / "lazyclash", "core", "stop"], success=False)
        assert user.process()[0] == original_pid
        assert user.status()["Capabilities"]["scope"] == "user"
        assert root.status()["Capabilities"]["scope"] == "system"
        assert user.status()["Capabilities"]["tun"]["supported"]
        assert user.status()["Capabilities"]["tun_scope"] == "uid"
        assert root.status()["Capabilities"]["tun_scope"] == "host"
        assert not user.status()["Capabilities"]["tun_authorized"]
        user.use_case("tun", "on", "--scope", "uid", "--confirm-uid", success=False)
        user.use_case("tun", "on", "--scope", "host", "--confirm-host", success=False)
        # Occupied ports must be rejected without stopping the existing owner.
        root.use_case("settings", "ports", "--mixed-port", str(user_mixed), success=False)
        assert user.status()["Service"]["Active"]
        root.cli("core", "start")
        _, uid, caps = root.process()
        assert uid != 0 and caps == 0, (uid, caps)
        _, uid, caps = user.process()
        assert uid == os.getuid() and caps == 0, (uid, caps)
        for target, peer in ((user, root), (root, user)):
            before = target.process()[0], peer.process()[0]
            target.cli("core", "enable")
            assert target.status()["Service"]["Enabled"] and not peer.status()["Service"]["Enabled"]
            target.cli("core", "disable")
            assert not target.status()["Service"]["Enabled"]
            assert (target.process()[0], peer.process()[0]) == before
        print("Autostart is scoped to the chosen instance and preserved both PIDs", flush=True)
        for port in (user_mixed, root_mixed):
            connection = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
            connection.request("GET", "http://%s:%d/ordinary" % (address, fixture.server_address[1]))
            assert connection.getresponse().read() == b"lazyclash-scope-fixture\n"
            connection.close()
        assert_private_controller(user, user_mixed)
        assert_private_controller(root, root_mixed)
        print("Both scopes own private Unix control sockets, reject unrelated UIDs and open no controller TCP port", flush=True)
        print("Concurrent proxy instances, occupied-port refusal and non-root core identities verified", flush=True)
        # A root invocation with an inherited user environment must use
        # root's default data tree, not the invoking user's installation.
        result = run(["sudo", "-n", "env", "HOME=" + str(Path.home()),
                      "XDG_DATA_HOME=" + str(work / "inherited-xdg"),
                      work / "lazyclash", "status", "--json"])
        direct = run(["sudo", "-n", "env", "-i", "HOME=/root", work / "lazyclash", "status", "--json"])
        assert json.loads(result.stdout)["ControlSocket"] == json.loads(direct.stdout)["ControlSocket"] == root.status()["ControlSocket"]
        print("sudo selects the root system instance without copying or adopting user state", flush=True)
        # Root TUI must be reachable with the same packaged executable.
        import pty_driver as module
        terminal = module.Terminal(root.command)
        try:
            terminal.wait("Overview")
            terminal.resize(120, 36)
            terminal.settle()
            terminal.wait("System Service")
            terminal.wait("systemd")
            terminal.key(b"1")  # Enter Overview card browsing.
            terminal.key(b"\x1b[F")  # Reveal the live traffic card.
            terminal.wait("Core memory")
            assert "Run lazyclash as your normal user" not in terminal.text()
            terminal.exit()
        finally:
            terminal.cleanup()
        print("Root packaged TUI opens successfully (120x36)", flush=True)
        if args.proxy_only:
            print("All packaged proxy-scope scenarios passed", flush=True)
            return
        if args.ui_tun_only:
            root_tun_ui_smoke(root, module.Terminal, work)
            print("All packaged root TUI TUN scenarios passed", flush=True)
            return
        profile = work / "fixture.yaml"
        profile.write_text("dns:\n  enable: true\n  enhanced-mode: redir-host\n  nameserver: [udp://%s:%d]\nproxies:\n  - name: fixture\n    type: http\n    server: %s\n    port: %d\nproxy-groups:\n  - name: PROXY\n    type: select\n    proxies: [fixture]\nrules: [\"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve\", \"MATCH,PROXY\"]\n" %
                           (address, dns.server_address[1], address, fixture.server_address[1]))
        check_user_tun(user, root, profile, fixture, dns, module.Terminal, work, user_mixed)
        root.use_case("tun", "on", success=False)
        run(["sudo", "-n", "/usr/sbin/ip", "tuntap", "add", "dev", foreign_tun, "mode", "tun"])
        foreign_owned = True
        conflict = root.use_case("tun", "on", "--scope", "host", "--confirm-host", success=False)
        assert foreign_tun.encode() in conflict.stderr
        run(["sudo", "-n", "/usr/sbin/ip", "link", "delete", "dev", foreign_tun])
        foreign_owned = False
        check_foreign_rule(root)
        root.use_case("profile", "add", profile, "--name", "scope-fixture")
        profiles = json.loads(root.use_case("profile", "list").stdout)
        profile_id = next(p["id"] for p in profiles if p["name"] == "scope-fixture")
        root.use_case("profile", "apply", profile_id)
        before_pid = root.process()[0]
        print("Starting explicitly confirmed host TUN in dedicated test VM", flush=True)
        root.use_case("tun", "on", "--scope", "host", "--confirm-host")
        assert_subscription_generations(root)
        status = root.status()
        assert status["TUN"] and status["TUNActual"] and status["Service"]["Active"], {key:status[key] for key in ("TUN","TUNActual","TUNError","Service","ServiceError","APIError")}
        assert not status.get("TUNError"), status.get("TUNError")
        assert_worker_privileges(0)
        pid, uid, caps = root.process()
        assert pid == before_pid and uid != 0 and caps == 0, (pid, uid, caps)
        conflict = other.use_case("tun", "on", "--scope", "host", "--confirm-host", success=False)
        assert b"TUN conflict" in conflict.stderr
        destinations = [("203.0.113.77", "203.0.113.77:80")]
        if has_ipv6:
            destinations.append(("2001:db8::77", "[2001:db8::77]:80"))
        for host, authority in destinations:
            connection = http.client.HTTPConnection(host, 80, timeout=10)
            try:
                connection.request("GET", "/through-tun")
                assert connection.getresponse().read() == b"lazyclash-scope-fixture\n"
                assert authority in fixture.connects
            finally:
                connection.close()
        print("Host TUN HTTP traffic verified over " + ("IPv4 and IPv6" if has_ipv6 else "IPv4"), flush=True)
        check_tun_dns(dns)
        print("Host TUN DNS hijack reached the local fixture; competing root instance refused", flush=True)
        # The same core must keep its TUN session across a profile reload.
        root.use_case("profile", "apply", profile_id)
        reapplied = root.status()
        assert reapplied["TUNActual"], {key:reapplied[key] for key in ("TUN","TUNActual","TUNError","Service","ServiceError","APIError","Mode")}
        pid, _, _ = root.process()
        # A killed core must run cleanup before systemd restarts the same unit.
        run(["sudo", "-n", "kill", "-KILL", str(pid)])
        replacement = wait(lambda: int(root.ctl("show", root.name, "--property=MainPID", "--value").stdout) not in (0, pid))
        wait(lambda: root.status()["Service"]["Active"] and root.status()["TUNActual"])
        assert replacement
        print("SIGKILL cleanup and automatic TUN restart succeeded", flush=True)
        config_path = root.home / "installation/current/config.yaml"
        original_config = run(["sudo", "-n", "cat", config_path]).stdout
        try:
            replace_private_bytes(config_path, original_config + b"\ninvalid: [\n")
            root.cli("core", "stop", success=False)
            assert int(root.ctl("show", root.name, "--property=MainPID", "--value").stdout) == 0
            assert_tun_released(root)
        finally:
            replace_private_bytes(config_path, original_config)
        assert not root.status()["Service"]["Active"]
        print("Corrupt current configuration reports inspection error while Stop still releases TUN resources", flush=True)
        root.use_case("tun", "off")
        root.cli("core", "start")
        _, uid, caps = root.process()
        assert uid != 0 and caps == 0
        print("Stop releases ownership and routes; core capabilities stay empty", flush=True)
        # Clean handoff requires an explicit subsequent administrator action.
        other.use_case("tun", "on", "--scope", "host", "--confirm-host")
        other.cli("core", "start")
        assert other.status()["TUNActual"]
        other.cli("core", "stop")
        assert_tun_released(other)
        other.use_case("tun", "off")
        print("Explicit TUN handoff to the other root instance succeeded", flush=True)
    except BaseException as error:
        failure = error
    finally:
        failures = []
        if foreign_owned:
            try:
                run(["sudo", "-n", "/usr/sbin/ip", "link", "delete", "dev", foreign_tun])
            except BaseException as error:
                failures.append("dedicated foreign TUN fixture: %s" % error)
        for instance in (other, root, user):
            try:
                instance.cleanup()
            except BaseException as error:
                failures.append("%s: %s" % (instance.name, error))
        try:
            environment.restore()
        except BaseException as error:
            failures.append("VM service defaults: %s" % error)
        for server in (fixture, dns):
            server.shutdown()
            server.server_close()
        if failures:
            raise AssertionError("Dedicated cleanup failed; preserve test directory: " + "; ".join(failures)) from failure
        (work / "cleanup-complete").touch()
        print("Dedicated units, accounts, data, fixtures and TUN resources cleaned", flush=True)
    if failure:
        raise failure
    print("All packaged service-scope scenarios passed", flush=True)


if __name__ == "__main__":
    main()
