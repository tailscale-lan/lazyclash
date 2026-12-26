"""Select the optional external build volume for this checkout on macOS."""

import os
from pathlib import Path
import plistlib
import subprocess
import sys
import tempfile
import uuid


ROOT = Path(__file__).resolve().parents[1]


def volume_path(volume_id):
    try:
        info = plistlib.loads(subprocess.check_output(
            ["/usr/sbin/diskutil", "info", "-plist", volume_id],
            stderr=subprocess.DEVNULL, timeout=10))
        mount = Path(info.get("MountPoint") or "")
        if (info.get("VolumeUUID") == volume_id and not info.get("Internal", True)
                and mount.parent == Path("/Volumes") and mount.is_mount()
                and not mount.is_symlink()):
            return mount
    except (OSError, subprocess.SubprocessError, plistlib.InvalidFileException):
        pass
    sys.exit("External build volume unavailable. Connect the configured disk before building.")


def configure(root=ROOT):
    """Fail before creating files if the configured disk or output links changed."""
    config = root / ".build-volume"
    if config.is_symlink():
        sys.exit("Refusing a symbolic link as the build volume configuration.")
    try:
        volume_id = str(uuid.UUID(config.read_text().strip())).upper()
    except FileNotFoundError:
        return None
    except (ValueError, OSError) as error:
        sys.exit(f"Invalid build volume configuration: {error}")
    mount = volume_path(volume_id)
    project = mount / "lazyclash"
    temporary = project / "go-tmp"
    cache = project / "go-build"
    modules = project / "go-mod"
    for directory in (project, temporary, cache, modules, project / "bin", project / "test-artifacts"):
        if (directory.is_symlink() or not directory.is_dir()
                or directory.stat().st_dev != mount.stat().st_dev
                or not os.access(directory, os.W_OK | os.X_OK)):
            sys.exit(f"Missing or unsafe build directory: {directory}")
    for name, target in (("bin", "bin"), (".test-artifacts", "test-artifacts")):
        link = root / name
        if not link.is_symlink() or link.resolve() != project / target:
            sys.exit(f"Expected {link} to point to {project / target}")
    # Python may have cached its temporary directory before loading this module.
    tempfile.tempdir = str(temporary)
    os.environ.update(GOCACHE=str(cache), GOMODCACHE=str(modules),
                      GOTMPDIR=str(temporary), TMPDIR=str(temporary),
                      PYTHONDONTWRITEBYTECODE="1")
    return project


if __name__ == "__main__":
    if len(sys.argv) < 2:
        sys.exit("Usage: python3 scripts/build_storage.py COMMAND [ARGS...]")
    configure()
    os.execvp(sys.argv[1], sys.argv[1:])
