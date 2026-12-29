<p align="right"><a href="CHANGELOG.md">English</a> · <b>简体中文</b></p>

# 更新记录

每个版本一节，新的在上。GitHub 发布页上的发版说明取自 [CHANGELOG.md](CHANGELOG.md)（英文）里该版本标题下的文字，由 `go run ./tools/dev release` 发布；候选版本（`v0.2.0-rc.1`）用它对应的那个版本的一节。这一份是它的中文版，两份一起改。1.0 之前，次版本号（`0.Y.0`）的变化可以包含不兼容的改动，写在「需要注意」里。

## 0.2.1（2026-12-29）

这一版修好了几处个人密钥或仓库令牌可能发到错误主机的问题，并改用没有已知漏洞的 Go 版本构建，建议服务端和 `rgd` 都升级。另外多支持两个 AI 工具，加上本机的 Skill MCP 服务。

### 包含什么

- **多支持两个 AI 工具：Pi 和 DeepSeek Harness。** 都能收到 Skill。DeepSeek Harness 还会读 `~/.agents/skills`，Codex 已经装在那里的 Skill 不会再写第二份。在 macOS 上用 Pi 1.5.2 和 DeepSeek Harness 0.2.2-rc.5 核对过。
- **本地账号密码的最短长度成为平台设置。** 管理员可以在「设置」里选 8 到 12 个字符；默认仍是 12，上限仍是 256。只检查新设的密码（首次设置、邀请、改密码、`rgd-server reset-admin`），已有的密码照常可用。
- **`rgd mcp skills`：本机的 Skill MCP 服务。** AI 工具可以列出本人能用的 Skill、预览安装某一个，并把已安装 Skill 的本机改动导出成 Git 补丁，不向外发送任何内容。安装要加 `--allow-install`，而且只执行预览过的那份计划。
- **Skill MCP：提交草稿，以及把 Skill 交给 Git 管理。** 加上 `--draft-source <目录>`（可写多次），AI 工具可以预览本机的 Skill 并提交为草稿；再加 `--allow-draft-update`，也能提交已发布 Skill 的本机改动。只读取写明的目录，预览 10 分钟内有效、提交的正是列出的那些文件，没有人发布就不会生效。管理员可以把上传的 Skill 绑定到内容完全相同的资源仓库。控制台多了一页接入说明。

### 需要注意

- **资源没有草稿时，`PUT /api/v1/resources/{code}/draft` 和 `PUT /api/v1/resources/{code}/draft/bundle` 现在会拒绝过期的 `If-Match`。** 以前资源没有待发布的草稿时（例如刚发布过，或第一次创建），`If-Match` 会被忽略；现在两个接口都返回 `412 Precondition Failed`，免得客户端拿着旧草稿的 ETag 覆盖刚发布的内容。
- **MCP 的请求头带个人密钥、地址又是别的电脑的明文 `http://` 时，现在是必须修复的问题。** 否则密钥会不加密地经过网络。请改用 `https://`；`localhost` 和回环地址仍可用 `http`。
- **`rgd mcp run`、`serve`、`call` 不再跟随 MCP 服务到别的主机、或从 `https` 到 `http` 的跳转。** 服务换了地址的话，请把新地址写进 `server.url`。同一主机上的跳转照常可用。
- **资源仓库的令牌不再带到别的主机。** 仓库地址改到另一台主机（或端口）时，必须同时填新令牌，或者删除已保存的；走 API 时，`PATCH /api/v1/sources/{source_id}` 否则返回 `credential: required`。仓库的服务器跳转到别的主机时，拉取会失败并写明是哪台主机：请改成新地址。同一主机上的跳转（例如仓库改名）照常可用。

### 修复

