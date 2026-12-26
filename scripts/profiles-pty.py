#!/usr/bin/env python3
"""Exercise Profiles in an isolated Linux instance with a stopped Mihomo core.

Uses a loopback subscription fixture and the existing stdlib terminal emulator.
"""
import argparse
from contextlib import ExitStack
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import threading
import time
import uuid

from e2e_instance import UserInstance


def wait_until(terminal, predicate, label, timeout=15):
    terminal.wait_until(predicate, label, timeout, interval=0.1, require_complete=False)


def paste(terminal, value):
    terminal.paste(value)


def mouse_text(terminal, label, button=0, first_row=0):
    terminal.wait(label)
    terminal.settle()
    point = terminal.screen.find_text(label, first_row=first_row)
    if point is None:
        raise AssertionError("missing mouse target: " + label)
    terminal.click(*point, button=button)


def menu_items(terminal):
    # Restrict labels to menu cells. Each action includes a one-glyph
    # prefix, sometimes with a Unicode text presentation selector.
    for y, cells in enumerate(terminal.screen.cells):
        match = re.search(r"│[ ›]+[^\w\s│]\ufe0e? +([^│]+?) *│", "".join(cells))
        if match:
            yield match[1], (terminal.screen.cell_offset(cells, match.start(1)), y)


def menu_item_position(terminal, label):
    return next((point for name, point in menu_items(terminal) if name == label), None)


def wait_profile_menu(terminal, visible=True):
    wait_until(terminal, lambda: (menu_item_position(terminal, "Settings") is not None) == visible,
               "profile menu did not " + ("open" if visible else "close"))


def click_profile_menu_settings(terminal):
    wait_profile_menu(terminal)
    terminal.click(*menu_item_position(terminal, "Settings"))


def dismiss_notifications(terminal):
    def notices_closed():
        close = terminal.screen.find_text("×")
        if close:
            terminal.click(*close)
        return close is None

    wait_until(terminal, notices_closed, "could not dismiss the completed subscription notifications")


def assert_saved_cards(terminal, count):
    terminal.settle()
    screen = terminal.screen.text()
    assert screen.count("⋯") == count, "unexpected number of profile cards\n" + screen
    for label in ("Built-in default configuration", "1 built-in", "Configurations ·"):
        assert label not in screen, "unexpected default card or summary\n" + screen


def profile_title_points(terminal, names):
    points = {}
    for y, row in enumerate(terminal.screen.cells):
        for x, cell in enumerate(row):
            if cell and cell != " ":
                suffix = "".join(row[x:])
                for name in names:
                    if suffix.startswith(name + "  "):
                        points[name] = (x, y)
    assert set(points) == set(names), "profile titles missing\n" + terminal.screen.text()
    return points


def profile_order(terminal, names):
    points = profile_title_points(terminal, names)
    return sorted(points, key=lambda name: points[name][::-1])


def mouse_event(terminal, button, point, final="M"):
    terminal.mouse_event(button, *point, final)


def drag_to(terminal, point, arrow):
    def arrow_count():
        return sum(row.count(arrow) for row in terminal.screen.cells[3:-1])

    before = arrow_count()
    mouse_event(terminal, 32, point)
    wait_until(terminal, lambda: arrow_count() > before, "drag arrow missing: " + arrow)


def exercise_profile_drag(terminal, names, capture):
    terminal.settle()
    order = profile_order(terminal, names)
    points = profile_title_points(terminal, names)
    left, right, next_row = (points[name] for name in order[:3])
    assert left[0] < right[0] and left[1] == right[1] < next_row[1], points
    # A click keeps the applied stripe without the keyboard marker.
    home_x, home_y = points["Home"]
    terminal.click(home_x, home_y)
    terminal.hover(0, 0)
    terminal.settle()
    assert terminal.screen.cells[home_y][home_x - 1] == " ", "mouse click left a keyboard marker"
    terminal.wait_absent("⠿")
    rail = home_x - 3
    # The selected stripe follows both half-cell edges in a tall terminal.
    for row, stripe, fill in ((home_y - 1, "▖", "▄"), (home_y + 4, "▘", "▀")):
        edge = "".join(terminal.screen.cells[row][rail:home_x + len("Home")])
        assert edge == stripe + fill * (len(edge) - 1), repr(edge)
    assert all(terminal.screen.cells[row][rail] == "▌" for row in range(home_y, home_y + 4))
    terminal.hover(home_x, home_y + 1)
    terminal.wait("▌⠿ Home")
    x, y = right
    mouse_event(terminal, 35, (x, y + 1))
    handle = "⠿"
    wait_until(terminal, lambda: terminal.screen.cells[y][x - 2] == handle, "grip did not follow the hovered card")
    grip = (x-2, y)
    capture("profiles-drag-hover-160x40")
    for icon in ("↻", "⋯"):
        mouse_event(terminal, 35, (terminal.screen.cells[y].index(icon, x), y))
        terminal.wait_absent(handle)
        mouse_event(terminal, 35, (x, y + 1))
        terminal.wait(handle)

    mouse_event(terminal, 35, right)
    terminal.wait(handle)
    mouse_event(terminal, 35, grip)
    mouse_event(terminal, 0, grip)
    drag_to(terminal, next_row, "↙")
    assert profile_order(terminal, names) == order, "order changed before release"
    capture("profiles-drag-diagonal-160x40")
    terminal.key(b"\x1b")
    terminal.wait_absent("↙")
    mouse_event(terminal, 0, next_row, "m")
    terminal.settle()
    assert profile_order(terminal, names) == order, "Escape saved a pending reorder"

    # Release over the right card's refresh control to check that drop owns it.
    mouse_event(terminal, 0, left)
    refresh = (terminal.screen.cells[y].index("↻", x), y)
    drag_to(terminal, refresh, "→")
    assert "→" in terminal.screen.cells[y], "horizontal drop arrow missed the title row"
    capture("profiles-drag-horizontal-160x40")
    mouse_event(terminal, 0, refresh, "m")
    order.insert(1, order.pop(0))
    wait_until(terminal, lambda: profile_order(terminal, names) == order, "horizontal order did not update")

    terminal.resize(80, 24)
    terminal.settle()
    points = profile_title_points(terminal, names)
    home_x, home_y = points["Home"]
    rail = home_x - 3
    assert terminal.screen.cells[home_y - 1][rail] not in ("▌", "▖")
    # Saved order depends on the generated IDs. The last card can have only
    # its title visible above the fixed footer after switching to one column.
    footer = terminal.screen.rows - 1
    assert home_y < footer and "Selected" not in "".join(terminal.screen.cells[home_y])
    assert all(terminal.screen.cells[row][rail] == "▌" for row in range(home_y, min(footer, home_y + 4)))
    start, end = (points[order[i]] for i in (0, 2))
    assert start[0] == end[0] and start[1] < end[1], points
    mouse_event(terminal, 0, start)
    drag_to(terminal, end, "↓")
    capture("profiles-drag-vertical-80x24")
    mouse_event(terminal, 0, end, "m")
    order.insert(2, order.pop(0))
    wait_until(terminal, lambda: profile_order(terminal, names) == order, "single column order did not update")
    return order


