# 验证指南

从仓库根目录运行命令。宿主构建需要 Go 1.26 或更新版本、Python 3 和 Make。Linux 服务与 TUN 的端到端测试会安装内核、操作服务和网络设备，应使用专用虚拟机。

## 本地检查

```sh
make check
make race
make build
python3 -m unittest discover -s scripts -p 'test_*.py'
```

`make check` 对主模块和项目固定的 Ultraviolet 依赖运行 Go 测试与 vet。`make race` 对同一组包运行竞态检测，每个包默认限时 40 分钟，慢速环境可以用 `make race RACE_TIMEOUT=60m` 调整。Python 测试覆盖分发渠道、终端画面解析、下载请求审计、Go 构建缓存和测试产物保留。

`./scripts/project-go test`（含 `test -c`）默认对 `internal/tui` 使用 `-dwarf=false`，减少反复编译测试时写入的调试信息。其他包和正常构建不受影响。需要用调试器时，可运行 `./scripts/project-go test -c -gcflags='all=-N -l' ./internal/tui`。命令行或环境变量 `GOFLAGS` 中显式设置的 `-gcflags` 优先。

修改页面布局或长列表交互时，可以单独比较绘制、导航和追加记录的耗时与分配。对比前后版本时使用相同的机器、窗口尺寸和运行参数。

```sh
./scripts/project-go test ./internal/tui ./internal/tui/pages/{proxies,logs} -run '^$' \
  -bench 'Benchmark(DashboardFrame|ProfileNavigation|Connections5000|RulesProxyWindow5000|ProxyGridNavigation|LogAppendAndView)$' \
  -benchmem -count=3
```

`BenchmarkProfileNavigation` 在 5 个和 1,000 个订阅下交替执行 Tab 与 Shift+Tab，另测窗口在 120×32 和 121×32 之间切换。每次计入完整的模型更新，不含终端输出和异步请求。

已有与宿主架构匹配的 Mihomo 时，可单独运行控制 API 和配置集成测试。将环境变量指向实际的可执行文件。

```sh
LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo \
  ./scripts/project-go test ./internal/mihomo/controller -run 'TestMihomo.*Integration$' -count=1 -v
```

其中 `TestMihomoDNSPolicyOrderIntegration` 使用本机 UDP 应答器和 HTTP 测试服务，让两个规则集同时命中。普通域名和代理节点域名使用相反的策略顺序，分别验证原序、逆序和覆写首项后的上游选择。测试使用独立的 Unix 控制套接字，不改动系统 DNS。

分享链接转换的测试矩阵可以在 Linux 用实际 Mihomo 验证。它为十二类链接各生成一份配置并运行内核的 `-t` 检查，不启动服务或连接节点：

```sh
LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo \
  ./scripts/project-go test ./internal/tui -run '^TestNodeShareLinkMihomoIntegration$' -count=1 -v
```

普通用户可用真实内核检查 GeoData 跨地址复用。测试只启动临时回环下载源并执行 `mihomo -t`，覆盖两种加载模式下的 GeoSite、GeoIP DAT、缺分类补库和部分文件损坏。还会检查 DNS 过滤条件，以及内核仅给出警告就跳过的内联规则。准备三个分类互不兼容的版本后，再尝试补一个不存在的分类。检查补库失败后，三个版本仍能跨地址反复复用且没有下载请求。

```sh
LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo \
  ./scripts/project-go test ./internal/app -run '^TestRealGeoCandidateSharedDAT$' -count=1 -v
```

### macOS 外接构建盘（可选）

未配置外接盘的工作区继续使用原有路径。经常编译时，用 `make` 或 `./scripts/project-go` 复用同一份缓存。每次为 `GOCACHE` 或 `XDG_CACHE_HOME` 新建临时目录都会额外保留一套编译结果。

每个工作区可用未纳入 Git 的 `.build-volume` 文件指定一个外接宗卷，文件中只写 `diskutil info` 显示的 Volume UUID。先在该卷上创建专用的 `lazyclash/{go-build,go-mod,go-tmp,bin,test-artifacts}` 目录，将仓库的 `bin` 和 `.test-artifacts` 分别链接到其中的 `bin` 和 `test-artifacts`。切换前先保存已有文件，测试产物目录不能混放其他资料，会按保留规则清理。

构建和测试前会核对宗卷及链接。未挂载、换了同名盘或目录不安全时会停止。用 `./scripts/project-go env GOCACHE GOMODCACHE GOTMPDIR` 检查编译缓存、独立模块缓存和临时目录。首次使用时需下载依赖。源码、Git 和其他项目的 Go 缓存保持原位。

普通 `go` 命令不会自动读取该文件。其他工具可用 `python3 -B scripts/build_storage.py 命令 参数…` 启动，继承外接盘临时目录并关闭 Python 字节码缓存。显式输出路径仍按原样使用。脚本测试可运行 `python3 -B scripts/build_storage.py python3 -m unittest discover -s scripts -p 'test_*.py'`。

断开前先等待构建和测试结束。要恢复内置盘构建，先保存需要的外接盘文件，核对并移除仓库内的两个链接和 `.build-volume`，再恢复本地输出目录。无需删除外接盘中的文件。

## 真实终端

在装有 Go、Bash、Zsh 和 Fish 的 Linux 上，从仓库根目录运行以下命令，检查 `go run .`、`go run ./`、`go run main.go` 和有 Make 时的 `make run` 能否识别启动它们的 Shell。测试使用临时家目录，通过真实终端检查子 Shell 自动激活、退出后原会话的代理变量、手动加载、跨进程会话识别、代理开关和卸载清理，不启动 Mihomo。装有 Dash 和 `/bin/bash` 时还会检查临时 Bash 能否跳过已有的 `.bashrc`，并拒绝在 `sudo` 环境中提供临时会话。

