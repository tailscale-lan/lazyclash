# Linux TUN 实验记录

> 本文保留设计与实验时的评估。现行行为以[权限边界](permissions.md)和[运行生命周期](runtime-lifecycle.md)为准。普通用户使用 UID 范围，root 的独立系统实例经确认使用整机范围。

2026-12-07 · [架构决策、目标配置和实施流程](linux-tun-architecture-2026-12-07.md)

以下数值来自本次测试。**实机**包括在 Linux 内核上执行的最小 Demo。特定 Demo 的成功与整个产品的集成验收分开记录。本文只使用实验地址、受控服务和摘要。

## 环境与测量口径

| 项目 | 实际环境 |
| --- | --- |
| 主实验 | 新建 `orb create --isolated --user lca debian:12 lc-tun-research-1207`，Debian 12 arm64，`7.2.12-orbstack-00394-gbecdd6130068`，PID 1 为 systemd 252.39。btrfs，`/dev/net/tun` 字符设备 10:200，具备 user manager、sudo、iproute2、nftables、POSIX ACL 和 OpenSSH |
| 第二环境 | 单独新建 Alpine 3.23.8 arm64，PID 1 为 init，使用 lazyclash builtin 后端。两台机器由 OrbStack 提供 Linux 内核，不能据此推及不同内核及 LSM 策略 |
| 源码与内核 | lazyclash `3db19e96928545557952219966137542cd32e78a`。v1.19.32 和 v1.19.33 来自项目已有 Linux 实验资产，分别用于换版和当前发行包验收。主要能力矩阵和代理连接实验用官方 stable v1.19.34（另以 v1.19.33 验证 root 分离身份），v1.19.34 commit `0455d0d28c4526937380505153e65a843d8612e8`，sing-tun v0.4.29 `e454d9c11e5a41ee348dd22fda93e9bb441ea2d8` |
| 完整性 | v1.19.34 arm64 压缩包 SHA256 `daaf78a6240a282cdfd75bcbf98fe321f6bd52765cc29e79f344191198f0b50f`，解压文件 `022da41e03ce70641a2f50c485b4f69ade8f1c7aeeece2cf1ec45c614a029441`。第一次传输中断，发现两端摘要不一致后重新完整传输，并重跑角色、Capability 和 TUN 相关基线。这里列的是复测结果。摘要是实验标识。上游发布者签名验证未包含在这一步 |
| 网络与恢复 | 管理经 Orb 控制通道。数据实验在 `plane` 和 `witness` 两个独立 netns 用 veth 直连，只在 witness 内提供双栈 HTTP、TCP/UDP DNS。SSH 交互使用 VM 内 `127.0.0.1:22077` 的真实 OpenSSH。项目原有 host TUN 测试只在新 VM 本身运行。每项比较 `ip -4/-6 rule`、专用路由表、接口和 `nft list tables`，重要用例另查规则计数及实际请求 |
| systemd 特例 | 初测在 unit 写 `NoNewPrivileges=yes` 后仍读到 `/proc/PID/status NoNewPrivs: 0`。定位到 OrbStack 生成的 `/run/systemd/system/service.d/zzz-lxc-service.conf`，其中设置 `NoNewPrivileges=no`。只在新 VM 暂存该文件及其生成器并 daemon-reload，进程变为 1。用户 manager 的能力单独采样。这个差异说明验收应读取实际进程和有效 drop-in |

双栈探针使用三个目标。`198.51.100.99` 和 `2001:db8:77::99` 的 HTTP 服务直连返回 200，Mihomo 遇到相应 `IP-CIDR/IP-CIDR6,REJECT,no-resolve` 规则则在 HTTP 状态行前关闭。`.98/::98` 通过 DIRECT 应返回 200。对 `.53/::53` 请求实验名称 `lc.test`，见证 DNS 回 `192.0.2.53`，TUN 内 Mihomo 的 hosts 回 `192.0.2.77`。因此“经过 TUN”可用真实服务的差异来判断。实验脚本解析空状态行记录为 `IndexError`，下文称为“无 HTTP 状态行”。

## 四种身份与已有产品

