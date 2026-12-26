# Linux 权限边界

同一个 Linux 网络命名空间内，每个实例只管理自己的一份 Mihomo。普通用户的 TUN 只接管该 UID 新发起的本地连接。root 在独立系统实例里确认的是整机范围，可能影响其他用户和服务。每次只能有一个实例使用 TUN，切换范围前先关闭原实例的 TUN。实例路径见[服务作用域](service-scopes.md)。

## 普通用户首次开启

普通代理、安装和更换用户内核都以当前用户身份运行。进入「概览 → 代理设置」，打开「虚拟网卡」的开关，阅读范围后选择授权。确认框默认取消。授权时界面把终端交给系统 sudo，lazyclash 不接收或保存密码。取消或授权失败时，当前代理继续运行。

默认安装到 `~/.local/bin/lazyclash` 时，选择「安装、授权并启用」。**一次交互式 sudo 会完成网络辅助程序的部署和当前实例的授权。** 无需提前安装辅助程序，也无需启动 root 实例。系统已有受保护的 `/usr/local/libexec/lazyclash-tun`、`/usr/local/bin/lazyclash` 或 `/usr/bin/lazyclash` 时，直接通过该入口授权。

首次自动安装需要允许执行系统安装命令的 sudo 权限。只在信任当前运行的 lazyclash 时确认。sudo 运行随客户端提供的固定安装脚本。脚本从 `/proc/<pid>/exe` 读取这次运行的程序，复制到 root 控制的临时目录，核对确认时的 SHA-256。安装路径在等待期间被替换不会改变本次安装的内容。

- 正式版还会用系统 `curl` 通过 HTTPS 从 GitHub Releases 获取同一版本、同一架构的 `lazyclash_linux_<arch>.sha256`，用 `cmp` 比对。需要系统 CA 和直连该发布资源的网络。下载失败、内容不符或版本标识异常都会终止安装。这里的校验依赖 GitHub 发布源，不能替代对客户端和安装脚本的信任。
- `dev` 开发版没有官方发布摘要。确认框会单独提示，仅适用于自己构建或已经核验来源的程序。正式版核验失败不会转入开发版流程。
- 通过核验的临时副本复用授权入口，以不可覆盖的方式发布 `/usr/local/libexec/lazyclash-tun`。这是供所有实例按需使用的受保护 lazyclash 副本。升级该副本需管理员权限。已有异常文件或不安全目录会阻止部署。

对于离线环境或 sudo 只允许特定命令的账号，管理员可以在受保护的目录中独立核验、解压同版本发行包，再预装辅助程序。仅授权指定的辅助程序命令，切勿为安装脚本、Shell 或用户目录程序配置免密 sudo。

```sh
sudo install -D -o root -g root -m 0755 ./lazyclash /usr/local/libexec/lazyclash-tun
```

系统入口及所有父目录须由 root 所有，禁止组或其他用户写入。授权入口拒绝符号链接、带 setuid 或 setgid 的文件。请勿以 root 身份直接运行用户可替换的路径。

