#!/usr/bin/env python3
"""Download the core and GEO databases that a packaged client embeds.

The core is pinned by version and SHA-256 in internal/mihomo/bundle/core.json.
GEO databases follow the newest upstream build and its published checksum.
"""

import gzip
import hashlib
import json
import os
from pathlib import Path
import shutil
import sys
import urllib.request

ROOT = Path(__file__).resolve().parents[1] / "internal/mihomo/bundle"
CORE = "https://github.com/Hoxiee/rain-core/releases/download"
GEO = "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest"
# Keep in sync with geodata.Defaults.
DATABASES = {
    "mmdb": ("geoip.metadb", "geoip.metadb"),
    "geosite": ("GeoSite.dat", "geosite.dat"),
    "geoip": ("GeoIP.dat", "geoip.dat"),
    "asn": ("ASN.mmdb", "GeoLite2-ASN.mmdb"),
}


def fetch(url):
    with urllib.request.urlopen(url, timeout=300) as response:
        return response.read()


def verified(url, digest):
    data = fetch(url)
    if hashlib.sha256(data).hexdigest() != digest:
        raise SystemExit(f"SHA-256 mismatch: {url}")
    return data


def databases():
    files = {}
    for kind, (name, remote) in DATABASES.items():
        digest, listed = fetch(f"{GEO}/{remote}.sha256sum").decode("ascii").split()
        if listed != remote:
            raise SystemExit(f"Unexpected checksum file for {remote}")
        data = verified(f"{GEO}/{remote}", digest)
        entry = {"name": name, "sha256": digest, "size": len(data)}
        files[kind] = entry, gzip.compress(data, 9, mtime=0)
    return files


def main(arches):
    pinned = json.loads((ROOT / "core.json").read_text(encoding="utf-8"))
    if not arches or any(arch not in pinned["core"] for arch in arches):
        raise SystemExit("usage: fetch-bundle.py amd64|arm64 ...")
    version, geo = pinned["version"], databases()
    for arch in arches:
        core = pinned["core"][arch]
        target = ROOT / "assets" / arch
        saved = target / "core.gz"
        # Rebuilding must not fetch the pinned core again.
        archive = saved.read_bytes() if saved.is_file() else b""
        if hashlib.sha256(archive).hexdigest() != core["sha256"]:
            archive = verified(f"{CORE}/{version}/{core['name']}", core["sha256"])
        if len(archive) != core["size"]:
            raise SystemExit(f"Unexpected size: {core['name']}")
        stage = target.with_name(f".{arch}.{os.getpid()}")
        stage.mkdir(parents=True)
        (stage / "core.gz").write_bytes(archive)
        for kind, (_, packed) in geo.items():
            (stage / f"{kind}.gz").write_bytes(packed)
        manifest = {"version": version, "arch": arch, "core": core,
                    "geo": {kind: entry for kind, (entry, _) in geo.items()}}
        (stage / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
        shutil.rmtree(target, ignore_errors=True)
        stage.rename(target)
        print(f"Bundled {version} and GEO databases for {arch}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1:])
