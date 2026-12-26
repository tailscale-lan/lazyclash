# Linux 内核、服务与 TUN 架构决策

> 本文保留设计与实验时的评估。现行行为以[权限边界](permissions.md)和[运行生命周期](runtime-lifecycle.md)为准。普通用户使用 UID 范围，root 的独立系统实例经确认使用整机范围。

2026-12-07 · 审计基线 `3db19e96928545557952219966137542cd32e78a` · 本文记录当时的候选方案和实施决策。

**决定采用单用户内核和按需网络辅助服务。** 每个登录 UID 管理一个普通权限 Mihomo。开启 TUN 时，由可信组件预建该实例可打开的 TUN 设备，管理宿主网络命名空间中的路由和入站过滤。Mihomo 按设备名接入，保持原服务、内核路径和控制 Socket。首版每个网络命名空间同时接受一个 lazyclash TUN，默认覆盖发起用户的本地流量。root 的管理身份和内核执行身份分开。

作出选择的实测依据有三项。文件 Capability 能在部分用户 manager 中生效，也允许获准用户在服务外启动同一带权内核。系统级 AmbientCapabilities 能把能力注入指定服务，但控制 API 仍可改变带权 Mihomo 的网络行为。第三条路径已经用零 Capability 的 Mihomo 实际转发 IPv4、IPv6 和 DNS，并由独立网络组件处理并发和内核退出。它使用户可以继续自由换用自定义内核，同时把管理员授权限定在约定的流量和资源操作上。**架构采用这条路径，发布须满足文末的故障和安全验收。** [实验、命令及逐项结果](linux-tun-experiments-2026-12-07.md)

文中 **实机** 表示本次 Linux 观测，**源码** 表示检查了指定实现，**模拟** 表示断言来自假服务或合成测试，**设计** 表示尚待产品实现或验证。表中的工期和维护判断均为设计判断。

## 审计基线的实现

