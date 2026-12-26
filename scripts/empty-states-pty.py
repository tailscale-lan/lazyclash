#!/usr/bin/env python3
"""Exercise empty live pages in an isolated Tea program with synthetic observations."""
import argparse
import json
from pathlib import Path
import sys
import time
import uuid


def observe(terminal, report, index, width, height):
    def ready():
        try:
            state = json.loads(report.read_text())
        except (FileNotFoundError, json.JSONDecodeError):
            return False
        if (state["index"], state["width"], state["height"]) != (index, width, height):
            return False
        # The same title may wrap at different points in English and Chinese.
        title = "".join(state["title"].split())
        return title and title in "".join(terminal.screen.text().split())

    terminal.wait_until(ready, f"Missing empty state {index} at {width}x{height}", interval=0.03)
    return json.loads(report.read_text())


def exercise(preview, args, output, language, profile, width, height):
    output.mkdir(parents=True, exist_ok=True)
    report = output / "state.json"
    terminal = preview.Terminal.fixture(
        args.binary, "TestEmptyStatesPTYFixture", language=language, profile=profile,
        environment={"LAZYCLASH_EMPTY_PTY_REPORT": str(report), "LAZYCLASH_EMPTY_PTY_LANGUAGE": language},
        columns=width, rows=height, screen_type=preview.StyledScreen)
    try:
        index = 0
        while True:
            state = observe(terminal, report, index, width, height)
            page, name = state["page"], state["state"]
            if page in ("rules", "proxies", "logs", "connections"):
                targets = [target["ID"] for target in state["targets"] or []]
                expected = {"uninstalled": "card.install", "stopped": "core.start", "service-failed": "core.start",
                            "unavailable": "snapshot.retry", "initial-failed": "snapshot.retry"}.get(name)
                for action in ("card.install", "core.start", "snapshot.retry"):
                    assert targets.count(action) == int(action == expected), (page, name, action, targets)
                if name == "unavailable":
                    assert "Fixture service status unreadable" in terminal.screen.text()
                if name == "unsupported":
                    assert "Fixture unsupported platform" in terminal.screen.text()
                preview.capture(terminal, output, page + "-" + name, args)
            index += 1
            if index == state["total"]:
                break
            terminal.key(b"n")
        terminal.exit()
        calls = json.loads(Path(str(report) + ".calls.json").read_text())
        assert all(value == 0 for value in calls.values()), calls
        print(f"PASS {language}/{profile} {width}x{height}: {index} empty states, no service or proxy actions")
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def run_suite(args, parser, preview):
    preview.configure_fonts(parser, args)
    output = args.output.resolve() / (time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6])
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor",):
            for width, height in ((80, 24), (40, 16)):
                exercise(preview, args, output / language / profile / f"{width}x{height}", language, profile, width, height)


if __name__ == "__main__":
    sys.dont_write_bytecode = True
    import pty_driver
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path)
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append")
    parser.add_argument("--profile", choices=["truecolor", "256", "no-color"], action="append")
    pty_driver.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, pty_driver)