def assert_settings_usage(terminal, quota, expiry):
    terminal.wait("Used / total")
    terminal.wait("Expiry date")
    rows = terminal.screen.text().splitlines()
    for label, value in [("Used / total", quota), ("Expiry date", expiry)]:
        assert any(label + " " + value in row for row in rows), f"missing compact settings metadata: {label}"
    footer = next(row for row in rows if "Last updated · " in row)
    assert "Save" in footer and "Cancel" in footer and "Deactivate" not in footer, "unexpected settings footer"


def assert_stacked_profile_fields(terminal):
    terminal.wait("Description")
    rows = terminal.screen.text().splitlines()
    first_frame = None
    previous = -1
    labels = ("Name", "Description", "Subscription URL", "User-Agent")
    for label in labels:
        pattern = re.compile(r"(?<!\S)" + re.escape(label) + r"(?: ⓘ)?(?=\s{2,}|$)")
        y, match = next((i, match) for i, row in enumerate(rows) if (match := pattern.search(row)))
        x = match.start()
        frame = (x, rows[y + 1].index("╮", x))
        assert y > previous and rows[y + 1][x] == "╭", f"field did not stack below its label: {label}"
        if first_frame is None:
            first_frame = frame
        assert frame == first_frame, f"field edges differ from the source field: {label}"
        previous = y


def header_row(terminal, label, *, enabled=True):
    needle = f"[{label}]" if enabled else label

    def header_visible():
        header = "\n".join(terminal.screen.text().splitlines()[:3])
        if needle in header:
            return True
        # The newest notification covers the page action. Another may replace it.
        if "×" in header:
            terminal.click_text("×")
        return False

    wait_until(terminal, header_visible, "page header not visible: " + label)
    rows = [i for i, line in enumerate(terminal.screen.text().splitlines()) if needle in line]
    assert len(rows) == 1 and rows[0] < 3, "page action was duplicated or left in the scrolling body: " + label + "\n" + terminal.screen.text()
    if not enabled:
        assert f"[{label}]" not in terminal.screen.text().splitlines()[rows[0]], "stopped core action appears enabled"
    assert "Mihomo ·" not in "\n".join(terminal.screen.text().splitlines()[:3]), "page retained the generic core status"
    return rows[0]


def assert_still_stopped(instance, profile_id):
    current = json.loads(subprocess.check_output(instance.product("status", "--json")))
    assert current["Installed"] and not current["Service"]["Active"], "subscription operation changed service state"
    assert current["Applied"] == profile_id and not current["ProfilePending"], "unexpected prepared subscription"
    manifest = json.loads((instance.home / "installation/current/manifest.json").read_text())
    saved = json.loads((instance.home / "profiles.json").read_text())["profiles"][profile_id]
    assert manifest["build"]["recipe"]["revision"] == saved["spec"]["revision"], "next startup would load a stale revision"
    assert (instance.home / "profiles" / profile_id / "source.yaml").read_bytes() == (instance.home / "installation/current/recipe-source.yaml").read_bytes(), "stopped generation did not pin the accepted source"


