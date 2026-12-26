"""Reject unexpected changes to GoReleaser's Ruby code before updating the Tap."""
from pathlib import Path
import hashlib
import re
import sys


PROJECT = "https://github.com/tailscale-lan/lazyclash"
ORIGINAL = "https://github.com/nelvko/lazyclash"

# The first Cask predates both the transfer and the installation check.
PREFLIGHT = '''
  preflight do
    system_command "/bin/sh", args: [staged_path/"install.sh", "--check-homebrew", HOMEBREW_PREFIX.to_s, ENV.fetch("HOMEBREW_PATH", ENV.fetch("PATH"))]
  end
'''


def check(tag, assets, current, candidate):
    old = current.read_text()
    version = re.search(r'^  version "([0-9]+\.[0-9]+\.[0-9]+)"$', old, re.M)
    if not version or not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag):
        raise ValueError("invalid release version")
    if tuple(map(int, tag[1:].split("."))) < tuple(map(int, version[1].split("."))):
        raise ValueError("refusing to downgrade the tap")
    expected = old.replace(version[0], f'  version "{tag[1:]}"')
    if version[1] == "0.1.0" and tag != "v0.1.0":
        anchor = "  depends_on :linux\n"
        if expected.count(anchor) != 1:
            raise ValueError("unexpected Linux dependency")
        expected = expected.replace(anchor, anchor + PREFLIGHT, 1)
        expected = expected.replace(f'  homepage "{ORIGINAL}"\n', f'  homepage "{PROJECT}"\n')
        expected = expected.replace(f'url "{ORIGINAL}/releases/download/', f'url "{PROJECT}/releases/download/')
    project = ORIGINAL if tag == "v0.1.0" else PROJECT
    if expected.count(f'  homepage "{project}"\n') != 1:
        raise ValueError("unexpected homepage")
    for arch, block in (("arm64", "arm"), ("amd64", "intel")):
        archive = assets / f"lazyclash_{tag}_linux_{arch}.tar.gz"
        digest = hashlib.sha256(archive.read_bytes()).hexdigest()
        url = (project + '/releases/download/v#{version}/'
               'lazyclash_v#{version}_linux_' + arch + '.tar.gz')
        pattern = r'(on_' + block + r' do\s+sha256 ")[a-f0-9]{64}("\s+url "' + re.escape(url) + '")'
        expected, count = re.subn(pattern, lambda m: m[1] + digest + m[2], expected)
        if count != 1:
            raise ValueError(f"unexpected {arch} block")
    if candidate.read_text() != expected:
        raise ValueError("generated Cask changed beyond version and verified digests, review manually")


if __name__ == "__main__":
    check(sys.argv[1], *(Path(p) for p in sys.argv[2:]))