- `rgd sync --repo <地址>` 之后，`rgd status` 说没有配置资源仓库，提示的命令照着敲会失败。现在它和上次同步的仓库比对，命令带上 `--repo`、`--branch`、`--dir`、`--product`。
- 在 Mac 上打的资源包（`tar` 或访达的「压缩」）因为 macOS 加的元数据（`._*`、`__MACOSX/`、`.DS_Store`）上传时被拒。现在服务端会去掉它们。
- Windows 上 `sync`、`status`、`uninstall` 显示目录时混用两种分隔符（`%USERPROFILE%\.rigdepot\backup/`），现在统一以反斜杠结尾。找不到 Git 程序时，提示里的路径不再把反斜杠写成两个。
- 安全：MCP 服务返回跳转时，`rgd` 会把请求头里的个人密钥原样带到新地址，即使是别的主机或明文 `http`。
- 安全：改用 Go 1.26.12 构建，go-jose 升到 4.1.6，golang.org/x/net 升到 0.64.0，修复之前所用版本的已知漏洞。
- MCP 服务不回答时，AI 工具关闭输入后 `rgd mcp run` 和 `rgd mcp serve` 不会退出。现在最多再等 5 秒。另外，只要有一个 HTTP 服务接受连接却不回答，`rgd mcp serve` 后面的其他服务也都用不了；现在 30 秒后放弃它。
- 部署文档里给安装包运行 `rgd-server` 命令的写法，会因为读不了 `/etc/rigdepot/server.env` 报「Permission denied」。
- 安全：资源仓库的服务器跳转到别的主机，或者管理员改了地址却没换令牌时，只读令牌会被发到那台主机。
- 安全：同一时刻发来的多个错误密码可以绕过账号锁定，因为每次都是检查完才计数。现在先计数再检查。
- 正在改密码的那一刻，如果有人用旧密码登录，可能把旧密码写回去。

## 0.2.0（2026-12-03）

这一版加上了环境：资源仓库可以描述团队的开发、测试、预发、生产环境，以及其中的服务器和数据库，`rgd` 把它们写成一份给 AI 读的环境地图，并按环境的级别限制 AI 能用的 MCP 工具。这一版只有描述和按级别过滤，还没有访问能力：预发、生产不给 AI 任何工具，也没有授权和共享凭据的下发。

### 包含什么

- **三种新资源类型：环境、服务器、数据库**（`envs/`、`servers/`、`databases/` 下各一个 YAML）。环境有级别：`dev`、`test`、`staging`、`prod`，固定这四个。三种都只是描述：在哪、做什么用、人怎么连、什么不能做；口令只能是整值的 `${secret:名字}` 引用。MCP 可以用 `env`、`database` 绑定一个环境和它的库，用 `tools[].statement` 标出装 SQL 的参数；`rigdepot.yaml` 的密钥可以标 `shared: true`。资源仓库格式仍是 `schema: 1`，只加了类型和可选字段。见 [docs/environments.zh-CN.md](docs/environments.zh-CN.md)。
- **环境地图。** 同步时把一个人拿到的全部环境、服务器、数据库写成一个 Skill `rgd-environments`：`SKILL.md` 一张总表，每个环境一页。装进 Claude Code 和 Codex，OpenCode 读 Claude Code 的那一份。地图里没有任何口令，也没有 `${secret:…}`。`sync --plan` 列出地图写到哪里，以及哪些工具因为级别不给 AI。Agent 的 `binds` 写了环境、服务器或数据库时，下发的说明指向这份地图。
- **按级别过滤 AI 能用的工具。** 单一入口（`rgd mcp serve`）和 `rgd mcp call` 对绑定了环境的 MCP：`dev` 和没绑定的照旧全给；`test` 只给标了 `statement`、没标 `writes` 的工具，写工具和没标注的都不给；`staging`、`prod`（以及级别不明的）一个都不给，MCP 进程不启动，也不读它的密钥。被隐藏的工具按名字直接调也调不到，回答会说明原因。不经 `rgd` 代理的地方（`native-env`，或者工具不能启动 stdio 入口），绑定 `test` 的 MCP 改以按需 Skill 下发，只列给 AI 的工具。
- **预发、生产不给连接细节。** 环境地图和 `GET /me/envmap` 用同一个判断：AI 不该连的条目（全部预发、生产，加上档位为 `none` 的）去掉共用账号、登录方式、跳板、端口、通道和单次限制，只留主机、库名和用途。
- **检查规则从八条增加到十二条。** 新的 `envcreds`（环境类资源和 MCP 里的字面口令、地址里的口令、像令牌的串、被没绑定环境的 MCP 引用的共享密钥）、`envref`（引用指向存在且类型对的资源，跳板不成环）、`envtier`（每个级别允许什么，比如生产的档位只能是 `none`、绑定预发或生产的 MCP 不能有写工具），都是必须修复；`frontmatter`（Agent 的 `AGENT.md` 开头自带别的工具的 frontmatter）是建议修复。`dangerous` 多两项：`destructive_sql`（DROP、TRUNCATE、不带 WHERE 的 DELETE / UPDATE，建议修复）和 `prod_target`（Skill、工作流、Agent 里同一行既点到同一仓库的生产环境、又是写操作，必须修复）。见 [docs/checks.zh-CN.md](docs/checks.zh-CN.md)。
- **`rgd env list` / `rgd env show`**，在命令行里看自己的环境地图：按级别列出环境、服务器、数据库和「AI 能做什么」，缺哪个密钥。来源和 `sync` 一样（`--repo`、服务端或 `repo.url`），`--json` 输出 `rgd.envs/v1` 和 `rgd.env/v1`。
- **服务端。** 从资源仓库导入环境、服务器、数据库，也能在网页上登记：只能引用已发布的资源；个人（`me`）范围只能是开发环境；字面口令直接拒收、不落库。新接口 `GET /api/v1/me/envmap` 给出本人的环境地图（不含口令和密钥引用）。0.2.0 之前的 `rgd` 拿不到绑定 `test`、`staging`、`prod` 环境的 MCP（见「需要注意」）。迁移 `0019` 给密钥定义加上 `shared`。
- **控制台的「环境」页。** 级别条、按级别分泳道的环境卡片、服务器和数据库两张表；详情抽屉看概览、AI 看到的地图页和工具、仓库里的文件；管理者可以登记环境、服务器、数据库（口令只能选密钥名，没有口令输入框），生成要放进仓库的文件，或者只在网页登记成草稿；下发预览列出地图和每个通道工具给不给 AI。资源管理里新建资源也能选这三种类型。
- **示例仓库**加了四个环境（商城开发、商城测试、支付测试、商城预发）和配套的服务器、数据库，以及两个可选的库通道 MCP（一个绑定测试库，一个绑定预发库）。

