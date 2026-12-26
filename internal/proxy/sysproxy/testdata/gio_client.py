"""Opt-in desktop integration fixture. All sockets are inside the test guest."""
import socket
import socketserver
import sys
import threading
import time

from gi.repository import Gio, GLib


class Endpoint(socketserver.ThreadingTCPServer):
    daemon_threads = True

    def __init__(self, address, marker, proxy=False):
        self.proxy = proxy
        self.marker = marker
        super().__init__((address, 0), Handler)
        threading.Thread(target=self.serve_forever, daemon=True).start()


class Handler(socketserver.StreamRequestHandler):
    def handle(self):
        self.connection.settimeout(2)
        if self.server.proxy:
            if not self.rfile.readline(4096).startswith(b"CONNECT "):
                return
            while self.rfile.readline(4096).strip():
                pass
            self.wfile.write(b"HTTP/1.1 200 Connection Established\r\n\r\n")
        self.wfile.write((self.server.marker + "\n").encode())


resolver = Gio.ProxyResolver.get_default()
client = Gio.SocketClient.new()
client.set_proxy_resolver(resolver)
client.set_timeout(2)
origin = Endpoint("127.0.0.2", "origin")
loopback = Endpoint("127.0.0.1", "loopback")
preset = Endpoint("127.0.0.3", "preset")
proxies = [Endpoint("127.0.0.1", name, proxy=True) for name in ("first", "second")]
routes = {proxy.server_address[1]: proxy.marker for proxy in proxies}
routes[0] = origin.marker
print(*(p.server_address[1] for p in proxies), resolver.__gtype__.name, flush=True)

# A full login fixture provides names in its hosts file. Prefer those when
# available because some resolvers always bypass literal loopback addresses.
def test_host(name, address):
    try:
        if socket.gethostbyname(name) == address:
            return name
    except OSError:
        pass
    return address


origin_host = test_host("lc-desktop-origin.test", "127.0.0.2")
preset_host = test_host("lc-desktop-bypass.test", "127.0.0.3")


def observed_route(server, name=None):
    host, port = server.server_address
    conn = client.connect_to_uri(f"http://{name or host}:{port}/", port, None)
    try:
        stream = Gio.DataInputStream.new(conn.get_input_stream())
        line, _ = stream.read_line(None)
        return line.decode()
    finally:
        conn.close(None)


for request in sys.stdin:
    expect = routes[int(request)]
    deadline = time.monotonic() + 6
    while time.monotonic() < deadline:
        context = GLib.MainContext.default()
        while context.pending():
            context.iteration(False)
        try:
            if (observed_route(origin, origin_host) == expect
                    and observed_route(loopback) == loopback.marker
                    and observed_route(preset, preset_host) == preset.marker):
                print("ok", flush=True)
                break
        except (GLib.Error, OSError, ValueError):
            pass
        time.sleep(0.05)
    else:
        # Proxy addresses from the external configuration are never logged.
        print("route changed or unconfirmed", flush=True)
