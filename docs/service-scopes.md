# Linux 服务 scope 与首发范围

Linux 提供两个独立作用域。普通用户管理自己的 `user` 实例，root 管理自己的 `system` 实例。两者都能运行本机 HTTP/SOCKS 代理，也可以在各自的授权范围内开启 TUN。

`sudo lazyclash` 选择 root 的独立实例，不复制、接管或切换原用户的配置与服务。普通用户在 TUN 首次授权和撤权时通过 sudo 确认，原用户实例和托管方式保持不变。内置托管后续用固定的免交互 sudo 命令唤起网络工作进程。项目尚未发行，不维护旧 unit、manifest、路径或命令的兼容层，不自动迁移旧安装。

## 作用域、路径与身份

| 项目 | 普通用户 `user` | root `system` |
| --- | --- | --- |
| systemd 托管 | 当前用户的 `systemctl --user` | 系统 `systemctl` |
| 默认数据目录 | `$XDG_DATA_HOME/lazyclash`，否则 `~/.local/share/lazyclash` | `/var/lib/lazyclash/lazyclash-mihomo` |
| systemd unit 目录 | 用户配置目录的 `systemd/user/` | `/etc/systemd/system/` |
| Mihomo 运行身份 | 当前普通用户 | 每个服务专用的非登录、非 root 账号 |
| 普通代理权限 | 当前用户权限，无额外 capabilities | 空的 capability bounding/ambient 集合 |
| TUN | 首次 sudo 授权，限当前 UID 本机流量 | 明确确认整机范围，排除专用 Mihomo 账号 |
| 注销后运行 | systemd 需要明确启用 linger。内置托管使用独立会话 | 独立系统实例 |
| 开机自启 | systemd 可启用 user unit。内置托管不可用 | systemd 可启用 system unit。内置托管不可用 |

默认服务名均为 `lazyclash-mihomo`。同名 user/system unit 属于不同 manager，各用自己的配置、密钥、安装记录和 `installation/runtime/control.sock`。运行目录由内核账户持有，权限为 `0700`。root 可进入系统实例的运行目录，同一 UID 的进程可进入对应的用户实例目录。CLI 和 TUI 会通过 Unix 对端凭据核对连接来自本实例的内核主进程。并存实例仍需为代理和显式启用的外部控制分配各自的监听端口。发现端口占用时会报告并保留其他实例。

systemd 后端确认当前作用域的管理器可访问，并读取具名属性。`SystemState=degraded` 仍可安装，只有服务名明确返回 `LoadState=not-found` 时才视为空闲。

每位普通用户使用自己的 `lazyclash-mihomo.service`。数据保存在 `$XDG_DATA_HOME/lazyclash`，未设置绝对 XDG 数据目录时使用 `$HOME/.local/share/lazyclash`。注册后，两个托管后端都通过 Linux 账号家目录里的 `~/.local/state/lazyclash/registry/instance-home` 核对数据路径。更改 XDG 前，应在原环境中停止并卸载内核，再切换目录。systemd 仍核对已加载 unit 和磁盘定义。更改 `XDG_CONFIG_HOME` 后如无法管理原服务，恢复安装时的值。

root 使用系统 manager 和 `/var/lib/lazyclash/lazyclash-mihomo`，实例定位独立于调用者的 HOME、XDG 和 sudo 环境。系统路径及其祖先须受 root 保护，安装目录须可由服务账号遍历。内核运行时会隐藏 `/tmp`、`/var/tmp`、`/home`、`/root`、`/run/user`。隔离系统测试使用 `/var/lib/lazyclash` 下单独的受保护目录。

升级前，如曾使用自定义服务名或将数据放在另一处，请先用原版本和原环境停止并卸载该实例。位于当前 XDG 路径、使用固定服务名的现有安装会在新版本首次管理时建立路径绑定。

## 日常操作

安装发布内核、默认配置和所选后端的托管定义，内核保持停止。systemd 用户管理器可用时，`core start` 和 `core restart` 无需 linger。用户级开机自启需要 linger，root 的系统实例不做此项检查。`core enable` 和 `core disable` 只改变自启动，`core stop` 只改变当前运行意图。退出 TUI 不会停止内核。未启用 linger 时，如果断开终端结束了最后一个登录会话，systemd 可能停止用户服务。

```sh
# 普通用户的本机代理
lazyclash core install --core-version latest
lazyclash core start

# 管理员已将可信发行版安装到受保护的位置；这些命令操作 root 实例
sudo /usr/local/bin/lazyclash core install --core-version latest
sudo /usr/local/bin/lazyclash status
sudo /usr/local/bin/lazyclash core start
```

在概览「代理设置」中切换「虚拟网卡」开关。设置页显示已保存的策略和当前运行状态，用户实例还会显示授权状态。首次申请、撤权和修改运行中策略的确认框默认取消。已停止的内核只保存下次启动策略。看到「未生效」时，打开「设置 → 代理设置」中的「虚拟网卡」检查实际状态。