**实机**　按当前命令名复现时使用 `lazyclash core install --bin <所选版本>`、`core start`、`status --json`，通过已有 `scripts/fixture` 的设置用例改互不冲突的监听端口。测试中为 A、B 和无 sudo 账号预先启用 linger，用新账号另测不启用 linger 的行为。源码中的管理接口和真实 systemd 均参与这组测试。

| 管理者 | 普通代理运行 EUID/EGID | 权威路径前缀 | 复测时的版本、PID、mixed 端口 |
| --- | --- | --- | --- |
| A，labalpha | 1000/1000 | `/home/labalpha/.local/share/lazyclash/installation` | v1.19.32，5235，7897 |
| B，labbeta | 1001/1001 | `/home/labbeta/.local/share/lazyclash/installation` | v1.19.33，5477，17882 |
| root | 专用账户 999/995 | `/var/lib/lazyclash/lazyclash-mihomo/installation` | v1.19.34，5683，17883 |
| 无 sudo 的 labplain | 1002/1002 | `/home/labplain/.local/share/lazyclash/installation` | v1.19.34，5836，17884 |

- 四个 Mihomo 的 `CapEff=0`。普通用户的 `CapBnd=000001ffffffffff`，root 实例的非 root 核心 `CapBnd=0`。初始 B 与 A 争用默认端口时收到 `local tcp port 127.0.0.1:7897 is unavailable (address already in use)`。
- A 通过已有本地升级夹具走升级用例，从 v1.19.32 升至 v1.19.34，PID 变为 6242。A 停止并卸载后 PID 为 0。B、root 和无 sudo 用户的 PID、版本和 Socket 全程不变。
- 两次独立的 B SSH 登录都得到 PID 5477 和相同的 `installation/runtime/control.sock`。B 用 `curl --unix-socket` 访问 A 失败，退出码 7。B 对 A 的 loopback mixed 端口完成 SOCKS5 握手，返回 `05 00`。
- 直接 root SSH、普通测试管理员经真正的 sudo、root 携带 A 的 HOME、XDG、LAZYCLASH_HOME、服务名和 SUDO_UID，均得到 PID 5683 和相同的 root Socket。B 携带 A 的 HOME/XDG 则得到 `permission denied`。生产目录之外、可被同 UID 写入的多个 XDG 根仍属设计问题。
- 另一个无 sudo 账号 1004 经 OpenSSH 已获得可用 user manager。`loginctl show-user` 为 `Linger=no`，安装成功，普通 Start 被当前应用的持久化检查拒绝。不能把“需要启用 linger 才能开机驻留”作为一般代理的启动条件。
- 实际重新启动专用 Debian VM 前，为 B 的 user unit 和 root 的 system unit 启用自启。重启后 B 的 `Sessions=` 为空、`Linger=yes`，两个 unit 均 active、InvocationID 均变化，私有 API 分别返回 v1.19.33 和 v1.19.34。这是当前核心服务的无人登录启动验证。
- Alpine 的独立普通用户 1000 安装并启动 v1.19.34，真实状态为 `Built-in supervisor`、core PID 561、supervisor PID 549。SIGKILL 内核后同一 supervisor 拉起 PID 654。应用报告开机自启不支持。

## 文件能力、Ambient 和 UID 0

以下表的十六进制位省略前导零。`1000` 表示 NET_ADMIN，`2000` 表示 NET_RAW，`3000` 表示两者。四个 UID/GID 字段在对应进程均一致。每行有实际 `/proc/PID/status` 采样。

