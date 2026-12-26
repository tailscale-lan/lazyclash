"""KConfig transaction on the calling Plasma account's kioslaverc."""
from importlib import import_module
import hashlib
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import time

VERSION = sys.argv[1]
DEFAULTS = dict(ProxyType="0", httpProxy="", httpsProxy="", ftpProxy="", socksProxy="",
                NoProxyFor="", ReversedException="false")
GROUP = b"[Proxy Settings]"
LAYOUT = "_file_layout"


def tool(action, file, key, *args):
    cmd = ["/usr/bin/k" + action + "config" + VERSION, "--file", str(file),
           "--group", "Proxy Settings", "--key", key, *args]
    return subprocess.check_output(cmd, stderr=subprocess.DEVNULL).decode().removesuffix("\n")


def layout(raw):
    """Locate plain owned keys; leave every unrelated byte in place."""
    lines = raw.splitlines(keepends=True)
    insertion = None
    managed = {}
    inside = False
    for i, line in enumerate(lines):
        text = line.strip()
        if text.startswith(b"["):
            if text == b"[$i]" or (text.startswith(GROUP) and b"[$" in text) or b"\\" in text:
                sys.exit(2)
            inside = text == GROUP
            if inside:
                if insertion is not None:
                    sys.exit(2)
                insertion = i + 1
            continue
        if not text or text.startswith(b"#"):
            continue
        raw_key = text.partition(b"=")[0].strip()
        key = raw_key.partition(b"[")[0].decode()
        if not inside:
            # libproxy 0.5 (used by KF6) scans key names across groups.
            # An unrelated duplicate can override what KConfig reads.
            if VERSION == "6" and key in DEFAULTS:
                sys.exit(2)
            continue
        # Escaped or localized keys cannot be reconstructed from an effective
        # KConfig value alone. Leave their original representation intact.
        if b"\\" in raw_key:
            sys.exit(2)
        if key in DEFAULTS:
            if raw_key != key.encode() or key in managed:
                sys.exit(2)
            managed[key] = i
    return lines, insertion, managed


def stamp(info):
    return info and (info.st_dev, info.st_ino, info.st_ctime_ns)


def read_file(path):
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        return b"", None
    except OSError:
        sys.exit(2)
    try:
        info = os.fstat(fd)
        limit = 1024 * 1024
        if not stat.S_ISREG(info.st_mode) or info.st_size > limit:
            sys.exit(2)
        with os.fdopen(fd, "rb", closefd=False) as stream:
            raw = stream.read(limit + 1)
        try:
            named = path.lstat()
        except FileNotFoundError:
            sys.exit(3)
        if len(raw) > limit or stamp(info) != stamp(os.fstat(fd)) or stamp(info) != stamp(named):
            sys.exit(3)
        return raw, info
    finally:
        os.close(fd)


def require_unchanged(path, raw, info):
    current, named = read_file(path)
    if current != raw or stamp(named) != stamp(info):
        sys.exit(3)


def inspect(path):
    raw, info = read_file(path)
    parent = path.parent.lstat()
    if (not stat.S_ISDIR(parent.st_mode) or parent.st_uid != os.getuid() or
            not os.access(path.parent, os.W_OK) or
            (info and (info.st_uid != os.getuid() or info.st_nlink != 1 or not os.access(path, os.W_OK)))):
        sys.exit(2)
    inherited = []
    for directory in os.environ.get("XDG_CONFIG_DIRS", "/etc/xdg").split(":"):
        if not os.path.isabs(directory):
            sys.exit(2)
        # Refuse immutable inherited entries, groups, and whole-file locks.
        layer = Path(directory) / "kioslaverc"
        data, layer_info = read_file(layer)
        layout(data)
        inherited.append((layer, data, layer_info))
    lines, insertion, managed = layout(raw)
    observed = {key: {"user": key in managed, "value": tool("read", "kioslaverc", key, "--default", default)}
                for key, default in DEFAULTS.items()}
    shape = "group"
    if insertion is None:
        if info is None:
            shape = "absent"
        elif raw and not raw.endswith(b"\n"):
            shape = "unterminated:" + hashlib.sha256(raw).hexdigest()
        else:
            shape = "file"
    elif insertion == len(lines) and not lines[-1].endswith(b"\n"):
        shape = "group-unterminated:" + hashlib.sha256(raw).hexdigest()
    # Layout is restoration metadata, never a KConfig override. External
    # additions can legitimately leave an originally absent file in place.
    observed[LAYOUT] = {"user": False, "value": shape}
    # KConfig resolves keys in separate native processes. Editors can ignore
    # QLockFile. Verify every layer after the last subprocess and check the
    # user file last, immediately before a publisher commits or unlinks it.
    for layer, data, layer_info in inherited:
        require_unchanged(layer, data, layer_info)
    require_unchanged(path, raw, info)
    return raw, info, lines, insertion, managed, observed


