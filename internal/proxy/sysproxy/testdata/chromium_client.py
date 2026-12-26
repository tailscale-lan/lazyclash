#!/usr/bin/python3 -I
"""Drive one disposable Chromium window and tab using its matching ChromeDriver."""
import json
import os
import socket
import subprocess
import sys
import tempfile
import time
from urllib.error import URLError
from urllib.parse import urlsplit
from urllib.request import build_opener, ProxyHandler, Request

with socket.socket() as s:
    s.bind(("127.0.0.1", 0))
    port = s.getsockname()[1]
opener = build_opener(ProxyHandler({}))


def api(path, payload=None, method=None):
    req = Request(f"http://127.0.0.1:{port}{path}", method=method,
                  headers={"Content-Type": "application/json"},
                  data=json.dumps(payload).encode() if payload is not None else None)
    with opener.open(req, timeout=18) as res:
        return json.load(res)["value"]


with tempfile.TemporaryDirectory() as profile, subprocess.Popen(
        [os.getenv("LAZYCLASH_TEST_CHROMEDRIVER", "/usr/bin/chromedriver"), f"--port={port}"],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as driver:
    session = None
    try:
        for _ in range(50):
            try:
                api("/status")
                break
            except URLError:
                time.sleep(0.1)
        args = ["--user-data-dir=" + profile, "--disable-dev-shm-usage",
                "--no-first-run", "--disable-background-networking"]
        # Chromium's sandbox helper is optional on some minimal test images.
        if os.getenv("LAZYCLASH_TEST_CHROMIUM_NO_SANDBOX") == "1":
            args.append("--no-sandbox")
        caps = {"pageLoadStrategy": "eager", "goog:chromeOptions": {"binary": os.getenv("LAZYCLASH_TEST_CHROMIUM", "/usr/bin/chromium"), "args": args}}
        started = api("/session", {"capabilities": {"alwaysMatch": caps}})
        session = "/session/" + started["sessionId"]
        print("Chromium", started["capabilities"]["browserVersion"], "using one WebDriver tab", file=sys.stderr)
        print("ready", flush=True)
        for uri in sys.stdin:
            api(session + "/url", {"url": uri.strip()})
            body = api(session + "/execute/sync", {"script": "return document.body.innerText.trim()", "args": []})
            print(body if body in ("first", "second", "direct", urlsplit(uri.strip()).path) else "request-failed", flush=True)
    finally:
        try:
            if session:
                api(session, method="DELETE")
        finally:
            driver.terminate()
