# Linux 系统代理

在「概览 → 代理设置」中打开「系统代理」右侧的开关，仅对跟随当前用户桌面设置的应用生效。通过「设置 → 代理设置 → 系统代理」查看桌面、状态和已接管的端口，Esc 返回原入口。系统代理、终端代理和虚拟网卡各自独立。正常关闭会恢复接管前的设置。遇到「外部设置」或「未生效」时，开关会变灰。请进入「设置 → 代理设置 → 系统代理」核对详情。接管期间发生外部修改时，可解除本实例的接管并保留外部设置；桌面已使用原设置时，可清理接管记录。其他实例的接管记录不能在这里移除。

## 会话和范围

系统代理配置归图形登录账号所有。同一账号的多个桌面会话若共用同一配置库，会看到同一组代理设置。普通用户管理自己的桌面。root 本人登录图形桌面时可管理 root 的桌面。直接 sudo、sudo 登录 Shell 和 SSH 均无法接管桌面。此时概览显示「不可用」，开关变灰。安装内核后，仍可通过「设置 → 代理设置 → 绕过规则」展开「系统代理专用」，编辑并保存本实例的桌面偏好。桌面启停和实际值读回需要在本地图形会话中进行。

lazyclash 使用调用进程在 logind 中的会话，核对账号、seat、登录类型和活动状态。用户级 systemd 可由多个登录共用；在登录 scope 以外的终端中，系统代理开关会变灰，即使它继承了某个桌面的环境。用户总线必须位于该 UID 的运行目录。SSH 转发、无法归属的终端复用器、后台服务、只读设置以及自定义 dconf 数据库均无法切换系统代理。服务 scope 只决定可管理的内核和 TUN。

使用 GSettings 的桌面需要系统 Python 3 的 PyGObject/GIO、桌面环境的代理 schema 和可写的 dconf。Deepin 还要有运行中的用户级 Network1 服务。lazyclash 核对该服务读出的模式、各协议端点和绕过项与 DDE schema 一致，并检查 DDE 扩展的认证开关。共享 `/system/proxy/` 的桌面共用一份接管记录。Plasma 5 和 6 共用 `~/.config/kioslaverc` 和另一份记录。lazyclash 只在账号默认的 HOME、配置目录和用户总线上操作。

Plasma 需要对应主版本的 `kreadconfig5/6`、`kwriteconfig5/6`、系统 Python 的 QtCore 绑定（PyQt5/PySide2 或 PyQt6/PySide6）以及 `dbus-send`。Debian 的 PyQt 绑定分别由 `python3-pyqt5` 和 `python3-pyqt6` 提供。在缺少绑定、配置目录不可写或管理员锁定代理键时，系统代理开关会变灰。

## 开启、还原与外部修改

开启要求当前系统代理模式为关闭，Mihomo 服务归本实例所有，并通过控制 API 读取混合端口、LAN 开关、绑定地址和允许／拒绝的来源网段。内核未报告必要字段时，桌面端点保持未知，已有接管仍可手动释放。确认运行配置允许本机访问后，lazyclash 还会在 127.0.0.1 上协商一次免认证 SOCKS5 连接。HTTP、HTTPS 和 SOCKS 使用同一混合端口。GSettings 留空 FTP 专用地址，GNOME 的 GIO 解析器会回退到 SOCKS，其他解析器可能选择直连。KDE 使用 HTTP 代理处理 FTP。桌面已有的绕过项与三个本机默认项、公共规则和系统代理专用规则合并。设置页显示继承项、合并预览和桌面读回值。保存列表时，已接管的桌面会立即更新并读回，即使端口没有变化。KDE 若原先使用反向例外列表，该列表中的目标需要走代理，接管期间只合并本机默认项和自定义绕过项，关闭时恢复原列表及其方向。Shell 的环境和 TUN 策略仍由各自的开关管理。

接管前会将受管键的原值、是否有用户覆盖、实例归属和接管端口写入账号私有的 `~/.config/lazyclash/desktop-proxy/` 目录，文件名分别为 `gnome.json` 和 `kioslaverc.json`。GSettings 批量提交受管键。Plasma 使用 KConfig 原生编码、Qt 文件锁与原子替换，保留其他配置组。两者都在新的读取进程中核实有效值。记录只在接管和恢复期间保留。

