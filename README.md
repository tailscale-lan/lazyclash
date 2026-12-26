<p align="center">
  <a href="https://lazyclash.pages.dev/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>终端里的 <a href="https://github.com/MetaCubeX/mihomo">Mihomo</a> 客户端</strong><br>
  将熟悉的 <strong>GUI</strong> 操作体验带入终端。
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/#demo">在线体验</a> ·
  <a href="https://lazyclash.pages.dev/guide/start/">快速开始</a> ·
  <a href="CHANGELOG.md">更新日志</a> ·
  <a href="README.en.md">English</a>
</p>

[![lazyclash 概览，显示代理设置、站点延迟和实时流量。点击体验在线演示](.github/assets/terminal-zh-CN.png)](https://lazyclash.pages.dev/#demo)

## 安装

目前支持 Linux（amd64 和 arm64）。任选一种方式安装即可。

### 在线安装

```sh
curl -fsSL https://lazyclash.pages.dev/install.sh | sh
```

### 加速安装

```sh
curl -fsSL https://lazyclash.pages.dev/install.sh | sh -s -- --mirror https://gh-proxy.org/
```

### npm

```sh
npm install -g lazyclash
```

### Homebrew

```sh
brew install --cask nelvko/tap/lazyclash
```

## 首次启动

1. 运行 `lazyclash`。若通过脚本安装后提示找不到命令，可直接运行 `~/.local/bin/lazyclash`。
2. 按向导安装 Mihomo，然后导入订阅链接或本地 YAML 配置。
3. 回到「概览」，在「内核状态」中选择「启动」。

---

<p align="center">
  <a href="https://github.com/lazyclash/lazyclash/issues">问题反馈</a> ·
  <a href="https://github.com/lazyclash/lazyclash/releases">版本发布</a> ·
  <a href="https://linux.do/">LINUX DO</a>
</p>