| 入口或状态 | 实际调用链及所有权（源码） |
| --- | --- |
| 识别实例 | `internal/cli/localization.go`、`internal/app/app.go` 的 `New`、`internal/store/store.go` 的 `HomeForService`、`internal/service/systemd.go` 的 `CurrentScope/New`。Linux EUID 0 选系统 manager 和 `/var/lib/lazyclash/<service-name>`，默认名 `lazyclash-mihomo`，忽略继承的用户服务名及数据环境。普通用户依次采用显式实验目录、`LAZYCLASH_HOME`、`XDG_DATA_HOME/lazyclash` 或 `$HOME/.local/share/lazyclash`。用户 unit 目录另取 `XDG_CONFIG_HOME/systemd/user` 或 `~/.config/systemd/user`。同 UID 默认共享磁盘锁和 manager，环境覆盖可以改变定位。 |
| 选择托管 | `app.coreManagerName` 优先读取 `installation/instance.json` 的安装 ID 和 backend，首次由 `/run/systemd/system` 决定。系统以 systemd 引导、用户总线发生故障时会报错。无 systemd 才选择 builtin。 |
| 安装与版本 | CLI `internal/cli/install.go` 和 TUI `internal/tui/inline_install_job.go` 进入 `app.PrepareInstall → InstallCore`。`internal/mihomo/release/` 解析版本、渠道和资产。`internal/app/install.go` 暂存下载或本地内核，验证 `-v` 和配置，生成配置代次及安装记录，再注册服务。`internal/mihomo/executable{,_linux}.go` 在执行前拒绝 setuid、setgid、文件 Capability。root 路径的版本探测先使用受保护的临时副本，再降身份执行。已安装文件的 SHA256 能检测内容变化，管理员信任供应者另需独立来源。 |
| 文件与更新 | `internal/app/installation.go` 的 `paths/loadGeneration/writeGeneration` 维护 `installation/mihomo`、`current → generations/g-…` 和稳定的 `runtime`。所选代次保存 manifest 和 YAML 摘要、binary SHA、版本及应用的配置。`internal/app/core_update.go` 的 `CheckUpdate/UpgradeCore` 复核已读计划。`internal/app/core.go` 的 `replaceCoreLocked/recoverCore` 管理暂存文件、旧 inode 备份、切换代次、需要时重启及恢复。普通安装/替换可以使运行中和磁盘版本暂时不同，运行版读取受管进程 API。 |
| 卸载 | `internal/app/removal.go` 要求内核停止、取消自启，校验 unit、Socket 及安装树归属后移除注册与已知安装内容，保留用户订阅与偏好。它会保护发生变化的文件。root 安装还复制一份受保护的 **lazyclash 管理程序**用于生命周期调用。正常安装中每个实例只有一份权威 Mihomo。 |
| systemd | `internal/service/systemd.go` 的 `content/Verify/InspectProcess/Action/SetEnabled`。用户 unit 执行 `mihomo -d <installation/runtime> -f <installation/current/config.yaml>`，`Type=exec`、`UMask=0077`、`NoNewPrivileges=true`、`Restart=on-failure`、2 秒重试、60 秒内最多 5 次，目标 `default.target`。标准输出和错误为 null。系统 unit 属于 `multi-user.target`，使用 `lc-<服务名摘要>` 专用 nologin 账户，`ProtectSystem=strict`、`ProtectHome=true`，只开放 runtime 写入。普通系统代理能力集为空，启用 TUN 时允许 ADMIN、RAW。带 `+` 前缀的 prepare/ready/cleanup 分别在 ExecStartPre/Post、ExecStopPost 调用受保护管理程序。 |
| builtin | `internal/service/builtin*.go`、`core_launch_linux.go`、`internal/cli/lifecycle.go`。注册在 `builtin-service/registration.json`，状态在同目录 `state.json`。Start 创建本实例的脱离终端监护进程，等待已验证的子进程 exec Mihomo。用 PID、启动时间、命名空间、启动令牌和 pidfd 管理进程。失败退避、限流，Stop 记录停止意图并结束监护。root 后端还隔离挂载、降 UID/GID 和能力。builtin 不提供开机自启。 |
| 运行、停止、自启 | `internal/app/runtime.go`、`state.go`、`snapshot.go` 与 `recovery.go`。操作拿实例锁，核对 unit 和代次、检查端口、发起服务动作、等待 API/代理就绪，保存期望状态和运行结果。`runtime-state.json` 记录意图，`stop-intent.json` 使恢复尊重用户停止请求。systemd 事实来自 MainPID、启动戳、ActiveState、Result 和 UnitFileState。普通 Start 当前也调用 `CheckPersistent`。实机在已有 SSH 用户 manager、`Linger=no` 时失败。这是免管理员使用普通代理的实际缺口。 |
| TUN | `internal/tui/tun.go`、`network_tun_config.go` → `internal/app/capabilities.go`、`tun.go:SetTUN`。当前只有 root 管理的实例能启用。`internal/mihomo/tun.go:WithTUN` 固定 mixed、双栈、MTU 1500、strict/auto-route、auto-detect、关闭 auto-redirect、TUN 内 DNS 劫持，以及从服务名导出的接口、表和规则段。`SetTUN` 校验并预备 GEO/代次，写 `apply-pending.json`，停止活动服务，改 unit 或 builtin 策略，切代次，再启动和验真。停止的服务只保存策略。失败调用恢复流程。 |
| 全局网络所有权 | `internal/service/tun/` 的 `CheckConflict/Prepare/Ready/Cleanup` 使用 `/run/lazyclash` 的锁和 `netns-<inode>.json`，记录安装 ID、调用 ID、接口索引与别名、双栈规则/路由。现实现预检甚至会拒绝已有其他 TUN 设备。启动后核对接口与路由并等待 API，停止或异常后按记录回收，对不认识的资源保留现场。当前只服务 root 模型，记录形状与原生 auto-route 的具体规则绑定。 |
| API、日志及终端 | `internal/mihomo/listeners.go` 生成 `external-controller-unix: control.sock`，`internal/app/listeners.go` 和 `runtime.go` 核对 Socket 归属及活跃服务 PID，`socket_peer_linux.go` 读取 `SO_PEERCRED`。`controller_transport.go` 直拨私有 Unix Socket，无 bearer，TCP 控制面可另配认证。日志等通过 API 流读取，systemd journal 可看服务退出原因。`internal/tui/profile_editor.go` 已用 `tea.ExecProcess`，`network_manual.go` 已用 `tea.Exec`，TUN 入口目前仅有确认弹窗。 |

