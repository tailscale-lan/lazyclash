"""DDE exposes its shared dconf proxy through the user's Network1 service."""


def deepin_authentication_in_use():
    # A DDE login may have configured credentials for a shared protocol.
    # Inspect only enable flags, including from other desktops using this path.
    # A true flag makes the snapshot differ from any credential-free takeover.
    fields = {}
    source = Gio.SettingsSchemaSource.get_default()
    backend = Gio.SettingsBackend.get_default()
    boolean = GLib.VariantType.new("b")
    for scheme in ("https", "ftp", "socks"):
        path = "/system/proxy/" + scheme + "/"
        key = "use-authentication"
        schema = source.lookup("com.deepin.wrap.gnome.system.proxy." + scheme, True)
        if schema is not None and schema.get_path() == path and schema.has_key(key):
            child = Gio.Settings.new_full(schema, None, None)
            enabled = child.get_boolean(key)
            user = child.get_user_value(key) is not None
        else:
            # Removing DDE's schemas does not remove their dconf values.
            value = backend.do_read(backend, path + key, boolean, False)
            enabled = value is not None and value.get_boolean()
            user = enabled and backend.do_read_user_value(backend, path + key, boolean) is not None
        if enabled:
            fields[scheme + "." + key] = {"value": True, "user": user}
    return fields


def deepin_proxy_root():
    schema = Gio.SettingsSchemaSource.get_default().lookup("com.deepin.wrap.gnome.system.proxy", True)
    if schema is None or schema.get_path() != "/system/proxy/":
        sys.exit(2)
    root = Gio.Settings.new_full(schema, None, None)
    bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
    service = "org.deepin.dde.Network1"
    flags = Gio.DBusCallFlags.NO_AUTO_START
    owner = bus.call_sync(
        "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus",
        "GetNameOwner", GLib.Variant("(s)", (service,)), GLib.VariantType.new("(s)"),
        flags, 750, None,
    ).unpack()[0]

    def query(method, arg=None, result_type="(s)"):
        return bus.call_sync(
            owner, "/org/deepin/dde/Network1", service, method, arg,
            GLib.VariantType.new(result_type), flags, 750, None,
        ).unpack()

    if query("GetProxyMethod")[0] != root.get_string("mode"):
        sys.exit(2)
    if query("GetProxyIgnoreHosts")[0] != ", ".join(root.get_strv("ignore-hosts")):
        sys.exit(2)
    for scheme in ("http", "https", "ftp", "socks"):
        child = root.get_child(scheme)
        if child.props.path != "/system/proxy/" + scheme + "/":
            sys.exit(2)
        host, port = query("GetProxy", GLib.Variant("(s)", (scheme,)), "(ss)")
        if host != child.get_string("host") or port != str(child.get_int("port")):
            sys.exit(2)
    return root