```sh
mkdir -p .test-artifacts/shell
go build -o .test-artifacts/shell/lazyclash .
go test -c -o .test-artifacts/shell/shell.test ./internal/proxy/shellproxy
python3 scripts/shell-integration-pty.py --go-run \
  --binary .test-artifacts/shell/lazyclash --helper .test-artifacts/shell/shell.test
```

概览、设置、代理、连接、规则和日志都有独立的 PTY 脚本。以下示例在终端中运行概览测试夹具，检查中文界面在不同尺寸下的渲染与交互。

```sh
python3 scripts/overview-pty.py --lang zh-Hans --profile truecolor --scenario running
```

用 `python3 scripts/overview-pty.py --scenario desktop` 检查概览「代理设置」的整行悬停高亮。脚本在 160×45 下依次指向名称、齿轮、状态文字、开关和行内空白，核对控件配色与点击范围，并检查移出卡片后底色是否恢复。

用 `python3 scripts/overview-pty.py --scenario start-limit --profile truecolor` 在 239×54、80×24 和 160×45 检查 systemd 启动限频提示。脚本在 160×45 点击「重试」，模拟启动被拒，检查错误通知约 8 秒后消失，内核状态卡仍保留限频原因。再次重试成功后，成功通知保留约 3 秒。改用 `--scenario tun-notices` 可在 160×45 验证首次 TUN 授权提示由切换结果替换，启用和关闭成功通知各保留约 3 秒。该场景使用模拟授权，不执行 sudo 或修改路由。

「站点延迟」的四个场景覆盖默认四站的两行两列布局、闪电按钮的悬停与聚焦提示、单站和批量测试、超时与失败、增删改、拖动排序和「全部站点」列表。另用 `ip-route` 检查切换路由后，出口地址、归属地、风险系数和 IP 类型都来自最新一次查询。120×32 下悬停可查看完整归属地和被截短的英文 IP 类型，提示需避开地址。80×24 和 40×16 下检查长 IPv6 分别分成两行和三行，归属地保留州名。默认检查中英文、真彩、256 色和无色终端，使用内存后端模拟响应。结果截图包含 160×45、120×32、80×24 和 40×16。

```sh
python3 scripts/overview-pty.py --scenario websites --scenario manage-websites \
  --scenario website-diagonal --scenario website-list --scenario ip-route
```

「实时流量」的 PTY 测试按实际时间采样，检查图表是否占满卡片内宽、聚焦后六项读数是否都在时间轴下方可见。160×45 验证滚轮和 `PgDn` 能向下滚动两行看全读数，120×15 和 120×14 验证上下排列与同行显示的切换，40×16 验证窄屏简写。下面的命令覆盖正常采样、等待首帧、零速率、断流恢复和内核重启。只运行 `--scenario steady` 时，可加 `--samples 61 --png --keep-artifacts` 留下完整时间窗口的截图。

```sh
python3 scripts/traffic-pty.py --lang zh-Hans --profile truecolor \
  --scenario steady --scenario waiting --scenario zero --scenario gap --scenario restart
```

首装夹具在真实 PTY 中运行 TUI，内核、下载、订阅和服务操作由内存后端模拟。以下命令覆盖首次查询、内核与 GeoData 下载进度、下载中断、导入及首次启动重试。去掉 `--theme light` 可检查深色主题。

用 `--scenario import` 检查从结果卡进入常规订阅页后输入框自动获得焦点，成功后出现订阅卡片。用 `--scenario start` 检查结果卡默认聚焦「启动内核」，无需订阅即可启动，成功后直接显示概览。两种场景均不应出现睡猫动画。

彩色终端的 `phases` 场景检查首帧直接出现表单，版本查询期间可以展开来源菜单。160×45 和 120×32 检查双栏，80×24 检查单栏。从 160×45 依次调整到 239×54、80×24、60×20 再恢复原尺寸，检查单栏和双栏布局切换后安装按钮的位置与焦点。

GeoData 下载期间，双栏布局检查「Mihomo」在右侧「安装环境」中与「服务管理」左对齐，行末显示「已安装 ✓」，左栏操作区上方保留完整分隔线。单栏布局检查安装状态仍在最后一个文件下方。用 `slow-stall` 检查剩余时间在双栏紧跟已完成数量，在单栏与内核安装状态同排。

用 `--scenario options` 切换内核来源，核对版本号、「本地内核」的可执行文件路径和加速地址。确认「导入配置」单独说明订阅链接和本地配置文件。全屏首装直接显示居中的卡片，顶部没有品牌标识和步骤栏。默认双栏表单高 17 行，上下各留两行，手动启动提示与安装按钮同排。已有非默认配置时，右侧提示到「订阅」页管理配置。

用 `--scenario service-conflict` 检查同名服务阻止安装时的界面。确认安装向导保留进度和错误提示，按返回后没有开始安装。

手动选择「GitHub 加速」且没有历史地址时，检查输入框为空并提示填写可信的镜像地址。用 `--scenario mirror` 在 160×45、120×32 和 80×24 下检查首次安装。确认向导预选「GitHub 加速」并显示安装脚本选定的镜像地址，切回「直连」后重新查询版本。

`--scenario mirror` 和 `--scenario options` 模拟 SSH 会话，分别用鼠标和键盘打开候选镜像弹窗。检查完整网址指向当前语言的快速开始文档，打开和关闭弹窗期间始终留在全屏界面，按 Esc 或 Enter 返回后保留原加速地址。`mirror` 检查弹窗内的复制按钮，`options` 检查地址下方的复制按钮，两者发出的 OSC 52 请求都应包含文档链接。`options` 还验证返回后仍能预览下载 URL。桌面环境可用普通用户手动检查默认浏览器能否定位到候选镜像列表。