### 修复

- 登录服务端且 `mcp.mode = direct` 时，同步给绑定 `test` 环境的 MCP 写的是一条 `rgd mcp run`，而 `rgd mcp run` 原样转发、不按级别过滤，测试库的写工具因此会到 AI 手里（只在 0.2 开发期间存在，0.1.0 没有环境）。现在这类 MCP 在 direct 模式下改以按需 Skill 下发，调用经已过滤的 `rgd mcp call`；`rgd mcp run` 也不再启动绑定 `test` 及以上、或级别不明的 MCP，不管条目是谁写的：它不列任何工具，每次调用说明为什么、该用什么。
- Agent 的 `AGENT.md` 开头自带 frontmatter（比如从 Claude Code 抄来的）时，下发的文件里出现两段 frontmatter，第二段成了正文。现在下发时去掉入口自带的那段，只留 `meta.yaml` 生成的；新的检查规则 `frontmatter` 提醒作者把名称和描述写进 `meta.yaml`。
- 主目录（`HOME`，Windows 上是 `USERPROFILE`）不存在或不是目录时，`status`、`sync`、`uninstall`、`enable`、`disable` 报的是「Internal error」；现在说出是哪个目录、要设哪个环境变量（`--json` 的错误码 `home_missing`、`home_not_dir`）。
- 用 `sync --repo` 同步过、但没配置仓库时，`rgd status` 首行说「没有配置资源仓库」，像是什么都没装；现在说出上次从哪个仓库同步、怎么和它比较。
- 网页登记、上传的资源引用了没发布的资源时，接口错误里的 `errors[].field` 是空串；现在指出引用写在哪个字段（契约要求它非空）。
- 测试：两个偶发失败。端到端测试新构建的程序在 macOS 上第一次运行要等系统检查（实测十几到几十秒），计入了等服务端就绪的期限：现在先预热再计时，上限可用 `RGD_TEST_START_TIMEOUT` 放宽。服务端测试伪造登录状态 cookie 的方式有 1/64 的机会没改动 cookie。

### 需要注意