**实机**　A、B、无 sudo 用户及 root 可同时运行各自实例。默认 mixed 端口 7897 会冲突，改端口后 A 换版和卸载时其他三个 PID 均保持。B 不能打开 A 的私有 Socket，能在 loopback 上完成 A 默认代理的匿名 SOCKS 握手。`sudo lazyclash` 与 root SSH 指向同一 root 实例。普通用户继承他人 HOME/XDG 时实测权限错误。可写的自定义 XDG 路径仍能产生同 UID 多套数据的可能。产品应在正常入口固定每 UID 的安装归属，保留显式隔离的测试入口，探测到既有实例与环境冲突时报告原路径。

**源码、模拟**　保存的 TUN 期望、运行 API、OS 路由和服务 PID 描述不同事实，值得分别读取。当前 manifest、生成 YAML、unit 能力和 builtin 注册又同时编码 TUN 布尔值，导致切换时必须跨文件重写。应复用安装代次、快照、Socket 对端校验和事务恢复，解除“内核具备权限”与“本次是否导流”的耦合。现有 `internal/app/tun_test.go` 的失败回滚、`internal/service/tun_test.go` 的陌生规则保护属于模拟证据。已有发行包的真实崩溃和交接测试另列在实验记录。[现有验证入口](verification.md)

## 方案取舍

