<p align="center">
  <a href="https://lazyclash.pages.dev/en/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>A terminal client for Mihomo, powered by <a href="https://github.com/Hoxiee/rain-core">Rain Core</a></strong><br>
  Bring a familiar <strong>GUI</strong> experience to your terminal.
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/en/#demo">Try the demo</a> ·
  <a href="https://lazyclash.pages.dev/en/guide/start/">Get started</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="README.md">简体中文</a>
</p>

[![lazyclash overview showing proxy settings, site latency, and live traffic. Click to try the interactive demo](.github/assets/terminal-en.png)](https://lazyclash.pages.dev/en/#demo)

This is a fork of [lazyclash/lazyclash](https://github.com/lazyclash/lazyclash). It differs from upstream in three ways:

- **Core**: uses [Hoxiee/rain-core](https://github.com/Hoxiee/rain-core), which keeps Mihomo's configuration and controller API.
- **HWID**: sends a device ID when downloading subscriptions. Customize it under **Settings → General → Advanced Settings**, or enter `off` to disable it.
- **Proxy groups**: listed in configuration order. Groups with `hidden: true` are not listed.

The demo and guides belong to upstream. Their install commands and the npm and Homebrew packages install the upstream version.

## Installation

Choose one of the following methods to install lazyclash on Linux (amd64 or arm64).

### Online installation

```sh
curl -fsSL https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh
```

### Install via a mirror

```sh
curl -fsSL https://gh-proxy.org/https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh -s -- --mirror https://gh-proxy.org/
```

## First launch

1. Run `lazyclash`. If you used the install script and your shell can't find the command, run `~/.local/bin/lazyclash`.
2. Follow the wizard to install Mihomo, then import a subscription URL or a local YAML file.
3. Return to **Overview** and select **Start** under **Core Status**.