授权只属于一个 UID 的一个安装实例。管理员记录位于 `/etc/lazyclash/tun-grants/<uid>.json`，绑定账号信息、服务名、安装 ID 和实例密钥摘要。原始密钥只保存在该实例私有的 `installation/instance.json`。每次连接都核对 [Unix 套接字对端凭据](https://man7.org/linux/man-pages/man7/unix.7.html)。客户端不能指定其他 UID、配置路径、可执行文件、网卡、路由或防火墙命令。

- 已授权的实例后续开关、重启、更新和替换 Mihomo 都不再要求输入 sudo 密码。授权和本次 TUN 是否开启是两个独立状态。
- 关闭 TUN 后，可从「设置 → 代理设置 → 虚拟网卡」选择「撤销授权」，由 sudo 确认。需要彻底移除授权时，请在卸载前执行此操作。
- 卸载会删除实例密钥。残留的管理员授权记录不会授予新安装权限。重新安装后须重新授权，旧实例仍在用 TUN 时拒绝替换。
- systemd 的用户服务保留原 unit 和运行账号。只有在「开机自启」弹窗选择「授权并开启」后，才会为当前用户调用 `loginctl enable-linger <当前 UID>`。系统负责身份验证，lazyclash 不读取密码。linger 对整个账号生效，关闭自启或卸载内核均会保留它。内置托管使用同一用户的监护进程。

同一 UID 内的其他进程也可能读取该用户的数据或打开已授权的 TUN 设备。不要将一个登录账号交给互不信任的使用者。回环代理端口本身不限制客户端 UID，需要隔离代理访问时请启用认证。

## 系统实例

root 的产品数据目录固定为 `/var/lib/lazyclash/lazyclash-mihomo`，实例定位独立于调用者的 HOME、XDG 和 sudo 环境。系统数据目录须通过 root 所有权、真实目录、可写权限和服务账号遍历检查，祖先目录也属于校验范围。系统数据禁止位于 `/tmp`、`/var/tmp`、`/home`、`/root`、`/run/user` 及其子目录，因为内核运行时的文件系统沙箱会隐藏这些位置；隔离测试也应使用 `/var/lib/lazyclash` 下受保护的专用目录。

每个系统服务有专用的非登录、非 root 账号。root 持有二进制、配置代际、manifest、journal 和受保护的 `installation/lazyclash` 生命周期副本；服务账号只能读取配置、执行内核并写入独立 runtime 缓存。root 管理命令的版本探测和配置校验同样降至该账号，清空附加组并使用最小环境，不以 root 执行候选 Mihomo。

内置托管的 root 启动进程在私有挂载命名空间内设置只读系统视图、隐藏 home、隔离临时目录，降至专用账号后执行 Mihomo。管理记录位于服务账号可写的 runtime 之外。建立此隔离需要宿主允许相应的挂载操作。systemd 的 system unit 使用 `NoNewPrivileges=true`、只读系统视图、隐藏 home、私有临时目录及限定 runtime 写入路径。无论 TUN 开关状态如何，系统 Mihomo 的 bounding 和 ambient 集合始终为空。不开启完整 root Mihomo，不授予 `CAP_SYS_ADMIN`，不把 capabilities 写到可执行文件上。所有版本检查和校验路径拒绝 setuid/setgid 内核；Linux 无法确认文件 capabilities 时也拒绝执行。[systemd.exec](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html)，[Linux capabilities](https://man7.org/linux/man-pages/man7/capabilities.7.html)

root 运行的 lazyclash 本身承担下载、配置和部署管理的 root 信任边界，管理员应从可信发行包安装到受保护的位置。内核降权、摘要和 unit 校验不能证明第三方二进制或订阅可信。系统实例不读取普通用户目录来继承配置，不使用用户可写 runtime 中的程序作为 root 生命周期入口。

## 网络辅助程序和资源归属

两种托管方式都要求可访问的 [`/dev/net/tun`](https://docs.kernel.org/networking/tuntap.html)、IPv4 和 IPv6、支持 JSON 的 iproute2 和 nftables、conntrack zone 以及 [pidfd](https://man7.org/linux/man-pages/man2/pidfd_open.2.html)。开启时会检查已有 TUN、保留地址、策略规则和路由表，检测到冲突会拒绝接管。已有 nftables 规则使用 conntrack zone 时也会拒绝启用。普通代理不依赖这些网络辅助功能。

| 环境 | 激活方式 | 退出清理 |
| --- | --- | --- |
| systemd | 管理员安装 `lazyclash-tun@.socket` 和 `lazyclash-tun@.service`。用户授权后启用该 UID 的套接字。连接到达才启动工作进程 | 工作进程跟踪内核，`ExecStopPost` 在异常退出时复核并清理 |
| 内置托管 | 普通用户的授权只增加 `/etc/sudoers.d/lazyclash-tun-<uid>` 中固定的 `sudo -n -- /usr/local/libexec/lazyclash-tun __tun wake` 调用。调用者不能追加参数。root 可直接唤起 | 按需启动的父进程等待网络工作进程，退出后补做清理。两者同时丢失时由下次激活核对遗留记录 |

网络工作进程在接收请求前检查自身权限，只允许 `CAP_NET_ADMIN`，并确保各线程已设置 `NoNewPrivileges`。若无法建立这个边界，会拒绝提供 TUN。关闭 TUN 后工作进程退出。root 直接使用整机范围，首次确认时可从当前受信任的 root 程序部署辅助程序。Mihomo 只需打开属于其执行 UID 的预建网卡。系统实例的专用 Mihomo 账号从整机导流中排除。订阅和覆写均不能改变授权范围。

允许打开 TUN 队列也意味着能写入数据包。辅助程序先安装独立的 nftables 过滤表，再交付网卡。用户模式只让匹配 UID 的出站流量进入本次 [conntrack zone](https://netfilter.org/projects/nftables/manpage.html)，只接受其中已建立连接的回复，阻止跨接口转发。工作进程监视过滤规则变化、内核退出和队列断开。发现防护丢失时撤下可确认归属的导流与接口。外部改动的资源留给管理员检查。

`/run/lazyclash/netns-*.json` 按网络命名空间记录归属，包含服务、安装、调用标识和本次资源的特征。通过设备名、别名、接口索引、策略规则、路由和过滤表指纹核对归属。无法确认时保留记录并报告冲突。切勿清空全机规则或根据接口名前缀批量删除资源。

TUN 处理当前命名空间内符合路由条件的新本机连接。已指定其他源地址或网卡的连接、本机回环、转发流量和其他命名空间不在承诺范围。只有进入 TUN 的 TCP/UDP 53 流量由 Mihomo 接管。系统解析器设置保持原样，使用本地 DNS stub 时，独立解析服务发起的上游请求可能属于其他 UID。DoH、DoT 也不属于端口 53 劫持。详见[运行生命周期](runtime-lifecycle.md#tun-的启动与退出)。

## 状态、凭据与验证

公开状态输出会隐藏 API 密钥、原始订阅及私有状态。Mihomo 原始 stdout/stderr 指向 `null`，退出诊断来自托管后端。实时日志通过实例私有目录（`0700`）内的 Unix socket 获取，客户端核对对端 PID 后读取并脱敏。外部 HTTP(S) 控制使用单独的监听设置和 API 密钥。[端口与访问](settings.md)

应用管理事务使用持久 journal，可处理失败立即回滚，中断后的恢复在下一次调用时触发。所选后端负责进程监督和退出清理，管理调用负责恢复未完成的事务。恢复失败保留证据；显式 Stop 优先于恢复，不能为回滚而复活已被要求停止的服务。

权限验收入口包括普通单测、Linux 全包、root 身份/数据测试和真实双作用域/TUN 端到端，实际结果见 [验证说明](verification.md)。缺少设置 `security.capability` 权限的测试必须明确 skip，macOS 单测和交叉编译不能代替 Linux capabilities、路由或清理实测。项目未发行，不提供旧安装兼容或自动迁移。
