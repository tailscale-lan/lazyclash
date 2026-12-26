"""Read or atomically replace the current user's GNOME manual proxy settings.

Input and output stay on private pipes. In particular, never print a setting on
failure or enumerate the authentication-user and authentication-password keys.
"""
import json
import sys

from gi.repository import Gio, GLib


def proxy_root():
    if sys.argv[1] == "deepin":
        return deepin_proxy_root()
    return Gio.Settings.new("org.gnome.system.proxy")


def settings():
    root = proxy_root()
    if root.props.backend.__gtype__.name != "DConfSettingsBackend":
        sys.exit(2)
    # Checking writability alone cannot detect a missing D-Bus writer.
    bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)

    def names(method):
        return bus.call_sync(
            "org.freedesktop.DBus", "/org/freedesktop/DBus",
            "org.freedesktop.DBus", method, None, GLib.VariantType.new("(as)"),
            Gio.DBusCallFlags.NONE, 1000, None,
        ).unpack()[0]

    if "ca.desrt.dconf" not in names("ListActivatableNames") + names("ListNames"):
        sys.exit(2)
    root.delay()  # All children created below share this delayed backend.
    return root


def proxy_fields(root):
    fields = {key: (root, key) for key in ("mode", "ignore-hosts", "use-same-proxy")}
    for scheme in ("http", "https", "ftp", "socks"):
        child = root.get_child(scheme)
        keys = ("host", "port", "use-authentication") if scheme == "http" else ("host", "port")
        for key in keys:
            fields[scheme + "." + key] = (child, key)
    if not all(group.is_writable(key) for group, key in fields.values()):
        sys.exit(2)
    return fields


def snapshot(fields):
    values = {
        name: {"value": group.get_value(key).unpack(), "user": group.get_user_value(key) is not None}
        for name, (group, key) in fields.items()
    }
    values.update(deepin_authentication_in_use())
    return values


def main():
    root = settings()
    fields = proxy_fields(root)
    observed = snapshot(fields)
    change = json.load(sys.stdin)
    if change is None:
        json.dump(observed, sys.stdout)
        return
    if observed != change["before"]:
        sys.exit(3)
    target = change["after"]
    if target.keys() != fields.keys():
        sys.exit(4)
    for name, (group, key) in fields.items():
        entry = target[name]
        if entry == observed[name]:
            continue
        if entry["user"]:
            value = GLib.Variant(group.get_value(key).get_type_string(), entry["value"])
            if not group.set_value(key, value):
                sys.exit(4)
        else:
            group.reset(key)
    # GSettings has atomic transactions but no compare-and-swap. Compare
    # the live backend again after staging and directly before publication.
    live = proxy_fields(proxy_root())
    if snapshot(live) != observed:
        sys.exit(3)
    root.apply()
    Gio.Settings.sync()


try:
    main()
except Exception:
    sys.exit(4)