- **示例仓库要求 `rgd` 0.2.0 以上**（`rigdepot.yaml` 写了 `requires.rgd: ">=0.2.0"`），0.1.x 的 `rgd` 读它会整个拒绝并提示升级。你自己的仓库里有绑定预发或生产环境的 MCP 时也必须这样写（`envtier` 会拦）。
- **0.1.x 的 `rgd` 拿不到绑定 `test`、`staging`、`prod` 环境的 MCP。** 服务端默认接受同一版本和上一个小版本的 `rgd`，也就是 0.1.x 照样能同步；但 0.1.x 不认识环境绑定，会把这类 MCP 当普通 MCP 装上，工具全给。所以服务端对 0.2.0 之前的 `rgd`（看它的 `User-Agent`）不下发这类 MCP，连同只因它们才下发的资源和只有它们用到的密钥，并在日志里写明没给哪些（「withheld from a command line before 0.2.0」）。绑定 `dev` 或没绑定环境的 MCP，以及其他一切，0.1.x 照常拿到。要让大家拿到这些 MCP，请大家升级 `rgd`；在控制台「工具适配」里把最低版本调到 0.2.0，则 0.1.x 不再能同步、会提示升级。
- **检查规则集版本从 1 升到 2。** 已发布的版本保留当时的检查结果；之后的导入、上传和网页登记按新规则检查，以前能发布的内容可能被新的必须修复项拦住，比如 MCP 的连接地址里带了口令（即使是 `${secret:…}` 引用）。发布前可以先用 `rgd check --repo` 对仓库跑一遍。
- **共享凭据这一版只记下来。** `shared: true` 的密钥不会下发给别人：用到它的每个人都要自己 `rgd secret set <名字>` 填一遍。
- **`rgd mcp run` 拒绝启动绑定 `test` 及以上（或级别不明）的 MCP**，即使是旧版同步写下的条目。升级 `rgd` 之后运行一遍 `rgd sync`，换成按需 Skill 或单一入口。`dev` 和没绑定环境的 MCP 不受影响。
- **Agent 的 `AGENT.md` 自带的 frontmatter 下发时被去掉**，里面只对某个工具有效的设置（比如 `tools`、`model`）不会再带过去。
- **Windows 仍是预览**，和 0.1.0 一样：这一版没有 Windows 的修复，GitHub Actions 的 Windows 上还有测试失败，也没在 Windows 真机上验证过。`go run ./tools/dev check` 在 macOS 上和 Linux 容器里（`check-linux`）跑过，浏览器测试只在 macOS 上跑过；发版工作流发布前会在 GitHub Actions 的 Linux 上再跑一遍完整的 check。
- 0.1.0 的其他已知限制照旧：可执行文件和 `checksums.txt` 没有签名，单一入口在 OpenCode 上还没验证过，没有无人值守的服务端初始化，服务端有些文字只有英文。`prod_target` 和 `envtier` 只和同一批里看得到的环境比：只在网页上登记的生产环境，不会拿来检查仓库里的 Skill。

### 升级