`phases` 还会点击底栏中的目标语言，检查 `L` 的位置和已查询的版本。随后按 `Ctrl+T` 隐藏底栏，用 `l` 或 `L` 切回，确认两种语言下画面都没有额外入口，再恢复底栏。检查卡片标题随 Mihomo 下载、解压、校验、安装和 GeoData 下载切换。安装完成后标题旁显示绿色 ✓。下载期间检查底栏已隐藏、取消按钮带有 `Esc` 提示且「已用时」与按钮同排靠右，进入 GeoData 阶段后核对已完成数量、四行进度和合计速率。安装结束后核对标题区的总用时、「尚未启动」及默认直连提示。用 Shift+Tab 从「启动内核」移到「导入配置」和 GeoData，确认橙色焦点跟随控件，展开详情后默认直连提示仍在，按钮位置不变。用 `success` 检查暂存完成后的 ✓ 和就绪数量，用 `slow-stall` 检查整体剩余时间在下载停滞时消失。`-download` 和 `-geodata` 分别记录这两个阶段。安装 Pillow 后可追加 `--png --keep-artifacts --output .test-artifacts/onboarding`，根据终端单元格生成截图。`-first` 显示版本查询期间的首帧，`-initial` 显示版本就绪后的表单，`-language` 和 `-hidden` 分别显示切换语言和隐藏底栏后的界面。`-result` 显示仍在首装页的安装结果，`-success` 显示返回概览后的界面。

```sh
mkdir -p .test-artifacts/onboarding
./scripts/project-go test -c -o .test-artifacts/onboarding/tui.test ./internal/tui
python3 scripts/onboarding-pty.py --binary .test-artifacts/onboarding/tui.test --test-binary \
  --lang zh-Hans --profile truecolor --theme light --size 160x45 --size 120x32 --size 80x24 \
  --scenario phases --scenario resume --scenario import --scenario start-retry
```

跨页改动可用以下脚本回放中英文操作。它们使用内存后端和真实伪终端。`empty-states-pty.py` 在 40×16、80×24 检查代理、连接、规则、日志的空状态及操作计数。`rules-pty.py` 覆盖从规则跳到代理再返回。`settings-pty.py --tabs-only` 覆盖分区跳转和页签位置。

`input-fields-pty.py` 检查输入框在 160×45、80×24、60×20、40×16 下的光标位置、清空按钮与草稿保留。在初始窗口按下中文字符的第二格并拖动，光标应停在该字符前。右键单击后仍能直接左键定位，鼠标上报保持开启。修改混合端口后，按一次 Ctrl+C 应提示再次按键将放弃改动并退出。这些输入操作都不应发出 OSC 52 剪贴板请求。

用下面的三个场景检查字段名。160×45 和 80×24 时，字段名应在输入框左侧并对齐文字行。高级设置在 60×20 和 40×16 时整组改为上方标签。两种布局中，说明图标与对应字段名都只隔一格。按 Tab 失焦、按 Shift+Tab 返回及清空内容后，标签和说明图标应保持原位，三行输入框的上边线保持完整。

```sh
python3 scripts/input-fields-pty.py --scenario website-address --scenario advanced-agent --scenario editor-command
```

`settings-pty.py --ports-only` 检查代理端口的分组和对齐、随机选号、开关悬停、停用后的端口保留、键盘焦点及保存。连续点击随机图标时，输入框、下一行和底部按钮应保持原位。测试仅短暂探测本机端口，使用内存后端。

`settings-pty.py --icons-only` 检查默认基础样式、预览取消与保存、预览和侧栏的两格间距、说明图标前的一格间距、说明图标两格都只显示提示且不触发整行设置、切回基础样式，以及切换图标时不发起字形查询。

