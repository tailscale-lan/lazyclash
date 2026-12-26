#!/usr/bin/python3 -I
"""Drive one visible Firefox tab for TestLiveDesktopProxyTraffic on Linux."""
import ctypes
import itertools
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit


def receive(stream):
    # Marionette frames each JSON packet with its decimal length and a colon.
    length = bytearray()
    while True:
        byte = stream.read(1)
        if byte == b":" and length:
            return json.loads(stream.read(int(length)))
        if not byte.isdigit() or len(length) >= 7:
            raise ValueError("invalid Marionette packet length")
        length.extend(byte)


def connect(browser, port):
    deadline = time.monotonic() + 35
    while browser.poll() is None and time.monotonic() < deadline:
        try:
            return socket.create_connection(("127.0.0.1", port), timeout=1)
        except OSError:
            time.sleep(0.05)
    raise RuntimeError("Firefox did not start Marionette")


def drive_tab(browser, port, log):
    with connect(browser, port) as conn, conn.makefile("rb") as stream:
        conn.settimeout(30)
        if receive(stream).get("marionetteProtocol") != 3:
            raise RuntimeError("unsupported Marionette protocol")
        ids = itertools.count(1)

        def command(name, params):
            seq = next(ids)
            data = json.dumps([0, seq, "WebDriver:" + name, params]).encode()
            conn.sendall(str(len(data)).encode() + b":" + data)
            kind, reply_id, error, result = receive(stream)
            if (kind, reply_id) != (1, seq):
                raise ValueError("unexpected Marionette reply")
            if error:
                raise RuntimeError(name + ": " + error["error"])
            return result

        caps = command("NewSession", {})["capabilities"]
        print(f'Firefox {caps["browserVersion"]}, GUI PID {caps["moz:processID"]}, one tab', file=log, flush=True)
        print("ready", flush=True)
        for line in sys.stdin:
            url = line.strip()
            expected = urlsplit(url).path
            try:
                command("Navigate", {"url": url})
                body = command("ExecuteScript", {"script": "return document.body.innerText.trim()",
                                                 "args": [], "newSandbox": True})["value"]
                print(expected if body == expected else "request-failed", flush=True)
            except RuntimeError as exc:
                print(exc, file=log, flush=True)
                print("request-failed", flush=True)


def terminate_with_driver():
    # PR_SET_PDEATHSIG also covers a test timeout that kills the Python driver.
    if ctypes.CDLL(None).prctl(1, signal.SIGTERM, 0, 0, 0) != 0:
        raise OSError("could not bind Firefox lifetime to its driver")


def main(log):
    with tempfile.TemporaryDirectory() as profile:
        with socket.socket() as reservation:
            reservation.bind(("127.0.0.1", 0))
            port = reservation.getsockname()[1]
        Path(profile, "user.js").write_text(
            f'user_pref("marionette.port", {port});\n'
            'user_pref("browser.shell.checkDefaultBrowser", false);\n'
            'user_pref("browser.startup.homepage_override.mstone", "ignore");\n')
        args = [os.environ["LAZYCLASH_TEST_DESKTOP_FIREFOX"], "--marionette", "--new-instance",
                "--no-remote", "--profile", profile, "about:blank"]
        browser = subprocess.Popen(args, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                                   preexec_fn=terminate_with_driver)
        try:
            drive_tab(browser, port, log)
        finally:
            browser.terminate()
            try:
                browser.wait(timeout=4)
            except subprocess.TimeoutExpired:
                browser.kill()
                browser.wait()


if __name__ == "__main__":
    path = os.getenv("LAZYCLASH_TEST_FIREFOX_LOG")
    if path:
        with open(path, "w") as log:
            main(log)
    else:
        main(sys.stderr)