| 维度 | A 用户 unit + 文件 Capability | B 授权后迁移内核到系统 unit | C 全部使用系统 unit | D 通用特权 Helper | 采用的网络专用 Helper |
| --- | --- | --- | --- | --- | --- |
| 普通代理、无 sudo、每 UID 独立 | 可以 | 可以 | 每 UID 可独立，但全新主机需管理员预置，淘汰默认方案 | 可以，取决于是否强制安装服务 | 普通代理直接用用户 manager 或 builtin |
| 首次、再次开关 | sudo 部署可信 inode，改 unit 的 NNP 策略并重启。之后可 PATCH | sudo 部署、切托管、就绪后再 PATCH | 预装后与 B 类似 | 取决于协议与内核托管方式 | sudo 授权网络资源，兼容的运行内核直接热接入。之后经私有 Socket 热切换 |
| 能力和攻击面 | 执行受保护 inode 即授能。参数、配置、API 和服务外运行都可影响主机网络 | 服务执行上下文授能，普通直接执行无能力。同 UID 的配置和 API 仍指挥带权内核 | 与 B 类似 | 安装、更新、进程控制、配置和 IPC 都可能进入高权边界 | Mihomo 与自定义内核持零网络管理权限。小型固定策略组件持 NET_ADMIN。TUN 队列仍能注入包，需内核侧入站过滤 |
| 多用户协调及撤销 | 用户态锁只能约束配合的进程。去掉 xattr 不回收现有进程能力 | 受管 unit 适合注册和清理。若 TUN 关闭时有带权内核可用 API 重开，仅靠启动钩子仍有空窗 | 同 B | 全局服务可仲裁，但要隔离账号和管理接口 | 按 netns 全局占用，从准备到清理持有，一次只给一个实例配置宿主路由 |
| 单/双内核、升级回滚 | 可单份。授权期写保护目录，升级需提权/重新验源和设 xattr | 可单份。部署和撤销时需切路径，授权期升级需可信发布 | 可单份。每用户换版仍要受保护发布 | 取决于部署协议，副本同步常见 | 全程单份权威安装，同一用户换版不触碰系统网络授权 |
| 迁移和服务管理权 | 同一用户 unit，必须处理旧进程和路径 | 两个 manager 的启停、自启、失败补偿。需 Polkit、窄 sudo 入口或控制代理 | 无迁移但所有用户需要系统控制授权 | Helper 要实现同等权限检查 | 原核心 manager 继续管理内核。普通用户只访问自己获准的网络 Socket |
| 持久、SSH、自启 | SSH 可用。用户 manager、linger、文件 xattr、nosuid、NNP、bounding set 都有影响 | 无需桌面。系统启动早于用户登录，也可能早于家目录解锁 | 同 B | SSH 需要无桌面认证途径，守护程序需自行托管 | systemd 保留监听 Socket，工作进程只在准备、活动和清理期间存在。会话启动和开机驻留分别处理 |
| 实现与长期开销（设计） | 初期代码最少，执行面和环境分支持续存在 | 服务迁移、受保护发布与管理授权成本最高之一 | 依赖系统安装，维护组织部署才有价值 | 常驻通用接口与内核生命周期重复，审计面最大 | 新增双栈路由、过滤、崩溃清理及少量 IPC，成本集中在 Linux 网络层。复用已有内核、服务和配置代码 |
| 结论 | 在已信任用户可管理全机网络的机器上可行。本产品默认的单用户授权边界排除该选项 | 实机可行。仅在产品明确允许该用户控制主机网络、需要任意原生 TUN 配置时重新评估 | 普通代理免管理员是硬约束。预配置组织部署暂不新增 | 通用常驻特权进程缺少足够收益 | 选定。允许授权用户处理本 UID 的代理流量，宿主路由变更由固定策略控制 |

**设计**　A、B 均可把单一权威文件从用户目录交接到 `/var/lib/lazyclash/cores/<uid>/`。先在目标文件系统暂存、由管理员独立验证内容、原子发布，保留旧 inode 至就绪。授权期内普通代理也从受保护安装运行，撤权前将同一摘要以普通文件发布回用户目录。跨文件系统和两个 manager 之间都需要日志及补偿。两个长期权威版本没有必要。保留下载缓存或事务备份也不应产生第二个“已安装版本”。双副本只在需要同时提供可独立变更的普通构建和冻结的管理员批准构建时有实义，这会引入用户已升级而 TUN 仍运行旧版本的产品状态。

**设计**　采用方案按安装路径、digest、版本描述“已安装”，按 manager 的 PID/启动戳、已打开的可执行 inode 和经校验的 `/version` 描述“正在运行”。不同则呈现待重启。File Capability 路径需要禁用的安全检查，在此方案中可以继续使用。管理员批准辅助程序的来源和版本，用户负责其普通 Mihomo，包括自定义构建。未经兼容性验证的自定义构建仍可作普通代理。

## 目标目录与启动契约

```text
用户数据目录/lazyclash/
  installation/{instance.json,mihomo,current,generations/,runtime/control.sock}
  configuration/library.json …  订阅与配置库
  runtime-state.json …          用户意图和应用事务
/var/lib/lazyclash/<root服务名>/   UID 0 自有安装，使用独立执行账户
/usr/libexec/lazyclash-tun        管理员保护的有限操作辅助程序
/etc/lazyclash/tun-grants/<uid>   root 管理的授权身份、范围及授权代次
/run/lazyclash-tun/control/      root 可写，<uid>.sock 归获准调用方，0600
/run/lazyclash-tun/state/        只允许可信网络组件写入，按 netns 记录所有权
```