| 实际启动上下文 | UID/GID | CapInh | CapPrm | CapEff | CapBnd | CapAmb | NNP | 结果 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| user manager 自身 | 1000/1000 | 0 | 0 | 0 | 1ffffffffff | 0 | 0 | 可以继承的上界包含 ADMIN |
| A，文件 ADMIN，用户 unit 开 NNP | 1000/1000 | 0 | 0 | 0 | 1ffffffffff | 0 | 1 | 无新 TUN |
| A，文件 ADMIN，用户 unit 关 NNP | 1000/1000 | 0 | 1000 | 1000 | 1ffffffffff | 0 | 0 | 实际创建网卡 |
| A，相同文件由 A 在终端直接启动 | 1000/1000 | 0 | 1000 | 1000 | 1ffffffffff | 0 | 0 | 实际创建网卡 |
| A，nosuid tmpfs，文件仍显示 ADMIN | 1000/1000 | 0 | 0 | 0 | 1ffffffffff | 0 | 0 | 无新 TUN |
| 隔离数据实验，空能力 | 1000/1000 | 0 | 0 | 0 | 0 | 0 | 1 | PATCH 204，TUN false |
| 同上，仅 RAW | 1000/1000 | 2000 | 2000 | 2000 | 2000 | 2000 | 1 | 同上 |
| 同上，root 无能力 | 0/0 | 0 | 0 | 0 | 0 | 0 | 1 | 同上 |
| B，系统 unit 注入 ADMIN | 1000/1000 | 1000 | 1000 | 1000 | 1000 | 1000 | 1 | TUN 和数据探针成功 |
| B，系统 unit 注入 ADMIN 和 RAW | 1000/1000 | 3000 | 3000 | 3000 | 3000 | 3000 | 1 | 相同的主要探针成功 |
| 预创建设备，Mihomo | 1000/1000 | 0 | 0 | 0 | 0 | 0 | 1 | TUN 和数据探针成功 |
| 按需网络工作进程 | 995/994 | 1000 | 1000 | 1000 | 1000 | 1000 | 1 | 设备、规则和 nft 操作成功 |

**A 实机**　使用 root:root 文件、root 独占写父目录、父目录对指定 UID 给搜索 ACL、文件给该 UID 的 `r-x` ACL。两个常规用户即使同属其他组，也无需依靠共享组授予执行权。B 直接执行得到 `Permission denied`。下列是隔离 VM 的实验命令节选。`$pid` 来自对应 manager 的 `MainPID`。

```sh
setfacl -m u:labalpha:--x /var/lib/lc-experiment/1000
setfacl -m u:labalpha:r-x /var/lib/lc-experiment/1000/mihomo
setcap cap_net_admin+ep /var/lib/lc-experiment/1000/mihomo
getcap /var/lib/lc-experiment/1000/mihomo
systemd-run --user --unit=lc-f-allowed -p NoNewPrivileges=no \
  /var/lib/lc-experiment/1000/mihomo -d /home/labalpha/cap-probe
grep -E '^(Uid|Gid|CapInh|CapPrm|CapEff|CapBnd|CapAmb|NoNewPrivs):' /proc/"$pid"/status
```

另将 UID 1006 的真实 user manager 放入 `plane`。v1.19.34 在该用户 unit 内以文件 ADMIN 运行，`CapInh/Amb=0`、`Prm/Eff=1000`。原生 auto-route 和 auto-redirect 分别跑通，双栈阻断、放行、DNS 探针按指定 UID 生效，关闭后回到基线。把 UID 1005 的 `user@1005.service` bounding set 单独排除 ADMIN 后，manager 的 `CapBnd=000001ffffffefff`。同类 `+ep` 文件在用户 unit 启动时得到 `203/EXEC: Operation not permitted`。上界可以令 exec 本身失败。