## 系统部署与执行权限

系统安装在数据目录内分别保存 root 管理的内核、配置代际、manifest、事务记录和生命周期入口。安装时把当前 lazyclash 可执行程序复制为受保护的 `installation/lazyclash`，供系统实例执行生命周期命令及内置托管。摘要与所属关系检查会拒绝该副本被替换的安装。

发布目录由 root 拥有，服务账号只获得所需的遍历、配置读取和二进制执行权限。`installation/runtime` 单独归该服务账号所有，是运行缓存的可写边界。原始 Profile、订阅、密钥和事务日志不对其他用户开放。版本探测与配置校验也降至专用账号，清理附加组与 root 环境，不因管理命令由 root 发起就以 root 执行候选 Mihomo。setuid/setgid 和带文件 capabilities 的内核会被拒绝。

system unit 使用 `NoNewPrivileges=true`、`ProtectSystem=strict`、`ProtectHome=true` 和私有临时目录，写入路径限定为 runtime。Mihomo 的 capability bounding 和 ambient 集合始终为空。

## TUN 策略、冲突与清理

默认用户安装首次开启 TUN 时，通过一次 sudo 安装网络辅助程序并授权当前实例。系统已有可信入口时直接授权。开关、升级、更换 Mihomo 均沿用原实例和服务。root 直接管理系统实例，开启时须确认整机范围。两种方式均不对 Mihomo 执行 `setcap`。[首次部署与撤权](permissions.md#普通用户首次开启)

运行中的内核热切换 TUN，服务注册和正常开关时的 PID 保持不变。已经通过 TUN 建立的连接在关闭时可能断开。停止时只保存策略。订阅、路由模式、端口和内核更新保留已确认的策略。

同一网络命名空间只有一个 TUN 所有者。另一实例、已存在的 TUN 设备、保留地址和路由资源冲突都会阻止接管。转移前关闭原实例的 TUN，或停稳原实例并确认网络资源释放。仅停机仍会保留原策略，下次启动将再次申请。

按需网络工作进程持有资源记录并监视内核生命周期。退出时只移除已核验的 IPv4/IPv6 规则、接口和过滤表。外部改动会留下诊断与待核对的记录。[切换和异常恢复](runtime-lifecycle.md#tun-的启动与退出)

## 内核托管与管理事务

systemd 的 user 和 system unit 直接启动各自的内核，负责 cgroup、异常重启、停止超时和自启动。两者通过安装时留存的 lazyclash 调用 `ExecStartPre`、`ExecStartPost` 和 `ExecStopPost` 钩子。普通代理不启动网络工作进程。TUN 的工作进程由独立的系统套接字按需激活。

无 systemd 的新安装使用内置托管。监护进程 `lazyclash-watch` 只在运行实例时出现，使用 Linux pidfd 核验进程身份，通过同一组生命周期操作协调网络工作进程。内核异常退出后先完成清理，再限频重试。监护进程意外终止时，内核设置的父进程死亡信号会终止内核。下一次管理操作核对启动标识、进程及命名空间，确认旧内核已退出后恢复清理。身份核验或清理失败时保留记录并报告故障。

首次安装通过 systemd 的启动标志选择后端，之后读取安装记录。systemd 服务短暂失联会显示该后端的错误。内置托管要求宿主允许 `pidfd_open` 与 `pidfd_send_signal`（Linux 5.3 起）。内置托管的系统实例还需要专用非登录账号，以及 Linux 5.12 起提供的递归只读 `mount_setattr` 和建立私有挂载命名空间的权限。两种 TUN 均需要 `/dev/net/tun`、pidfd、双栈、iproute2 和 nftables。

CLI/TUI 直接调用共享应用用例，安装、更新、配置和 TUN 变更在应用锁及持久 journal 下进行。可处理的失败立即回滚；应用被强制终止后，遗留 journal 在下一次应用调用时核对并恢复。管理事务由客户端恢复。两种后端都能独立于 TUI 处理已启动内核的退出。显式 Stop 的持久意图优先于事务恢复。

## 打包与验证

[`make package`](verification.md#客户端发行包) 在 `bin/packages/` 生成 Linux/amd64、Linux/arm64 的快照归档与 SHA256SUMS。每个归档包含 lazyclash 程序、当前用户安装脚本 `install.sh` 和 README。Mihomo 由安装用例下载或从明确选择的本地文件安装。

双作用域验收使用 `scripts/service-scopes-e2e.sh VM /absolute/packaged/lazyclash /absolute/vm/mihomo`。测试在专用 VM 中隔离目录、服务名和端口，验证真实 TUN 的 HTTP/DNS、异常恢复和停止清理。内置托管另有 Linux 验收入口。[验证说明](verification.md)
