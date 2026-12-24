<p align="center">
  <a href="https://lazyclash.pages.dev/">
    <img src="docs/images/logo.svg" width="200" alt="lazyclash">
  </a>
</p>

<p align="center">
  <strong>终端里的 <a href="https://github.com/Hoxiee/rain-core">Rain Core</a>（Mihomo）客户端</strong><br>
  将熟悉的 <strong>GUI</strong> 操作体验带入终端。
</p>

<p align="center">
  <a href="https://lazyclash.pages.dev/#demo">上游演示</a> ·
  <a href="https://lazyclash.pages.dev/guide/start/">上游指南</a> ·
  <a href="CHANGELOG.md">更新日志</a> ·
  <a href="README.en.md">English</a>
</p>

[![lazyclash 概览，显示代理设置、站点延迟和实时流量。点击体验在线演示](.github/assets/terminal-zh-CN.png)](https://lazyclash.pages.dev/#demo)

本项目基于 [lazyclash](https://github.com/lazyclash/lazyclash)，在上游功能之外做了以下改动。

- **内核**：使用 [Rain Core](https://github.com/Hoxiee/rain-core)，安装和升级都从它的正式版获取。
- **离线首装**：程序内置内核和四份 GEO 数据库，首次安装无需联网。
- **绕过中国**：在「设置 → 代理设置 → 绕过规则」中点击「添加绕过中国」，国内域名和 IP 即可直连。公共规则对虚拟网卡同样有效。
- **HWID**：下载订阅时发送设备标识，支持限制设备数的 Remnawave 等面板。在「设置 → 通用设置 → 高级设置」中修改，填 `off` 关闭。

## 安装

目前支持 Linux（amd64 和 arm64）。npm 和 Homebrew 上的 `lazyclash` 是上游版本，不包含以上改动。

### 在线安装

需要本仓库公开且已发布正式版。

```sh
curl -fsSL https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh
```

### 加速安装

```sh
curl -fsSL https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh -s -- --mirror https://gh-proxy.org/
```

### 从源码构建

需要 Go、Python 3 和 make。构建时会下载并校验要内置的文件，得到的程序可以复制到离线设备使用。

```sh
make build                # 当前架构，输出 bin/lazyclash
make build GOARCH=arm64   # 指定架构
make build-lite           # 不内置内核，首次安装时下载
```

## 首次启动

1. 运行 `lazyclash`。若通过脚本安装后提示找不到命令，可直接运行 `~/.local/bin/lazyclash`。
2. 按向导安装内置的内核，然后导入订阅链接或本地 YAML 配置。
3. 回到「概览」，在「内核状态」中选择「启动」。
