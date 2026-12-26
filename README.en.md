<p align="center">
  <a href="https://lazyclash.pages.dev/en/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>A terminal client for <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a></strong><br>
  Bring a familiar <strong>GUI</strong> experience to your terminal.
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/en/#demo">Try the demo</a> ·
  <a href="https://lazyclash.pages.dev/en/guide/start/">Get started</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="README.md">简体中文</a>
</p>

[![lazyclash overview showing proxy settings, site latency, and live traffic. Click to try the interactive demo](.github/assets/terminal-en.png)](https://lazyclash.pages.dev/en/#demo)

## Installation

Choose one of the following methods to install lazyclash on Linux (amd64 or arm64).

### Online installation

```sh
curl -fsSL https://lazyclash.pages.dev/en/install.sh | sh
```

### Install via a mirror

```sh
curl -fsSL https://lazyclash.pages.dev/en/install.sh | sh -s -- --mirror https://gh-proxy.org/
```

### npm

```sh
npm install -g lazyclash
```

### Homebrew

```sh
brew install --cask nelvko/tap/lazyclash
```

## First launch

1. Run `lazyclash`. If you used the install script and your shell can't find the command, run `~/.local/bin/lazyclash`.
2. Follow the wizard to install Mihomo, then import a subscription URL or a local YAML file.
3. Return to **Overview** and select **Start** under **Core Status**.
