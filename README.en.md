<p align="center">
  <a href="https://lazyclash.pages.dev/en/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>A terminal client for <a href="https://github.com/Hoxiee/rain-core">Rain Core</a> (Mihomo)</strong><br>
  Bring a familiar <strong>GUI</strong> experience to your terminal.
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/en/#demo">Upstream demo</a> ·
  <a href="https://lazyclash.pages.dev/en/guide/start/">Upstream guide</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="README.md">简体中文</a>
</p>

[![lazyclash overview showing proxy settings, site latency, and live traffic. Click to try the interactive demo](.github/assets/terminal-en.png)](https://lazyclash.pages.dev/en/#demo)

This project is based on [lazyclash](https://github.com/lazyclash/lazyclash) and makes these changes:

- **Core**: [Rain Core](https://github.com/Hoxiee/rain-core) replaces the official Mihomo builds for installs and upgrades.
- **Offline first install**: the binary embeds the core and four GEO databases, so the first install needs no network.
- **Bypass China**: select **Add China bypass** in **Settings → Proxy Settings → Bypass Rules** to connect Chinese domains and IPs directly. Shared rules also apply to TUN.
- **HWID**: subscription downloads identify the device, as required by panels with device limits such as Remnawave. Change it in **Settings → General → Advanced Settings**, or enter `off` to disable it.

## Installation

Linux on amd64 and arm64 is supported. The `lazyclash` packages on npm and Homebrew are the upstream version and do not include these changes.

### Online installation

This requires the repository to be public and to have a stable release.

```sh
curl -fsSL https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh
```

### Install via a mirror

```sh
curl -fsSL https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh -s -- --mirror https://gh-proxy.org/
```

### Build from source

You need Go, Python 3 and make. The build downloads and verifies the embedded files. You can then copy the binary to an offline machine.

```sh
make build                # current architecture, writes bin/lazyclash
make build GOARCH=arm64   # another architecture
make build-lite           # no embedded core; the first install downloads it
```

## First launch

1. Run `lazyclash`. If you used the install script and your shell can't find the command, run `~/.local/bin/lazyclash`.
2. Follow the wizard to install the built-in core, then import a subscription URL or a local YAML file.
3. Return to **Overview** and select **Start** under **Core Status**.
