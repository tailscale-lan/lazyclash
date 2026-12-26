"""Print one release body from CHANGELOG.md for GoReleaser."""

from pathlib import Path
import re
import sys


def release_notes(tag):
    changelog = Path(__file__).resolve().parents[1] / "CHANGELOG.md"
    sections = re.split(r"^##[ \t]+", changelog.read_text(encoding="utf-8"), flags=re.MULTILINE)
    matches = []
    for section in sections[1:]:
        heading, _, body = section.partition("\n")
        if heading.strip().partition(" - ")[0] == tag:
            matches.append(body.strip("\n"))

    if not matches:
        print(f"Missing {tag} in CHANGELOG.md. Add the notes during draft review.", file=sys.stderr)
        return ""
    if len(matches) != 1 or not matches[0].strip():
        raise SystemExit(f"Expected one non-empty section for {tag} in CHANGELOG.md")
    return matches[0] + "\n"


if __name__ == "__main__":
    sys.stdout.write(release_notes(sys.argv[1]))