只有本实例已接管桌面设置、读回值与运行端口匹配时，界面才显示「已开启」。关闭时恢复原来的用户覆盖，原本继承默认值的键恢复为继承。确认系统代理已停用且接管记录已清理后，界面显示「已关闭」。

已有的手动代理或 PAC、其他实例的接管，以及在外部修改过的受管键都会显示为「外部设置」，lazyclash 不会自动覆盖。若接管期间用户编辑了桌面设置，详情可解除本实例的接管并保留整套当前配置。写入前会再次比较受管值；GSettings 不提供比较并交换。Plasma 写入与遵守 Qt 锁的 KConfig 编辑器互斥。直接改文件的程序可以绕过该锁；两类后端在最后一次比较与发布之间均可能遇到外部并发写入。端口切换或还原中断后，下一次本地图形操作会依据日志和实际值判断可继续的操作。

Plasma 配置提交后，lazyclash 向当前用户的会话总线发送 KIO 5 的代理重载信号。配置和通知分别记录进度。若信号发送失败，下一次本地核对会重试。KF6 的网络路径取决于发行版的 Qt 与 libproxy 构建。应用能否跟随变化还取决于其代理实现，已经建立的连接可以继续使用原路径。[KDE 代理架构](https://github.com/KDE/kio-extras/blob/master/kcms/proxy/README.md)

## 内核生命周期

| 事件 | 桌面行为 |
| --- | --- |
| 从本地图形会话明确停止 | 确认内核停止后，恢复仍由本实例接管的桌面设置。再次启动需要手动打开已关闭的系统代理。 |
| 重启、修改混合端口或重新加载设置 | 本地重启及端口设置提交后核对端点。TUI 和 `status --json` 读取快照时，也会用实际端口校正仍匹配的接管记录。新监听暂时无法确认时显示不可用，仍可手动关闭。混合端口已配置时，[启动期间暂报的零端口](runtime-lifecycle.md#状态与管理事务)会保留接管记录。 |
| 从 SSH 停止、卸载或改端口 | 操作只影响内核。回到可管理的桌面读取状态后，确认停止或卸载就还原，确认新端口就更新。 |
| lazyclash 退出、崩溃，或内核异常退出 | 桌面配置会保留。systemd 或内置监护进程按其重试策略处理内核异常退出。恢复同一监听后，桌面应用可继续连接。下一次本地桌面快照处理已确认的停止、失败或端口变化。 |
| 系统重启 | 桌面数据库和归属记录都持久保存。登录后若内核已自启且端口相同，可继续使用；否则下一次可管理的桌面快照按实际状态还原或更新。 |

在没有本地 lazyclash 客户端观察的时段，旧代理可能继续指向尚未启动或已经停止的内核。桌面与内核分别提交；若内核变更已成功而桌面同步失败，界面保留内核的实际结果并显示桌面错误。

## 桌面与客户端支持

以下结果来自相应版本的真实桌面会话。每个客户端在同一进程中依次发起新连接，核对直连、代理 A、代理 B 和恢复直连。已建立的 TCP 流可能继续使用原路径。

| 桌面与验证环境 | 实际客户端与结果 |
| --- | --- |
| GNOME Wayland，Debian 12 arm64，GNOME Shell 43.9、foot | 同一个默认 GIO 客户端依次直连、走 A、走 B、恢复直连。自定义绕过与本机绕过在切换期间均保留。 |
| Plasma 5.27，Debian 12 arm64，X11 | KF5 KIO 和 Chromium 156 的已开窗口能跟随端口。该发行版的普通 Qt 5 Network 未链接 libproxy，单独的 QNetworkAccessManager 持续直连。 |
| Plasma 6.3，Debian 13 arm64，X11 | 使用 Qt 6.8.2、KF6 KIO 6.13 和 Chromium 156 分别验收。已有配置显式关闭时，三种客户端均能从直连切换到 A、B，再恢复直连。 |
| Cinnamon 6、MATE 1.26、Unity 7.7，Ubuntu 24.04 arm64，X11 | 各自的原生控制中心使用同一组 GSettings 键。三个会话中的 Firefox ESR 153 均跟随端口并恢复直连，在该发行版使用默认 GLibproxyResolver 的 GIO 客户端则保持直连。 |
| Budgie 10.9，Ubuntu 24.04 arm64，X11 | 会话声明 `Budgie:GNOME`。Firefox 和默认 GIO 客户端均跟随端口，原有的绕过项和外部修改保留。 |
| UKUI，Ubuntu 24.04 arm64，X11 | UKUI 控制中心 3.22 使用 GSettings。实际 UKUI、UKWM 和 xterm 会话中，Firefox 和 Chromium 均跟随端口。默认 GIO 客户端保持直连。[UKUI 控制中心](https://github.com/ukui/ukui-control-center/blob/6730b4605f16bc714288cc7c97b0da4425697257/plugins/network/proxy/proxy.cpp) |
| Pantheon，Fedora 43 arm64，Wayland | 在 Gala 8.4、Wingpanel 8.0 和 foot 中，默认 GIO 与 Firefox ESR 153 均跟随端口并恢复直连。已有绕过项和外部编辑保留。libproxy 0.5.12 的 FTP 解析始终为直连。此项覆盖 Pantheon 合成器及面板，未测试完整 elementary OS 发行版会话。[Pantheon 控制中心](https://github.com/elementary/switchboard-plug-network/blob/db01b23b98ee61a34861370e6c33f79f469d0bad/src/Widgets/Proxy/ProxyConfigurationPage.vala) |
| Deepin DDE 6.2.1，Arch Linux x86_64，X11 | LightDM、DDE Shell、KWin 和官方 Network1 插件中，Firefox 161 跟随端口并恢复直连。通过 DDE 接口在外部改写 HTTPS 并启用认证后，DDE 与 GNOME 视图均保留修改。Arch 原包缺少此插件时，只有可写 schema，开关隐藏。正向测试使用从上游源码构建的插件，未测试 Deepin 官方发行镜像。[DDE 网络服务](https://github.com/linuxdeepin/dde-network-core/blob/37be1be475c96a2178f8a4200343526565a80529/network-service-plugin/src/session/networkproxy.cpp) |

Plasma 有两个容易影响复测的初始条件。应用启动时若还没有 `kioslaverc`，部分客户端不会监视随后创建的文件，首次开启后需要重新打开应用。用户配置文件已存在、`ProxyType` 来自继承时，部分 KF6/Qt 客户端能从 A 切到 B，关闭后却仍缓存 B。首次接管创建的文件在安全删除后，Chromium 也可能保留旧路径。lazyclash 恢复原有的配置与继承关系；新连接仍走旧路径时，重新打开该应用。[libproxy KDE 配置读取实现](https://github.com/libproxy/libproxy/blob/main/src/backend/plugins/config-kde/config-kde.c)

### 核对流量路径

真实内核测试将源站绑定到客机的 IPv4 地址，核对本机路由后用独立路径标识请求。源站暂停响应时，测试在 Mihomo `/connections` 中匹配目的地址、目的端口和混合入站端口，随后校验源站响应。开启前和关闭后的直连请求也必须到达源站。

Fedora 43 的默认 `10-timeout-abort.conf` 属于系统级 unit drop-in，服务归属检查会拒绝附带该文件的 Mihomo unit。表中 Pantheon 客户端使用原桌面配置，真实内核验收在一次性客机上临时隔离了这个 drop-in。

端口由测试动态分配。部分 KDE 客户端在配置变更后的首个请求仍会失败或走旧路径，验收允许应用在六秒内用新请求重试，每次均重新校验流量去向。

核对混合端口时同时检查 Mihomo 的绑定地址及 LAN 访问规则，避免将同端口上的其他回环监听认成本实例。[Mihomo 运行配置](https://github.com/MetaCubeX/mihomo/blob/v1.19.33/hub/executor/executor.go#L122)

### 未提供开关的环境

| 桌面 | 接口与验证边界 |
| --- | --- |
| Xfce 4.18 | Xfsettingsd 管理桌面外观和输入等设置，未找到统一的桌面 HTTP/SOCKS 代理接口。在实际 Xfce 登录中写入已安装的 GNOME schema 后，默认 GIO 应用仍然直连，lazyclash 隐藏开关。[Xfce 设置组件](https://docs.xfce.org/xfce/xfce4-settings/start) |
| LXQt 1.4 | 会话管理器能保存启动环境。已经运行的进程保留各自的环境；在实际 LXQt 登录中改写 GNOME schema 后，默认客户端仍直连。lazyclash 保留独立的终端代理入口。[LXQt 会话环境](https://github.com/lxqt/lxqt-session/blob/master/README.md#environment-advanced) |
| COSMIC | 上游仍在跟踪全局代理设置，未找到桌面及运行中应用共同遵循的手动 HTTP/SOCKS 读写接口。此项为上游接口评估。[COSMIC 设置跟踪](https://github.com/pop-os/cosmic-settings/issues/1908) |
| LXDE、独立窗口管理器 | 未确认可同时设置代理、绕过并通知运行中应用的原生接口。程序不会从当前会话安装了哪些 GTK 或 Qt 库推断支持。 |

### 重跑验收

以下入口会修改当前账号的代理，请仅在一次性本地图形登录中运行。真实内核用例还会创建和清理独立命名的用户服务。

```sh
LAZYCLASH_TEST_DESKTOP_PROXY=session go test ./internal/proxy/sysproxy -run '^TestGnomeSessionIntegration$' -v
LAZYCLASH_TEST_DESKTOP_FIREFOX=/usr/bin/firefox go test ./internal/proxy/sysproxy -run '^TestDesktopFirefoxIntegration$' -v
LAZYCLASH_TEST_DESKTOP_PROXY=deepin-session go test ./internal/proxy/sysproxy -run '^TestDeepinSessionIntegration$' -v
LAZYCLASH_TEST_DESKTOP_PROXY=plasma6 go test ./internal/proxy/sysproxy -run '^TestPlasma(ClientIntegration|KConfigTransaction|FileRestoration)$' -v
LAZYCLASH_TEST_BROWSER_PROXY=kde go test ./internal/proxy/sysproxy -run '^TestChromiumClientIntegration$' -v
LAZYCLASH_TEST_DESKTOP_PROXY=session LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo go test ./internal/app -run '^TestLiveDesktopSystemProxy$' -v
LAZYCLASH_TEST_DESKTOP_TRAFFIC=1 LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo go test ./internal/app -run '^TestLiveDesktopProxyTraffic$' -v
```

Plasma 5 使用 `plasma5`。通过 `LAZYCLASH_TEST_KIO_CLIENT` 可让桌面测试使用与 Qt 主版本配套编译的 `internal/proxy/sysproxy/testdata/kio_client.cpp`；真实内核测试通过 `LAZYCLASH_TEST_DESKTOP_CLIENT` 选择同一客户端。Chromium 测试需要匹配的 ChromeDriver。真实内核测试也可以直接把 `LAZYCLASH_TEST_DESKTOP_CLIENT` 指向仓库中的 `internal/proxy/sysproxy/testdata/chromium_client.py` 或 `firefox_traffic.py` 的绝对路径。Firefox 使用内置 Marionette 并从 `LAZYCLASH_TEST_DESKTOP_FIREFOX` 读取浏览器路径。通过 `LAZYCLASH_TEST_CLIENT_START_ENABLED=1` 可单独复测应用在代理开启后启动的情形。

Firefox 测试要求客机将 `lc-desktop-origin.test` 和 `lc-desktop-bypass.test` 分别解析到 `127.0.0.2` 和 `127.0.0.3`。已知默认 GIO 持续直连的发行版用 `LAZYCLASH_TEST_GIO_STAYS_DIRECT=1` 断言该行为。仅 FTP 持续直连的环境用 `LAZYCLASH_TEST_GIO_FTP_DIRECT=1`。DDE 缺少服务时使用 `deepin-no-service` 验证开关隐藏。