def qt_core():
    modules = ("PyQt5", "PySide2") if VERSION == "5" else ("PyQt6", "PySide6")
    for module in modules:
        try:
            return import_module(module + ".QtCore")
        except ImportError:
            continue
    sys.exit(2)


def encoded_fields(settings):
    with tempfile.TemporaryDirectory(prefix="lazyclash-kconfig-") as tmp:
        stage = Path(tmp) / "values"
        for key in DEFAULTS:
            if settings[key]["user"]:
                tool("write", stage, key, "--", settings[key]["value"])
        lines, _, positions = layout(read_file(stage)[0])
    return {key: lines[index] for key, index in positions.items()}


def publish(path, request, qt):
    # KConfigIniBackend uses the canonical filename plus this QLockFile suffix.
    lock = qt.QLockFile(str(path) + ".lock")
    if not lock.tryLock(1000):
        sys.exit(4)
    try:
        raw, info, lines, insertion, managed, observed = inspect(path)
        if observed != request["before"]:
            sys.exit(3)
        after = request["after"]
        if after.keys() != DEFAULTS.keys() | {LAYOUT}:
            sys.exit(4)
        original_layout = after[LAYOUT]["value"]
        values = encoded_fields(after)
        additions = []
        for key in DEFAULTS:
            entry = after[key]
            if entry == observed[key]:
                continue
            value = values.get(key, b"")
            if key in managed:
                lines[managed[key]] = value
            elif value:
                additions.append(value)
        if additions:
            if insertion is None:
                if lines and not lines[-1].endswith(b"\n"):
                    lines[-1] += b"\n"
                lines.extend([GROUP + b"\n", *additions])
            else:
                if not lines[insertion - 1].endswith(b"\n"):
                    lines[insertion - 1] += b"\n"
                lines[insertion:insertion] = additions
        if not original_layout.startswith("group") and insertion is not None:
            end = next((i for i in range(insertion, len(lines))
                        if lines[i].strip().startswith(b"[")), len(lines))
            if not any(lines[insertion:end]):
                lines[insertion - 1] = b""
        data = b"".join(lines)
        if "unterminated:" in original_layout and data.endswith(b"\n"):
            # Only undo the separator added on acquisition when every
            # original byte remains. Preserve outside edits otherwise.
            if hashlib.sha256(data[:-1]).hexdigest() == original_layout.split(":", 1)[1]:
                data = data[:-1]
        remove = False
        if (original_layout == "absent" and not data and info and
                stat.S_IMODE(info.st_mode) == 0o600 and info.st_nlink == 1):
            # Unlink only the private file in the exact representation we
            # created. Preserve a reformatted or chmod'ed file even when its
            # effective settings still match the previously applied snapshot.
            previous = encoded_fields(observed)
            remove = raw == GROUP + b"\n" + b"".join(previous[key] for key in DEFAULTS)
        # libproxy 0.4 caches by whole-second mtime. Give consecutive commits
        # distinct timestamps, including rapid enable/disable or port changes.
        if info and int(info.st_mtime) == int(time.time()):
            time.sleep(max(0, int(info.st_mtime) + 1.001 - time.time()))
        # QSaveFile uses the same atomic replacement as KConfig. Disable its
        # optional direct-write fallback so interruption cannot truncate data.
        staged = None
        if not remove:
            staged = qt.QSaveFile(str(path))
            staged.setDirectWriteFallback(False)
            mode = qt.QIODevice.WriteOnly if VERSION == "5" else qt.QIODevice.OpenModeFlag.WriteOnly
            if not staged.open(mode) or staged.write(data) != len(data):
                sys.exit(4)
        current, stat_now, _, _, _, settings_now = inspect(path)
        if current != raw or stamp(stat_now) != stamp(info) or settings_now != observed:
            if staged is not None:
                staged.cancelWriting()
            sys.exit(3)
        if remove:
            path.unlink()
        elif not staged.commit():
            sys.exit(4)
        fd = os.open(path.parent, os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
    finally:
        lock.unlock()


def main():
    os.umask(0o077)
    qt = qt_core()  # The actual Qt lock is required before advertising support.
    path = Path(os.environ["XDG_CONFIG_HOME"]) / "kioslaverc"
    request = json.load(sys.stdin)
    if request is None:
        json.dump(inspect(path)[-1], sys.stdout)
    else:
        publish(path, request, qt)


try:
    main()
except Exception:
    sys.exit(4)