**A 实机**　运行中用 `setcap -r` 去掉文件 xattr，存活进程仍有 `CapEff=1000`。以普通新 inode 替换受保护安装后 `getcap` 为空。撤权需处理已运行进程。如果允许用户任意启动，管理服务无法仅通过停止自己的 unit 证明全机已撤权。文件权限、挂载标志、上界与 NNP 的含义可对照 Linux 能力文档。[capabilities(7)](https://man7.org/linux/man-pages/man7/capabilities.7.html)

**B、C 实机**　B 的受保护内核不带 xattr，系统 unit 设置 `User=1000`、`Group=1000`、`NoNewPrivileges=yes`、`CapabilityBoundingSet=CAP_NET_ADMIN`、`AmbientCapabilities=CAP_NET_ADMIN`，重用同一私有数据目录和 Unix 地址。先停并取消旧用户 unit 自启，再试系统 unit。故意把测试候选改为不可执行，得到 `ExecMainStatus=203, ActiveState=failed`。恢复旧 unit、自启及 Socket 后 `/version` 再次返回 v1.19.34。恢复文件权限后真正切到系统 unit，重新 enable、restart 成功，并能切回用户 unit。此为有中断、可补偿的交接，跨 manager 没有一个原子提交点。

默认 `systemctl --system --no-ask-password start` 得到 `Interactive authentication required`。实验 Polkit 规则只接受用户 labalpha、动作 `org.freedesktop.systemd1.manage-units`、精确的 `lc-b@1000.service` 及 start/stop/restart。A 无密码重启成功。B 对 A 的 stop 被拒。enable/disable 由实验管理员完成。C 的系统 unit 在同一权限模型下需要系统安装或预布置。该默认拒绝及普通用户无法部署系统 unit 已足以排除 C 作为默认架构。未将 C 另做一套产品实现。

## 原生 TUN 的实际数据面

**实机**　各组使用 `systemd-run -p NetworkNamespacePath=/run/netns/plane -p User=…`，分别改变 bounding/ambient，使用 v1.19.34 的私有 Unix API。固定 mixed、auto-route、auto-detect-interface、双栈、MTU 1500、表 20777、起始优先级 12000，控制变量为权限、UID 范围、stack 和 auto-redirect。取出实际路由和运行态的命令如下。

```sh
curl --unix-socket /var/tmp/lc-probe/ctrl -X PATCH -H 'Content-Type: application/json' \
  --data '{"tun":{"enable":true,"device":"lcprobe","stack":"mixed","auto-route":true,"auto-detect-interface":true,"include-uid":[1000],"iproute2-table-index":20777,"iproute2-rule-index":12000}}' http://localhost/configs
curl --unix-socket /var/tmp/lc-probe/ctrl http://localhost/configs
ip -n plane -4 rule
ip -n plane -6 route show table 20777
ip netns exec plane nft list tables
journalctl -u lc-m-admin -o cat --no-pager
```

| 原生范围 | A 的 HTTP .99 / DNS | B | root |
| --- | --- | --- | --- |
| 无 UID 限制 | 无状态行 / .77 | 无状态行 / .77 | 无状态行 / .77 |
| include 1000 | 无状态行 / .77 | 200 / .53 | 200 / .53 |
| exclude 1001 | 无状态行 / .77 | 200 / .53 | 此行未单测 |
| include 0 | 200 / .53 | TCP DNS .53 | 无状态行 / .77 |

- IPv4 和 IPv6 均测。放行目标 .98/::98 返回 200。另以真实 TCP DNS 查询复测 all/include 1000/include 0，两个地址族均按表分流。一个 `User=root` 的 systemd 测试服务在 include 0 时同样取得 .77，说明范围也含系统服务的流量。
- 仅 ADMIN 的 mixed、system、gVisor 及 v1.19.34 的 Mips 四种 stack 均通过样本。日志显示默认接口监视器选到 `west`。auto-redirect 在 ADMIN 下创建 `table inet mihomo`，数据面成功。关闭后表消失。空能力、仅 RAW 和去掉能力的 UID 0 遇到 `configure tun interface: operation not permitted`。在本测试栈、设备和协议下原生创建及管理路由所需的单项是 NET_ADMIN。追加 RAW 没有改变这些结果。未将 raw socket、所有 ICMP 模式、其他系统版本的绑定和嗅探需求纳入这一最小集。
- 普通同 UID 零能力核心在 `find-process-mode: always` 时，`/connections` 报 A 的 `uid=1000`、`/usr/bin/python3.11`。对 B 的测试连接进程名为空，返回的 uid 字段为默认 0。不能据此把未知来源识别成 root。Linux 实现会查 INET_DIAG 和 `/proc/<pid>/fd`，增加全局 ptrace 或 DAC 权限会扩大对其他账号的读取能力。[Mihomo 进程识别](https://github.com/MetaCubeX/mihomo/blob/0455d0d28c4526937380505153e65a843d8612e8/component/process/process_linux.go#L65)
- 两个不同 UID 的系统 unit 同时用相同设备、表、优先级、不同端口和私有 Socket。第一个 TUN true，第二个 false，错误为 `device or resource busy`。原生 auto-redirect 的 nft 表名固定为 `mihomo`，输入/输出 mark 及回退优先级也有默认值。即使分配不同网卡名，也不能据此承诺多实例并行。不同设备名下所有 nft/标记组合尚未穷举。[Mihomo 创建 auto-redirect](https://github.com/MetaCubeX/mihomo/blob/0455d0d28c4526937380505153e65a843d8612e8/listener/sing_tun/server.go#L431)

**实机、源码**　PATCH 开关不重启核心。空能力请求返回 204，但 `GET /configs` 显示 false。非法 stack 的请求返回 `400 Body invalid`。正常开启时得到 `default via 198.18.0.2 dev lcprobe` 和 `default via fdfe:dcba:9876::2 dev lcprobe`。原生开关前后各建立的 HTTP CONNECT 和 SOCKS5 长连接均在这次切换后收到 200。同一台机器仅 PATCH 后重启读取磁盘的 false。把期望 true 写入启动配置后重启可恢复 true 和双栈数据面。SIGKILL 时原生非持久 TUN 消失，IPv4/IPv6 policy rules 可残留，包括 `iif lcprobe [detached]`。同一测试配置重新启动后再次正常停止，网络回到基线。上游代码会在 handler 末尾返回 NoContent，创建监听失败则由 listener 记录错误并清 enable。[PATCH 处理](https://github.com/MetaCubeX/mihomo/blob/0455d0d28c4526937380505153e65a843d8612e8/hub/route/configs.go#L376) · [ReCreateTun](https://github.com/MetaCubeX/mihomo/blob/0455d0d28c4526937380505153e65a843d8612e8/listener/listener.go#L498)

## 预建设备、入站过滤和故障对照

**实机**　准备和路由操作在独立 netns 内完成。使用真正的 `/dev/net/tun`，没有使用 mock，也没有将 FD 注入 Mihomo。下面是准备命令，随后以 `CapBnd=CapEff=0, NoNewPrivs=1` 的 Mihomo 执行 API 热接入。Linux 允许设备所有者附着，sing-tun v0.4.29 针对无权配置 MTU 的分支直接返回。[Linux TUN/TAP](https://docs.kernel.org/networking/tuntap.html) · [sing-tun 打开设备](https://github.com/MetaCubeX/sing-tun/blob/e454d9c11e5a41ee348dd22fda93e9bb441ea2d8/tun_linux.go#L49) · [处理 EPERM](https://github.com/MetaCubeX/sing-tun/blob/e454d9c11e5a41ee348dd22fda93e9bb441ea2d8/tun_linux.go#L306)

```sh
ip -n plane tuntap add dev lcowned mode tun user 1000
ip -n plane addr add 198.18.0.1/30 dev lcowned
ip -n plane -6 addr add fdfe:dcba:9876::1/126 dev lcowned nodad
ip -n plane link set lcowned up mtu 1500
ip -n plane -4 route add table 20777 default dev lcowned
ip -n plane -6 route add table 20777 default dev lcowned
```

- 用 `device=lcowned, stack=gvisor, auto-route=false, auto-redirect=false, auto-detect-interface=true`。先关闭、删除设备、再创建和开启共三轮，同一个零权限 PID 6526。A 经 TUN 正确拒绝 .99、放行 .98、解析 .77。B 和 root 到 .99 为 200、解析 .53。用 rtnetlink 观测附着前后 `LOWER_UP` 的变化。systemd 服务进入 netns 后，其已有 sysfs 挂载视图可能不同，Demo 初测通过 sysfs 判断失误，改用同 netns 的 rtnetlink 后复测成功。
- 对已建立的连接做反例。A、B 各先建立一个 HTTP CONNECT 隧道和一个 SOCKS5 隧道，用同一 TCP 连接反复请求 .98。仅以 `iif lo uidrange 1000-1000 lookup 20777` 抢选路时，四条既有隧道在首次切换后均收到 EOF。仅以 `from ::/128` 匹配 IPv6 的修正又使 A 的 IPv6 探针绕过 TUN。对照 sing-tun 的源选择规则修正后，A 的双栈 TUN 与 B 的直连均正确。四条已建立隧道经过十轮开启和关闭，全部返回 200。杀死 Mihomo 后，四条连接均收到 EOF。[sing-tun IPv4/IPv6 策略规则](https://github.com/MetaCubeX/sing-tun/blob/e454d9c11e5a41ee348dd22fda93e9bb441ea2d8/tun_linux.go#L835)
- 修正后的实验 IPv4 在优先级 12001 对本 UID、`iif lo` 且源为 `0.0.0.0/32` 或 TUN 段的流量查私表。IPv6 先在 12000 对 TUN 源前缀查私表，再在 12001 对 `::/1` 和 `8000::/1` 两段已有源地址跳至 12010 的 nop，余下本 UID、`iif lo` 流量在 12002 查私表。优先级、表、UID 范围均为实验值，已存在的 VPN/VRF/主机自定义策略需单独处理。
- 入站防护实验在 raw output 对 `oifname lcowned + skuid 1000` 选择 conntrack zone 46137，raw prerouting 对来自该 TUN 的包选同一 zone。input 仅接受该 zone 的 `ct direction reply ct state established`，其余来自 TUN 的输入及 forward 为 drop。双栈修正用例的允许计数 20 包、1436 字节。它验证了正常流量穿过过滤器，未验证所有异常包或共存防火墙行为，亦未授予用户修改过滤器的接口。

**实机**　每 UID 一个 `0600` systemd 监听 Socket，连接激活工作进程，`SO_PEERCRED` 核对调用者，全局可信目录中的 flock 仲裁。实验 ACL 拒绝 B 打开 A 的 Socket。两个用户同时 prepare，一方 prepared，另一方 busy。释放后资源与基线相同。worker UID/GID 995/994，`CapEff=CapBnd=CapAmb=1000, NoNewPrivs=1`，Mihomo 保持空能力。未附着时 commit 没有开放路由。附着后 active，A/B 的双栈探针按预期分流。发起 prepare 的客户端退出后，悬空的 prepare 在三秒窗口后回收。杀死活动 Mihomo 后，worker 观测到掉 carrier，两次 50 ms 轮询并进行网络采样后，设备、路由、规则与表回到基线，worker inactive，socket active。

**实机**　另一个实验直接杀死**没有安装 ExecStopPost 恢复钩子的网络 worker**。持久 TUN、双栈私表和 nft 表均残留。实验显式收回所属资源后，Mihomo 的 GET 仍显示 TUN true，需单独关闭监听。这是将可信恢复钩子、代次记录和实际 OS 观测列为发布门槛的原因。两种故障路径需要分别测试。功能 Demo 把过滤器装在 commit 阶段，生产版必须将入站保护提前到设备向用户开放之前。

**实机**　另用 v1.19.33 验证 root 的分离身份。执行 Mihomo 的专用 nologin 账户为 1007/1007，五项能力全为 0、NNP 为 1。设备 owner 为 1007，路由匹配 0，入站 zone 对应 skuid 0。root 请求在两个地址族命中 TUN 规则、DNS 回 .77，A、B 和核心账户自身直连得到 200 和 .53，关闭后恢复基线。

**实机**　Alpine 单独安装 iproute2，用只匹配受保护固定程序、严格空参数的临时 sudoers 项执行预建接口，程序核对 `SUDO_UID=1000`，限时退出并删除设备。builtin 的普通 Mihomo 通过自身控制 Socket 热接入，返回 `204 / true`，接口 LOWER_UP，关闭后 `204 / false`，PID 保持。实际 `CapEff=0, NoNewPrivs=1`。随后删除临时授权。Alpine 此项只验证窄授权与设备附着。完整双栈网络、自动 lease 恢复测试在 Debian 进行。

## 原生 sudo 与终端

**实机**　用仓库固定的 `charm.land/bubbletea/v2 v2.1.2` 和项目相同的 Ultraviolet replace 构建 Linux 最小 TUI。View 请求 alternate screen，以 `tea.ExecProcess(exec.Command("/usr/bin/sudo", "--", "/usr/bin/true"), callback)` 测无副作用的授权边界。SSH 强制分配真实 PTY，80×24、无桌面。检查 `ESC[?1049h → ESC[?1049l → ESC[?1049h` 的顺序和返回后的 `SETTINGS focus=tun`。产品已有同样的外部编辑器机制。[Bubble Tea v2.1.2 exec.go](https://github.com/charmbracelet/bubbletea/blob/v2.1.2/exec.go#L101)

| 情况 | 实际结果 |
| --- | --- |
| sudo 凭据已缓存 | 单独实验账号仅允许 `/usr/bin/true`，用该账号专属无密码交互的 PAM 夹具建立真实 sudo 时间戳，同 TTY `sudo -n true` 成功。TUI 接着执行时无提示、返回成功，进出 alt screen 的字节位置 102 / 190 / 212 |
| 原生密码提示后 Ctrl+C | 标准 PAM 提示确实出现在释放后的终端，Ctrl+C 使 callback 失败。重新进入 alt screen，页面和焦点恢复，位置 5 / 93 / 177 |
| 认证失败 | 在原生提示只提交空行，得到失败，恢复原页面，位置 5 / 93 / 288 |
| 用户无 sudo 权限 | sudo 原生拒绝，callback 失败，恢复页面，位置 5 / 93 / 153 |
| SSH 在提示处中断 | 真实断开 SSH，进入提示的程序没有执行成功操作。网络准备超时另测。正式授权在任意部署步骤断开后的完整恢复待测 |
| 人工正确密码 | 未执行人工输入正确密码的正例。成功分支覆盖真实 sudo 时间戳和独立 PAM 夹具，未将其记为人工密码认证。程序和脚本均未接触 sudo 密码 |

## 参照实现与可迁移的结论

- **源码，Mihomo**。`v1.19.34/0455d0d2` 的 Unix listener 特意用空 secret 构建 router，Socket chmod 0666。私有父目录承担本地访问控制。`PUT /configs` 可接收配置 payload，PATCH 的 tunSchema 暴露 auto-route、auto-redirect、接口、UID 范围等字段。带 NET_ADMIN 内核读取用户可改的配置和 API，必须按可影响主机网络的授权对待。官方 systemd 示例还列 BIND_SERVICE、SYS_TIME、SYS_PTRACE、DAC_READ_SEARCH、DAC_OVERRIDE 等能力，这些能力未成为本实验中 TUN 的前提。[Unix listener](https://github.com/MetaCubeX/mihomo/blob/0455d0d28c4526937380505153e65a843d8612e8/hub/route/server.go#L251) · [配置 API](https://github.com/MetaCubeX/mihomo/blob/0455d0d28c4526937380505153e65a843d8612e8/hub/route/configs.go#L62) · [官方 systemd 示例](https://wiki.metacubex.one/startup/service/) · [官方 TUN 参数](https://wiki.metacubex.one/config/inbound/tun/)
- **源码，Clash Verge Rev**。`clash-verge-rev/clash-verge-rev@7c89c9adb39900e02ce0574efcd5ba20b6669991` 的 lifecycle 根据服务状态选择 Sidecar、Service 或等待，交接需要处理旧进程。升级流程先 stage 核心并调用 `stage_approved_core` 请求服务接纳，失败走补偿。该客户端锁定的服务 IPC 提交为 `3e06ff153e9cb19ae20e0a61f861b371d3f7b2aa`。服务端在 Linux 检查 root 持有的路径链，按批准目录内的文件名选核心，拒绝暂存和替换中的文件。[模式决策](https://github.com/clash-verge-rev/clash-verge-rev/blob/7c89c9adb39900e02ce0574efcd5ba20b6669991/src-tauri/src/core/manager/lifecycle.rs#L32) · [升级及服务接纳](https://github.com/clash-verge-rev/clash-verge-rev/blob/7c89c9adb39900e02ce0574efcd5ba20b6669991/src-tauri/src/feat/core_upgrade.rs#L67) · [Linux 路径检查](https://github.com/clash-verge-rev/clash-verge-service-ipc/blob/3e06ff153e9cb19ae20e0a61f861b371d3f7b2aa/src/core/trusted_core_location.rs#L74) · [服务端批准副本](https://github.com/clash-verge-rev/clash-verge-service-ipc/blob/3e06ff153e9cb19ae20e0a61f861b371d3f7b2aa/src/core/runtime_generation/assets.rs#L451)
- **源码，Clash Party**。核对 `mihomo-party-org/clash-party` 的 v2.0.5 `2c65be7aa43a1ef0afbca8b0041e5d5b6e4d4109` 和 HEAD `a4a72f998a90f921f6a1d072af4345373c234eb2`。Linux `grantTunPermissions` 实际经 pkexec 执行 chown root:root 和 chmod +sx。这里是 setuid 路线。启动校验权限丢失时可关闭已配置的 TUN。不能用这两个版本为 setcap 或更新后自动补设文件 Capability 作证。[Linux 授权](https://github.com/mihomo-party-org/clash-party/blob/2c65be7aa43a1ef0afbca8b0041e5d5b6e4d4109/src/main/core/permissions.ts#L245) · [启动校验](https://github.com/mihomo-party-org/clash-party/blob/a4a72f998a90f921f6a1d072af4345373c234eb2/src/main/core/permissions.ts#L400)
- **源码，Clash Nyanpasu**。`libnyanpasu/clash-nyanpasu@83b2ca790f67d44ce40554adabb8ec9a62b6df07` 将服务安装和运行状态查询放在独立 RPC，配置层另管理 TUN 开关、stack 和覆盖字段。可借鉴状态解耦。[服务状态](https://github.com/libnyanpasu/clash-nyanpasu/blob/83b2ca790f67d44ce40554adabb8ec9a62b6df07/backend/nyanpasu-rpc/src/commands/system/service.rs#L29) · [TUN 配置](https://github.com/libnyanpasu/clash-nyanpasu/blob/83b2ca790f67d44ce40554adabb8ec9a62b6df07/backend/nyanpasu-config/src/clash/config/overrides/tun.rs#L6)
- **源码，FlClash**。`chen08209/FlClash v0.9.5,deba70d80d2af509171f9c6465de9d14719f0399`。Linux 安装根据原生授权提供的 UID 绑定 owner，服务启动检查已配置的 core SHA256，`AuthorizedIncoming` 在 Unix Socket 层读取 peer credential 并比较 UID。全局运行 root 核心所需的产品取舍与 lazyclash 不同。Linux 对端身份校验值得采用。[安装者绑定](https://github.com/chen08209/FlClash/blob/deba70d80d2af509171f9c6465de9d14719f0399/services/helper/src/service/linux.rs#L107) · [监听与对端凭据](https://github.com/chen08209/FlClash/blob/deba70d80d2af509171f9c6465de9d14719f0399/services/helper/src/service/linux.rs#L289)

## 已有项目验证与边界

本次实际执行以下仓库入口。发行包测试使用隔离 VM 和已有 v1.19.33，额外验证了当前 root TUN 的 HTTP/DNS 真实流量、持有者冲突、SIGKILL 自动重启、配置损坏后的停止、清理及显式交接。

```sh
./scripts/verify-linux.sh lc-tun-research-1207
make package VERSION=tun-audit-1207
./scripts/service-scopes-e2e.sh lc-tun-research-1207 /tmp/lc-arch-mfmBF5/package/lazyclash /opt/lc-lab/mihomo
```

```text
Actual Linux test execution passed (lc-tun-research-1207, arm64).
SIGKILL cleanup and automatic TUN restart succeeded
All packaged service-scope scenarios passed
```

复核时在重新启动后的隔离 VM 重新建立 netns，按实验包 README 再跑一次双栈和十轮长连接场景，网络恢复基线。释放测试服务、移除两个 netns 并恢复 Debian 测试机原有的 systemd 生成器后，已销毁本次创建的 Debian、Alpine 两台虚拟机。复现夹具和精选观测保存在本地 `.test-artifacts/tun-architecture-2026-12-07/experiments.zip`。

**尚待验证**　物理机及 x86_64 运行、SELinux/AppArmor 强制策略、旧内核和传统 iptables 环境、分离式 TUN 在加密家目录主机上的无人登录开机恢复，以及家目录保留时的账户重建。Demo 只使用合成请求、受控 DNS、一个主要出口和一个 Linux 内核系列。未做对抗性入站隔离认证、没有将未成功读到的进程名升级权限，未将临时 helper 当成生产级恢复实现。完整授权事务、生产服务的 systemd 加固选项、helper 在各提交点被杀的恢复、自定义核心兼容矩阵及真实人工密码认证均应纳入下一阶段。