- **服务端：**换程序或镜像标签再重启，启动时自动执行迁移 `0019`（给密钥定义加一列）。开始之前做一份备份、确认主密钥在手边。用 SQLite 时服务端在迁移前自己写一份 `pre-migrate-…` 快照；用 PostgreSQL 时请先自己 `pg_dump`。迁移后旧版程序不能再打开这个库，要退回 0.1.0 得恢复迁移前的快照。见 [docs/deploy.zh-CN.md](docs/deploy.zh-CN.md#升级)。
- **`rgd`：**重新运行安装命令（或 `brew upgrade --cask rigdepot`、`scoop update rigdepot`），然后 `rgd sync`。0.1.0 写下的本机清单和 MCP 记录照常读，绑定环境的字段读成没绑定。
- 资源仓库格式（`schema: 1`）和接口（`/api/v1`）都只有新增：新的类型、可选字段、`GET /me/envmap` 和几个新的错误码。

## 0.1.0（2026-11-25）

Rigdepot 的第一个版本：命令行 `rgd`，以及团队服务端 `rgd-server` 和它的网页控制台。两者出自同一个仓库，版本号相同。

### 包含什么

- **不连服务端的 `rgd`。** `sync --repo` 把一个 Git 仓库里的 Skill、MCP、工作流、Agent 和知识库装进 Claude Code、Codex 和 OpenCode。`sync --plan` 先列出要动的每个文件和每条配置；不经同意不改工具的全局配置。`status`（带 `--diff`）找出之后被改过的，`uninstall` 只撤销本机清单里记着的，`check` 跑八条入库检查规则，`doctor` 检查本机环境。另有 `enable` / `disable`、`flow next`、`config` 和命令补全。
- **连服务端的 `rgd`。** `login`（在浏览器里确认一个码）、从服务端目录 `sync` 并上报安装结果、按设备加密下发的个人密钥（`secret`）、填好密钥再启动的 MCP（`mcp run`，以及把它们合成一个入口的 `mcp serve`）、`feedback`。
- **`rgd-server`。** 初始化向导、本地账号、OIDC 和 GitLab 登录、邀请和开通申请、产品及其成员和角色、访问令牌、定时拉取的资源仓库、目录（草稿、入库检查、版本、发布和回滚）、上传资源包和在网页上登记 MCP、向 `rgd` 下发、静态加密的个人密钥、反馈、站内和邮件通知、带哈希链的审计日志、HTTPS（证书文件或 ACME）、备份、`doctor`、`config check`、指标，以及从自己的地址分发 `rgd`，给不能上外网的网络用。
- **网页控制台**，嵌在 `rgd-server` 里：M1 的全部页面，中英文、亮色暗色。
- **怎么获取。** `rgd` 在 macOS、Linux、Windows 的 amd64 和 arm64 上的压缩包；`install.sh` 和 `install.ps1`（下载、核对 SHA-256、放到位，不做别的）；Homebrew cask（`brew install --cask code2rich/tap/rigdepot`）和 Scoop 清单（`code2rich/scoop-bucket`）。服务端有 Linux 压缩包、带 systemd 单元的 Debian 和 RPM 包，以及 linux/amd64 和 linux/arm64 的容器镜像（`ghcr.io/code2rich/rigdepot-server`），镜像另有一份给 `docker load` 用的文件，供拉不到镜像仓库的网络。所有文件都列在 `checksums.txt` 里。第三方许可在每个压缩包和安装包的 `THIRD_PARTY_NOTICES` 里。

### 已知限制

- **Windows 是预览。** `rgd` 有 Windows 的 amd64 和 arm64 版本，但测试在 Windows 上还没全部通过：GitHub Actions 的 Windows 机器上有一些测试失败，多数在路径的显示方式和测试本身的假设上（比如 `%USERPROFILE%\.rigdepot\backup/` 混用了分隔符）。`install.ps1` 没在 Windows 上跑过。在 Windows 上会有不顺手的地方，计划在 0.1.1 修复。Linux 在容器里和 GitHub Actions 上验证过，没在 Linux 真机上验证。发布之前，发版工作流在 GitHub Actions 的 Linux 上跑了完整的 `go run ./tools/dev check`，macOS 上也跑过；浏览器测试（`tools/dev e2e-web`）只在 macOS 上跑过。
- **可执行文件没有签名，也没有公证。** 在 macOS 上用浏览器下载的 `rgd` 第一次运行会被 Gatekeeper 拦下；安装脚本和 Homebrew 不受影响（cask 会去掉它装的那一个文件的隔离标记）。在 Windows 上用浏览器下载可能出现 SmartScreen 警告；Scoop 和安装脚本不会。`checksums.txt` 也没有签名：下载后用 SHA-256 对照它核对。
- 发版的机器上装了 `syft` 才附带 **SBOM**。
- 单一入口的 MCP（`rgd mcp serve`）在 Claude Code 和 Codex 上验证过，OpenCode 上还没有。
- 没有无人值守的服务端初始化（`rgd-server setup --from`），请用初始化向导。
- 服务端有些文字只有英文：接口返回的错误说明、审计动作名、检查规则的名字。

### 升级

这是第一个版本，没有可以升级的旧版本。本机清单、资源仓库格式（`schema: 1`）和接口（`/api/v1`）从这里开始；以后的版本都能读这个版本写下的东西。