def exercise_override_editor(terminal, instance, profile_id, capture):
    home = instance.home
    override = home / "profiles" / profile_id / "overrides" / "default.yaml"
    title = "Subscription YAML override · pty-airport"
    installation = home / "installation"
    current = installation / "current"

    def generations():
        return set((installation / "generations").glob("g-*"))

    def wait_override(status):
        terminal.wait("This subscription")
        terminal.wait("Edit")
        terminal.wait_until(lambda: any("YAML override" in row and status in row
                                        for row in terminal.screen.text().splitlines()),
                            "wrong subscription override status")

    def edit():
        mouse_text(terminal, "Edit")
        terminal.wait(title)
        terminal.wait("Ctrl+G")

    def save(value):
        before = generations()
        terminal.key(b"\x13")
        terminal.wait_absent(title)
        wait_override("Configured" if value else "Unset")
        assert generations() - before == {current.resolve()}, "expected one new generation"
        config = (current / "config.yaml").read_text()
        if value:
            assert override.read_text().strip() == value and value in config
        else:
            assert not override.exists() and "global-ua: example-" not in config

    def clear(value):
        edit()
        terminal.wait(value)
        terminal.key(b"\x07")  # Ctrl+G selects the whole document.
        terminal.key(b"\x7f")
        terminal.wait("Saving will remove this override")
        assert override.read_text().strip() == value
        save(None)

    mouse_text(terminal, "⋯")
    wait_profile_menu(terminal)
    terminal.click(*menu_item_position(terminal, "Override"))
    terminal.wait("This subscription")
    mouse_text(terminal, "YAML override")
    wait_override("Unset")
    assert not override.exists()
    edit()
    first = "global-ua: example-alpha"
    terminal.paste(first)
    terminal.wait("Unsaved changes")
    save(first)
    clear(first)
    capture("profiles-override-cleared-160x40")

    edit()
    before, selected = generations(), current.resolve()
    terminal.paste("bad: [")
    terminal.wait("Unsaved changes")
    terminal.key(b"\x13")
    error = "override must be one YAML mapping with unique keys"
    terminal.wait(error)
    assert title in terminal.screen.text() and "bad: [" in terminal.screen.text()
    assert generations() == before and current.resolve() == selected and not override.exists()
    capture("profiles-override-rejected-160x40")
    corrected = "global-ua: example-beta"
    terminal.key(b"\x07")
    terminal.paste(corrected)
    terminal.wait(corrected)
    terminal.wait_absent(error)
    save(corrected)
    capture("profiles-override-corrected-160x40")
    clear(corrected)
    terminal.key(b"\x1b")
    terminal.wait_absent("Edit")
    terminal.settle()
    terminal.key(b"\x1b")
    terminal.wait("⋯")
    assert_saved_cards(terminal, 1)
    assert not (home / "profiles" / "global" / "overrides" / "default.yaml").exists()
    assert_still_stopped(instance, profile_id)


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--mihomo-bin", required=True, type=Path, help="Local Mihomo executable for the dedicated Linux instance")
    parser.add_argument("--drag-only", action="store_true", help="Verify drag sorting with saved local subscriptions")
    parser.add_argument("--activation-only", action="store_true", help="Verify saving and activating subscriptions with real GeoSite validation")
    sys.dont_write_bytecode = True
    import pty_driver as preview
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    preview.configure_fonts(parser, args)
    binary, output = args.binary.resolve(), args.output.resolve()
    output.mkdir(parents=True, exist_ok=True)
    smoke = preview
    if args.drag_only:
        run_drag_suite(binary, output, preview, args)
        return
    run_activation_suite(binary, output, preview, args)
    if args.activation_only:
        return
    payload = [b"rules: ['MATCH,DIRECT']\n"]
    provider_name = ["pty-airport"]
    gib = 1024**3
    year = time.localtime().tm_year
    expires = int(time.mktime((year + 1, 6, 15, 12, 0, 0, 0, 0, -1)))
    future_date = time.strftime("%Y-%m-%d", time.localtime(expires))
    quota = [f"upload={gib}; download={2*gib}; total={10*gib}; expire={expires}"]
    requests = []
    remote_agents = []
    remote_started = threading.Event()
    remote_release = threading.Event()

    class Fixture(BaseHTTPRequestHandler):
        def do_GET(self):
            requests.append(self.path)
            if self.path == "/new-profile":
                remote_agents.append(self.headers.get("User-Agent"))
                remote_started.set()
                remote_release.wait(timeout=10)
            if self.path == "/invalid-configuration":
                self.send_response(200)
                self.end_headers()
                self.wfile.write(b"rules: [invalid\n")
                return
            self.send_response(200)
            self.send_header("Content-Type", "text/yaml")
            self.send_header("profile-title", provider_name[0])
            if quota[0] is not None:
                self.send_header("Subscription-Userinfo", quota[0])
            self.end_headers()
            self.wfile.write(payload[0])

        def log_message(self, *_):
            pass

    server = ThreadingHTTPServer(("127.0.0.1", 0), Fixture)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    terminals = []
    try:
        with tempfile.TemporaryDirectory(prefix="lazyclash-profiles-pty-") as workspace, ExitStack() as services:
            base = Path(workspace)
            home = base / "home"
            home.mkdir(mode=0o700)
            (home / "settings.json").write_text(json.dumps({
                "HasRun": True, "GuideDismissed": True, "StartPage": "profiles",
            }))
            instance = UserInstance(binary, home, "lazyclash-profiles-pty-" + uuid.uuid4().hex[:12])
            command = instance.product("--lang", "en")
            library_path = home / "profiles.json"

            def library():
                return json.loads(library_path.read_text()) if library_path.exists() else {}

            def profile_id(label):
                return next((profile_id for profile_id, record in library().get("profiles", {}).items() if record.get("name") == label), None)

            primary_id = [None]

            def primary_profile():
                saved = primary_id[0] or profile_id("pty-airport")
                return library().get("profiles", {}).get(saved, {})

            def revision():
                return primary_profile().get("spec", {}).get("revision")

            uninstalled = smoke.Terminal(command)
            terminals.append(uninstalled)
            uninstalled.wait("No saved profiles")
            uninstalled.wait("Go to installation")
            uninstalled.wait("Global override")
            assert all(smoke.PROFILE_UPDATE_ICON not in "".join(row) for row in uninstalled.screen.cells[:3])
            (output / "profiles-before-install.txt").write_text(uninstalled.screen.text())
            uninstalled.exit()
            services.enter_context(instance.stopped_core(args.mihomo_bin))

            terminal = smoke.Terminal(command)
            terminal.screen = preview.StyledScreen(120, 40)
            terminals.append(terminal)
            terminal.wait("No saved profiles")
            terminal.resize(160, 40)
            assert_saved_cards(terminal, 0)
            terminal.wait("Global override")
            assert all(smoke.PROFILE_UPDATE_ICON not in "".join(row) for row in terminal.screen.cells[:3])
            (output / "profiles-empty.txt").write_text(terminal.screen.text())
            assert "Sources (" not in terminal.screen.text(), "source management remained in the Profiles header"
            terminal.click_text("Subscription URL or config path")
            terminal.key(b"\r")
            assert not library().get("profiles"), "empty import created a profile"
            secret = "pty-private-token-q1234567"
            address = "http://127.0.0.1:%d/%s?token=%s" % (server.server_port, secret, secret)
            paste(terminal, address)
            terminal.wait(secret)
            terminal.wait("Enter Import")
            assert not library().get("profiles"), "editing a URL unexpectedly saved a profile"
            terminal.key(b"\r")
            wait_until(terminal, lambda: revision() == hashlib.sha256(payload[0]).hexdigest(), "automatic subscription was not persisted")
            terminal.wait("Takes effect")
            screen = terminal.screen.text()
            x, y = terminal.screen.require_text("Takes effect")
            detail = " ".join("".join(row[x:]).strip() for row in terminal.screen.cells[y:y + 2])
            assert "Takes effect at the next core start" in detail, screen
            assert "Imported and selected" in screen and screen.count("×") == 1, screen
            preview.capture(terminal, output, "profiles-first-import-result", args)
            dismiss_notifications(terminal)
            primary_id[0] = profile_id("pty-airport")
            assert primary_id[0] and library()["profiles"][primary_id[0]]["name_source"] == "provider"
            terminal.wait_absent(secret)
            update_row = terminal.header_icon(smoke.PROFILE_UPDATE_ICON)
            assert_saved_cards(terminal, 1)
            assert primary_profile()["address"] == address
            assert_still_stopped(instance, primary_id[0])
            for columns, rows in [(40, 16), (60, 20), (160, 40)]:
                terminal.resize(columns, rows)
                terminal.wait("3.0 GiB / 10.0 GiB")
                terminal.wait("━")
                terminal.settle()
                screen = terminal.screen.text()
                origin_row = next(line for line in screen.splitlines() if "127.0.0.1" in line)
                assert origin_row.rstrip().endswith("just now"), "missing source fallback or misplaced fetch age"
                usage = next(line for line in screen.splitlines() if "3.0 GiB / 10.0 GiB" in line)
                assert "Used " not in usage and "30%" not in screen, "redundant quota label or percentage"
                assert usage.rstrip().endswith(future_date) and "Expires" not in usage, "incorrect card expiry: " + usage
                (output / f"profiles-quota-{columns}x{rows}.txt").write_text(screen)
            preview.capture(terminal, output, "profiles-added", args)

            saved_revision = revision()
            exercise_override_editor(terminal, instance, primary_id[0],
                                     lambda name: preview.capture(terminal, output, name, args))
            assert revision() == saved_revision, "editing an override changed the original subscription"

            # Menu entrypoints use the same private Profile without applying it.
            before = len(requests)
            mouse_text(terminal, "pty-airport", button=2)
            wait_profile_menu(terminal)
            menu_rows = [name for name, _ in menu_items(terminal)]
            assert "Use" not in menu_rows, "current profile was offered for selection again"
            first = menu_rows.index("Edit")
            assert menu_rows[first:] == [
                "Edit", "Edit externally", "Override", "Update", "Settings", "Delete…",
            ], "remote profile actions were missing, separated, or out of order"
            (output / "profiles-menu-160x40.txt").write_text(terminal.screen.text())
            terminal.key(b"\x1b")
            wait_profile_menu(terminal, visible=False)
            mouse_text(terminal, "↻", button=2, first_row=3)
            wait_profile_menu(terminal)
            terminal.key(b"\x1b")
            wait_profile_menu(terminal, visible=False)
            mouse_text(terminal, "⋯")
            wait_profile_menu(terminal)
            terminal.key(b"q")
            terminal.key(b"2")
            paste(terminal, "menu-owned-paste")
            wait_profile_menu(terminal)
            assert "menu-owned-paste" not in terminal.screen.text(), "menu paste escaped to a page input"
            # Clicking outside dismisses the menu without opening the creation form.
            mouse_text(terminal, "[New]")
            wait_profile_menu(terminal, visible=False)
            assert "New profile" not in terminal.screen.text(), "outside menu click reached its underlying control"
            terminal.key(b"m")
            wait_profile_menu(terminal)
            terminal.key(b"\x1b")
            wait_profile_menu(terminal, visible=False)
            assert len(requests) == before, "opening or dismissing a menu downloaded a subscription"
            assert_still_stopped(instance, primary_id[0])
            terminal.key(b"a")
            terminal.key(b"\x1b")

            # Enter on the card opens the same Settings panel as its menu.
            terminal.key(b"\x1b[B")
            terminal.key(b"\r")
            terminal.wait("Profile settings")
            assert_settings_usage(terminal, "3.0 GiB / 10.0 GiB", future_date)
            terminal.wait("Hidden")
            assert secret not in terminal.screen.text(), "settings revealed the saved URL"
            assert_stacked_profile_fields(terminal)
            preview.capture(terminal, output, "profiles-settings-private-160x40", args)
            assert_still_stopped(instance, primary_id[0])
            memo = "Description only"
            terminal.key(b"\t")  # display name -> description
            paste(terminal, memo)
            terminal.key(b"\t")
            terminal.wait("Hidden · Enter to edit")
            assert secret not in terminal.screen.text(), "Tab revealed the saved URL"
            terminal.key(b"\r")
            terminal.wait(secret)
            terminal.key(b"\t")  # address → UA
            terminal.wait("Hidden")
            assert secret not in terminal.screen.text(), "leaving the address kept it visible"
            terminal.key(b"\t\t")  # proxy update → Cancel
            terminal.wait("›[Cancel]")
            terminal.key(b"\t")
            terminal.wait("›[Save]")
            terminal.click_text("[Save]")
            wait_until(terminal, lambda: primary_profile().get("description") == memo, "settings did not save description")
            terminal.wait_absent("Profile settings")
            assert primary_profile()["name_source"] == "provider" and len(requests) == before
            terminal.wait(memo)
            memo_row = next(line for line in terminal.screen.text().splitlines() if memo in line)
            assert memo_row.rstrip().endswith("just now") and "127.0.0.1" not in memo_row, "description did not replace source, or age moved"

            payload[0] = b"rules: ['MATCH,REJECT']\n"
            provider_name[0] = "pty-updated"
            cutoff = int(time.time()) + 10
            cutoff_date = time.strftime("%Y-%m-%d", time.localtime(cutoff))
            quota[0] = f"upload={gib}; download={5*gib}; total={10*gib}; expire={cutoff}"
            mouse_text(terminal, "pty-airport", button=2)
            mouse_text(terminal, "Update")
            wait_until(terminal, lambda: revision() == hashlib.sha256(payload[0]).hexdigest(), "menu Update did not persist a profile revision")
            terminal.wait_absent("Updating profile")
            assert_still_stopped(instance, primary_id[0])
            terminal.wait("pty-updated")
            terminal.wait("6.0 GiB / 10.0 GiB")
            terminal.wait_absent("3.0 GiB / 10.0 GiB")
            terminal.wait(cutoff_date)
            terminal.wait("Expired")  # no input or refresh across the provider's cutoff
            assert time.time() >= cutoff
            card = terminal.screen.text()
            usage = next(line for line in card.splitlines() if "6.0 GiB / 10.0 GiB" in line)
            assert "Used " not in usage and "60%" not in card, "refresh restored a redundant quota label or percentage"
            assert usage.split("6.0 GiB / 10.0 GiB", 1)[1].strip() == "Expired" and cutoff_date not in card
            assert profile_id("pty-updated") == primary_id[0], "provider rename changed its stable ID"
            assert primary_profile()["description"] == memo

            mouse_text(terminal, "pty-updated", button=2)
            click_profile_menu_settings(terminal)
            terminal.wait("Profile settings")
            assert_settings_usage(terminal, "6.0 GiB / 10.0 GiB", cutoff_date)
            terminal.wait("│ " + memo)
            # A malformed replacement must preserve both the record and the draft.
            prior = primary_profile()
            new_memo = "Changed together"
            invalid_address = f"http://127.0.0.1:{server.server_port}/invalid-configuration"
            terminal.key(b"\x15")
            paste(terminal, "My Airport")
            terminal.key(b"\t\x15")
            paste(terminal, new_memo)
            terminal.key(b"\t")  # description → subscription address
            terminal.wait("Hidden · Enter to edit")
            terminal.key(b"\r")
            terminal.wait(secret)
            terminal.key(b"\x15")
            paste(terminal, invalid_address)
            terminal.key(b"\r")
            wait_until(terminal, lambda: "/invalid-configuration" in requests, "invalid source was not checked")
            terminal.wait("invalid Mihomo YAML")
            terminal.wait("Profile settings")
            terminal.wait(new_memo)
            terminal.wait("My Airport")
            terminal.wait("/invalid-configuration")
            assert primary_profile() == prior, "failed validation changed existing profile metadata"
            replacement_address = f"http://127.0.0.1:{server.server_port}/replacement"
            provider_name[0] = "provider-renamed-again"
            terminal.key(b"\x15")
            paste(terminal, replacement_address)
            terminal.key(b"\r")
            wait_until(terminal, lambda: primary_profile()["address"] == replacement_address, "fixed source was not committed")
            terminal.wait_absent("Profile settings")
            assert profile_id("My Airport") == primary_id[0] and primary_profile()["name_source"] == "custom"
            assert primary_profile()["description"] == new_memo
            terminal.wait_absent(secret)

            terminal.resize(60, 20)
            mouse_text(terminal, "My Airport", button=2)
            click_profile_menu_settings(terminal)
            terminal.wait("Profile settings")
            terminal.wait("│ My Airport")
            (output / "profiles-settings-60x20.txt").write_text(terminal.screen.text())
            terminal.key(b"\x1b")
            terminal.wait_absent("Profile settings")
            terminal.key(b"m")
            wait_profile_menu(terminal)
            for columns, rows in [(60, 20), (40, 16), (20, 12)]:
                terminal.resize(columns, rows)
                wait_profile_menu(terminal)
                assert_still_stopped(instance, primary_id[0])
                (output / ("profiles-menu-%dx%d.txt" % (columns, rows))).write_text(terminal.screen.text())
            terminal.key(b"\x1b")
            wait_profile_menu(terminal, visible=False)
            terminal.resize(160, 40)
            terminal.key(b"a")
            terminal.key(b"\x1b")
            terminal.header_icon(smoke.PROFILE_UPDATE_ICON)
            payload[0] = b"rules: ['DOMAIN,example.invalid,REJECT', 'MATCH,DIRECT']\n"
            quota[0] = None
            terminal.header_icon(smoke.PROFILE_UPDATE_ICON, click=True)
            wait_until(terminal, lambda: revision() == hashlib.sha256(payload[0]).hexdigest(), "Update all did not persist a profile revision")
            terminal.wait_absent("Updating profiles")
            terminal.wait_absent("6.0 GiB / 10.0 GiB")
            for columns, rows in [(60, 20), (160, 40)]:
                terminal.resize(columns, rows)
                terminal.wait("My Airport")
                terminal.settle()
                screen = terminal.screen.text()
                assert not any(item in screen for item in (future_date, cutoff_date, "Expired", "━")), "stale expiry or quota after the provider omitted its header"
                (output / f"profiles-no-quota-{columns}x{rows}.txt").write_text(screen)

            local_dir = base / "配置 files" / "nested folder"
            local_dir.mkdir(parents=True)
            (base / "配置 other").mkdir()
            local = local_dir / "pty-local"
            local.write_text("rules: ['MATCH,DIRECT']\n")
            (local_dir / "pty-other.yaml").write_text("rules: ['MATCH,DIRECT']\n")
            terminal.click_text("[New]")
            terminal.wait("New profile")
            paste(terminal, str(base) + "/配")
            terminal.wait_absent("User-Agent")
            terminal.wait("› 配置 files/")
            terminal.wait("配置 other/")
            terminal.key(b"\x1b[B")
            terminal.wait("› 配置 other/")
            terminal.key(b"\x1b[A")
            terminal.wait("› 配置 files/")
            terminal.key(b"\t")
            terminal.wait("› nested folder/")
            assert len(library()["profiles"]) == 1, "directory completion created a profile"
            terminal.key(b"\t")
            terminal.wait("› pty-local")
            terminal.wait("pty-other.yaml")
            terminal.key(b"\x1b[B")
            terminal.wait("› pty-other.yaml")
            terminal.key(b"\x1b[A")
            terminal.wait("› pty-local")
            terminal.key(b"\t")
            assert len(library()["profiles"]) == 1, "file completion created a profile"
            assert profile_id("pty-local") is None, "Tab created the selected file profile before Enter"
            terminal.wait("› pty-local")
            terminal.key(b"\r")
            wait_until(terminal, lambda: profile_id("pty-local") is not None, "new local profile was not persisted")
            terminal.wait_absent("Importing")
            terminal.wait_absent("nested folder")
            terminal.header_icon(smoke.PROFILE_UPDATE_ICON)
            local_id = profile_id("pty-local")
            local_record = library()["profiles"][local_id]
            local_source = home / "profiles" / local_id / "source.yaml"
            assert local_source.read_bytes() == local.read_bytes(), "managed source does not match the accepted local configuration"
            assert local_record["address"] == str(local), "new local profile did not retain its source for updates"
            assert local_record["name_source"] == "url", "empty optional name was treated as a custom name"
            assert not local_record.get("description"), "empty optional description was not left empty"
            assert_still_stopped(instance, primary_id[0])

            # Use the two saved cards to check horizontal navigation. Their
            # order comes from the rendered grid, independent of generated IDs.
            terminal.wait("pty-local")
            card_row = next(line for line in terminal.screen.text().splitlines() if "pty-local" in line and "My Airport" in line)
            right_name = max(("My Airport", "pty-local"), key=card_row.index)
            terminal.key(b"a")
            terminal.key(b"\x1b")
            terminal.key(b"\x1b[B")
            terminal.key(b"\x1b[C")
            terminal.key(b"\r")
            terminal.wait("Profile settings")
            wait_until(terminal, lambda: any("│ " + right_name in line for line in terminal.screen.text().splitlines()),
                       "settings opened for a different card")
            terminal.key(b"\x1b")
            terminal.wait_absent("Profile settings")

            before = len(requests)
            local.write_text("rules: ['DOMAIN,local.invalid,REJECT', 'MATCH,DIRECT']\n")
            mouse_text(terminal, "pty-local", button=2)
            wait_profile_menu(terminal)
            mouse_text(terminal, "Update")
            wait_until(terminal, lambda: library()["profiles"][local_id]["spec"]["revision"] == hashlib.sha256(local.read_bytes()).hexdigest(), "local menu Update did not reread the retained path")
            terminal.wait_absent("Updating profile")
            wait_profile_menu(terminal, visible=False)
            assert len(requests) == before, "local Update sent an HTTP request"
            assert profile_id("pty-local") == local_id, "local refresh changed its stable profile ID"
            assert local_source.read_bytes() == local.read_bytes(), "local refresh did not publish exact source bytes"
            assert_still_stopped(instance, primary_id[0])

            # The second toolbar action also creates a named remote profile.
            # Hold its response to exercise the busy form without racing the
            # immediate loopback fixture; input must not submit it twice.
            remote_name = "PTY named remote"
            remote_description = "Remote metadata from New profile"
            remote_agent = "PTY-Subscription/1.0"
            remote_address = "http://127.0.0.1:%d/new-profile" % server.server_port
            terminal.click_text("[New]")
            terminal.wait("New profile")
            paste(terminal, remote_address)
            terminal.wait("User-Agent")
            assert_stacked_profile_fields(terminal)
            terminal.key(b"\t")
            paste(terminal, remote_agent)
            terminal.key(b"\x1b[Z" * 3)  # UA → address → description → name
            paste(terminal, remote_name)
            terminal.key(b"\t")
            paste(terminal, remote_description)
            terminal.key(b"\r")  # description -> primary action without submitting
            terminal.wait("›[Create]")
            terminal.key(b"\x1b[Z")
            terminal.wait("›[Cancel]")
            terminal.key(b"\t")
            terminal.wait("›[Create]")
            before = len(requests)
            terminal.key(b"\r")
            wait_until(terminal, remote_started.is_set, "New profile did not start its remote download")
            terminal.wait("Importing")
            terminal.key(b"\r\t\r")
            paste(terminal, "busy-input-must-not-edit")
            assert len(library()["profiles"]) == 2, "busy creation published a partial profile"
            remote_release.set()
            wait_until(terminal, lambda: profile_id(remote_name) is not None, "named remote profile was not created")
            terminal.wait_absent("Importing")
            terminal.wait_absent("User-Agent")
            remote_id = profile_id(remote_name)
            remote_record = library()["profiles"][remote_id]
            assert len(requests) == before + 1, "New profile downloaded the remote source more than once"
            assert remote_agents == [remote_agent], "new remote profile used the wrong User-Agent"
            assert remote_record["name_source"] == "custom" and remote_record["name_base"] == remote_name
            assert remote_record["description"] == remote_description, "New profile lost the description"
            assert remote_record["address"] == remote_address, "New profile lost its remote refresh source"
            assert remote_record["spec"]["revision"] == hashlib.sha256(payload[0]).hexdigest()
            assert "busy-input-must-not-edit" not in terminal.screen.text(), "busy form input leaked into the page"
            assert_still_stopped(instance, primary_id[0])
            preview.capture(terminal, output, "profiles-created", args)

            terminal.key(b"a")
            terminal.key(b"\x1b")
            # A short viewport scrolls the cards; Update all stays fixed above
            # it and mouse updates still commit drafts without Apply.
            terminal.resize(40, 16)
            update_row = terminal.header_icon(smoke.PROFILE_UPDATE_ICON)
            terminal.key(b"\x1b[F")
            assert terminal.header_icon(smoke.PROFILE_UPDATE_ICON) == update_row
            payload[0] = b"rules: ['DOMAIN,header.invalid,DIRECT', 'MATCH,REJECT']\n"
            terminal.header_icon(smoke.PROFILE_UPDATE_ICON, click=True)
            wait_until(terminal, lambda: revision() == hashlib.sha256(payload[0]).hexdigest(), "fixed header Update all did not refresh while scrolled")
            terminal.wait_absent("Updating profiles")
            assert_still_stopped(instance, primary_id[0])
            assert terminal.header_icon(smoke.PROFILE_UPDATE_ICON) == update_row
            terminal.resize(20, 12)
            terminal.header_icon(smoke.PROFILE_UPDATE_ICON)
            terminal.resize(160, 40)
            terminal.wait(remote_name)
            assert_saved_cards(terminal, 3)
            (output / "profiles-header.txt").write_text(terminal.screen.text())

            terminal.key(b"2")
            terminal.wait("Proxy groups appear after the core starts")
            terminal.settle()
            proxy_header = "\n".join(terminal.screen.text().splitlines()[:3])
            assert "Proxies" in proxy_header, "proxy header lost its page title"
            assert "Refresh" not in proxy_header and "↻" not in proxy_header, "proxy header retained a refresh action"
            for key, action in [(b"4", "Pause"), (b"5", "Rule providers"), (b"6", "Clear")]:
                terminal.key(key)
                header_row(terminal, action, enabled=False)
            terminal.key(b"7")
            terminal.wait("Resource Downloads")
            terminal.key(b"3")
            terminal.click_text("Subscription URL or config path")
            terminal.wait("Esc Leave input")
            provider_name[0] = "My Airport"
            before = len(requests)
            paste(terminal, replacement_address)
            terminal.wait(replacement_address)
            terminal.wait("Enter Import")
            terminal.key(b"\r")
            wait_until(terminal, lambda: profile_id("My Airport (1)") is not None, "duplicate automatic name was not disambiguated")
            duplicate_id = profile_id("My Airport (1)")
            assert duplicate_id != primary_id[0], "duplicate import reused the existing profile ID"
            assert requests[before:] == ["/replacement"], "duplicate import did not fetch its intended source once"
            # The card appears while validation still owns the header controls.
            terminal.wait("Imported “My Airport (1)”")
            dismiss_notifications(terminal)
            for _ in range(2):
                before = len(requests)
                before_remote = len(remote_agents)
                previous = {pid: record["updated_at"] for pid, record in library()["profiles"].items()}
                terminal.header_icon(smoke.PROFILE_UPDATE_ICON)
                terminal.header_icon(smoke.PROFILE_UPDATE_ICON, click=True)
                wait_until(terminal, lambda: len(requests) >= before + 3, "Update all did not refresh all three remote profiles")
                wait_until(terminal, lambda: all(record["updated_at"] != previous[pid] for pid, record in library()["profiles"].items()), "Update all did not save every refreshed profile")
                terminal.wait("Enter Update all")
                assert profile_id("My Airport (1)") == duplicate_id, "repeated updates accumulated a duplicate suffix or changed the ID"
                assert profile_id("My Airport") == primary_id[0], "duplicate refresh changed the custom profile name"
                assert profile_id(remote_name) == remote_id, "provider refresh changed the New profile custom name or ID"
                assert library()["profiles"][remote_id]["description"] == remote_description, "provider refresh discarded the description"
                assert remote_agents[before_remote:] == [remote_agent], "refresh did not reuse the saved User-Agent"
            terminal.exit()

            # Use a separate local profile to exercise menu actions after reopening.
            subprocess.run(instance.fixture("profile", "add", str(local), "--name", "pty-delete"), check=True, capture_output=True, timeout=15)
            delete_id = profile_id("pty-delete")
            assert delete_id and library()["profiles"][delete_id]["address"] == str(local), "local profile lost its source"

            terminal = smoke.Terminal(command)
            terminals.append(terminal)
            terminal.wait("pty-delete")
            terminal.resize(160, 40)
            terminal.wait("My Airport")
            terminal.wait("My Airport (1)")
            terminal.wait("pty-local")
            terminal.wait(remote_name)
            assert_saved_cards(terminal, 5)
            assert profile_id(remote_name) == remote_id and profile_id("pty-local") == local_id
            reopened_remote = library()["profiles"][remote_id]
            assert reopened_remote["name_source"] == "custom" and reopened_remote["name_base"] == remote_name
            assert reopened_remote["description"] == remote_description and reopened_remote["address"] == remote_address
            assert library()["profiles"][local_id]["address"] == str(local)
            assert secret not in terminal.text()
            assert_still_stopped(instance, primary_id[0])
            (output / "profiles-reopened.txt").write_text(terminal.screen.text())
            before = len(requests)
            mouse_text(terminal, "pty-delete", button=2)
            wait_profile_menu(terminal)
            assert "Update" in terminal.screen.text(), "local profile omitted its update action"
            assert len(requests) == before, "opening the local profile menu sent a download request"
            assert_still_stopped(instance, primary_id[0])
            terminal.key(b"\x1b")
            wait_profile_menu(terminal, visible=False)
            mouse_text(terminal, "pty-delete", button=2)
            mouse_text(terminal, "Delete…")
            terminal.wait("Delete profile")
            terminal.wait("›[Cancel]")
            terminal.key(b"\r")
            terminal.wait_absent("Delete profile")
            assert profile_id("pty-delete") == delete_id, "default Enter deleted a profile instead of canceling"

            mouse_text(terminal, "pty-delete", button=2)
            mouse_text(terminal, "Delete…")
            terminal.wait("›[Cancel]")
            # A confirmation has no name field. Typed or pasted text must not
            # activate deletion or leak into an invisible input.
            terminal.key(b"q3")
            paste(terminal, "ignored-name")
            assert profile_id("pty-delete") == delete_id, "typing activated deletion"
            terminal.wait_absent("ignored-name")
            for columns, rows in [(120, 32), (60, 20), (40, 16), (24, 7)]:
                terminal.resize(columns, rows)
                terminal.wait("[Confirm delete]")
                wait_until(terminal, lambda: re.search(r"›\[ *Cancel *\]", terminal.screen.text()),
                           "Cancel did not retain keyboard focus after resizing")
                (output / ("profiles-delete-%dx%d.txt" % (columns, rows))).write_text(terminal.screen.text())
            terminal.resize(120, 32)
            terminal.wait("[Confirm delete]")
            terminal.key(b"\t")
            terminal.wait("›[Confirm delete]")
            terminal.click_text("[Confirm delete]")
            wait_until(terminal, lambda: profile_id("pty-delete") is None, "confirmed deletion did not remove the selected profile")
            terminal.wait_absent("Deleting profile")
            assert not (home / "profiles" / delete_id).exists(), "confirmed deletion left its managed profile directory"
            assert local.exists() and local_source.exists(), "deletion removed an external file or a different subscription"
            assert len(requests) == before, "deletion requested a subscription download"
            (output / "profiles-delete-confirmed.txt").write_text(terminal.screen.text())
            terminal.exit()
            result = {
                "passed": True,
                "override_scenarios": [
                    "save and remove a subscription override",
                    "invalid YAML preserves input and generation",
                    "correct and save in place without changing the subscription source",
                ],
                "usage_scenarios": ["labeled usage and future expiry", "card becomes Expired at cutoff without input", "Settings labels the usage and expiry date", "missing header clears old usage and expiry"],
                "scenarios": ["empty library has no built-in card or count summary", "first card is the first saved profile", "visible URL bracketed paste", "saved URL remains hidden until edited and hides again on blur", "first import selected for the next start", "two-column arrows", "Enter opens Settings", "provider name update retains ID", "Settings protects provider names on description-only edits", "failed source validation retains all settings and form input", "changing the source and manual name together retains the stable ID", "menu Update", "Update all", "New profile local file with optional metadata omitted", "live directory and file matches", "arrow selection and Tab completion without creating", "Unicode and spaced directories with an extensionless configuration", "New remote profile with a custom name, description and User-Agent reused on refresh", "Tab and Shift+Tab reach Create and Cancel", "busy form ignores editing and duplicate submission", "one download per new remote profile", "retained local source refresh", "60x20 resize and Escape", "fixed header while scrolled", "header mouse update without Apply", "20x12 compact header", "page-specific controls", "duplicate imports retain distinct IDs", "repeated updates preserve duplicate suffix", "exit and reopen metadata and source persistence"],
                "menu_scenarios": ["right-click card without Apply", "right-click update icon opens containing card menu", "left-click menu button", "menu owns q, page digits and pasted text", "outside click closes without opening the underlying creation form", "keyboard m and Escape focus restoration", "menu Settings edits metadata atomically", "menu edge avoidance through resize", "retained local file Update rereads the source without HTTP", "local reload available after reopening"],
                "menu_dimensions": [[160, 40], [60, 20], [40, 16], [20, 12]],
                "delete_scenarios": ["default Enter cancels", "no name input or validation", "confirmation owns typed and pasted text", "confirmation stays visible from 120x32 to 24x7", "explicit mouse confirmation deletes once"],
                "http_requests": len(requests),
                "limitations": "Subscriptions are validated using an installed, stopped Mihomo. Running-core Apply is exercised separately.",
            }
            (output / "result.json").write_text(json.dumps(result, indent=2) + "\n")
            print(json.dumps(result, ensure_ascii=False))
    finally:
        remote_release.set()
        for terminal in terminals:
            terminal.cleanup()
        server.shutdown()
        server.server_close()
        thread.join(timeout=5)