截图脚本按伪终端的字符和颜色重绘画面，英文和图标共用 `--font` 指定的字体。下例使用完整的 JetBrainsMono Nerd Font Mono。检查中英文预览里的图标是否清晰，40×16 下补充字体名是否完整显示在同一行。要验证[补充字体](settings.md#图标缺失或显示为方框)的实际效果，请在本地终端打开图标预览。

```sh
python3 scripts/empty-states-pty.py --profile truecolor
python3 scripts/sidebar-status-pty.py --profile truecolor
python3 scripts/rules-pty.py --profile truecolor
python3 scripts/settings-pty.py --profile truecolor --tabs-only
python3 scripts/settings-pty.py --ports-only
python3 scripts/settings-pty.py --icons-only
# 保留中英文图标截图，检查图标是否显示成空方块
python3 scripts/settings-pty.py --icons-only --png --keep-artifacts \
  --font "$HOME/Library/Fonts/JetBrainsMonoNerdFontMono-Regular.ttf" \
  --output .test-artifacts/icon-review
```

macOS 和 Linux 均可检查产品启动时的终端配色。

```sh
make build
python3 scripts/theme-pty.py --binary "$PWD/bin/lazyclash" --colors-only
```

订阅导入和通知场景需要在 Linux 以普通用户运行，并指定可执行的本地 Mihomo。脚本会在临时实例中安装内核，让它保持停止，再检查真实的订阅导入、更新或通知。先将测试夹具构建到产品二进制旁边。

```sh
make build
./scripts/project-go build -o bin/lazyclash-fixture ./scripts/fixture
python3 scripts/profiles-pty.py --binary "$PWD/bin/lazyclash" --mihomo-bin "$MIHOMO"
python3 scripts/theme-pty.py --binary "$PWD/bin/lazyclash" --mihomo-bin "$MIHOMO" --notifications-only
```

`MIHOMO` 是这台 Linux 测试机上内核的绝对路径。订阅脚本会从订阅卡片的「⋯」进入「覆写」，在 160×40 终端依次保存、清空并修正无效 YAML。检查每次有效保存只发布一个配置代，错误输入留在原编辑器中，订阅原文、全局覆写和内核停用状态保持不变。加上 `--drag-only` 可单独验证卡片排序。各 PTY 脚本的 `--help` 列出可选的语言、颜色和场景。

加上 `--activation-only` 可单独验证订阅导入、重试和选用。脚本用本地 HTTP 服务分别模拟从自定义来源下载和从内置默认源加速下载，在 64 KiB 处暂停响应，检查速度降为零、已知总量时显示百分比。首次校验失败时，在 80×24 终端检查右上角提示、卡片原因和「重试」。内置默认源的第二个文件请求返回 HTTP 503 后，检查错误码只在卡片上显示一次，保留通知并打开「更改下载方式」，删除上游订阅后重试，再选用订阅。请求记录应表明只有失败的文件需要重试，校验阶段未改动运行目录。

最后让一张卡片保持在 GeoSite 下载中，再切换到需要另一份已缓存 GeoSite 的订阅。检查切换无需等待且没有新请求，并确认仍可新建、切换和编辑其他订阅。

## 客户端发行包

打包需要 [GoReleaser OSS](https://goreleaser.com/install/) v2，CI 使用 v2.20.6。普通的 `make build` 不需要它。下面的命令会清空并重建 `bin/packages/`，只生成本地快照，不会发布或更新分发渠道。

```sh
goreleaser check
make package
(cd bin/packages && sha256sum -c lazyclash_dev_SHA256SUMS)
```

macOS 上可将 `sha256sum` 换成 `shasum -a 256`。`make build`、`go install .` 和 `make package` 的默认版本均为 `dev`。默认快照的 `bin/release-meta/version.txt` 只包含 `dev`。用 `make package VERSION=v0.3.0` 在本地演练版本注入时，确认该文件和客户端的 `--version`、`-v` 均输出 `v0.3.0`。

在 Git 仓库中执行 `make build` 后，检查 `./bin/lazyclash --version` 和 `./bin/lazyclash -v` 输出相同，且与 `./bin/lazyclash about | head -n 1` 中的版本一致。开发版显示 `dev (提交号前八位)`，构建时有未提交改动应带 `-dirty`。使用 `-buildvcs=false` 构建开发版时，三处均回退为 `dev`。

每个 `.gz` 只压缩一个 `lazyclash` 可执行文件，供客户端更新使用。同名 `.tar.gz` 供在线安装和 v0.2.0 的内置更新使用，另含安装脚本、说明和许可声明，其中的程序应与 `.gz` 完全相同。验证两种架构的文件时，应能用 `gzip -dN` 在独立空目录中恢复同名程序。对照 `bin/release-meta/lazyclash_linux_<arch>.sha256` 核验程序摘要。npm 主包的 `LICENSE` 应与对应提交中的原文一致。两个架构包均应只含 `package.json` 和 `bin/lazyclash`。

正式[发行流程](settings.md#lazyclash-客户端更新与发布)发布后可从 Release 重新下载附件并重复校验。发版工作流会对八份附件生成 [GitHub 构建来源证明](https://github.com/actions/attest)。在下载目录运行以下命令。核对签名工作流为 `.github/workflows/release.yml`、源码提交为已批准的提交。快照不生成证明。

```bash
version=v0.3.0
: "${approved_sha:?请设置已核准的完整提交 SHA}"
test "$(cat version.txt)" = "$version" || exit 1
sha256sum -c "lazyclash_${version}_SHA256SUMS" || exit 1
for asset in version.txt "lazyclash_${version}_SHA256SUMS" \
  lazyclash_linux_{amd64,arm64}.sha256 lazyclash_${version}_linux_{amd64,arm64}.{gz,tar.gz}
do
  gh attestation verify "$asset" --repo tailscale-lan/lazyclash \
    --signer-workflow tailscale-lan/lazyclash/.github/workflows/release.yml \
    --source-ref refs/heads/main --source-digest "$approved_sha" --deny-self-hosted-runners || exit 1
done
```

在各自架构的 Linux 测试机上检查解压出的程序。`./lazyclash --version` 应输出预期版本，`./lazyclash --help` 应正常退出。将解压目录的绝对路径赋给 `PACKAGE`，在同一台测试机的项目目录中验收 Bash、Zsh 和 Fish 下的安装与 Shell 集成。

```sh
chmod 0755 "$PACKAGE/lazyclash"
python3 scripts/shell-startup-pty.py --binary "$PACKAGE/lazyclash"
```

Zsh 场景使用临时 `ZDOTDIR`，在测试进程中跳过 Debian 和 Ubuntu 的全局补全初始化，避免主机补全目录的权限询问抢占输入。测试等到用户 `.zshrc` 设置的提示符出现后，再检查会话和原有提示符钩子。

在专用 Debian VM 中，传入带稳定版本号（例如 `v0.2.0`）的可信 Linux 客户端，额外验收系统安装。测试需要免密 sudo、挂载命名空间和 `/usr/bin/curl`。脚本在私有挂载中临时覆盖 `/usr/local`、`/root` 和 curl，使用本地构造的发行包，不下载外部文件。检查 root 与 sudo 的安装位置、所有权、权限、更新失败后的旧版本和不安全目标拒绝行为。

```sh
./scripts/verify-install-linux.sh "$PACKAGE/lazyclash"
```

客户端手动升级可在不发布软件包的情况下验证。下列测试用本地归档检查校验失败、版本不符、取消、替换后回滚和弹窗确认。Linux 验证脚本还会用独立的临时 HOME 启动测试程序，覆盖真实运行文件的原子替换、旧进程拒绝再次发布、npm 和 Homebrew 路径识别及未知位置的保护。测试用本地 HTTPS 镜像处理版本查询、校验清单和安装包请求，检查损坏的安装包不会替换原程序、切换镜像后需要重新确认，HTTP 镜像只能检查更新。

```sh
./scripts/project-go test ./internal/selfupdate ./internal/cli ./internal/tui ./internal/proxy/shellproxy \
  -run 'Test(ClientReplacement|LinuxClientImage|InstallationSource|ClientUpgrade|ClientPackage|AboutClientUpdate|StablePackageEntry|MissingClientPath)' -count=1
```

用 `TestClientUpgradePTY` 预览客户端升级弹窗。以下命令在当前终端启动隔离夹具，按 `U` 打开弹窗。检查 160×45、120×32、80×24 和 40×16 下的列表缩进、版本、镜像地址和按钮。使用 v0.2.0 的双语说明时，确认中文界面仅显示四条中文说明，英文界面仅显示四条英文说明。在 40×16 下按 End 滚到底部，确认只有发行说明移动。点「下载并升级」后按 Esc 取消模拟下载。加上 `LAZYCLASH_CLIENT_PREVIEW_LANG=en` 可检查英文界面。设置 `LAZYCLASH_CLIENT_PREVIEW_SUCCESS=1` 可模拟成功，确认升级标题只出现一次，正文只说明如何使用新版本。

```sh
./scripts/project-go test -c -o .test-artifacts/client-upgrade.test ./internal/tui
LAZYCLASH_CLIENT_PREVIEW=accelerated \
LAZYCLASH_CLIENT_PREVIEW_NOTES="$(python3 scripts/release-notes.py v0.2.0)" \
  ./.test-artifacts/client-upgrade.test -test.run '^TestClientUpgradePTY$'
```

v0.2.0 的内置升级只识别 `.tar.gz`，新版识别 `.gz`，两者都应能升级。从上一正式版执行 `lazyclash upgrade --check`。核对 `source`、`installedVersion`、`latestVersion` 和 `canInstall`。用户标准路径安装应先测试取消，然后确认升级，重新启动后核对版本，并再次检查同版本不替换。npm 和 Homebrew 安装应只显示命令，分别用原包管理器完成升级。清理旧版本后新开 Bash、Zsh 和 Fish，验证终端代理仍可开关。核对原 Mihomo 进程和用户配置保持不变。

在干净的 Linux 测试账号中分别验证最新稳定版和指定版本。检查 `~/.local/bin/lazyclash --version` 与对应标签一致，Shell 启动文件未改变，且安装目录中没有临时文件。以下命令一次选用一条。

```sh
# 中文提示（默认）
curl -fsSL https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh
# 英文提示
curl -fsSL https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh
# 指定版本时改用以下命令
# curl -fsSL https://raw.githubusercontent.com/tailscale-lan/lazyclash/main/scripts/install-online.sh | sh -s -- v0.2.0
```

用 `python3 -m unittest discover -s scripts -p test_install.py` 在临时目录模拟断网和损坏的发行包。测试将脚本通过标准输入交给 `sh`，用独立的伪终端验证选择、重试、取消及校验失败后保留原程序。检查发行包下载时的进度条、速度、用时和预计剩余时间。换源后重新采样，续传只估算剩余字节。检查超过一小时的显示、未知总大小及连续 5 秒未收到数据时的占位符，完成时应移除预计时间。彩色终端中已下载部分为绿色，剩余部分为灰色，下载速度的数值和单位均为青色，预计剩余时间的数值为黄色。百分比、文件大小、标签、已用时间和占位符保持原色。检查 UTF-8 终端的部分填充和下载完成时的全绿进度条，确认响应未提供文件大小时仍显示已下载量和速度。直连 GitHub 时，将发行包限速到 128 KiB/s 以下并保持 8 秒，检查平均速度、分行列出的下载源和默认选项。在支持光标定位的终端分别检查 80×24、60×24 和 40×8。确认换源菜单只有 5 行，黄色标出低速提示，青色标出编号与输入位置。设置 `NO_COLOR=1` 后，进度仍应刷新，进度条和提示均无颜色。确认进度条或百分比在选项上方，输入编号后等待进度刷新，数字和光标仍在最后一行。直接回车或下载完成后，菜单应自动收起。忽略提示时下载应继续，按回车换源后只请求同一版本发行包的剩余字节。检查 `206` 响应的 `Content-Range` 与已下载位置和文件总大小一致，续传再次中断后使用新的偏移量。服务器忽略范围请求、返回 `416` 或分段不匹配时，应提示并从头下载。重新下载再次失败时，检查下次运行从两次下载中较大的有效偏移量继续。拼接后的文件必须通过原有 SHA256 校验。已选加速站或下载进度达到 90% 时不应出现低速提示。分别在英文和中文系统中验证两个入口的默认语言，检查 `--lang zh-Hans` 与 `--lang en` 覆盖入口的默认语言，提示语言一直延续到发行包内的安装脚本。自动化运行可传 `--non-interactive` 禁止询问和动态进度。显式指定加速站时使用 `sh install.sh --mirror https://gh-proxy.org/ v0.2.0`，只选择可信站点。

分别验证中英文 README 和官网的加速安装命令。README 从对应语言的官网入口下载脚本，官网首页和快速开始页则通过 gh-proxy.org 下载默认分支的脚本并显式传入 `--lang`。两种命令都应通过 `--mirror https://gh-proxy.org/` 下载发行包。核对 README 中的 npm 和 Homebrew 命令与官网一致。

下载版本标记、校验清单的单次请求限时 30 秒，发行包限时 30 分钟。连接限时 8 秒，持续约 20 秒无数据时中止。版本标记最多 128 字节，校验清单最多 64 KiB，发行包最多 64 MiB。使用本地 HTTPS 夹具验证时，先返回带 512 字节正文的重定向，再返回短版本号，确认中间响应不会被误判为版本文件过大。也要检查超限的最终文件不会进入安装流程。

跨进程续传使用同一测试账号和隔离的 `XDG_CACHE_HOME`。下载中按 `Ctrl+C`，记录 `lazyclash/installer/` 下的 `.part` 文件大小。重新运行安装命令，确认脚本重新获取校验清单，续传请求从已保存的字节数开始，成功后移除对应文件。版本、架构或校验值变化时不能复用旧文件。安装新版成功后，检查仅删除当前账号和架构下版本号更低的未完成下载。安装失败或缓存被占用时保留旧文件。缓存被其他进程锁定、路径不安全或没有 `flock` 时应使用临时目录。系统安装测试还会传入调用者的缓存目录，确认 root 只使用自己的缓存。

## Linux 虚拟机

在 macOS 上用 `orb list` 查看专用 OrbStack VM。已有测试机时，将其名称赋给 `VM`。新机可在仓库根目录执行以下命令，创建 Debian 12 测试机并准备用户服务和终端测试环境。

```sh
VM=lazyclash
orb create debian:12 "$VM"
orb -m "$VM" sh -ec '
  sudo apt-get update
  sudo apt-get install -y --no-install-recommends bash zsh fish python3 curl ca-certificates openssl iproute2 procps acl libcap2-bin dbus-user-session nftables unzip jq
  sudo loginctl enable-linger "$(id -un)"
'
orb -m "$VM" systemctl --user is-active default.target
```

手动测试时，在 macOS 终端运行 `./scripts/dev.sh "$VM"`，进入虚拟机后输入 `lazyclash`。每次调用都会通过 OrbStack 的 `mac` 命令在宿主运行 `go build`，再在 Linux 中启动。Go 检查 `bin/linux-<架构>/lazyclash` 的构建 ID，匹配时复用已有程序，跳过重新链接。此入口需要共享项目目录，使用虚拟机内的默认实例。输入 `exit` 返回 macOS。只有一台名称为 `lazyclash` 或以 `lazyclash-` 开头的虚拟机时，可以省略参数。

通用 Linux 检查需要普通用户和 Python 3。在 macOS 上运行以下脚本，宿主构建对应架构的测试程序，再到 VM 中按包执行。

```sh
./scripts/verify-linux.sh "$VM"
```

如果 VM 同时具备 Bash、Zsh 和 Fish，脚本会额外构建 Linux 版 lazyclash，并通过 `TestShellIntegrationPTY` 在每种 Shell 的两个独立终端中运行。用例使用临时家目录，检查首次加载立即生效、重复加载、会话隔离、端口同步、关闭后清除代理地址和还原绕过列表。缺少任一 Shell 时，脚本会提示跳过这组用例，继续执行其他检查。

### systemd 和真实 Mihomo

在专用 Linux VM 中可单独核对 systemd 属性和进程计时。CentOS 7 的 systemd 219 可在 root 系统实例运行以下测试。第一项查询独立服务名，系统实例还会用 `systemd-analyze verify` 检查临时生成的服务文件。第二项启动、重启并停止短时 `sleep` 服务。两项都不会启动 Mihomo。

```sh
LAZYCLASH_TEST_SYSTEMD=1 LAZYCLASH_TEST_SYSTEMD_UPTIME=1 \
  ./scripts/project-go test ./internal/service -count=1 -v \
  -run '^TestSystemd(Manager|ProcessUptime)Integration$'
```

使用用户 manager 可用、已启用 linger 的 systemd VM。用户服务验收通过独立的测试夹具注入随机服务名、临时数据目录和本机端口，检查安装、升级、配置应用、控制 API、终端交互及退出清理。默认直连下载官方内核。需要沿用 VM 的 HTTP(S) 代理环境时，使用第二条命令。

```sh
./scripts/e2e.sh "$VM"
# 使用环境代理时运行
./scripts/e2e.sh "$VM" --download-method environment
```

本地安装用例启用自启并启动测试服务后，向 `core uninstall` 重定向输入 `y`，检查退出码为 2、提示包含 `--yes`、进程 PID 和自启状态保持不变。再运行 `core uninstall --yes`，核对 systemd 已卸载服务，安装目录、运行记录、停机标记和卸载日志均已清理。

局域网访问用例从虚拟机 IPv4 主路由表中读取默认路由的首选源地址。若路由未指定源地址，则读取对应网卡的主 IPv4 地址。这样即使用户 TUN 接管了到 `host.orb.internal` 的路由，macOS 也能探测虚拟机的局域网地址。关闭局域网访问时，宿主机必须连接失败（curl 返回 7），测试源站不能收到请求。开启后，宿主机必须收到 HTTP 200 和预期正文，源站恰好收到一次请求。

单独验证手动启停和崩溃重启时，将 `lazyclash-fixture` 放在产品二进制旁，`MIHOMO` 指向 VM 内的真实内核。在 VM 内运行下列命令。脚本使用临时目录、随机用户服务名和空闲端口，连续手动启停六轮、重启六次，再用 pidfd 向核对过可执行文件的临时内核发送 SIGKILL。检查自动重启五次后停止，且无需等满一分钟即可手动恢复。

```sh
python3 scripts/core-toggle-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO"
```

配置代用例在真实热加载及仅原文变化的磁盘提交后，核对当前代和上一成功代的独立原文，并用测试工具 `lazyclash-fixture` 的 `generation-stats` 操作交叉检查。该操作只读并输出 JSON，跳过事务恢复。`History` 包含正常保留的上一代，`Incomplete` 表示统计可能不完整。双作用域和内置托管用例也核对配置代数量。在隔离实例上可用 `./scripts/project-go test -count=1 ./internal/app -run '^TestGeneration(Retention|Stats)'` 复查事务保护、文件替换和引用释放。文件占用用例需要支持租约的 Linux 文件系统。

使用没有 lazyclash 配置和同名用户服务的专用虚拟机账号验证终端代理。将 `lazyclash-fixture` 放在产品二进制旁，`MIHOMO` 指向 VM 内已有的真实内核。在 systemd 上，脚本会使用真实的 `lazyclash-mihomo.service` 和用户配置目录。请使用没有现成 Fish 集成的测试账号。

运行 `python3 scripts/overview-pty.py --scenario terminal-start --profile truecolor`，在 120×32、80×24、40×16 检查启动确认、首次激活的两个选项以及取消后恢复「已关闭」且未写入剪贴板。这个场景使用内存后端。改用 `--scenario terminal-toggle` 可在 160×45、120×32 和 80×24 检查已加载集成时概览只更新开关，省略成功通知。

用 `--scenario temporary-bash --scenario manual-dash` 检查临时 Bash 选项、悬停说明和手动配置入口。真实内核用例 `--temporary-bash` 从 Dash 打开临时 Bash，验证启停、HTTP 和 SOCKS 访问、启用验证后的同步、退出后原环境和启动文件保持不变。

`--cli` 在交互式 Bash、Zsh 和 Fish 中验证按需启动、重复开关、跨会话隔离、清除代理地址、保留手动修改、恢复绕过列表和 `off --stop`。用本机 HTTP 请求保持一条活跃连接，验证停核会给出断连提醒，空闲和重复停核时静默。它还会检查非交互调用不会启停服务，并通过本地 HTTP 服务检查用户验证和端口设置。这个场景也适用于没有 systemd 的 Alpine 测试机，会使用临时配置目录并检查内置监护进程拒绝开机自启。

```sh
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO" --cli
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO" --temporary-bash
```

下面的 TUI 验收需要 systemd。前两项通过代理请求 GitHub，最后一项使用本地 HTTP 服务。

```sh
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO"
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO" --missing-reference
python3 scripts/shell-tui-e2e.py --binary "$PWD/bin/lazyclash" --mihomo "$MIHOMO" --new-terminal-default
```

「允许局域网」用例从设置弹窗保存，在 VM 内用 `ss` 核对 Mihomo 的 TCP 和 UDP 监听，并通过 OrbStack 的 `mac curl` 从 macOS 宿主机请求 VM 内的回环 HTTP 服务。开启并绑定虚拟机网卡后应返回 HTTP 200，关闭后仅回环可用。用例同时开启所有接口并补齐临时实例缺失的 GeoSite 数据，以触发需要重启的保存。选择「返回编辑」后进程继续运行，确认「应用并重启」后，用户服务日志应只新增一次停止和一次启动，且 PID 随之变化。

同一套件还会在独立的普通用户实例中通过设置页验证四种恢复行为。

- **DNS 覆写**使用两个回环 UDP 上游和三个不同域名。经私有 Unix 套接字查询，验证开启前由订阅上游应答、开启后由实例上游应答。重新打开客户端，确认能读取已保存的覆写，关闭后恢复订阅上游。三次查询的服务 PID 保持一致，设置页摘要和状态 JSON 不显示覆写地址。
- **TCP Keep Alive**关闭后，新建 SOCKS 连接的服务端没有保活计时器。重新开启后，从 Linux TCP 表读取首次探测前的 3 秒和发送探测后重新计时的 11 秒。
- **外部控制**停用时，HTTP 和 HTTPS 均拒绝连接，私有 Unix 套接字仍可管理内核。重新开启后，测试使用 VM 内 `openssl` 生成的临时证书验证 TLS，并检查原 API 密钥、CORS 私有网络响应头和自定义 DoH 路径返回的本地 DNS 记录。普通用户实例在内核停止时验证保存的非零路由标记，运行时使用标记 0。
- **免验证网段**配置为 `127.0.0.2/32`。删除最后一个账号后，两个测试来源都可匿名访问。添加新账号后，该网段仍可匿名访问，另一个来源匿名请求返回 HTTP 407，使用新账号返回 HTTP 200。

可在同一类虚拟机上使用已有的真实 Mihomo 单独运行配置验收。将 Linux 架构匹配的产品和测试夹具 `lazyclash-fixture` 放在同一目录。脚本创建独立实例和用户服务，检查 YAML 合并、订阅刷新、规则意图保留、热加载及回滚。

```sh
python3 scripts/configuration-e2e.py --binary "$PWD/bin/lazyclash" --mihomo-bin "$MIHOMO"
```

用户与 root 实例并存、用户和整机 TUN 及故障恢复使用发行包验收。在宿主执行 `make package VERSION=dev`，解压与 VM 架构匹配的归档。传入宿主上解压出的 lazyclash 和 VM 内已有的 Mihomo，两者均使用绝对路径。此场景需要 VM 内的免密码 sudo 和空闲的测试资源。仅在一次性 VM 中运行。系统会部署受保护的辅助程序和激活模板，重新验收时应使用同一构建的辅助程序。

在没有 `~/.local/bin/lazyclash` 的一次性账号下运行。首次验收应使用未安装系统 lazyclash 和网络辅助程序的干净 VM。脚本使用 `install -Dm 0755` 安装到用户目录，先测试普通用户，检查取消时未部署、确认后系统副本内容和权限正确，且没有遗留安装暂存目录。已有可信入口时走复用授权路径。

用户用例还检查 UID 路由隔离、反复开关时原 PID 与已建立的 CONNECT 隧道、过滤表消失、工作进程被终止、重启和主动撤权。整机用例检查已有规则引用空路由表时拒绝接管、非 root 内核的权限、IPv4 HTTP 转发、DNS 劫持和停止后的资源清理。VM 有全局 IPv6 地址时，也验证 IPv6 HTTP 流量经过 TUN。验证 IPv4-only 启动时，使用没有全局 IPv6 地址的专用 VM。

```sh
./scripts/service-scopes-e2e.sh "$VM" /absolute/packaged/lazyclash /absolute/vm/mihomo
```

在命令末尾加 `--geodata-only` 可单独验证用户和系统实例的 GeoData。此场景无需启用 TUN，仍须使用一次性 VM。脚本使用回环地址提供数据库和校验和，核对管理页的来源、就绪数、停机补齐、运行中更新和失败回滚。

- 核对跨地址复用、缺分类时补库，以及校验未选中订阅时不改运行目录。使用兼容库时，选用订阅和增删全局覆写 `geox-url: null` 均保持原来的分流和内核 PID。
- 撤掉互不兼容的两份 GeoSite 下载资源后，往返切换 7 次。再开启 Fake-IP，分别使用 `memconservative` 和 `standard` 同时切换 GeoSite 与 GeoIP DAT，各切换 4 次。检查原始下载源零请求、文件内容和权限、内核 PID，以及四个域名和四个 IP 的实际分流。
- 已有 CONNECT 隧道持续收发，其中一条经过只在订阅 A 中定义的 HTTP 代理。切到 B 后检查新请求不再使用这个节点。另保留同一个 SOCKS5 UDP 会话，每次换库或原进程回滚后检查双向收发，以及目标端看到的出口地址和端口。
- 让 GeoSite 写入成功而 GeoIP 写入失败，确认原进程和隧道保留，原库和原分流恢复。在加载正式配置期间改写文件，分别检查写入不同内容时的原进程回滚和写回旧内容时的重启恢复。强制终止管理程序后，检查下次调用可以离线恢复。需重启的场景单独验证就绪失败与中断恢复。

### 无 systemd 的内置托管

在专用 Alpine VM 中验证监护进程、退出 SSH 后的运行状态、异常重启、用户与 root 实例并存，以及 TUN 清理。脚本在回环 SSH 会话中使用一次性测试账号，先在 sudo 密码提示处按 Ctrl+C，核对代理和权限未变，再通过终端输入随机测试密码。后续启停仅允许程序安装的固定唤起命令。

环境需要 iproute2、nftables、sudo、Python 3、OpenSSH 和可用的双栈 TUN。此用例刻意限制临时账号只能执行精确的授权和撤权命令。请按[管理员预装方式](permissions.md#普通用户首次开启)将同一份测试构建安装到受保护的辅助程序路径。将仓库的 `scripts/` 放在 VM 中，并把匹配该机架构的 `lazyclash`、`lazyclash-fixture` 和 `mihomo` 放在同一目录。增加可执行的 `mihomo-old` 可验证 TUN 开启时暂存新版、原进程继续运行，以及重启复用原授权。

```sh
sudo python3 scripts/builtin-e2e.py /absolute/path/to/test-binaries --evidence /tmp/lazyclash-builtin-evidence
```

### Linux amd64 隔离验收

在 GitHub Actions 的 **Linux amd64 acceptance** 中选择 `master` 手动运行。推送到 `master` 时，修改该工作流、`scripts/verify-amd64.sh` 或 `scripts/service-scopes-e2e.py` 也会触发验收。

工作流在支持 KVM 的 x86_64 主机上生成并校验两个本地快照，按固定 SHA-256 校验 Mihomo v1.19.34，随后启动没有外网网卡的 Debian 12 虚拟机。虚拟机用模拟网卡和本地 HTTP、DNS 服务验证双栈路由，整机 TUN 只影响虚拟机。版本快照用于系统安装和 Bash、Zsh、Fish 启动测试，开发快照用于 systemd 双实例、用户与整机 TUN 和撤权测试。正式版本首次授权所需的公开摘要须在发布后另行验证。工作流不会创建标签或发布附件。

## 结果和证据

经统一记录器运行的测试将最近一次摘要写入 `.test-artifacts/managed/summaries/`。失败材料保存在 `.test-artifacts/managed/failures/`，共用 2 GB 预算。支持截图的 PTY 脚本可加 `--png --keep-artifacts --output 目录` 导出画面。顶层导出目录自动保留 7 天，并共用 2 GB 预算。需要长期保留的导出目录可在目录根部放置 `.keep` 文件。也可以运行 `make clean-test-artifacts` 立即执行同一套清理。`scripts/project-go` 会在最后一个并发构建退出后将项目 Go 缓存限制在 2 GB 左右。向他人分享前应检查订阅地址、API 密钥和原始配置是否已脱敏。

2026 年 12 月 25 日，在 Debian 12/arm64 的 systemd 用户和系统实例中，Mihomo v1.19.35、v1.19.36 分别通过上述 GeoData 验收。两份不兼容的库已缓存后，每组切换 15 次，合计 60 次。全程未访问原始下载源，PID 保持不变，原 TCP 隧道持续收发。双库切换还验证了 SOCKS5 UDP 会话保留、实际分流及故障回滚。此项测试未开启 TUN。

2026 年 12 月 18 日，Debian 12/arm64 通过 Linux 测试、真实终端、系统安装、交互式 Shell 和 systemd 双实例验收。Debian 与 Alpine 3.22/arm64 均通过真实 Mihomo 的用户和整机 TUN 验收。Alpine 使用内置监护进程，管理员预装了相同构建的辅助程序。

2026 年 12 月 14 日，用户与整机 TUN 在 Debian 12/arm64 的 systemd 和 Alpine 3.22.8/arm64 的内置托管中通过验收。Debian 另行验证了用户服务随系统冷启动恢复。Alpine 用 Mihomo v1.19.33 到 v1.19.34 验证更换内核和复用授权。当时 Linux/amd64 仅验证打包。

2026 年 12 月 2 日的端到端验收覆盖 Debian 12/arm64 的 systemd 后端和 Alpine 3.23.8/arm64 的内置后端，使用 Mihomo v1.19.33。两个发行架构均已验证打包。上述服务、SSH 和 TUN 运行结果来自 arm64。历史逐次记录可在本文件的 Git 历史中查阅。