**设计**　systemd 的普通内核 unit 保留直接执行、`NoNewPrivileges=yes`、`UMask=0077`、受控环境和用户 `default.target`。root 的内核继续使用系统 unit 的专用非 root UID、空 bounding/ambient set、只读安装和可写 runtime。普通用户只要求有效登录会话即可 Start。需要越过最后一次登出或无人登录时开机启动，才检查 linger，并在 TUI 内按需发起原生授权。无权限时仍能在当前会话运行。内核的开机意图与网络授权 Socket 的启用各有独立含义。

以下为拟实施的 systemd 单元。实验用 `NetworkNamespacePath` 将工作进程放入实验网络，正式版使用目标宿主命名空间。helper 的绝对路径和参数为内部接口。

```ini
# lazyclash-tun@.socket
[Socket]
ListenStream=/run/lazyclash-tun/control/%i.sock
SocketUser=%i
SocketMode=0600
RemoveOnStop=yes

[Install]
WantedBy=sockets.target
```

```ini
# lazyclash-tun@.service
[Service]
Type=exec
User=lazyclash-net
Group=lazyclash-net
UMask=0077
ExecStart=/usr/libexec/lazyclash-tun serve %i
ExecStopPost=/usr/libexec/lazyclash-tun cleanup %i
CapabilityBoundingSet=CAP_NET_ADMIN
AmbientCapabilities=CAP_NET_ADMIN
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ReadWritePaths=/run/lazyclash-tun/state
DevicePolicy=closed
DeviceAllow=/dev/net/tun rw
RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6
```

**实机、设计**　`Accept=no` 使用 systemd 默认行为。监听 FD 激活受限工作进程，`accept` 后读取每条连接的 `SO_PEERCRED`。验证 UID、当前授权代次和账户绑定，以受保护记录确定资源。进程仅接受准备、提交、查询、释放，绑定本次操作与实例标识，返回已观测状态。重复请求应幂等，准备超时或内核退出自动清理。实验验证了模板 socket、对端身份、非 root NET_ADMIN、并发和退出。上面的设备白名单、完整恢复钩子与生产协议需联合验收。

**设计**　首次授权由 TUI 用 `tea.ExecProcess` 启动系统绝对路径的 sudo 和可信安装/授权入口。辅助程序及所有父目录由管理员保护。已有包安装可直接使用，纯用户解压安装应由 TUI 调用发行版受信任的软件包安装入口，再授权本 UID。当前仓库只提供用户安装脚本，可信 helper 的分发是发布依赖。不得把用户目录的可执行程序或用户选定的下载镜像作为 root 信任根。身份取自真正 sudo 边界产生的调用者信息并核对 NSS。root 直接管理时明确使用 UID 0。服务进程始终依据 Socket 凭据，拒绝用户提供目标 UID、可执行路径、YAML、命令行、设备名或任意网络规则。

**设计**　无 systemd 的普通内核复用 builtin。在没有 socket activation 的系统上，授权时可安装仅匹配受保护 helper 固定入口、禁用传参的按用户 sudoers 项。由不持特权的实例监护程序用 `sudo -n` 拉起同一网络工作进程，绑定调用 UID，准备失败或关闭后退出。这个后端必须验收调用者身份、连接失效、内核和监护双崩溃及取消授权。已有 builtin 的 root 网络能力与新普通用户授权路径分别验收。普通代理不依赖 sudo、Polkit 或网络组件。

## TUN 资源、配置与安全边界

**实机、源码**　受限组件先创建持久 TUN，owner 为**内核执行 UID**，设置 MTU、IPv4/IPv6 地址、接口别名和过滤。Mihomo 在零能力下打开 `/dev/net/tun`，按名称附着到已授权设备。sing-tun 的 Linux 实现遇到无权改 MTU 时结束该配置分支，留给管理员已设好的接口参数。这里无需传递数字 FD。FD 路径虽然存在，但 FD 属于进程、listener 关闭会关闭它，需要额外的生命周期设计。目标配置示例基于实测的 gVisor 路径，设备名、地址和生成的策略由实例管理器匹配。

