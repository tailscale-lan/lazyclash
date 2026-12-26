#!/usr/bin/env python3
"""Exercise Mihomo maintenance, upgrades and manual replacement through a real PTY.

The opt-in fixture uses no network, managed storage, core executable or system service.
The report counts calls so opening the management UI cannot silently auto-check.
"""
import argparse
import json
from pathlib import Path
import sys
import time

from pty_checks import load_labels


def exercise_replacement(terminal, preview, output, words, version_link, args):
    change = words["wizard.manual_install"]
    title = words["wizard.replace_title"]
    source = words["dashboard.setup.source"]
    specific = words["dashboard.setup.pinned"]
    tag = words["dashboard.setup.tag"]
    method = words["dashboard.setup.downloadMethod"]
    proceed = words["wizard.check_continue"]
    confirm = words["wizard.confirm_replace"]
    reinstall = words["wizard.reinstall_same_version"]

    terminal.click_text(version_link)
    terminal.wait(change)
    terminal.settle()
    terminal.resize(80, 24)
    terminal.settle()
    terminal.click_text(change)
    terminal.wait(title)
    terminal.wait(specific)
    terminal.paste("v1.19.33")  # The version field is focused on entry.
    terminal.wait("v1.19.33")
    preview.capture(terminal, output, "replace-source-80x24", args)
    terminal.click_text(proceed)
    terminal.wait("v1.19.32 → v1.19.33")
    terminal.wait(confirm)
    assert reinstall not in terminal.screen.text()
    preview.capture(terminal, output, "replace-review-80x24", args)
    terminal.key(b"\r")  # The review defaults to Back.
    terminal.wait(proceed)
    terminal.wait("v1.19.33")
    terminal.key(b"\x1b")
    terminal.wait(change)
    terminal.settle()

    terminal.resize(40, 16)
    terminal.settle()
    terminal.click_text(change)
    terminal.wait(proceed)
    ys = [terminal.screen.find_text(label)[1] for label in (source, tag, method)]
    assert ys[0] < ys[1] < ys[2], "narrow form did not stack its fields in reading order"
    assert reinstall not in terminal.screen.text()
    preview.capture(terminal, output, "replace-source-40x16", args)
    terminal.settle()
    terminal.resize(28, 14)
    terminal.settle()
    back_xy = terminal.screen.find_text(words["wizard.back"])
    proceed_xy = terminal.screen.find_text(proceed)
    assert back_xy and proceed_xy and back_xy[::-1] < proceed_xy[::-1], "footer lost its reading order"
    preview.capture(terminal, output, "replace-source-28x14", args)
    terminal.resize(40, 16)
    terminal.settle()
    terminal.key(b"\x1b[Z\r")  # Shift+Tab from version input to the source, then open it.
    local = words["dashboard.setup.file"]
    terminal.wait(local)
    preview.capture(terminal, output, "replace-source-menu-40x16", args)
    terminal.click_text(local)
    terminal.wait(words["dashboard.setup.coreFile"])
    terminal.paste("/tmp/same-mihomo")
    terminal.wait("/tmp/same-mihomo")
    terminal.key(b"\t\x1b[Z\r")  # Tab to Clear, reverse to the field, then preflight.
    terminal.wait("v1.19.32 → v1.19.32")
    terminal.wait(words["wizard.replace_same_version"])
    terminal.wait(reinstall)
    assert confirm not in terminal.screen.text(), "same version could be confirmed without opting in"
    preview.capture(terminal, output, "replace-same-version-40x16", args)
    terminal.key(b"\x1b[Z\r")  # Back, then reverse to Reinstall and select it.
    terminal.wait(confirm)
    terminal.wait("[x] " + reinstall)
    # The English timing wraps at this width.
    effect = words["wizard.replace_on_start"]
    terminal.wait_until(lambda: effect in " ".join(terminal.screen.text().split()),
                        "replacement review did not show the next start")
    preview.capture(terminal, output, "replace-reinstall-40x16", args)
    terminal.key(b"\t\r")  # Back, then Confirm change.
    terminal.wait(words["wizard.installed"])
    terminal.key(b"\r")
    terminal.wait(words["settings.core"])


