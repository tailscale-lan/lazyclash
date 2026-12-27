<p align="center">
  <a href="https://lazyclash.pages.dev/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>终端里的 Mihomo 客户端，使用 <a href="https://github.com/Hoxiee/rain-core">Rain Core</a> 内核</strong><br>
  将熟悉的 <strong>GUI</strong> 操作体验带入终端。
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/#demo">在线体验</a> ·
  <a href="https://lazyclash.pages.dev/guide/start/">快速开始</a> ·
  <a href="CHANGELOG.md">更新日志</a> ·
  <a href="README.en.md">English</a>
</p>

[![lazyclash 概览，显示代理设置、站点延迟和实时流量。点击体验在线演示](.github/assets/terminal-zh-CN.png)](https://lazyclash.pages.dev/#demo)

本仓库是 [lazyclash/lazyclash](https://github.com/lazyclash/lazyclash) 的分支版，与上游的区别：

- **内核**：改用 [Hoxiee/rain-core](https://github.com/Hoxiee/rain-core)，兼容 Mihomo 的配置和控制接口。
- **HWID**：下载订阅时发送设备标识，可在「设置 → 通用设置 → 高级设置」中自定义，填 `off` 关闭。
- **代理组**：按配置文件中的顺序显示，`hidden: true` 的组不显示。

在线演示和使用指南来自上游，其中的安装命令、npm 和 Homebrew 包安装的是上游版本。

## 安装

目前支持 Linux（amd64 和 arm64）。已安装上游版本时，请先卸载或用同一路径覆盖安装。

### 在线安装

```sh
curl -fsSL https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh
```

### 加速安装

```sh
curl -fsSL https://gh-proxy.org/https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh -s -- --mirror https://gh-proxy.org/
```

## 首次启动

1. 运行 `lazyclash`。若通过脚本安装后提示找不到命令，可直接运行 `~/.local/bin/lazyclash`。
2. 按向导安装 Mihomo，然后导入订阅链接或本地 YAML 配置。
3. 回到「概览」，在「内核状态」中选择「启动」。

---

<p align="center">
  <a href="https://github.com/tailscale-lan/lazyclash/issues">问题反馈</a> ·
  <a href="https://github.com/tailscale-lan/lazyclash/releases">版本发布</a> ·
  <a href="https://linux.do/">LINUX DO</a>
</p>
