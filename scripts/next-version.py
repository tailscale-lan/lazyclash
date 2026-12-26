"""Print the tag to release: the requested version, or the next one if blank."""

from pathlib import Path
import re
import subprocess
import sys

NUMBER = r"(0|[1-9][0-9]*)"
STABLE = re.compile(rf"v{NUMBER}\.{NUMBER}\.{NUMBER}")
RELEASE = re.compile(rf"{STABLE.pattern}(-(alpha|beta|rc)\.{NUMBER})?")


def next_version(requested, tags, changelog):
    requested = requested.strip()
    if requested:
        if not requested.startswith("v"):
            requested = "v" + requested
        if not RELEASE.fullmatch(requested):
            raise SystemExit(f"Invalid version {requested}. Use vX.Y.Z, optionally with -rc.N.")
        if requested in tags:
            raise SystemExit(f"{requested} already exists. Choose another version.")
        return requested
    # A version described in the changelog but not yet released goes first.
    heading = re.search(r"^##[ \t]+(\S+)", changelog, flags=re.MULTILINE)
    if heading and STABLE.fullmatch(heading[1]) and heading[1] not in tags:
        return heading[1]
    released = [tuple(map(int, match.groups())) for match in map(STABLE.fullmatch, tags) if match]
    if not released:
        raise SystemExit("No version in CHANGELOG.md and no earlier release. Enter a version.")
    major, minor, patch = max(released)
    return f"v{major}.{minor}.{patch + 1}"


if __name__ == "__main__":
    existing = subprocess.check_output(["git", "tag", "--list"], text=True).split()
    notes = (Path(__file__).resolve().parents[1] / "CHANGELOG.md").read_text(encoding="utf-8")
    print(next_version(sys.argv[1] if len(sys.argv) > 1 else "", existing, notes))