def exercise(preview, binary, output, language, profile, args):
    output.mkdir(parents=True, exist_ok=True)
    report = output / "calls.json"
    words = load_labels(language)
    check = words["core_update.check"]
    change = words["wizard.manual_install"]
    remove = words["settings.remove"] + "…"
    upgrade = words["core_update.upgrade"]
    compare = "v1.19.32 → v1.19.33"
    environment = {"LAZYCLASH_CORE_UPDATE_PTY_REPORT": str(report), "LAZYCLASH_CORE_UPDATE_PTY_LANGUAGE": language}
    terminal = preview.Terminal.fixture(
        binary, "TestCoreUpdatePTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen, columns=160, rows=45)
    try:
        terminal.wait("○ " + words["dashboard.status.stopped"])
        terminal.key(b"7")
        version_link = "Mihomo v1.19.32 ❯"
        terminal.wait(version_link)
        version_x, row = terminal.screen.find_text(version_link)
        name_x = next(x for x, y in terminal.screen.text_positions(words["settings.coreVersion"]) if y == row)
        # Client checks live in About. Core checks appear only after opening Mihomo.
        assert name_x < version_x and check not in terminal.screen.text()
        preview.capture(terminal, output, "settings", args)
        terminal.click((name_x + version_x) // 2, row)
        terminal.wait(check)
        terminal.wait(change)
        terminal.wait(remove)
        assert upgrade not in terminal.screen.text()
        preview.capture(terminal, output, "manage", args)
        terminal.click_text(remove)
        terminal.wait(words["settings.removeConfirm"])
        preview.capture(terminal, output, "remove-confirm", args)
        terminal.key(b"\r")  # The uninstall confirmation defaults to Cancel.
        terminal.wait(remove)
        terminal.settle()
        terminal.click_text(check)
        terminal.wait(compare)
        terminal.wait(upgrade)
        preview.capture(terminal, output, "check", args)
        for width, height in [(120, 32), (80, 24), (60, 20), (40, 16), (120, 18), (160, 45)]:
            terminal.resize(width, height)
            deadline = time.monotonic() + 5
            while time.monotonic() < deadline:
                terminal.read(0.1)
                screen = terminal.screen.text()
                effect = "new version takes effect" if language == "en" else words["core_update.impact_stopped"]
                if not terminal.screen.synchronized and all(text in screen for text in (upgrade, compare, effect, change, remove)):
                    break
            else:
                raise AssertionError("upgrade confirmation became inaccessible after resize\n" + terminal.screen.text())
            preview.capture(terminal, output, "check-%dx%d" % (width, height), args)
        terminal.key(b"\t\t\r")  # Return, Check again, Confirm upgrade.
        terminal.wait("Fixture transfer")
        terminal.key(b"\x1b")
        terminal.wait(words["core_update.cancelled"])
        assert words["core_update.failed"] not in terminal.screen.text()
        preview.capture(terminal, output, "cancel-result", args)
        terminal.key(b"\r")
        terminal.wait(version_link)
        terminal.wait(words["settings.core"])
        exercise_replacement(terminal, preview, output, words, version_link, args)
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls == {"checks": 1, "upgrades": 1, "resolves": 1, "prepares": 3, "reinstalls": 1, "replacements": 1}, calls
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS %s/%s: maintenance, upgrade cancellation, replacement and reinstall at 80×24 and 40×16"
              % (language, profile), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, help="Use an existing TUI test binary (default: build a temporary one)")
    sys.dont_write_bytecode = True
    import pty_driver as preview
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append", help="Repeat to select languages; default: both")
    parser.add_argument("--profile", choices=["truecolor", "256", "no-color"], action="append", help="Repeat to select color capabilities; default: all")
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    preview.configure_fonts(parser, args)
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor", "256", "no-color"):
            exercise(preview, args.binary, args.output.resolve() / language / profile, language, profile, args)


if __name__ == "__main__":
    main()
