"""Supply synthetic URL entries at a real terminal and check echo and cleanup."""
import errno
import json
import os
import pty
import select
import signal
import sys
import termios
import time

entries = json.loads(sys.argv[1])
pid, fd = pty.fork()
if pid == 0:
    os.execv(sys.argv[2], sys.argv[2:])

transcript = bytearray()
prompt = b"(hidden): "
try:
    cursor = 0
    for index, entry in enumerate(entries):
        deadline = time.monotonic() + 8
        while prompt not in transcript[cursor:]:
            remaining = deadline - time.monotonic()
            if remaining <= 0 or not select.select([fd], [], [], remaining)[0]:
                raise RuntimeError(f"input prompt {index + 1} did not appear")
            chunk = os.read(fd, 65536)
            if not chunk:
                raise RuntimeError(f"shell closed before prompt {index + 1}")
            transcript.extend(chunk)
        cursor = len(transcript)
        os.write(fd, entry.encode() + b"\r")

    deadline = time.monotonic() + 8
    while time.monotonic() < deadline:
        if not select.select([fd], [], [], .2)[0]:
            continue
        try:
            chunk = os.read(fd, 65536)
        except OSError as err:
            if err.errno == errno.EIO:
                break
            raise
        if not chunk:
            break
        transcript.extend(chunk)
    else:
        raise RuntimeError("shell did not finish")

    _, status = os.waitpid(pid, 0)
    pid = 0
    if b"fixtureSecret" in transcript:
        raise RuntimeError("credential was printed to the terminal")
    if os.waitstatus_to_exitcode(status):
        raise RuntimeError(f"shell assertions failed (status={os.waitstatus_to_exitcode(status)})")
    if not termios.tcgetattr(fd)[3] & termios.ECHO:
        raise RuntimeError("terminal echo was not restored")
finally:
    if pid:
        os.kill(pid, signal.SIGKILL)
        os.waitpid(pid, 0)
    os.close(fd)
