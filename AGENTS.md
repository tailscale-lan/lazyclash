# lazyclash

Go 1.26+ 的 Mihomo 管理器，以 TUI 为主。项目仍处于早期，允许为明确需求重构，不做旧版兼容或自动迁移。

## 开发边界

- Cobra CLI 和 Bubble Tea TUI 共用 `internal/app` 用例，TUI 不调用 CLI。数据和协议逻辑归各业务包。包职责见[架构说明](docs/architecture.md)和[依赖检查](internal/architecture_test.go)。
- 页面负责局部交互和渲染，根 TUI 协调导航、共享运行状态和弹窗。优先复用 Charm Bubbles v2，遵循[操作按钮顺序与焦点规则](docs/tui-modals.md#操作按钮顺序)，危险确认默认聚焦安全退出项。
- 用户实例和 root 系统实例相互独立，`sudo lazyclash` 不复制或切换用户数据。系统实例用专用非 root 身份运行 Mihomo。普通代理无额外权限，明确确认开启 host TUN 后才授予 `CAP_NET_ADMIN` 和 `CAP_NET_RAW`。
- Linux 由 systemd 引导时使用 systemd，否则由每个实例的内置监护进程托管。管理事务中断后，在下次调用时恢复。详见[权限边界](docs/permissions.md)和[运行生命周期](docs/runtime-lifecycle.md)。
- 运行实验使用隔离数据目录和专用服务名。切勿提交订阅凭据、API 密钥、原始配置或未脱敏日志。

## 验证与交付

- 按改动验证实际行为。`make check` 对主模块和固定的 Ultraviolet 依赖运行测试与 vet，竞态检查用 `make race`。脚本测试用 `python3 -m unittest discover -s scripts -p 'test_*.py'`。
- Linux 改动先读[验证指南](docs/verification.md)，在专用 VM 运行 `./scripts/verify-linux.sh "$VM"`。涉及用户服务或真实终端时运行 `./scripts/e2e.sh "$VM"`，双作用域或 host TUN 按指南运行 `service-scopes-e2e.sh`。交叉编译不能替代运行验证。
- 使用 Conventional Commits。同步更新受影响的文档，PR 说明验证结果与限制，TUI 改动附终端截图和测试尺寸。