def run_activation_suite(binary, output, preview, args):
    from geodata_e2e import geosite, local_sources

    with tempfile.TemporaryDirectory(prefix="lazyclash-activation-") as workspace, local_sources() as source, ExitStack() as cleanup:
        home = Path(workspace)
        (home / "settings.json").write_text(json.dumps({
            "HasRun": True, "GuideDismissed": True, "StartPage": "profiles",
        }))
        instance = UserInstance(binary, home, "lazyclash-activation-" + uuid.uuid4().hex[:12])
        cleanup.enter_context(instance.stopped_core(args.mihomo_bin))
        url = f"http://127.0.0.1:{source.server_port}"
        for name in ("Office", "Travel"):
            source.content[f"/{name}.yaml"] = (
                f"geox-url: {{geosite: {url}/db-{name}}}\n"
                "rules: ['GEOSITE,cn,DIRECT', 'MATCH,REJECT']\n"
            ).encode()
        terminal = preview.Terminal(instance.product("--lang", "en"), columns=120, rows=32,
                                    screen_type=preview.StyledScreen,
                                    environment={"NO_COLOR": None, "COLORTERM": "truecolor"})
        cleanup.callback(terminal.cleanup)
        cleanup.callback(source.release.set)
        terminal.wait("No saved profiles")
        terminal.wait("⎘")
        paste_row = terminal.screen.require_text("⎘")[1]
        new_position = terminal.screen.require_text("New")

        def import_from_page(name):
            terminal.click_text("Subscription URL or config path")
            terminal.paste(f"{url}/{name}.yaml")
            terminal.wait("Enter Import")
            terminal.key(b"\r")

        def saved(name):
            library = json.loads((home / "profiles.json").read_text())
            return next((pid, record) for pid, record in library["profiles"].items() if record["name"] == name)

        def use(name):
            # A notification may cover the right-hand card or contain its name.
            dismiss_notifications(terminal)
            mouse_text(terminal, name, button=2, first_row=4)
            wait_profile_menu(terminal)
            assert menu_item_position(terminal, "Use"), "inactive subscription is missing its Use action"
            terminal.key(b"\r")  # Use is the first action for an inactive card.
            terminal.wait(f"Selected subscription “{name}”")
            assert_still_stopped(instance, saved(name)[0])

        def single_notice(text):
            terminal.wait(text)
            terminal.settle()
            screen = terminal.screen.text()
            assert screen.count("×") == 1, "expected one import notification\n" + screen

        def wait_geosite_diagnostic():
            # The two-column card wraps the reason at 120 columns. Read
            # beneath its own heading, omitting the sidebar and adjacent card.
            reason = "Mihomo could not load the GeoSite database"

            def visible():
                screen = terminal.screen
                for x, y in screen.text_positions("Validation failed"):
                    lines = screen.cells[y + 1:y + 3]
                    if " ".join("".join(row[x:x + len(reason)]).strip() for row in lines).startswith(reason):
                        return True
                return False

            terminal.wait_until(visible, "Missing validation diagnostic: " + reason)

        def clear_failed_import(name):
            dismiss_notifications(terminal)
            terminal.click_text(name + ".yaml")
            terminal.key(b"\x01\x0b")
            terminal.wait("Subscription URL or config path")

        def import_in_progress(validating=False):
            terminal.wait("Importing")
            assert terminal.screen.require_text("New") == new_position
            terminal.screen.require_text("Cancel", first_row=paste_row, last_row=paste_row + 1)
            assert terminal.screen.find_text("⎘") is None
            if validating:
                terminal.wait("Validating configuration")
            # A regular slow job would publish a progress toast after 500 ms.
            deadline = time.monotonic() + 0.8
            while time.monotonic() < deadline:
                terminal.read(0.05)
                if not terminal.screen.synchronized and terminal.screen.state == "text":
                    assert "×" not in terminal.screen.text(), "import published a progress notification"

        source.held = "/Missing.yaml"
        import_from_page("Missing")
        wait_until(terminal, source.entered.is_set, "download did not start")
        import_in_progress()
        terminal.wait("No saved profiles")
        preview.capture(terminal, output, "profiles-import-download-120x32", args)
        source.release.set()
        single_notice("download failed (HTTP 503)")
        clear_failed_import("Missing")

        for name, body, notice in (
            ("Homepage", b"<!doctype html><title>Home</title>", "web page"),
            ("Empty", b" \n", "empty content"),
            ("Expired", b"subscription expired", "recognized as a subscription"),
            ("Error", b'{"message":"subscription expired"}', "recognized as a subscription"),
        ):
            source.content[f"/{name}.yaml"] = body
            import_from_page(name)
            single_notice(notice)
            assert_saved_cards(terminal, 0)
            clear_failed_import(name)

        source.entered.clear()
        source.release.clear()
        source.held = "/db-Office"
        import_from_page("Office")
        wait_until(terminal, source.entered.is_set, "first subscription did not start GeoSite validation")
        import_in_progress(validating=True)
        assert not saved("Office")[1]["validated"]
        preview.capture(terminal, output, "profiles-saved-activating-120x32", args)
        source.release.set()  # No database yet: the core rejects the candidate.
        single_notice("Saved “Office”. Validation failed")
        terminal.wait("Retry")
        preview.capture(terminal, output, "profiles-import-failure-notice-120x32", args)
        assert not json.loads(subprocess.check_output(instance.product("status", "--json")))["Applied"]
        dismiss_notifications(terminal)
        terminal.wait("Validation failed")
        wait_geosite_diagnostic()
        preview.capture(terminal, output, "profiles-activation-failed-120x32", args)
        source.content["/db-Office"] = geosite("office.fixture.invalid")
        use("Office")
        assert source.requests.count("/Office.yaml") == 1, "retry downloaded the saved subscription again"

        dismiss_notifications(terminal)
        source.held = "/db-Travel"
        source.entered.clear()
        source.release.clear()
        import_from_page("Travel")
        wait_until(terminal, source.entered.is_set, "additional subscription did not start validation")
        import_in_progress(validating=True)
        source.release.set()
        single_notice("Saved “Travel”. Validation failed")
        terminal.wait("Retry")
        assert saved("Travel")[1]["validation_failure"]["code"] == "diagnostic.config.validationGeoSite"
        assert_still_stopped(instance, saved("Office")[0])
        preview.capture(terminal, output, "profiles-retry-snapshot-120x32", args)
        terminal.resize(48, 24)
        terminal.wait("GeoSite")
        preview.capture(terminal, output, "profiles-retry-snapshot-48x24", args)
        terminal.resize(120, 32)
        terminal.wait("Global override")
        dismiss_notifications(terminal)
        wait_geosite_diagnostic()
        source.content["/db-Travel"] = geosite("travel.fixture.invalid")
        del source.content["/Travel.yaml"]
        terminal.click_text("Retry")
        terminal.wait("Validated subscription “Travel”")
        assert saved("Travel")[1]["validated"] and "validation_failure" not in saved("Travel")[1]
        assert source.requests.count("/Travel.yaml") == 1
        assert_still_stopped(instance, saved("Office")[0])
        preview.capture(terminal, output, "profiles-saved-inactive-120x32", args)
        use("Travel")
        assert source.requests.count("/Travel.yaml") == 1 and saved("Travel")[1]["validated"]
        preview.capture(terminal, output, "profiles-manual-selection-120x32", args)
        terminal.exit()
    print("PASS first subscription activation, failed snapshot retry without downloading, and later manual selection")