```yaml
ipv6: true
tun:
  enable: true
  device: lcowned
  stack: gvisor
  mtu: 1500
  auto-route: false
  auto-redirect: false
  auto-detect-interface: true
  inet6-address: ["fdfe:dcba:9876::1/126"]
  dns-mode: disabled
  dns-hijack: ["any:53", "tcp://any:53"]
```

IPv4 实验使用内核默认 TUN 网段 `198.18.0.1/30`。须从所选版本和实际配置确认两侧地址，碰到已占用的网段、表、优先级、zone 或接口应报告冲突。用户态 DNS 另需启用且具有可用上游。保持系统 resolver 配置，展示作用范围。访问 `127.0.0.53` 的本地 stub 和独立 resolver 服务发出的上游流量可能使用其他 UID。DoH/DoT 不属于端口 53 劫持。普通代理的 loopback 监听在同一 netns 对其他用户可达，私有控制 Socket 要靠父目录权限限制。多用户部署需提供代理认证、独立端口和安全的冲突提示。

**设计，经实机验证主要路径**　宿主组件只为本机发起、匹配授权流量 UID 的新路由选择导流。普通用户默认该 UID。root 默认为 UID 0，TUI 须点明系统中所有 UID 0 守护进程也在范围内。全机模式只对 root 另行明确确认。连接来自其他 netns、转发流量、系统 DNS 和防火墙既有策略各有边界。保留当前 root 主机模式的验收作为独立用例。首版关闭 auto-redirect 和通配转发，按用户授权无需交出 nft 规则的编辑权。

**设计**　用户可通过自己的程序或 Mihomo 配置接管属于自己的 TUN 队列。TUN 可向内核送包，所以仅检查 owner 或限制出站 UID 不足以隔离其他用户。生产工作进程必须在创建可由用户打开的设备之前，按预留接口名安装入站和转发保护。随后配置专属 conntrack zone，仅将该 UID 发往 TUN 的受管出站流量放入其中。由 TUN 回到主机的输入仅放行该 zone 已建立流的回复，阻断其他输入和转发。路由源地址、优先级和四层连接的影响见实验。须防止其他宿主规则复用同一 zone、重定向改变选路、IPv6 扩展头或意外转发放宽范围。功能探针验证了正常回复计数。对不可信本机用户的完整隔离尚需专项验收，能力缺失或规则无法装载时保持普通代理。

**设计**　全局锁与授权是两个机制。可信组件在同一 netns 内持有独占锁，并在创建第一项资源前记录实例、授权代次、boot ID、netns inode 和调用 ID。准备过滤和设备 → 确认监听附着 → 发布双栈规则 → 用 API、rtnetlink 和数据面验证。清理先退出导流，再删除本次接口/路由，最后撤入站过滤。接口索引、别名、表、每条规则及 nft 对象均须与记录匹配。新任务遇到残留先核对旧调用、进程及资源。发现不一致时保留诊断和陌生资源。工作进程的崩溃由 systemd 清理钩子在同一锁下恢复。即使另一个实例先获得锁也必须先处理未完成记录。不要仅依赖内存锁或 `carrier`：可信监护还要跟踪经核验的核心进程生命周期，例如 pidfd。其他网络管理软件不受此锁约束。

**设计**　授权记录和生命周期日志使用固定目录 FD、拒绝链接的相对访问、普通文件检查、原子发布和 fsync。特权路径从不跟随用户目录的 `current`，也不替用户创建或覆盖配置。网络账户只读管理员授权，只写其私有状态区。对端 UID 外，持久授权还要绑定账号身份和授权代次，新建账号不能仅凭复用 UID 继承权限。可绑定独立随机凭证（管理程序保存摘要，首次授权在用户私有存储交付），配合删号撤权和过期重验。原账号名、家目录、凭证同时被原样保留时需管理员撤权，Linux 数字 UID 本身无法区分这类重建。root 对本机的既有管理能力在威胁模型之外。

