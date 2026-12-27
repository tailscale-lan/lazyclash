# Changelog

## v0.3.0

### 简体中文

- 同步上游 v0.3.0，内核改用 Rain Core，已安装的官方 Mihomo 可直接升级。
- 下载订阅时发送设备标识（HWID），可自定义或填 `off` 关闭。
- 代理组按配置顺序显示，不列出 `hidden: true` 的组。
- 订阅保存后在后台校验，每个订阅可单独设置下载方式。
- 按需下载并复用已校验的 GEO 数据，可取消或重试。
- 在临时 Bash 中立即启用终端代理，输入 `exit` 返回原会话。
- 各代理端口可单独开关，也可随机选取可用端口。
- 支持点击定位光标、跨行选择文本和隐藏滚动条。

### English

- Based on upstream v0.3.0 with Rain Core. Official Mihomo installs upgrade in place.
- Send a device ID (HWID) with subscription downloads. Customize it or enter `off`.
- List proxy groups in configuration order without `hidden: true` groups.
- Validate profiles in the background and set a download method per profile.
- Reuse verified GEO files. Cancel or retry downloads.
- Open a proxied Bash session. Type `exit` to return.
- Toggle proxy ports or pick a free one.
- Click to move the cursor, select across lines or hide scrollbars.

## v0.2.0

- 简化首次安装，支持断点续传和重复安装检测。首次安装 Mihomo 可沿用安装脚本选定的镜像。
- 开启终端代理时可一并启动 Mihomo，终端和系统代理可共用绕过规则。
- 新增出口 IP 归属地、IPPure 风险等级和可选的 Nerd Fonts 图标。
- 卸载时自动停止 Mihomo 并关闭自启，保留订阅和通用设置。非交互卸载需加 `--yes`。

- Resume downloads, detect duplicate installs and reuse the same mirror for Mihomo setup.
- Start Mihomo with the terminal proxy and share bypass rules with the system proxy.
- View IP location and IPPure risk levels, and opt into Nerd Fonts icons.
- Uninstall stops Mihomo and disables autostart but keeps profiles and settings. Scripts need `--yes`.

## v0.1.0 - 2026-12-18

### 首次发布

lazyclash 是 Linux 上的 Mihomo 终端客户端，支持本地和 SSH 远程管理。

[安装指南](https://lazyclash.pages.dev/guide/start/) · [在线演示](https://lazyclash.pages.dev/#demo)

### Initial release

lazyclash lets you manage Mihomo from a Linux terminal, locally or over SSH.

[Installation guide](https://lazyclash.pages.dev/en/guide/start/) · [Interactive demo](https://lazyclash.pages.dev/en/#demo)
