#!/usr/bin/env python3
"""Verify proxy providers and page headers through an isolated real PTY.

The opt-in fixture uses memory state, with no network, storage or service changes.
"""
import argparse
import importlib.util
import json
from pathlib import Path
import sys
import time
import uuid

from pty_checks import check_color_profile

sys.dont_write_bytecode = True


def load_module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


PANEL = load_module("proxy_provider_panel_helpers", Path(__file__).with_name("rules-management-pty.py"))
PROXIES = load_module("proxy_provider_group_helpers", Path(__file__).with_name("proxies-pty.py"))
RULES = PANEL.RULES


def fixture_terminal(preview, binary, report, language, profile):
    environment = {"LAZYCLASH_PROXY_PROVIDERS_PTY_REPORT": str(report),
                   "LAZYCLASH_PROXY_PROVIDERS_PTY_LANGUAGE": language}
    return preview.Terminal.fixture(
        binary, "TestProxyProvidersPTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen)


def calls(report):
    return json.loads(report.read_text())


def assert_header(terminal, words):
    PROXIES.assert_proxy_header(terminal, words)
    assert words["providers.search.proxies"] not in terminal.screen.text(), "provider search appeared outside its panel"
    if terminal.screen.columns < 50:
        _, _, _, bottom = PROXIES.proxy_header_positions(terminal, words)
        modes = [RULES.position(terminal, words["dashboard.mode." + mode]) for mode in ("rule", "global", "direct")]
        assert all(y > bottom for _, y in modes), "narrow modes disappeared from the body"
    PROXIES.assert_compact_proxy_body(terminal, words, "PROXY")


def search(terminal, value):
    RULES.search(terminal, value)


def exercise(preview, binary, output, language, profile, args):
    output.mkdir(parents=True)
    words = RULES.labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile)

    def wait_slow_provider_row():
        RULES.wait_until(terminal, lambda: any("remote_slow" in row and "↻" in row
                                               for row in terminal.screen.text().splitlines()),
                         "Filtered provider row did not show its Update action")

    try:
        terminal.wait("PTY example")
        terminal.key(b"2")
        terminal.wait("PROXY")
        terminal.settle()
        for width, height in ((160, 45), (80, 24), (60, 20), (40, 16), (160, 45)):
            terminal.resize(width, height)
            terminal.settle()
            assert_header(terminal, words)
            preview.capture(terminal, output, "header-%dx%d" % (width, height), args)
        PANEL.click_label(terminal, words["providers.title.proxies"], header=True)
        terminal.wait("remote_nodes")
        terminal.wait(words["providers.close"])
        preview.capture(terminal, output, "providers-open", args)
        # Search owns ordinary keys; Escape ends editing without closing.
        terminal.key(b"/")
        terminal.key(b"\x15")
        RULES.paste(terminal, "q123")
        terminal.wait(words["providers.no_matches.proxies"])
        terminal.key(b"\x1b")
        terminal.wait(words["providers.close"])
        terminal.resize(40, 16)
        terminal.settle()
        clear_x, clear_y = PANEL.no_matches_clear_position(terminal, words["providers.no_matches.proxies"])
        terminal.key(b"\t")
        RULES.wait_until(terminal, lambda: terminal.screen.cells[clear_y][clear_x - 1] == "›",
                         "Tab did not focus the in-field clear button")
        preview.capture(terminal, output, "providers-no-matches-40x16", args)
        terminal.key(b"\r")
        terminal.wait("remote_node…" if language == "en" else "remote_nodes")
        terminal.wait_absent(words["providers.no_matches.proxies"])
        terminal.key(b"\x1b")  # Clearing returns to the search editor.
        terminal.resize(160, 45)
        terminal.settle()
        terminal.wait("remote_nodes")
        terminal.key(b"\x1b[H")
        terminal.key(b"u")
        RULES.wait_until(terminal, lambda: calls(report)["updates"] == ["remote_nodes"], "single provider did not update")
        terminal.wait(words["providers.entries.proxies"] % "6")
        sources = ["remote_nodes", "local_nodes", "remote_second", "remote_third", "remote_slow", *PANEL.SCROLL_SOURCES]
        PANEL.click_refresh(terminal, words["providers.update_all"])
        expected = ["remote_nodes", *sources]
        RULES.wait_until(terminal, lambda: len(calls(report)["updates"]) == len(sources), "batch did not finish external sources")
        failure = words["providers.failed"] % "fixture local source read failed"
        terminal.wait(failure)
        result = calls(report)
        assert result["failures"] == ["local_nodes"] and result["max_active"] == 3, result
        assert sorted(result["attempts"]) == sorted(expected), result
        assert sorted(result["updates"] + ["local_nodes"]) == sorted(expected), result
        preview.capture(terminal, output, "providers-partial-failure", args)
        PANEL.click_refresh(terminal, words["providers.retry"], "local_nodes")
        RULES.wait_until(terminal, lambda: len(calls(report)["updates"]) == len(expected), "failed file provider did not retry")
        terminal.wait_absent(failure)
        assert calls(report)["attempts"][-1] == "local_nodes"
        search(terminal, "remote_second")
        terminal.wait(words["providers.filtered_count"] % (1, len(sources)))
        preview.capture(terminal, output, "providers-matching-only", args)
        PANEL.click_refresh(terminal, words["providers.update_matches"])
        RULES.wait_until(terminal, lambda: len(calls(report)["updates"]) == len(expected) + 1, "filtered update did not finish")
        assert calls(report)["attempts"][len(expected) + 1:] == ["remote_second"], "filtered update touched a hidden provider"
        attempts = len(calls(report)["attempts"])
        for hidden in ("compatible", "inline"):
            search(terminal, hidden)
            terminal.wait(words["providers.no_matches.proxies"])
            terminal.wait(words["providers.filtered_count"] % (0, len(sources)))
            assert hidden + "_nodes" not in terminal.screen.text()
            RULES.click_cell(terminal, *PANEL.refresh_position(terminal))
            terminal.key(b"\x1b[H")
            terminal.key(b"u")
            terminal.settle()
            assert len(calls(report)["attempts"]) == attempts, "read-only provider updated"
        PANEL.check_filtered_scroll(preview, terminal, output, words, args, len(sources))
        PANEL.click_label(terminal, words["providers.close"])
        terminal.wait_absent(PANEL.SCROLL_SOURCES[0])
        PROXIES.open_group(terminal, "PROXY")
        terminal.wait("Updated node")
        PROXIES.wait_delay(terminal, "Updated node", "67")
        left, y, right = PROXIES.card_bounds(terminal, "Updated node")
        assert "Shadowsocks" in "".join(terminal.screen.cells[y + 1][left:right]), "provider node type is missing"
        preview.capture(terminal, output, "updated-main-list-160x45", args)
        PROXIES.click_delay(terminal, "Updated node", "67")
        PROXIES.wait_delay(terminal, "Updated node", "73")
        assert calls(report)["delays"] == ["PROXY/Updated node"], "provider node was not tested once"
        assert PROXIES.chosen(terminal, "AUTO"), "delay click changed the selected proxy"
        preview.capture(terminal, output, "provider-node-tested-160x45", args)
        terminal.resize(80, 24)
        terminal.settle()
        if "Updated node" not in terminal.screen.text():
            PROXIES.open_group(terminal, "PROXY")
        PROXIES.wait_delay(terminal, "Updated node", "73")
        left, y, right = PROXIES.card_bounds(terminal, "Updated node")
        assert "Shadowsocks" in "".join(terminal.screen.cells[y + 1][left:right]), "narrow provider node type is missing"
        preview.capture(terminal, output, "provider-node-tested-80x24", args)
        terminal.resize(160, 45)
        terminal.settle()
        PANEL.click_label(terminal, words["providers.title.proxies"], header=True)
        terminal.wait(PANEL.SCROLL_SOURCES[0])
        terminal.wait(words["providers.filtered_count"] % (len(PANEL.SCROLL_SOURCES), len(sources)))
        search(terminal, "remote_slow")
        wait_slow_provider_row()
        terminal.key(b"\x1b[H")
        terminal.key(b"u")
        RULES.wait_until(terminal, lambda: len(calls(report)["attempts"]) == attempts + 1, "slow update never started")
        terminal.key(b"q")
        terminal.wait_absent("remote_slow")
        RULES.wait_until(terminal, lambda: calls(report)["canceled"] == 1, "closing panel did not cancel update")
        PANEL.click_label(terminal, words["providers.title.proxies"], header=True)
        wait_slow_provider_row()
        terminal.key(b"q")
        terminal.wait_absent("remote_slow")
        terminal.exit()
        result = calls(report)
        assert result["service"] == result["modes"] == 0 and result["reads"] >= 3, result
        raw = bytes(terminal.raw)
        check_color_profile(raw, profile)
        (output / "pty.raw").write_bytes(raw)
        print("PASS %s/%s: mode headers, provider search, update/retry/batch, read-only sources, resize/scroll, close cancellation and provider card type/delay; %s" %
              (language, profile, json.dumps(result)), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def exercise_direct(preview, binary, output, args):
    output.mkdir(parents=True)
    words = RULES.labels("zh-Hans")
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, "zh-Hans", "truecolor")
    try:
        terminal.wait("PTY example")
        terminal.key(b"2")
        terminal.wait("PROXY")
        PROXIES.open_group(terminal, "PROXY")
        terminal.wait("Hysteria2")
        terminal.click_text(words["dashboard.mode.direct"])
        PROXIES.wait_mode(terminal, words, "direct")
        terminal.wait(words["proxies.direct.description"])
        terminal.settle()
        metrics = PROXIES.assert_direct_empty(terminal, words)
        (output / "direct-before-providers-centering.json").write_text(json.dumps(metrics, indent=2) + "\n")
        preview.capture(terminal, output, "direct-before-providers", args)
        terminal.resize(40, 16)
        terminal.settle()
        PROXIES.assert_direct_empty(terminal, words)
        PANEL.click_label(terminal, words["providers.title.proxies"], header=True)
        terminal.wait("remote_nodes")
        terminal.wait(words["providers.close"])
        preview.capture(terminal, output, "direct-providers-40x16", args)
        PANEL.click_label(terminal, words["providers.close"])
        terminal.wait_absent("remote_nodes")
        terminal.settle()
        metrics = PROXIES.assert_direct_empty(terminal, words)
        (output / "direct-after-providers-40x16-centering.json").write_text(json.dumps(metrics, indent=2) + "\n")
        preview.capture(terminal, output, "direct-after-providers-40x16", args)
        terminal.resize(160, 45)
        terminal.settle()
        terminal.click_text(words["dashboard.mode.rule"])
        PROXIES.wait_mode(terminal, words, "rule")
        terminal.wait("Hysteria2")
        terminal.settle()
        assert PROXIES.group_header(terminal, "PROXY")[3].rstrip().endswith(PROXIES.DISCLOSURE_EXPANDED), "closing Direct providers lost the saved expansion"
        terminal.exit()
        result = calls(report)
        assert result["modes"] == 2 and result["service"] == 0 and result["reads"] == 1 and not result["attempts"], result
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS independent Direct provider fixture: centered empty state, narrow provider access, close and expanded Rule restoration; " + json.dumps(result), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, help="Use an existing TUI test binary (default: build a temporary one)")
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append")
    parser.add_argument("--profile", choices=["truecolor", "256", "no-color"], action="append")
    import pty_driver as preview
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    preview.configure_fonts(parser, args)
    output = args.output.resolve() / (time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6])
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor",):
            exercise(preview, args.binary, output / language / profile, language, profile, args)
    exercise_direct(preview, args.binary, output / "direct-mode", args)


if __name__ == "__main__":
    main()
