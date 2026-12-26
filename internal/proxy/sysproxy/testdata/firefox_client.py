"""Use Firefox's default system proxy from an open tab in a disposable login."""

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import os
import socket
import subprocess
import sys
import tempfile
import threading
import time
from urllib.parse import urlsplit


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        path = urlsplit(self.path)
        if path.path == "/page":
            body = page.encode()
            content_type = "text/html"
        elif path.path == "/report":
            self.server.observed = path.query
            body = b"ok"
            content_type = "text/plain"
        else:
            # Read the identity of the listener which actually took the GET,
            # including requests in absolute form made to the two HTTP proxies.
            body = self.server.marker.encode()
            content_type = "text/plain"
        self.send_response(200)
        self.send_header("Content-Type", content_type)
        self.send_header("Cache-Control", "no-store")
        self.send_header("Access-Control-Allow-Origin", "*")
        self.send_header("Access-Control-Allow-Private-Network", "true")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


def endpoint(host, marker):
    server = ThreadingHTTPServer((host, 0), Handler)
    server.marker = marker
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server


# The VM's hosts file must map these reserved test names to two different
# loopback addresses. A hostname is needed because browsers may bypass all
# literal loopback addresses regardless of the desktop's proxy settings.
for hostname, required in [("lc-desktop-origin.test", "127.0.0.2"),
                           ("lc-desktop-bypass.test", "127.0.0.3")]:
    if socket.gethostbyname(hostname) != required:
        sys.exit(1)

origin = endpoint("127.0.0.2", "origin")
control = endpoint("127.0.0.1", "control")
preset = endpoint("127.0.0.3", "preset")
first, second = endpoint("127.0.0.1", "first"), endpoint("127.0.0.1", "second")
routes = {0: origin.marker, first.server_port: first.marker, second.server_port: second.marker}

page = """<!doctype html><meta charset=utf-8><script>
async function read(url) {
    return await (await fetch(url, {cache: "no-store"})).text();
}
async function poll() {
    try {
        const origin = await read("http://lc-desktop-origin.test:%d/route");
        const local = await read("http://127.0.0.1:%d/route");
        const preset = await read("http://lc-desktop-bypass.test:%d/route");
        await fetch("/report?" + [origin, local, preset].join("-"));
    } finally {
        setTimeout(poll, 150);
    }
}
poll();
</script>""" % (origin.server_port, control.server_port, preset.server_port)

with tempfile.TemporaryDirectory() as profile:
    # Only suppress startup UI. Leave the proxy mode and resolver unchanged.
    Path(profile, "user.js").write_text(
        'user_pref("browser.shell.checkDefaultBrowser", false);\n'
        'user_pref("browser.startup.homepage_override.mstone", "ignore");\n')
    browser = subprocess.Popen(
        [os.environ["LAZYCLASH_TEST_DESKTOP_FIREFOX"], "--no-remote", "--new-instance",
         "--profile", profile, f"http://127.0.0.1:{control.server_port}/page"],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        print(first.server_port, second.server_port, f"Firefox(PID={browser.pid})", flush=True)
        for request in sys.stdin:
            wanted = f"{routes[int(request)]}-{control.marker}-{preset.marker}"
            control.observed = ""
            deadline = time.monotonic() + 20
            while time.monotonic() < deadline and browser.poll() is None:
                if control.observed == wanted:
                    print("ok", flush=True)
                    break
                time.sleep(0.1)
            else:
                print("route unconfirmed", flush=True)
    finally:
        browser.terminate()
        try:
            browser.wait(timeout=8)
        except subprocess.TimeoutExpired:
            browser.kill()
            browser.wait()
