# Changelog

## v0.3.0

- 基于上游 lazyclash v0.2.0 的首个分支版，更新检查和安装改用 tailscale-lan/lazyclash。
- 内核改用 Hoxiee/rain-core，已安装的官方 Mihomo 可直接升级。
- 下载订阅时发送设备标识（HWID），可在「高级设置」中自定义或填 `off` 关闭。
- 代理组按配置文件中的顺序显示，`hidden: true` 的组不显示。

- First fork release, based on upstream v0.2.0. Updates and installs use tailscale-lan/lazyclash.
- The core is now Hoxiee/rain-core. Official Mihomo installs can upgrade in place.
- Subscription downloads send a device ID (HWID). Customize it or enter `off` in Advanced Settings.
- Proxy groups follow configuration order, and `hidden: true` groups are not listed.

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
