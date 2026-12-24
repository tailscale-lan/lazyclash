"""Exercise the piped installer and the real offline installer without a network."""

import errno
import fcntl
import hashlib
import io
import os
from pathlib import Path
import pty
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import termios
import threading
import unittest

from pty_driver import Screen


ROOT = Path(__file__).resolve().parents[1]
ONLINE = ROOT / "scripts/install-online.sh"
OFFLINE = ROOT / "scripts/install.sh"
RELEASES = "https://github.com/tailscale-lan/lazyclash/releases"
VERSION = "v1.2.3"


class InstallTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.home = self.root / "user home"
        self.binary = self.home / ".local/bin/lazyclash"
        self.cache = self.home / ".cache/lazyclash/installer"
        self.binary.parent.mkdir(parents=True)
        self.binary.write_text("old version")
        self.tools = self.root / "tools"
        self.tools.mkdir()
        self.log = self.root / "requests"
        self.log.touch()
        self.release = self.root / "release"
        self.release.mkdir()
        self.marker = self.release / "version.txt"
        self.marker.write_text(VERSION + "\n")
        self.env = {
            "HOME": str(self.home),
            "PATH": str(self.tools) + os.pathsep + os.environ["PATH"],
            "RELEASE": str(self.release),
            "LOG": str(self.log),
        }
        self.tool("uname", """
case "$1" in
    -s) echo "${OS:-Linux}" ;;
    -m) echo "${ARCH:-x86_64}" ;;
    *) exit 2 ;;
esac""")
        self.tool("curl", """
offset=0
while [ "$#" -gt 0 ] && [ "$1" != --output ]; do
    case "$1" in
        --dump-header) headers=$2 ;;
        --continue-at) offset=$2 ;;
        --max-time) timeout=$2 ;;
        --max-filesize) maxsize=$2 ;;
        --speed-limit) limit=$2 ;;
        --speed-time) seconds=$2 ;;
    esac
    shift
done
test "$limit:$seconds" = 1:20
test "$#" = 3
case "$3" in
    */version.txt|*_SHA256SUMS) test "$timeout:$maxsize" = 30:65536 ;;
    *.tar.gz) test "$timeout:$maxsize" = 1800:134217728 ;;
esac
printf '%s\\n' "$3" >> "$LOG"
file="$RELEASE/${3##*/}"
attempt=$(wc -l < "$LOG")
if [ "$attempt" -eq 5 ] && [ -n "${FAIL_RESTART_AT_BYTES:-}" ]; then
    head -c "$FAIL_RESTART_AT_BYTES" "$file" > "$2"
    printf '000 0'
    exit 28
fi
if [ "$attempt" -eq "${FAIL_AT:-0}" ]; then
    head -c 512 "$file" > "$2"
    printf 'HTTP/2 200\\r\\nContent-Length: %s\\r\\n' "$(wc -c < "$file")" > "$headers"
    printf '%s' "${HTTP_STATUS:-000}"
    exit "${CURL_ERROR:-28}"
fi
if [ "$offset" -gt 0 ]; then
    test "$(wc -c < "$2")" -eq "$offset"
    printf '%s\\n' "$offset" >> "$LOG.offsets"
    total=$(wc -c < "$file")
    start=$offset
    case "${RESUME:-}" in
        ignored) printf '200 0'; exit 33 ;;
        rejected) printf '416 0'; exit 22 ;;
        wrong) start=0 ;;
        changed) total=$((total + 1)) ;;
    esac
    printf 'HTTP/1.1 302 Found\\r\\nContent-Length: 0\\r\\n\\r\\nHTTP/2 206\\r\\n' > "$headers"
    printf 'Content-Length: %s\\r\\ncontent-range: bytes %s-%s/%s\\r\\n' \\
        "$((total - offset))" "$start" "$((total - 1))" "$((total + 0))" >> "$headers"
    if [ "${RESUME:-}" = interrupted ] && [ "$offset" = 512 ]; then
        tail -c +513 "$file" | head -c 256 >> "$2"
        printf '206 256'
        exit 18
    fi
    tail -c "+$((offset + 1))" "$file" >> "$2"
    case "${RESUME:-}" in
        changed) printf 'x' >> "$2" ;;
        corrupt) printf 'x' | dd of="$2" bs=1 seek=0 conv=notrunc 2>/dev/null ;;
    esac
    printf '206 2048'
    exit 0
fi
test ! -s "$2"
case "$3" in
    *.tar.gz)
        if [ -n "${SLOW:-}" ]; then
            printf 'HTTP/1.1 302 Found\\r\\nContent-Length: 32\\r\\n\\r\\nHTTP/2 200\\r\\n' > "$headers"
            if [ "$SLOW" = known ]; then
                printf 'content-length: 1024\\r\\n' >> "$headers"
            elif [ "$SLOW" = early ]; then
                printf 'content-length: 20480\\r\\n' >> "$headers"
            elif [ "$SLOW" = resumable ]; then
                printf 'content-length: %s\\r\\n' "$(wc -c < "$file")" >> "$headers"
            elif [ "$SLOW" = nearly-done ]; then
                printf 'Content-Length: 540\\r\\n' >> "$headers"
            fi
            if [ "$SLOW" = at-limit ]; then
                dd if=/dev/zero bs=1024 count=1024 > "$2" 2>/dev/null
            else
                head -c 512 "$RELEASE/${3##*/}" > "$2"
            fi
            sleep 2
        fi ;;
esac
cp "$RELEASE/${3##*/}" "$2.complete"
mv -fT -- "$2.complete" "$2"
printf '200 2048'
""")
        if sys.platform == "darwin":
            # macOS mv lacks GNU -T. Exercise the same replacement on a file.
            self.tool("mv", 'test "$1" = -fT; /bin/mv -f "$3" "$4"')
            self.tool("stat", """
case "$2" in
    %u) fmt=%u ;;
    %a) fmt=%Lp ;;
    %u:%a:%h) fmt=%u:%Lp:%l ;;
    *) exit 2 ;;
esac
exec /usr/bin/stat -f "$fmt" "$3"
""")
        if not shutil.which("flock"):
            # Keep the macOS Python launcher's Library cache out of the test HOME.
            self.tool("flock", f"""export HOME="$RELEASE"
exec "{sys.executable}" -B -S -c '
import fcntl, sys
try:
    fcntl.flock(int(sys.argv[1]), fcntl.LOCK_EX | fcntl.LOCK_NB)
except BlockingIOError:
    sys.exit(1)
' "$2" """)
        if not shutil.which("sha256sum"):
            self.tool("sha256sum", 'exec shasum -a 256 "$@"')
        self.package()

    def tool(self, name, body):
        path = self.tools / name
        path.write_text("#!/bin/sh\nset -eu\n" + body + "\n")
        path.chmod(0o755)

    def package(self, arch="amd64", binary=None, version=VERSION):
        if binary is None:
            binary = f'#!/bin/sh\ncase "$1" in --version) echo {version} ;; --help) exit 0 ;; __install-mirror) echo "$LAZYCLASH_INSTALL_MIRROR" > "$LOG.mirror" ;; *) exit 1 ;; esac\n'.encode()
        self.sums = self.release / f"lazyclash_{version}_SHA256SUMS"
        self.archive = self.release / f"lazyclash_{version}_linux_{arch}.tar.gz"
        with tarfile.open(self.archive, "w:gz") as bundle:
            bundle.add(OFFLINE, arcname="install.sh")
            entry = tarfile.TarInfo("lazyclash")
            entry.mode = 0o755
            entry.size = len(binary)
            bundle.addfile(entry, io.BytesIO(binary))
        digest = hashlib.sha256(self.archive.read_bytes()).hexdigest()
        self.sums.write_text("0" * 64 + "  other.tar.gz\n" + digest + "  " + self.archive.name + "\n")

    def install(self, *args, success=True, answers=None, columns=80, rows=24, **env):
        # Keep these fixtures unprivileged even in a root-run CI container.
        # The separate VM test covers system installs in a private mount namespace.
        credentials = {}
        if os.geteuid() == 0:
            credentials = dict(user=65534, group=65534, extra_groups=[])
            for path in [self.root, *self.root.rglob("*")]:
                os.chown(path, 65534, 65534, follow_symlinks=False)
        argv = ["sh", "-s", "--", *args]
        stderr = subprocess.PIPE
        if answers is not None:
            # Keep stdin piped while /dev/tty supplies the answers, like curl | sh.
            master, stderr = pty.openpty()
            self.addCleanup(os.close, master)
            fcntl.ioctl(stderr, termios.TIOCSWINSZ, struct.pack("HHHH", rows, columns, 0, 0))
            pending = list(answers) if isinstance(answers, list) else []
            # Drain while the child runs. macOS waits for pending terminal
            # output before the session leader can exit.
            transcript = bytearray()

            def drain():
                start = 0
                while True:
                    try:
                        data = os.read(master, 4096)
                    except OSError as err:
                        if err.errno != errno.EIO:
                            raise
                        return
                    if not data:
                        return
                    transcript.extend(data)
                    if pending and pending[0][0] in transcript[start:]:
                        _, reply = pending.pop(0)
                        os.write(master, reply)
                        start = len(transcript)

            reader = threading.Thread(target=drain, daemon=True)
            reader.start()
            if isinstance(answers, bytes):
                os.write(master, answers)
            argv = [sys.executable, "-c", """
import fcntl, os, sys, termios
fcntl.ioctl(2, termios.TIOCSCTTY, 0)
os.execvp("sh", sys.argv[1:])
""", *argv]
        try:
            result = subprocess.run(argv, input=ONLINE.read_bytes(), **credentials, start_new_session=True,
                                    stdout=subprocess.PIPE, stderr=stderr, env={**self.env, **env},
                                    cwd=self.root, timeout=10)
        finally:
            if answers is not None:
                os.close(stderr)
                reader.join(timeout=2)
        if answers is not None:
            result.stderr = bytes(transcript)
        self.assertEqual(result.returncode == 0, success, result.stderr)
        self.assertEqual(list(self.home.glob(".lazyclash-install.*")), [])
        self.assertEqual(list(self.binary.parent.glob(".lazyclash.*")), [])
        if success:
            self.assertTrue(os.access(self.binary, os.X_OK))
            self.assertTrue(b"No interactive shell" in result.stdout or
                            "未检测到交互式 Shell".encode() in result.stdout, result.stdout)
        else:
            self.assertEqual(self.binary.read_text(), "old version")
        return result

    def test_standalone_installers_share_the_same_check(self):
        def detector(path):
            content = path.read_text()
            start = content.index("check_install() (")
            return content[start:content.index("\n)\n", start)]
        self.assertEqual(detector(ONLINE), detector(OFFLINE))

    def test_other_channels_stop_before_download_without_running_the_command(self):
        entry = self.tools / "lazyclash"
        for package, name in (("lib/node_modules/lazyclash", "npm"),
                              ("Caskroom/lazyclash/0.1.0", "Homebrew")):
            binary = self.root / "prefix [1]" / package / "bin/lazyclash"
            binary.parent.mkdir(parents=True)
            binary.write_text('#!/bin/sh\necho invoked >> "$LOG"\n')
            binary.chmod(0o755)
            entry.symlink_to(binary)
            result = self.install("--lang", "zh-Hans", success=False)
            self.assertIn(f"检测到已有 lazyclash（{name}）：{entry}".encode(), result.stderr)
            self.assertEqual(self.log.read_text(), "")
            entry.unlink()
        self.tool("lazyclash", "exit 99")
        self.install(LAZYCLASH_ALLOW_MULTIPLE="1")

    def test_package_managers_detect_script_outside_path_and_skip_local_npm(self):
        self.binary.chmod(0o755)
        env = dict(self.env, npm_config_global_prefix=str(self.root / "prefix"))
        for args in (["--check-npm"], ["--check-homebrew", str(self.root), "/usr/bin"]):
            result = subprocess.run(["sh", OFFLINE, *args], capture_output=True,
                                    env=dict(env, npm_config_global="true"))
            self.assertEqual(result.returncode, 1)
            self.assertIn(str(self.binary).encode(), result.stderr)
        subprocess.run(["sh", OFFLINE, "--check-npm"], env=env, check=True)
        self.assertEqual(self.binary.read_text(), "old version")

    def test_same_prefix_upgrade_and_conflicting_package_manager(self):
        prefix = self.root / "npm prefix"
        binary = prefix / "lib/node_modules/lazyclash/bin/lazyclash"
        binary.parent.mkdir(parents=True)
        binary.write_text("#!/bin/sh\nexit 99\n")
        binary.chmod(0o755)
        entry = prefix / "bin/lazyclash"
        entry.parent.mkdir()
        entry.symlink_to(binary)
        env = dict(self.env, npm_config_global_prefix=str(prefix), npm_config_global="true")
        subprocess.run(["sh", OFFLINE, "--check-npm"], env=env, check=True)
        result = subprocess.run(["sh", OFFLINE, "--check-homebrew", prefix, env["PATH"]],
                                capture_output=True, env=env)
        self.assertEqual(result.returncode, 1)
        self.assertIn(b"Found lazyclash (npm)", result.stderr)
        self.assertTrue(entry.is_symlink())

    def test_script_does_not_replace_package_link_even_with_override(self):
        existing = self.root / "old version"
        self.binary.rename(existing)
        self.binary.symlink_to(existing)
        self.install(LAZYCLASH_ALLOW_MULTIPLE="1", success=False)
        self.assertTrue(self.binary.is_symlink())
        self.assertEqual(self.log.read_text(), "")

    def test_path_suggestions_and_scope_follow_effective_user(self):
        # Inherited sudo metadata alone must never grant system scope.
        first = self.install(SUDO_UID="501")
        self.assertIn(b'export PATH="$PATH:$HOME/.local/bin"', first.stdout)
        self.assertIn(b'fish_add_path --path --append', first.stdout)
        second = self.install(PATH=str(self.binary.parent) + os.pathsep + self.env["PATH"])
        self.assertIn(b"Run lazyclash to get started.", second.stdout)
        self.assertNotIn(b'export PATH=', second.stdout)
        self.tool("lazyclash", "exit 99")
        shadowed = self.install()
        self.assertIn(b'Another lazyclash', shadowed.stdout)
        self.assertNotIn(b'export PATH=', shadowed.stdout)

    def test_first_install_leaves_shell_startup_files_alone(self):
        self.binary.unlink()
        self.binary.parent.rmdir()
        startup = self.home / ".bashrc"
        startup.write_text("# existing\n")
        self.install()
        self.assertEqual(startup.read_text(), "# existing\n")
        self.assertEqual(sorted(p.name for p in self.home.iterdir()), [".bashrc", ".cache", ".local"])
        self.assertEqual(list(self.cache.iterdir()), [])

    def test_latest_pins_both_downloads_and_ignores_current_directory(self):
        (self.root / "lazyclash").write_text("not the package")
        self.install()
        self.assertEqual(self.log.read_text().splitlines(), [
            RELEASES + "/latest/download/version.txt",
            f"{RELEASES}/download/{VERSION}/{self.sums.name}",
            f"{RELEASES}/download/{VERSION}/{self.archive.name}",
        ])

    def test_pinned_arm64_does_not_request_latest(self):
        self.marker.unlink()
        self.package("arm64")
        self.install(VERSION, ARCH="aarch64")
        self.assertEqual(len(self.log.read_text().splitlines()), 2)

    def test_terminal_shows_progress_and_speed_with_or_without_length(self):
        for length, indicator in (("known", b"[##########>---------]  50%  512 B / 1.0 KiB"), ("unknown", b"[...]")):
            with self.subTest(length=length):
                result = self.install(answers=b"\n", SLOW=length)
                self.assertIn(indicator, result.stderr)
                estimate = b"00:01" if length == "known" else b"--:--"
                self.assertIn(b"512 B/s  1s  ETA " + estimate, result.stderr)
                self.assertNotIn(b"ETA", result.stderr.split(b"100%")[-1])
                self.assertIn(b"100%", result.stderr)
                self.assertIn(b"2.0 KiB/s", result.stderr)
                self.assertNotIn(b"B/s", result.stdout)

    def test_remaining_time_uses_recent_samples_and_remaining_bytes(self):
        # Drive the real progress formatter without waiting for a long transfer.
        functions = ONLINE.read_bytes().split(b"main() {", 1)[0]
        result = subprocess.run(["sh"], input=functions + b"""
cols=80
lang=zh-Hans
ansi=yes
prompt_open=no
green='' gray='' reset='' accent='' warning='' blocks=0
progress 3072 256 3 34816 '512 768 256'
progress 1024 1 1 4685 '1'
progress 1024 0 7 4685 '0 0 0 0 0'
progress 1024 256 8 0 '256'
progress 4685 256 ''
""", capture_output=True, check=True)
        lines = result.stderr.decode().replace("\x1b[K", "").splitlines()
        self.assertTrue(lines[1].endswith("剩余 01:02"), lines)
        self.assertTrue(lines[2].endswith("剩余 01:01:01"), lines)
        self.assertTrue(lines[3].endswith("剩余 --:--"), lines)
        self.assertTrue(lines[4].endswith("剩余 --:--"), lines)
        self.assertNotIn("剩余", lines[5])

    def test_progress_colors_include_speed_units_and_preserve_plain_labels(self):
        green, gray, reset = b"\x1b[32m", b"\x1b[90m", b"\x1b[0m"
        for length, left, right, percent in [
            ("early", "▍", "░" * 19, 2),
            ("known", "█" * 10, "░" * 10, 50),
        ]:
            with self.subTest(length=length):
                result = self.install(answers=b"", SLOW=length, TERM="xterm-256color", LANG="C.UTF-8")
                bar = green + left.encode() + gray + right.encode() + reset
                self.assertIn(b"[" + bar + f"] {percent:3}%".encode(), result.stderr)
                self.assertIn(green + ("█" * 20).encode() + reset + b"] 100%", result.stderr)
                eta = b"00:39" if length == "early" else b"00:01"
                self.assertIn(b"\x1b[36m512 B/s\x1b[0m  1s  ETA \x1b[33m" + eta + reset, result.stderr)
                self.assertIn(b"\x1b[36m2.0 KiB/s\x1b[0m", result.stderr)
                self.assertNotIn(b"\x1b", result.stdout)

    def test_progress_uses_ascii_without_utf8_or_color(self):
        result = self.install(answers=b"", SLOW="known", TERM="xterm", LC_ALL="C")
        self.assertIn(b"[\x1b[32m##########\x1b[90m>---------\x1b[0m]  50%", result.stderr)
        result = self.install(answers=b"", SLOW="known", TERM="xterm", LANG="C.UTF-8", NO_COLOR="1")
        self.assertIn(b"[##########>---------]  50%", result.stderr)
        self.assertNotRegex(result.stderr, rb"\x1b\[[0-9;]*m")

    def test_redirected_and_noninteractive_downloads_only_log_steps(self):
        for args, answers in [((), None), (("--non-interactive",), b"\n")]:
            result = self.install(*args, answers=answers)
            self.assertIn(b"Checking the latest version (GitHub)", result.stderr)
            self.assertIn(self.archive.name.encode(), result.stderr)
            self.assertIn(b"Verifying SHA256", result.stderr)
            self.assertNotIn(b"B/s", result.stderr)

    def accelerate_meter(self):
        # Shorten only the meter's one-second ticks, not curl's two-second delay.
        self.tool("sleep", 'if [ "$1" = 1 ]; then exec /bin/sleep 0.08; fi; exec /bin/sleep "$@"')

    def test_slow_direct_download_continues_without_an_answer(self):
        self.accelerate_meter()
        result = self.install(answers=b"", SLOW="unknown", TERM="xterm-256color")
        self.assertEqual(result.stderr.count(b"GitHub is slow"), 1, result.stderr)
        self.assertIn(b"[...]", result.stderr)
        self.assertIn(b"ETA --:--", result.stderr)
        self.assertNotIn(b"\x1b[90m", result.stderr)
        self.assertIn(b"Keep downloading (default)", result.stderr)
        screen = Screen(80, 24)
        screen.feed(result.stderr)
        self.assertNotIn("Choose a trusted source", screen.text())
        self.assertIn("100%", screen.text())
        self.assertNotIn("ghproxy.net", screen.text())
        self.assertEqual(screen.text().count("B/s"), 1, screen.text())
        self.assertEqual(len(self.log.read_text().splitlines()), 3)

    def test_slow_prompt_preserves_input_while_the_meter_updates(self):
        self.accelerate_meter()
        result = self.install(answers=[(b"[1] >\x1b[0m ", b"2"), (b"  10s", b"\n")],
                              TERM="xterm", SLOW="resumable", columns=60, LANG="C.UTF-8")
        self.assertIn(b"\x1b[33mGitHub is slow\x1b[0m", result.stderr)
        self.assertIn(b"\x1b[36m[2]\x1b[0m gh-proxy.org", result.stderr)
        self.assertIn(b"\x1b[36m[1] >\x1b[0m 2", result.stderr)
        screen = Screen(60, 24)
        end = result.stderr.index(b"\x1b8", result.stderr.index(b"  9s")) + 2
        screen.feed(result.stderr[:end])
        visible = screen.text()
        self.assertIn("[1] Keep downloading (default)\n  [2] gh-proxy.org\n  [3] ghproxy.net", visible)
        self.assertIn("512 B / ", visible)
        self.assertIn("  9s  ETA --:--", visible)
        self.assertLess(visible.index("  9s"), visible.index("GitHub is slow"))
        prompt = "Choose a trusted source [1] > 2"
        self.assertTrue(visible.rstrip().endswith(prompt), visible)
        self.assertEqual(len(visible[visible.index("GitHub is slow"):].rstrip().splitlines()), 5)
        self.assertEqual(screen.y, len(visible.rstrip().splitlines()) - 1)
        self.assertEqual(screen.x, len(prompt))
        screen.feed(result.stderr[end:])
        self.assertNotIn("Choose a trusted source", screen.text())
        self.assertIn("from gh-proxy.org", screen.text())
        self.assertIn("https://gh-proxy.org/", self.log.read_text())
        self.assertEqual(self.log.with_suffix(".offsets").read_text(), "512\n")

    def test_narrow_slow_prompt_returns_to_one_meter_on_enter(self):
        self.accelerate_meter()
        result = self.install("--lang", "zh-Hans", answers=[(b"  10s", b"\n")],
                              TERM="xterm", NO_COLOR="1", SLOW="known", columns=40, rows=8)
        self.assertNotRegex(result.stderr, rb"\x1b\[[0-9;]*m")
        screen = Screen(40, 8)
        end = result.stderr.index(b"\x1b8", result.stderr.index(b"  9s")) + 2
        screen.feed(result.stderr[:end])
        visible = screen.text().rstrip()
        self.assertLess(visible.index("  9s"), visible.index("GitHub 直连较慢"))
        self.assertIn("剩余 --:--", visible)
        self.assertTrue(visible.endswith("选择可信源并回车 [1] >"), visible)
        self.assertEqual(screen.y, len(visible.splitlines()) - 1)
        screen.feed(result.stderr[end:])
        self.assertNotIn("选择可信源并回车", screen.text())
        self.assertIn("100%", screen.text())
        self.assertEqual(screen.text().count("B/s"), 1, screen.text())
        self.assertEqual(len(self.log.read_text().splitlines()), 3)

    def test_slow_prompt_accepts_default_without_terminal_controls(self):
        self.accelerate_meter()
        result = self.install(answers=[(b"[1] > ", b"\n")], TERM="dumb", SLOW="known")
        self.assertIn(b"[1] Keep downloading (default)", result.stderr)
        self.assertNotIn(b"\x1b", result.stderr)
        self.assertEqual(len(self.log.read_text().splitlines()), 3)

    def test_slow_direct_download_can_switch_without_refetching_checksum(self):
        self.accelerate_meter()
        result = self.install("--lang", "zh-Hans", answers=b"3\n", SLOW="resumable")
        self.assertEqual(result.stderr.count("GitHub 直连较慢".encode()), 1, result.stderr)
        self.assertEqual(self.log.with_suffix(".offsets").read_text(), "512\n")
        self.assertEqual(self.log.with_suffix(".mirror").read_text(), "https://ghproxy.net/\n")
        self.assertIn("续传".encode(), result.stderr)
        self.assertNotIn("下载失败".encode(), result.stderr)
        asset = f"{RELEASES}/download/{VERSION}/{self.archive.name}"
        self.assertEqual(self.log.read_text().splitlines(), [
            RELEASES + "/latest/download/version.txt",
            f"{RELEASES}/download/{VERSION}/{self.sums.name}",
            asset, "https://ghproxy.net/" + asset,
        ])

    def test_no_slow_prompt_for_mirror_nearly_complete_or_fast_download(self):
        self.accelerate_meter()
        for args, speed in [(("--mirror", "https://example.org"), "known"), ((), "nearly-done"),
                            ((), "at-limit"), (("--non-interactive",), "unknown")]:
            result = self.install(*args, answers=b"2\n", SLOW=speed)
            self.assertNotIn(b"GitHub is slow", result.stderr)
            self.assertNotIn(b"awk:", result.stderr)

    def test_language_follows_locale_and_can_be_overridden(self):
        result = self.install("--lang", "auto", LANG="en", LC_MESSAGES="zh_CN.UTF-8",
                              answers=b"2\n", FAIL_AT="1")
        self.assertIn("下载超时".encode(), result.stderr)
        self.assertIn("请选择".encode(), result.stderr)
        self.assertIn("正在下载 SHA256 校验清单（GitHub）".encode(), result.stderr)
        self.assertIn("（gh-proxy.org）".encode(), result.stderr)
        self.assertIn("已安装到".encode(), result.stdout)
        result = self.install("--lang", "en", LANG="zh_CN.UTF-8")
        self.assertIn(b"No interactive shell", result.stdout)
        result = self.install(LC_ALL="C", LC_MESSAGES="zh_CN.UTF-8")
        self.assertIn(b"Checking the latest version", result.stderr)
        self.binary.write_text("old version")
        self.archive.write_bytes(b"broken")
        result = self.install("--lang", "zh-Hans", VERSION, success=False)
        self.assertIn("SHA256 校验失败".encode(), result.stderr)
        self.log.write_text("")
        self.install("--lang", "invalid", success=False)
        self.assertEqual(self.log.read_text(), "")

    def test_network_failure_prompts_on_tty_and_remembers_choice(self):
        result = self.install(answers=b"2\n", FAIL_AT="1")
        self.assertIn(b"ghproxy.net", result.stderr)
        marker = RELEASES + "/latest/download/version.txt"
        self.assertEqual(self.log.read_text().splitlines(), [
            marker, "https://gh-proxy.org/" + marker,
            f"{RELEASES}/download/{VERSION}/{self.sums.name}",
            f"https://gh-proxy.org/{RELEASES}/download/{VERSION}/{self.archive.name}",
        ])

    def test_retry_custom_and_cancel(self):
        self.install(answers=b"\n", FAIL_AT="1")
        self.assertTrue(all(s.startswith(RELEASES) for s in self.log.read_text().splitlines()))
        self.log.write_text("")
        self.install(answers=b"4\nhttp://invalid/\n4\nhttps://example.org/gh\n", FAIL_AT="1")
        self.assertTrue(self.log.read_text().splitlines()[-1].startswith("https://example.org/gh/" + RELEASES))
        self.log.write_text("")
        self.binary.write_text("old version")
        self.install(answers=b"5\n", FAIL_AT="1", success=False)
        self.assertEqual(len(self.log.read_text().splitlines()), 1)

    def test_archive_retry_keeps_the_official_checksum_and_pinned_version(self):
        self.install(answers=b"3\n", FAIL_AT="3")
        self.assertEqual(self.log.with_suffix(".offsets").read_text(), "512\n")
        asset = f"{RELEASES}/download/{VERSION}/{self.archive.name}"
        self.assertEqual(self.log.read_text().splitlines(), [
            RELEASES + "/latest/download/version.txt",
            f"{RELEASES}/download/{VERSION}/{self.sums.name}",
            asset, "https://ghproxy.net/" + asset,
        ])

    def test_interrupted_resume_advances_offset_across_sources(self):
        self.install(answers=b"2\n1\n", FAIL_AT="3", RESUME="interrupted")
        self.assertEqual(self.log.with_suffix(".offsets").read_text(), "512\n768\n")
        self.assertEqual(len(self.log.read_text().splitlines()), 5)

    def test_next_install_resumes_after_cancel_or_unattended_failure(self):
        for answers in (b"5\n", None):
            with self.subTest(answers=answers):
                self.binary.write_text("old version")
                self.log.write_text("")
                result = self.install(answers=answers, FAIL_AT="3", success=False)
                self.assertNotIn(b"Download saved", result.stderr)
                part, = self.cache.iterdir()
                self.assertEqual(part.read_bytes(), self.archive.read_bytes()[:512])
                self.assertEqual(part.stat().st_mode & 0o777, 0o600)
                self.assertEqual(self.cache.stat().st_mode & 0o777, 0o700)
                result = self.install("--mirror", "https://example.org", VERSION)
                self.assertIn(b"Resuming at byte 512", result.stderr)
                self.assertEqual(self.log.read_text().splitlines()[-2:], [
                    f"{RELEASES}/download/{VERSION}/{self.sums.name}",
                    f"https://example.org/{RELEASES}/download/{VERSION}/{self.archive.name}",
                ])
                self.assertEqual(list(self.cache.iterdir()), [])

    def test_rechecks_release_digest_before_using_cached_prefix(self):
        self.install(FAIL_AT="3", success=False)
        self.package(binary=b"#!/bin/sh\necho v1.2.3\nexit 0\n")
        self.install()
        self.assertFalse(self.log.with_suffix(".offsets").exists())

    def test_user_cache_respects_xdg_and_rejects_writable_parent(self):
        base = self.root / "custom cache"
        self.install(FAIL_AT="3", success=False, XDG_CACHE_HOME=str(base))
        part, = (base / "lazyclash/installer").iterdir()
        self.assertFalse(self.cache.exists())
        base.chmod(0o777)
        result = self.install(XDG_CACHE_HOME=str(base))
        self.assertIn(b"temporary download", result.stderr)
        self.assertEqual(part.read_bytes(), self.archive.read_bytes()[:512])

    def test_cache_is_specific_to_linux_architecture(self):
        self.install(FAIL_AT="3", success=False)
        self.package("arm64")
        self.install(ARCH="arm64")
        self.assertFalse(self.log.with_suffix(".offsets").exists())

    def test_successful_upgrade_prunes_only_older_private_downloads(self):
        self.install(FAIL_AT="3", success=False)
        old, = self.cache.iterdir()

        def cached(version, arch="amd64", digest="a" * 64):
            return self.cache / f"lazyclash_{version}_linux_{arch}.tar.gz.{digest}.part"

        older = [cached("v0.99.0"), cached("v1.9.100"), cached("v1.10.9")]
        keep = [cached("v1.10.10"), cached("v1.10.11"), cached("v2.0.0"), cached("v1.0.0", "arm64"),
                cached("v01.0.0"), cached("v1.0.0", digest="invalid"), self.cache / "other.part"]
        for path in older + keep:
            path.write_bytes(b"partial")
            path.chmod(0o600)
        link = cached("v1.1.0")
        link.symlink_to(keep[0])
        alias = cached("v1.1.1")
        os.link(keep[1], alias)

        self.package(version="v1.10.10")
        self.marker.write_text("v1.10.10\n")
        self.install()
        self.assertFalse(old.exists())
        self.assertEqual(set(self.cache.iterdir()), set(keep + [link, alias]))

    def test_failed_upgrade_preserves_older_download(self):
        self.install(FAIL_AT="3", success=False)
        old, = self.cache.iterdir()
        self.package(version="v1.3.0", binary=b'#!/bin/sh\ntest "$1" = --version && echo v1.3.0\n')
        self.install("v1.3.0", success=False)
        self.assertTrue(old.exists())
        self.assertIn(b"Resuming at byte 512", self.install(VERSION).stderr)

    def test_complete_cache_does_not_request_archive(self):
        self.install(FAIL_AT="3", success=False)
        part, = self.cache.iterdir()
        part.write_bytes(self.archive.read_bytes())
        self.log.write_text("")
        self.install()
        self.assertEqual(len(self.log.read_text().splitlines()), 2)
        self.assertEqual(list(self.cache.iterdir()), [])

    def test_busy_cache_never_shares_a_writable_archive(self):
        self.install(FAIL_AT="3", success=False)
        part, = self.cache.iterdir()
        self.package(version="v1.3.0")
        fd = os.open(self.cache, os.O_RDONLY)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            before = part.read_bytes()
            for version in (VERSION, "v1.3.0"):
                result = self.install(version)
                self.assertIn(b"temporary download", result.stderr)
                self.assertEqual(part.read_bytes(), before)
        finally:
            os.close(fd)

    def test_never_writes_through_cache_links(self):
        self.install(FAIL_AT="3", success=False)
        part, = self.cache.iterdir()
        protected = self.home / "protected"
        protected.write_bytes(b"untouched")
        part.unlink()
        part.symlink_to(protected)
        result = self.install()
        self.assertIn(b"temporary download", result.stderr)
        self.assertEqual(protected.read_bytes(), b"untouched")
        self.assertTrue(part.is_symlink())

    def test_corrupt_cached_prefix_cannot_replace_installed_binary(self):
        self.install(FAIL_AT="3", success=False)
        part, = self.cache.iterdir()
        part.write_bytes(b"x" * 512)
        result = self.install(success=False)
        self.assertIn(b"SHA256 verification failed", result.stderr)
        self.assertEqual(list(self.cache.iterdir()), [])

    def test_unsupported_or_invalid_range_restarts_once_on_the_chosen_mirror(self):
        asset = f"https://gh-proxy.org/{RELEASES}/download/{VERSION}/{self.archive.name}"
        for response in ("ignored", "rejected", "wrong", "changed"):
            with self.subTest(response=response):
                self.log.write_text("")
                result = self.install(answers=b"2\n", FAIL_AT="3", RESUME=response)
                self.assertEqual(result.stderr.count(b"Restarting the download"), 1)
                self.assertEqual(self.log.read_text().splitlines()[3:], [asset, asset])

    def test_corrupt_resumed_archive_fails_original_checksum(self):
        result = self.install(answers=b"2\n", FAIL_AT="3", RESUME="corrupt", success=False)
        self.assertIn(b"SHA256 verification failed", result.stderr)
        self.assertEqual(len(self.log.read_text().splitlines()), 4)

    def test_failed_restart_keeps_the_longer_prefix_for_next_install(self):
        for response, received in (("ignored", 0), ("wrong", 128), ("rejected", 768)):
            with self.subTest(response=response, received=received):
                self.log.write_text("")
                self.binary.write_text("old version")
                self.install(answers=b"2\n5\n", FAIL_AT="3", RESUME=response,
                             FAIL_RESTART_AT_BYTES=str(received), success=False)
                part, = self.cache.iterdir()
                size = max(512, received)
                self.assertEqual(part.read_bytes(), self.archive.read_bytes()[:size])
                result = self.install()
                self.assertIn(f"Resuming at byte {size}".encode(), result.stderr)
                self.assertEqual(list(self.cache.iterdir()), [])

    def test_large_responses_fail_before_processing_or_installing(self):
        self.marker.write_bytes(VERSION.encode() + b"\n" * 200)
        self.assertIn(b"size limit", self.install(success=False).stderr)
        self.assertEqual(len(self.log.read_text().splitlines()), 1)
        self.sums.write_bytes(self.sums.read_bytes() + b"\n" * 65536)
        self.assertIn(b"size limit", self.install(VERSION, success=False).stderr)
        self.assertEqual(len(self.log.read_text().splitlines()), 2)
        self.package()
        result = self.install(VERSION, FAIL_AT="4", CURL_ERROR="63", success=False)
        self.assertIn(b"size limit", result.stderr)
        self.assertEqual(list(self.cache.iterdir()), [])

    def test_final_download_choice_reaches_installed_client(self):
        choice = self.log.with_suffix(".mirror")
        self.install(VERSION, LAZYCLASH_INSTALL_MIRROR="https://stale.example/")
        self.assertEqual(choice.read_text(), "\n")
        self.install("--mirror", "https://example.org/proxy", VERSION)
        self.assertEqual(choice.read_text(), "https://example.org/proxy/\n")
        self.log.write_text("")
        self.install(answers=b"3\n", FAIL_AT="1")
        self.assertEqual(choice.read_text(), "https://ghproxy.net/\n")

    def test_offline_github_and_explicit_mirror(self):
        self.install(answers=b"3\n", FAIL_AT="1", CURL_ERROR="22", HTTP_STATUS="503")
        self.assertIn("https://ghproxy.net/" + RELEASES, self.log.read_text())
        self.log.write_text("")
        self.install("--mirror", "https://example.org", VERSION, FAIL_AT="1")
        self.assertEqual(self.log.read_text().splitlines(), [
            f"{RELEASES}/download/{VERSION}/{self.sums.name}",
            f"https://example.org/{RELEASES}/download/{VERSION}/{self.sums.name}",
            f"https://example.org/{RELEASES}/download/{VERSION}/{self.archive.name}",
        ])

    def test_no_unrequested_mirror_or_prompt(self):
        for prefix in ("", "http://example.org", "https://user@host", "https://host/?a", "https://x\ny",
                       "https://example.org:0/", "https://example.org:65536/path"):
            self.install("--mirror", prefix, success=False)
        self.assertEqual(self.log.read_text(), "")
        for args, answers, error in [((), None, "28"), (("--non-interactive",), b"2\n", "28"),
                                     ((), b"2\n", "60"), ((), b"2\n", "22")]:
            self.log.write_text("")
            result = self.install(*args, answers=answers, FAIL_AT="1", CURL_ERROR=error,
                                  HTTP_STATUS="404", success=False)
            self.assertNotIn(b"Choice", result.stderr)
            self.assertEqual(len(self.log.read_text().splitlines()), 1)

    def test_bad_checksum_never_offers_a_mirror(self):
        self.archive.write_bytes(b"bad archive")
        result = self.install(answers=b"2\n", success=False)
        self.assertIn(b"SHA256 verification failed", result.stderr)
        self.assertNotIn(b"Choice", result.stderr)
        self.assertEqual(len(self.log.read_text().splitlines()), 3)

    def test_unsupported_host_and_invalid_arguments_fail_before_download(self):
        for env in ({"OS": "Darwin"}, {"ARCH": "i686"}, {"HOME": "relative"}):
            self.install(success=False, **env)
        for args in [("",), ("v1.2.3/other",), ("v01.2.3",), (VERSION, VERSION)]:
            self.install(*args, success=False)
        self.assertEqual(self.log.read_text(), "")

    def test_no_stable_release_or_invalid_marker(self):
        self.marker.unlink()
        self.install(success=False)
        for marker in ("v1.0.0-rc.1", "v1.0.0\nother", "<html>404</html>"):
            self.marker.write_text(marker)
            self.install(success=False)
        self.assertNotIn("/releases/download/", self.log.read_text())

    def test_missing_or_ambiguous_checksum(self):
        valid = self.sums.read_text()
        for sums in ("", valid + valid, valid.replace(self.archive.name, "other.tar.gz")):
            self.sums.write_text(sums)
            self.install(success=False)

    def test_corrupted_or_missing_archive(self):
        with self.archive.open("ab") as f:
            f.write(b"corrupt")
        self.install(success=False)
        self.archive.unlink()
        self.install(success=False)

    def test_broken_binary_preserves_installed_client(self):
        self.package(binary=b"#!/bin/sh\nexit 1\n")
        self.install(success=False)

    def test_wrong_version_preserves_installed_client(self):
        self.package(binary=b"#!/bin/sh\necho v1.2.2\n")
        self.install(success=False)

    def test_failing_package_self_check_preserves_installed_client(self):
        self.package(binary=f'#!/bin/sh\ntest "$1" = --version && echo {VERSION}\n'.encode())
        self.install(success=False)