### 特权入口的信任边界

| 输入或主体 | 需要防守的位置（设计） |
| --- | --- |
| 普通用户、下载镜像、自定义 Mihomo | 用户可编辑配置、换二进制、启动额外进程、控制自己的 API。A 把文件能力授给所有允许的执行方式。B 把能力授给 unit，仍需将可热改的网络策略视为管理员委托。若要求某些策略不可由用户更改，需要在内核外约束。网络专用方案接受用户处理其被导流的数据，不信任其配置来决定宿主路由。 |
| 安装器、可执行文件和父目录 | A/B 如部署受保护核心，按打开的 FD 在受保护文件系统暂存，用独立受信发布元数据验证摘要后再设属主、ACL、xattr 和原子发布。不能先检查用户路径，再按同一路径以 root 打开或执行。自定义带权核心必须由管理员单独审阅并按摘要批准，不能沿用旧路径的信任。所选方案将这项供应链责任缩小到固定辅助程序。 |
| 配置、API、环境、外部资源 | 核心可使用 provider、GEO 和订阅。下载与配置解析继续留在用户身份。系统辅助程序不加载用户插件、库、代理地址、配置和 URL。固定可执行路径、参数和环境，任何用户提供的路径或符号链接均不作为特权写入目标。A/B 的系统 unit 即使用保护目录，也须考虑受控环境变量、网络控制 API、运行时可写目录和用户自选出站配置。 |
| 另一 UID、过期授权或重放请求 | peer UID、授权记录、实例代次、预备令牌和被观察的网络资源同时核对。工作协议不暴露 systemctl、shell 或任意命令代理。撤权与 prepare/commit 共用授权锁。普通用户的实例锁、Mihomo 的 include-uid 和可修改的配置仅用于协调或选择流量。 |
| TUN 使用者和主机其他服务 | 持有队列即拥有包的读写能力。工作进程创建接口前先建立保护，清除接口及所有附着后才移除保护。已存在的 VPN 或防火墙占用、部分规则安装失败或资源身份不符时拒绝发布新导流。工作进程本身持宿主 NET_ADMIN，属于必须维护和审计的可信计算基。 |

## 用户操作与状态转换

| 操作 | 管理及界面行为（设计） |
| --- | --- |
| 普通用户首次开启 | 读取受管 PID 的身份、能力、API、网络授权及资源占用。零能力是所选模型的正常状态。弹窗说明所选 UID、DNS 范围、中断可能性及获准操作，默认聚焦“取消”，右侧“授权并开启”。通过原终端 sudo，返回后复查账号、实例、PID、授权及期望版本。准备网络，PATCH，核对 `GET /configs`、接口附着、路由/过滤及探针，再提交期望代次。具备条件时第一次也可热开。 |
| 已授权再次开启 | 获取本 UID 工作进程、网络锁和准备令牌。接口/过滤准备好后热接入，验真再提交。占用者存在则展示实例和状态，不停止另一用户。已开启的重复操作只验证，显示结果。 |
| 关闭 | 先撤导流，PATCH 关闭监听，核对资源释放、新连接走原路径，然后记录关闭。授权可保留。空闲时只剩受保护的授权记录和监听 Socket，Mihomo 一直是普通权限。 |
| 撤销 | 设置页显示授权范围、使用中状态和“撤销授权”。确认默认聚焦取消。冻结新操作，停导流、清工作进程，禁用并移除本 UID socket 或窄 sudo 项，撤销凭证并核对实际资源。用户可请求撤自己的授权，系统写操作由可信入口完成。其他用户或 root 明确管理的撤销须校验身份。 |
| 升级/自定义替换 | 保持单一内核发布事务。审查候选版本、架构、摘要和普通权限下的配置/兼容性。活动实例先释放租约，换 inode 后按原意图重启，在新 PID 上重新热接入。失败恢复先前二进制、代次与运行意图，复核实际网络。缺少接口兼容性的自定义版本应明确报告，允许普通代理。 |
| 卸载 | 停止、移除自启和本 UID 网络授权，核对后台资源，再按现有删除守卫移除内核注册和安装。保留订阅、配置偏好。其他用户的版本和会话不参与。 |
| root | `sudo lazyclash` 和直接 root 登录均操作 UID 0 的独立实例。设置、换版、卸载与其他用户共用应用事务。网络设备 owner 是专用核心账户，路由 selector 是 0，两者必须分别传递。root 可直接调用可信授权入口。开关走相同的验证和清理。若 worker 的 bounding set、设备或 LSM 禁止创建 TUN，展示实际诊断并保持普通代理。 |

