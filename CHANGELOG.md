# Changelog

## v0.2.2

- 不再内置内核和 GEO 数据库，首次安装时在线下载，与上游一致。已安装的内核和数据库不受影响。
- 「添加绕过中国」只生成一条 `GEOIP,CN` 规则，并替换订阅中的同类规则，规则页面不再出现重复项。
- 移除「终端代理专用」和「系统代理专用」规则，统一使用公共规则。已保存的专用规则继续生效，清空后不再显示。

- Stop embedding the core and GEO databases. The first install downloads them, as upstream does. Installed files are unaffected.
- Bypass China now adds a single `GEOIP,CN` rule and replaces the subscription's own, so the Rules page shows no duplicates.
- Remove the terminal-specific and system-specific rule lists in favor of shared rules. Saved entries still apply and disappear once cleared.

## v0.2.1

- 修复「绕过规则」的公共规则对虚拟网卡和直接使用代理端口的程序无效。现在内核也会执行这些规则。
- 「绕过中国」移到「绕过规则」，点击「添加绕过中国」写入公共规则，不再默认开启。从 v0.2.0 升级后，请打开「绕过规则」重新添加并保存。
- 调整规则顺序：指定的目标最先匹配，订阅开头的广告拦截规则先于中国大陆规则。

- Fix shared bypass rules having no effect on TUN and programs that use the proxy port directly. The core now applies them too.
- Move Bypass China to Bypass Rules, where **Add China bypass** adds shared entries. It is no longer on by default. After upgrading from v0.2.0, add it again there and save.
- Reorder rules: listed destinations match first, and leading ad blocking rules of a subscription precede the China rules.

## v0.2.0

- 内核改为 [Rain Core](https://github.com/Hoxiee/rain-core)，不再提供 Alpha 渠道检查。
- 程序内置内核和 GEO 数据库，首次安装无需联网。
- 新增「绕过中国」，国内域名和 IP 直连。新安装默认开启，已有安装保持关闭。
- 下载订阅时发送 HWID，支持限制设备数的面板。可在「高级设置」中自定义或关闭。

- Use [Rain Core](https://github.com/Hoxiee/rain-core) as the core. The Alpha channel check is gone.
- Embed the core and GEO databases, so the first install needs no network.
- Add Bypass China to connect Chinese domains and IPs directly. On for new installs, off for existing ones.
- Send an HWID with subscription downloads for panels that limit devices. Customize or disable it in Advanced Settings.

### 来自上游 v0.2.0 / From upstream v0.2.0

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
