"""Prepare release metadata and digests for first-use TUN installation."""

import hashlib
import os
from pathlib import Path
import re
import subprocess
import sys


output = Path("bin/release-meta")
output.mkdir(parents=True, exist_ok=True)
if sys.argv[1:2] == ["--digest"]:
    _, _, arch, binary = sys.argv
    if arch not in ("amd64", "arm64"):
        raise SystemExit("Unsupported release architecture")
    digest = hashlib.sha256(Path(binary).read_bytes()).hexdigest()
    (output / f"lazyclash_linux_{arch}.sha256").write_text(digest + "\n", encoding="ascii")
    raise SystemExit(0)

_, version = sys.argv
if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*", version):
    raise SystemExit("Invalid package version")

ref = version if re.fullmatch(r"v\d+\.\d+\.\d+(?:-.*)?", version) else "HEAD"
readme = Path("README.md").read_text(encoding="utf-8")
raw = f"https://raw.githubusercontent.com/tailscale-lan/lazyclash/{ref}"
for folder in ("docs/images/", ".github/assets/"):
    for prefix in ("](", 'src="'):
        readme = readme.replace(prefix + folder, f"{prefix}{raw}/{folder}")
repo = f"https://github.com/tailscale-lan/lazyclash/blob/{ref}"
readme = readme.replace("](docs/", f"]({repo}/docs/")
for page in ("README.en.md", "CHANGELOG.md"):
    readme = readme.replace(f'href="{page}"', f'href="{repo}/{page}"')

(output / "README.md").write_text(readme, encoding="utf-8")
(output / "version.txt").write_text(version + "\n", encoding="ascii")

# Include only modules linked into the Linux binaries, using the actual fork
# and version for replaced modules. Keep build-machine paths out of the archive.
modules = set()
for arch in ("amd64", "arm64"):
    template = ("{{with .Module}}{{if not .Main}}{{with or .Replace .}}"
                "{{.Path}}@{{.Version}} {{.Dir}}{{end}}{{end}}{{end}}")
    deps = subprocess.check_output(
        ["go", "list", "-mod=readonly", "-buildvcs=false", "-deps", "-f", template, "."],
        env=dict(os.environ, GOOS="linux", GOARCH=arch, CGO_ENABLED="0"), text=True,
    )
    modules.update(line for line in deps.splitlines() if line)

goroot = Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
go_license = goroot / "LICENSE"
if not go_license.exists() and goroot.name == "libexec":  # Homebrew
    go_license = goroot.parent / "LICENSE"
notices = ["Go standard library", go_license.read_text(encoding="utf-8")]
for module in sorted(modules):
    name, directory = module.split(" ", 1)
    files = sorted(path for path in Path(directory).iterdir()
                   if path.name.lower() in {"license", "license.txt", "license.md", "copying", "notice"})
    if not any(path.name.lower() != "notice" for path in files):
        raise SystemExit(f"Missing dependency license for {name}")
    notices.append(name)
    notices.extend(path.read_text(encoding="utf-8") for path in files)
notices.append(Path("internal/mihomo/bundle/NOTICE.txt").read_text(encoding="utf-8"))
(output / "THIRD_PARTY_NOTICES.txt").write_text("\n\n".join(notices), encoding="utf-8")