**设计**　TUI 用独立字段显示授权、期望开关、受管进程、监听和实际导流。呈现未授权、等待原生认证、正在准备、正在验证、已启用、已授权未启用、被其他实例占用，以及恢复待处理。sudo 返回 0 只触发重新读取状态。失败、Ctrl+C、SSH 断开都应由系统授权事务和网络准备超时收尾。后台刷新用操作代次丢弃旧结果，返回时保留原页面、滚动和开关焦点。设置页只需状态及撤销入口，申请由第一次操作开关触发。保留现有按钮阅读顺序及正反向 Tab。无需新增面向用户的 CLI 命令。

**设计**　将期望写入配置代次，但启动时采用普通代理基线，在新 PID 和私有 API 就绪后由实例生命周期重新应用期望。重启/登出后的恢复不能依赖 TUI 仍在场。管理事务在涉及 root 网络和用户磁盘时以可恢复日志、操作 ID、超时和补偿实现。PATCH 成功但 OS 失败时撤规则，偿还准备资源，恢复旧期望或显示恢复待处理。UI 只能在已核实的导流状态上显示“已启用”。

## 实施顺序与验收

1. **身份和生命周期**。在 `internal/app` 固化 ownerUID、coreUID、安装 ID、backend 和期望开关的职责。解除一般 Start 的 linger 门槛，保留自启的独立检查。测试伪 HOME/XDG、UID 0、四个账号、多终端和加密家目录延迟可用。
2. **先交付网络资源的独立验证**。在 `internal/service` 提取 netns 锁、资源身份和清理记录。单独的受保护入口只执行固定网络动作。实现 IPv4/IPv6 源选择、zone 隔离、双栈部分成功回滚。每个阶段注入工作进程 SIGKILL、服务重启及主机重启，验证陌生资源不受影响。验证锁争用、提交前掉线、授权和撤销并发、root 专用执行身份及相同 UID 复用。
3. **接入控制 API**。`internal/mihomo` 增加最小 TUN PATCH 和读回。`internal/app` 负责配置代次、DNS 策略、热切换和探测。比较 v1.19.33、v1.19.34 和自定义核心，覆盖进程更换、状态回滚、旧连接、IPv6、TCP/UDP DNS、系统 stub 与代理认证。测试分开记录 API 与实际流量。
4. **接入两种托管与 TUI**。`internal/service/systemd.go` 持有核心的启动/停止职责，builtin 复用相同应用协议。`internal/tui` 复用现有弹窗和 ExecProcess，实测 80×24 SSH、窄屏、缓存凭据、无 sudo、认证错误、Ctrl+C、断连与焦点。设置页展示撤权。加入受信分发、升级和移除辅助程序的发行包验收。
5. **上线门槛**。验证 helper 自身被 SIGKILL、UID/zone 重用、跨 UID 异常入站、已有 nft/firewalld 规则共存、切换默认出口、多网卡、旧 Linux/LSM、IPv6 不可用、无 systemd 上的按需授权及真实交互式密码成功。实验限定在独立 ARM64 Linux，具体覆盖和未验证项见实验记录。任何必要边界无法建立时，保留可运行的普通代理，并报告具体原因。
