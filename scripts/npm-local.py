"""Exercise npm's platform selection against unpublished packages on loopback."""
from base64 import b64encode
from hashlib import sha512
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
from threading import Thread
from urllib.parse import unquote, urlsplit


def install(directory, version, cpu, prefix):
    responses = {}
    downloads = set()

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            path = unquote(urlsplit(self.path).path)
            if path not in responses:
                self.send_error(404)
                return
            payload = responses[path]
            archive = path.endswith(".tgz")
            if archive:
                downloads.add(path)
            self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream" if archive else "application/json")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)

    with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
        registry = f"http://127.0.0.1:{server.server_port}"
        for name in ("lazyclash", "@nelvko/lazyclash-linux-x64", "@nelvko/lazyclash-linux-arm64"):
            filename = name.lstrip("@").replace("/", "-") + f"-{version}.tgz"
            package = directory / filename
            with tarfile.open(package) as tar:
                manifest = json.load(tar.extractfile("package/package.json"))
            if (manifest["name"], manifest["version"]) != (name, version):
                raise ValueError(f"unexpected manifest in {filename}")
            data = package.read_bytes()
            responses["/" + filename] = data
            manifest["dist"] = {"tarball": f"{registry}/{filename}",
                                "integrity": "sha512-" + b64encode(sha512(data).digest()).decode()}
            responses["/" + name] = json.dumps({
                "name": name, "dist-tags": {"latest": version}, "versions": {version: manifest},
            }).encode()
        worker = Thread(target=server.serve_forever, daemon=True)
        worker.start()
        try:
            with tempfile.TemporaryDirectory() as cache:
                root = prefix / "lib/node_modules/lazyclash"
                binary = root / f"node_modules/@nelvko/lazyclash-linux-{cpu}/bin/lazyclash"
                for flags in ([], ["--ignore-scripts"]):
                    subprocess.run(["npm", "install", "-g", "lazyclash", "--prefix", str(prefix),
                                    "--registry", registry, "--cache", cache, "--userconfig=/dev/null",
                                    "--no-audit", "--no-fund", "--no-update-notifier", "--fetch-retries=0",
                                    *flags],
                                   check=True, cwd=directory)
                    images = {p for p in root.rglob("lazyclash") if p.is_file()}
                    if images != {root / "bin/lazyclash", binary}:
                        raise ValueError(f"unexpected installed files: {images}")
        finally:
            server.shutdown()
            worker.join()

    expected = {f"/lazyclash-{version}.tgz", f"/nelvko-lazyclash-linux-{cpu}-{version}.tgz"}
    if downloads != expected:
        raise ValueError(f"expected only {expected}, downloaded {downloads}")


if __name__ == "__main__":
    work = Path(sys.argv[1]).resolve()
    install(work, sys.argv[2], sys.argv[3], work / "npm prefix")