def run_drag_suite(binary, output, preview, args):
    with tempfile.TemporaryDirectory(prefix="lazyclash-profiles-drag-") as workspace, ExitStack() as services:
        base = Path(workspace)
        home = base / "home"
        home.mkdir(mode=0o700)
        (home / "settings.json").write_text(json.dumps({
            "HasRun": True, "GuideDismissed": True, "StartPage": "profiles",
        }))
        instance = UserInstance(binary, home, "lazyclash-profiles-drag-" + uuid.uuid4().hex[:12])
        services.enter_context(instance.stopped_core(args.mihomo_bin))
        command = [sys.executable, "-c", preview.WRAPPER, "160", "40", "truecolor", "en",
                   *instance.product("--lang", "en")]
        names = ["Home", "Work", "Travel", "Backup"]
        for name in names:
            source = base / (name + ".yaml")
            source.write_text("rules: ['MATCH,DIRECT']\n")
            subprocess.run(instance.fixture("profile", "add", str(source), "--name", name),
                           check=True, capture_output=True, timeout=15)
        library = home / "profiles.json"
        original = json.loads(library.read_text())
        ids = {record["name"]: profile_id for profile_id, record in original["profiles"].items()}

        terminal = preview.Terminal(command)
        terminal.screen = preview.StyledScreen(160, 40)
        try:
            terminal.header_icon(preview.PROFILE_UPDATE_ICON)
            assert_saved_cards(terminal, len(names))
            order = exercise_profile_drag(terminal, names,
                                          lambda name: preview.capture(terminal, output, name, args))
            saved = json.loads(library.read_text())
            assert saved["profile_order"] == [ids[name] for name in order], "saved drag order differs from grid"
            assert saved["profiles"] == original["profiles"], "sorting changed subscription records"
            assert_still_stopped(instance, ids["Home"])
            terminal.exit()
        finally:
            terminal.cleanup()

        terminal = preview.Terminal(command)
        terminal.screen = preview.StyledScreen(160, 40)
        try:
            terminal.header_icon(preview.PROFILE_UPDATE_ICON)
            assert_saved_cards(terminal, len(names))
            assert profile_order(terminal, names) == order, "subscription order was lost after reopening"
            preview.capture(terminal, output, "profiles-drag-reopened-160x40", args)
            terminal.exit()
        finally:
            terminal.cleanup()
    print("PASS subscription drag grips, diagonal cancel, horizontal and vertical reorder, and reopen persistence")


if __name__ == "__main__":
    main()
