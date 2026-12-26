"""Commands targeting an E2E harness's private ordinary-user instance."""
from contextlib import contextmanager
from http.client import HTTPConnection
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import sys


@contextmanager
def disposable_product_settings():
    """Real user systemd requires its actual unit directory. Reserve only a fresh
    sibling application directory, never using or removing an existing one."""
    base = Path(os.environ.get("XDG_CONFIG_HOME", ""))
    if not base.is_absolute():
        base = Path.home() / ".config"
    directory = base / "lazyclash"
    try:
        directory.mkdir(mode=0o700, parents=True, exist_ok=False)
    except FileExistsError:
        raise RuntimeError(f"Use a disposable VM account without existing {directory}") from None
    original = directory.lstat()
    try:
        yield base
    finally:
        if not os.path.samestat(original, directory.lstat()):
            raise RuntimeError(f"Fixture settings directory changed: {directory}")
        for name in ("settings.json", "settings.lock"):
            (directory / name).unlink(missing_ok=True)
        directory.rmdir()  # Never remove unexpected files.


class UnixHTTPConnection(HTTPConnection):
    """Make HTTP requests to a dedicated instance through its Unix listener."""

    def __init__(self, path, timeout=5):
        super().__init__("localhost", timeout=timeout)
        self.path = path

    def connect(self):
        sock = socket.socket(socket.AF_UNIX)
        try:
            sock.settimeout(self.timeout)
            sock.connect(self.path)
        except OSError:
            sock.close()
            raise
        self.sock = sock


@contextmanager
def accepted_mixed_connection(port):
    with socket.create_connection(('127.0.0.1', port), timeout=3) as client:
        client.sendall(b'\x05\x01\x00')
        assert client.recv(2, socket.MSG_WAITALL) == b'\x05\x00', 'SOCKS listener did not accept the connection'
        yield client


def inbound_keepalive_timer(client):
    """Seconds left on the accepted Mihomo socket's Linux TCP timer, or None if disabled."""
    port = client.getpeername()[1]
    remote = client.getsockname()[1]
    for name in ('tcp', 'tcp6'):
        for row in (Path('/proc/net') / name).read_text().splitlines()[1:]:
            fields = row.split()
            if (fields[3] == '01' and int(fields[1].split(':')[1], 16) == port
                    and int(fields[2].split(':')[1], 16) == remote):
                timer, remaining = fields[5].split(':')
                if timer == '00':
                    return None
                assert timer == '02', f'unexpected inbound socket timer {timer}'
                return int(remaining, 16) / os.sysconf('SC_CLK_TCK')
    raise AssertionError('accepted server-side TCP socket is missing')


class UserInstance:
    def __init__(self, binary, home, name, *, product_paths=False):
        self.product_paths = product_paths
        self.binary = Path(binary).resolve()
        self.home = Path(home)
        self.name = name
        if not self.home.is_absolute() or not name.startswith("lazyclash-"):
            raise ValueError("expected a dedicated test home and service name")
        if sys.platform.startswith("linux") and os.geteuid() == 0:
            raise ValueError("run the ordinary-user harness without sudo")

    def product(self, *arguments):
        return self.fixture("cli", *arguments)

    @contextmanager
    def paused_core(self, pid):
        fd = os.pidfd_open(pid)
        try:
            main_pid = subprocess.check_output(['systemctl', '--user', 'show', self.name + '.service',
                                                '--property=MainPID', '--value'], timeout=10)
            assert int(main_pid) == pid and Path(f'/proc/{pid}/exe').samefile(self.home / 'installation/mihomo')
            signal.pidfd_send_signal(fd, signal.SIGSTOP)
            try:
                yield
            finally:
                try:
                    signal.pidfd_send_signal(fd, signal.SIGCONT)
                except ProcessLookupError:
                    pass  # Timeout recovery may already have replaced this exact process.
        finally:
            os.close(fd)

    @contextmanager
    def stopped_core(self, mihomo_bin):
        """Install a local Mihomo in this fresh test instance and remove it on exit."""
        if not sys.platform.startswith("linux") or not mihomo_bin:
            raise ValueError("subscription PTY checks require Linux and --mihomo-bin")
        if (self.home / "installation").exists():
            raise ValueError("subscription PTY checks require a fresh instance")
        result = subprocess.check_output(self.product("core", "install", "--bin", str(Path(mihomo_bin).resolve())))
        if json.loads(result)["Operation"] != "install":
            raise RuntimeError("expected a new dedicated installation")
        try:
            status = json.loads(subprocess.check_output(self.product("status", "--json")))
            assert status["Installed"] and not status["Service"]["Active"] and not status["Applied"]
            yield status
        finally:
            subprocess.run(self.product("core", "uninstall", "--yes"), check=True)

    def fixture(self, *arguments):
        binary = self.binary.with_name("lazyclash-fixture")
        if not binary.is_file():
            raise FileNotFoundError(f"Build the E2E fixture beside the tested product with go build -o {binary} ./scripts/fixture")
        return [str(binary), "--home", str(self.home), "--service-name", self.name, *(["--product-paths"] if self.product_paths else []), *arguments]

    def command(self, *arguments):
        if arguments and arguments[0] in {"connections", "generation-stats", "logs", "mode", "nodes",
                                          "profile", "rules", "select", "settings", "stats", "tun"}:
            return self.fixture(*arguments)
        return self.product(*arguments)
