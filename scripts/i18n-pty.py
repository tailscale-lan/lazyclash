#!/usr/bin/env python3
"""Verify language switching in a real PTY with an isolated, uninstalled home.

Build lazyclash first and pass the binary path. This only opens settings
and the initial installation/network forms; it never starts an installation.
"""
import argparse
import json
from pathlib import Path
import tempfile

from tui_layout import select_option, select_trigger

from pty_capture import save_snapshot

from pty_driver import Terminal


def click(terminal, label, last=False):
    """Locate text in terminal cells, including wide CJK characters."""
    terminal.wait(label)
    settle(terminal)
    matches = list(terminal.screen.text_positions(label))
    if matches:
        terminal.click(*(matches[-1] if last else matches[0]))
        return
    raise AssertionError("No clickable text: " + label)


def capture(terminal, output, name):
    settle(terminal)
    if output:
        output.mkdir(parents=True, exist_ok=True)
        save_snapshot(terminal, output, name, newline=False)


def settle(terminal):
    terminal.settle(timeout=3, interval=0.1, description="Terminal did not finish drawing a frame")


def cancel_initial_lookup(terminal, title, network_choice):
    # Exercise the first-run modal even if the automatic version query is in flight.
    terminal.wait(title)
    terminal.key(b"n")
    terminal.wait(network_choice)
    terminal.key(b"\x1b")
    terminal.wait_absent(network_choice)
    settle(terminal)


def run(binary, output):
    with tempfile.TemporaryDirectory(prefix="lazyclash-i18n-pty-") as data:
        home = Path(data) / "lazyclash"
        config = Path(data) / "config"
        settings = config / "lazyclash" / "settings.json"
        command = [str(binary)]
        env = ["/usr/bin/env", f"XDG_DATA_HOME={data}", f"XDG_CONFIG_HOME={config}"]
        terminal = Terminal([*env, "LC_ALL=C", *command])
        try:
            terminal.wait("Overview")
            cancel_initial_lookup(terminal, "Install Mihomo core", "GitHub acceleration")
            # Closing the modal resumes the lookup. Settings enables its download row when it finishes.
            terminal.wait_absent("Checking version…", timeout=40)
            terminal.key(b"7")
            terminal.wait("Language")
            click(terminal, "Resource Downloads")
            terminal.wait("GitHub acceleration")
            click(terminal, "Custom proxy")
            terminal.wait("Proxy server address")
            terminal.key(b"\t")
            proxy = "socks5://127.0.0.1:1088"
            terminal.key(proxy.encode())
            terminal.wait(proxy)
            click(terminal, "Save")
            terminal.wait_absent("Proxy server address")
            assert json.loads(settings.read_text())["Network"] == {"method": "proxy", "proxy_url": proxy}
            click(terminal, select_trigger(terminal, "Auto"))
            select_option(terminal, "Auto", checked=True)
            select_option(terminal, "English")
            click(terminal, select_option(terminal, "简体中文"))
            terminal.wait("常规")
            select_trigger(terminal, "简体中文")
            capture(terminal, output, "settings-zh-120x40")
            assert json.loads(settings.read_text())["Language"] == "zh-Hans"
            mark = len(terminal.text())
            terminal.resize(80, 24)
            terminal.wait("语言", after=mark)
            capture(terminal, output, "settings-zh-80x24")
            mark = len(terminal.text())
            terminal.resize(120, 40)
            terminal.wait("设置", after=mark)
            terminal.wait("q 退出")
            terminal.key(b"\x14")
            terminal.wait_absent("q 退出")
            terminal.wait("常规")
            capture(terminal, output, "settings-zh-hints-hidden")
            terminal.exit()
        finally:
            terminal.cleanup()

        # An ordinary new invocation must pick up both saved preferences.
        terminal = Terminal([*env, "LC_ALL=C", *command])
        try:
            terminal.wait("概览")
            cancel_initial_lookup(terminal, "安装 Mihomo 内核", "GitHub 加速")
            terminal.key(b"7")
            terminal.wait("语言")
            select_trigger(terminal, "简体中文")
            terminal.wait_absent("q 退出")
            terminal.key(b"\x1b[116;5u")
            terminal.wait("q 退出")
            terminal.wait("常规")
            capture(terminal, output, "settings-zh-hints-shown")
            terminal.key(b"1")
            terminal.wait("安装 Mihomo 内核")
            terminal.key(b"n")
            terminal.wait("代理服务器地址")
            terminal.wait(proxy)
            capture(terminal, output, "network-zh")
            click(terminal, "直连")
            click(terminal, "取消")
            terminal.wait_absent("GitHub 加速")
            assert json.loads(settings.read_text())["Network"] == {"method": "proxy", "proxy_url": proxy}
            terminal.key(b"7")
            terminal.wait("语言")
            click(terminal, select_trigger(terminal, "简体中文"))
            select_option(terminal, "简体中文", checked=True)
            click(terminal, select_option(terminal, "English"))
            terminal.wait("General")
            select_trigger(terminal, "English")
            capture(terminal, output, "settings-en")
            assert json.loads(settings.read_text())["Language"] == "en"
            click(terminal, select_trigger(terminal, "English"))
            click(terminal, select_option(terminal, "Auto"))
            select_trigger(terminal, "Auto")
            terminal.exit()
        finally:
            terminal.cleanup()
        assert json.loads(settings.read_text())["Language"] == "auto"
        # Reopen the same home in a Chinese locale after saving Auto in English.
        terminal = Terminal([*env, "LC_ALL=zh_CN.UTF-8", *command])
        try:
            terminal.wait("概览")
            cancel_initial_lookup(terminal, "安装 Mihomo 内核", "GitHub 加速")
            terminal.key(b"7")
            terminal.wait("语言")
            click(terminal, select_trigger(terminal, "自动"))
            select_option(terminal, "自动", checked=True)
            capture(terminal, output, "settings-zh-auto")
            terminal.key(b"\x1b")
            terminal.exit()
        finally:
            terminal.cleanup()
        assert not (Path(home) / "installation").exists(), "smoke test installed a core"
    print("PASS: language switching, CJK mouse targets, footer toggle and persistence, network form and resize")


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    test_artifacts.run_pty(parser, run_suite)


def run_suite(args, parser):
    run(args.binary.resolve(), args.output)


if __name__ == "__main__":
    main()
