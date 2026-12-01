<p align="right"><a href="environments.md">English</a> · <b>简体中文</b></p>

# 环境、服务器、数据库

AI 编码工具常常卡在「东西在哪」，而不是代码上：哪个库是测试库、服务器的日志在哪、哪个环境是生产、在那里什么事绝对不能做。从 0.2 起，资源仓库可以描述团队的环境、服务器和数据库。每个人拿到一个生成的 Skill，叫**环境地图**，告诉 AI 有什么、各自做什么用、能做什么、不能做什么。

这一版只做描述，不给 AI 增加任何访问的路：唯一的路仍是你本来就下发的 MCP，只是环境越接近生产，`rgd` 给 AI 的工具越少。

## 目录

- [三种类型](#三种类型)
- [环境](#环境)
- [服务器](#服务器)
- [数据库](#数据库)
- [通道：绑定了数据库的 MCP](#通道绑定了数据库的-mcp)
- [密钥永远只写引用](#密钥永远只写引用)
- [各级别 AI 能做什么](#各级别-ai-能做什么)
- [环境地图](#环境地图)
- [数据库的工具怎么到 AI 手里](#数据库的工具怎么到-ai-手里)
- [看自己的地图：`rgd env`](#看自己的地图rgd-env)
- [在网页上登记](#在网页上登记)
- [用示例仓库试一试](#用示例仓库试一试)
- [检查规则](#检查规则)
- [已知限制](#已知限制)

## 三种类型

| 类型 | 文件 | 是什么 |
| --- | --- | --- |
| 环境 | `envs/<标识>.yaml` | 一起部署、一起用的一组东西，带一个**级别**：`dev` 开发、`test` 测试、`staging` 预发、`prod` 生产。入口地址、共用测试账号、依赖、给 AI 的规矩 |
| 服务器 | `servers/<标识>.yaml` | AI 可能要登录看一眼的机器，或经它去别的机器的跳板。属于一个环境（`env`），可以经另一台服务器到达（`via`） |
| 数据库 | `databases/<标识>.yaml` | AI 可能要查的库。属于一个环境，可以经一台服务器到达 |

三种都是描述：在哪、做什么用、人怎么连、什么不能做。都不含任何口令。标识和其他类型一样，整个仓库内唯一。级别只能是这四个固定值，仓库不能自己加：检查规则和单一入口要靠它判断什么是生产。

环境、服务器、数据库不单独下发，合起来就是环境地图。下面的例子都取自示例仓库 [examples/resources](../examples/resources)。

用到它们的仓库在 `rigdepot.yaml` 里写明，因为 0.2 之前的 `rgd` 不认识它们：

```yaml
requires:
  rgd: ">=0.2.0"
```

仓库里有绑定了预发或生产环境的 MCP 时必须写（检查规则 `envtier` 拦没写的）：旧的 `rgd` 会把这个 MCP 当普通的下发，不过滤它的工具。经服务端同步时，0.2.0 之前的 `rgd` 根本拿不到绑定 `test`、`staging`、`prod` 环境的 MCP，服务端日志里写明没给哪些。

## 环境

[`envs/shop-test.yaml`](../examples/resources/envs/shop-test.yaml)：

```yaml
meta:
  name: 商城测试环境
  summary: 商城的集成测试环境，每天 02:00 从主干自动部署
  scope: shop
  stages: [develop, test, ops]
  maintainers: [xuran]

tier: test

urls:
  - { name: 运营后台, url: https://shop-test.example.com/admin }
  - { name: 买家端, url: https://shop-test.example.com/ }
  - { name: 接口文档, url: https://shop-test.example.com/api/docs, note: 需要先登录运营后台 }

accounts:                        # 共用的测试账号；口令只写引用，值由维护人在网页上填
  - name: 运营管理员
    user: ops-admin
    password: "${secret:SHOP_TEST_OPS_PASSWORD}"
  - name: 普通买家
    user: buyer-01
    password: "${secret:SHOP_TEST_BUYER_PASSWORD}"

depends:
  - { env: pay-test, note: 下单走支付测试环境 }
  - { name: 短信网关沙箱, url: https://sms-sandbox.example.com, note: 验证码固定 000000 }

rules:
  - 测试数据一律以 e2e- 开头，用完自己清理
  - 每天 02:00–02:10 重新部署，期间不可用，别把这段时间的报错当缺陷
  - 不要在服务器上手改文件，改动走流水线
```

| 字段 | |
| --- | --- |
| `tier` | 必填。`dev`、`test`、`staging`、`prod` 之一 |
| `urls` | 给人和 AI 看的入口地址，每项有 `name`、`url`，可选 `note` |
| `accounts` | 只登记共用的测试账号，不登记个人账号：`name`、`user`、`password`（引用）。地图里只出现用户名，不出现口令 |
| `depends` | 每项要么是 `env:`（仓库里的另一个环境），要么是 `name:` 加 `url:`（仓库外的东西），可选 `note` |
| `rules` | 给 AI 的自然语言，原样进地图。是提醒，不是闸门 |
| `meta` | 同其他类型；`scope`（`org` 或产品代号）决定这个环境进谁的地图 |

生产环境也可以描述，让 AI 知道「这是生产，别碰」。很多团队不想让生产的地址进 Git，那就只在网页上登记（见[下文](#在网页上登记)）。

## 服务器

[`servers/shop-test-app.yaml`](../examples/resources/servers/shop-test-app.yaml)：

```yaml
meta:
  name: 商城测试应用服务器
  summary: 跑 shop-api 和定时任务 shop-job
  scope: shop
  maintainers: [xuran]

env: shop-test
host: app01.shop-test.example.com
os: linux
role: 应用服务器（shop-api、shop-job）
via: shop-test-bastion

login:
  method: ssh-key
  user: deploy
  key: "${secret:SHOP_TEST_SSH_KEY}"

paths:
  - { path: /var/log/shop/, note: 应用日志，按天切分，app.log 是当天的 }
  - { path: /opt/shop/current/, note: 当前部署的版本，只读 }

access:
  level: read                    # 环境访问打开之后才生效
  allow: [tail, cat, less, grep, ls]   # 只读档的白名单只能收窄
```

| 字段 | |
| --- | --- |
| `env` | 必填。属于哪个环境，级别从那里来 |
| `host` | 主机名或地址，不带协议、用户和端口。`os` 是 `linux`、`windows`、`macos` 之一；`role` 随便写 |
| `via` | 可选。经仓库里的哪台服务器到达。顺着 `via` 走不能绕回自己 |
| `login` | 人怎么登录：`method` 是 `ssh-key`、`ssh-cert`、`password`、`none` 之一；`user`；有 `key` 或 `password` 时写引用 |
| `paths` | 常看的目录，每个带一句说明 |
| `access` | 将来（后续版本有了授权之后）AI 在这里能做什么：`level` 是 `none`、`read`、`exec` 之一；`allow` 只能收窄只读档的命令白名单，不能放宽。不写 `level` 时按级别的默认值 |

## 数据库

[`databases/shop-test-mysql.yaml`](../examples/resources/databases/shop-test-mysql.yaml)：

```yaml
meta:
  name: 商城测试库
  summary: 商城的业务库（订单、商品、用户）
  scope: shop
  maintainers: [xuran]

env: shop-test
engine: mysql
version: "8.0"
host: mysql.shop-test.example.com
port: 3306
database: shop
via: shop-test-bastion

accounts:
  read:                          # AI 用的只读账号
    user: ai_ro
    password: "${secret:SHOP_TEST_DB_RO}"
  write:                         # 只给人看「有这么个账号」，AI 永远不用
    user: shop_app
    password: "${secret:SHOP_TEST_DB_RW}"
    ai: false

notes:                           # 表的说明，给 AI 读
  - orders 按 user_id 分 16 张表：orders_00 到 orders_15
  - 金额字段都是「分」，整数
  - 软删除：deleted_at 不为空的行当作不存在

access:
  level: read
  max_rows: 200
  timeout: 30s
```

| 字段 | |
| --- | --- |
| `env`、`via` | 同服务器 |
| `engine` | `postgres`、`mysql`、`sqlite`、`redis`、`mongodb`、`other` 之一。只有 `postgres`、`mysql` 的档位可以不是 `none`：它们的 SQL 能分类 |
| `host`、`port`、`database`、`version` | 在哪 |
| `accounts.read` | AI 用的只读账号。AI 要读的库必须配：账号本身是最硬的一道限制 |
| `accounts.write` | 可选，让人知道有这个账号。在预发、生产上必须写 `ai: false`；在开发、测试上建议写 |
| `notes` | 关于表的几句话，给 AI 读 |
| `access` | `level` 是 `none`、`read`、`write` 之一；`max_rows`、`timeout`（如 `30s`）限制单次查询。不写 `level` 时按级别的默认值（MySQL、PostgreSQL 在开发、测试上是 `read`，更高的级别是 `none`） |

## 通道：绑定了数据库的 MCP

光有描述什么也连不上。AI 经一个普通的 MCP 查库，通常是社区的 MySQL 或 PostgreSQL MCP，多写两个可选字段，并在工具上做标注。[`mcp/shop-test-db.yaml`](../examples/resources/mcp/shop-test-db.yaml)：

```yaml
meta:
  name: 商城测试库（查询）
  summary: 让 AI 查商城测试库，只读
  scope: shop
  policy: optional
  stages: [develop, test]
  when: 排查测试环境的订单、商品数据问题时
  try: 查一下测试环境里 e2e- 开头、今天下的订单

env: shop-test                   # 属于哪个环境；单一入口按它的级别管这些工具
database: shop-test-mysql        # 是哪个库的通道；地址、库名要和那边写的一致

server:
  type: stdio
  command: npx
  args: ["-y", "@example/mysql-mcp@2.1.0", "--read-only"]
  env:
    MYSQL_HOST: mysql.shop-test.example.com
    MYSQL_DATABASE: shop
    MYSQL_USER: ai_ro
    MYSQL_PASSWORD: "${secret:SHOP_TEST_DB_RO}"

delivery: native

tools:
  - { name: query, summary: 执行一条查询, statement: sql }   # statement：装 SQL 的参数名
  - { name: list_tables, summary: 列出表 }                    # 没标 writes、也没标 statement：测试环境里不给 AI
  - { name: execute, summary: 执行写语句, writes: true }      # 写工具：测试环境里不给 AI
```

- `env` 把这个 MCP 绑到一个环境：`rgd` 按那个环境的级别过滤它的工具（见[下一节](#各级别-ai-能做什么)）。
- `database` 说明它是哪个库的通道。这个库必须属于同一个环境。主机和库名写了两遍（这里一遍、库里一遍），两边不一致时检查规则 `envref` 给建议。
- `tools[].statement` 写装 SQL 的参数名；标了 `writes: true` 的工具会改东西。在测试环境里，两样都没标的工具当作会写。

## 密钥永远只写引用

口令、私钥、令牌只能写成 `${secret:名字}`，而且引用必须是**整个值**：

```yaml
password: "${secret:SHOP_TEST_DB_RO}"                         # 可以
password: "changeme"                                         # 不行：字面值
url: "mysql://ai_ro:${secret:SHOP_TEST_DB_RO}@mysql.shop-test.example.com/shop"   # 不行：拼在地址里
```

带口令的地址会进进程列表和日志，口令是引用也一样。能写引用的字段是：环境的 `accounts[].password`、服务器的 `login.key` 和 `login.password`、数据库的 `accounts.read.password` 和 `accounts.write.password`，以及 MCP 原有的 `server.env`、`headers`。主机名、库名、用户名不是密钥，照原样写。

每个密钥都在 `rigdepot.yaml` 里登记名字。标了 `shared: true` 的是给环境、服务器、数据库的账号用的，只能被绑定了环境的 MCP 引用：

```yaml
secrets:
  SHOP_TEST_DB_RO:
    label: 商城测试库只读口令
    shared: true
    howto: 由商城测试环境的维护人在网页上填
```

这一版的 `shared` 只是记下来：「维护人填一次、按授权下发给被授权的人」要等后续版本的环境访问。在那之前，**每个人自己填**：登录服务端后用 `rgd secret set`：

```sh
rgd secret set SHOP_TEST_DB_RO     # 不回显地读入口令，封装给这台电脑
```

口令不会写进任何工具的配置，也不进地图；`rgd` 启动这个库的 MCP 时才填进去。

## 各级别 AI 能做什么

| 级别 | 在地图里 | 地图里有连接细节 | 绑定它的 MCP 给 AI 哪些工具 | 写操作 |
| --- | --- | --- | --- | --- |
| `dev` | 有 | 有 | 全部，和没绑定环境的一样 | 由账号决定 |
| `test` | 有 | 有 | 只给标了 `statement`、没标 `writes: true` 的；AI 只有只读工具 | 经 `rgd` 做不了 |
| `staging` | 有，「现在不给 AI 访问」 | 没有 | 一个都不给 | 不允许 |
| `prod` | 有，「禁止连接」 | 没有 | 一个都不给 | 永不开放，管理员也不行 |

- 「连接细节」是：共用账号的用户名，服务器的跳板和登录方式，数据库的端口、跳板、账号、通道和单次限制。预发、生产，以及档位为 `none` 的服务器和数据库，地图、`rgd env` 和服务端的 `GET /me/envmap` 都不给这些，只说它是什么、在哪。
- 预发要等后续版本：本人申请、别人批准、限时的授权。生产的写永不开放：AI 要改生产数据，正确的做法是写一个变更脚本，走你们自己的变更流程。
- 不给的工具既不列出、也调不了，并告诉 AI 原因：单一入口和 `rgd mcp call` 都一样。`rgd sync --plan` 列出每个被隐藏的工具和原因。

## 环境地图

地图是一个 Skill，`rgd-environments`，由这个人拿到的全部环境、服务器、数据库生成：

```text
rgd-environments/
├── SKILL.md             一张表：环境、级别、一句话、你能做什么；总规矩
└── references/
    ├── shop-dev.md      一个环境一页：地址、账号名、服务器、数据库、规矩、依赖
    ├── shop-test.md
    └── shop-staging.md
```

- 汇总成一个，而不是一个环境一个：每个 Skill 的描述都常驻在 AI 的上下文里，一行比几十行省。AI 用到哪个环境，再读 `references/` 下那一页。
- 每个人的地图不同（「你能做什么」取决于他的产品和他启用了什么）。它在清单里记为虚拟资源 `env/rigdepot`，没有版本，只在内容变了时重写。一个环境、服务器、数据库都没有时不写地图，以前写过的撤掉。
- 地图里没有任何口令、私钥、令牌，也没有 `${secret:…}` 引用，更没有「手工怎么连」（没有 `mysql -h …`），只让 AI 用 Rigdepot 给它的工具。语言跟仓库走（`rigdepot.yaml` 的 `locale`）。
- Agent 的 `binds` 可以写环境、服务器、数据库。它们在工具里没有自己的东西，所以 Agent 的说明里按标识列出（`shop-test`: an environment），并让它去看 `rgd-environments`。绑定只表示它干活会用到，不带授权。

三个工具里各落在哪：

| 工具 | 位置 |
| --- | --- |
| Claude Code | `~/.claude/skills/rgd-environments/` |
| Codex | `~/.agents/skills/rgd-environments/` |
| OpenCode | 它读 Claude Code 的技能目录，用的就是同一份 |

## 数据库的工具怎么到 AI 手里

绑定了 `test` 及以上环境的 MCP 从不原生接进工具，只经 `rgd`，由它过滤工具：

- **登录了服务端**（默认的 `mcp.mode`，即 `single-entry`）：经单一入口 `rgd mcp serve`，也就是每个工具配置里那一个 MCP `rigdepot`。AI 看到的工具名是 `shop-test-db__query`（在 Claude Code 里是 `mcp__rigdepot__shop-test-db__query`）。
- **登录了服务端，`mcp.mode = direct`**：每个 MCP 有自己的一条，启动 `rgd mcp run <标识>`；它原样转发每条消息，没法过滤。所以绑定 `test` 的 MCP 不写这一条，改以下面说的按需 Skill 下发，调用经 `rgd mcp call`。`rgd mcp run` 自己也不启动绑定 `test` 及以上的 MCP，不管是谁运行的（旧版同步写下的条目，或者 AI 在命令行里直接跑）：它回答工具要经 `rgd mcp serve` 或 `rgd mcp call` 用。
- **只用 `--repo`**（没有服务端）：以按需 Skill `rgd-shop-test-db` 下发，让 AI 运行 `rgd mcp call shop-test-db <工具> '<JSON>'`，只列给 AI 的工具。库的口令来自服务端，本人登录并填好之前，调用会回答缺什么、怎么填。

工具全被隐藏的 MCP（比如绑定预发的）根本不下发。绑定 `dev` 的 MCP、以及没绑定环境的 MCP，照原来的方式下发。

## 看自己的地图：`rgd env`

```sh
rgd env list                          # 按级别列出我的环境，带服务器、数据库和 AI 能做什么
rgd env list --tier test              # 只看一个级别：dev、test、staging、prod
rgd env show shop-test                # 一个环境，连同它的服务器和数据库
rgd env show shop-test-mysql          # 一台服务器或一个库
```

从哪读和 `rgd sync` 一样：给了 `--repo`（可配 `--branch`、`--dir`、`--product`）就读仓库；否则读登录的服务端（`GET /me/envmap`）；都没有时读 `repo.url`。读仓库时按同步写地图的方式算，按 `--product` 和 `rgd enable` 过滤，但不知道你填了哪些密钥。读服务端时还会说缺哪些密钥，并给出要运行的 `rgd secret set`。

`--json` 输出一个文档：`list` 是 `rgd.envs/v1`，`show` 是 `rgd.env/v1`，字段和 `GET /me/envmap` 一致。

| 退出码 | 什么时候 |
| --- | --- |
| 0 | 成功，地图为空也算 |
| 1 | 服务端早于 0.2、没有环境地图（可以改用 `--repo`），或其他失败 |
| 2 | `--tier` 不是四个级别之一；`show` 的标识不在你的地图里；没有可读的来源（没登录、没给 `--repo`、没设 `repo.url`） |
| 6 | 没登录，或登录已失效 |
| 7 | 连不上服务端或资源仓库 |
| 8 | 仓库要求更新的 `rgd` |

## 在网页上登记

服务端控制台的「环境」页按级别列出你的环境；能登记资源的人可以在那里登记环境、服务器、数据库（和登记 MCP 一样），不经 Git。适合生产：生产的地址往往不想进仓库。

- 登记的资源只能引用**已发布**的资源：`env`、`via`、`depends[].env`，以及 MCP 的 `env`、`database`，都必须指向已经发布、类型对的资源。
- 表单里没有口令输入框。凭据只能选成 `${secret:名字}`；字面口令、令牌、地址里的口令一律拒绝（`resource.plaintext_secret`），不落库。
- 个人资源（`me` 范围，给自己登记的）只能是 `dev` 环境，或 `dev` 环境的服务器、数据库（`resource.personal_env_not_dev`）。
- 成员只看得见整个组织的和自己所在产品的环境。
- 网页上登记的不回写 Git。

## 用示例仓库试一试

示例仓库有两个产品的四个环境：商城的 `shop-dev`、`shop-test`、`shop-staging`，支付的 `pay-test`。在主目录为空的 shell 里运行，免得碰到你真实的 AI 工具：

```sh
cd rigdepot
env -u CLAUDE_CONFIG_DIR -u CODEX_HOME -u XDG_CONFIG_HOME -u XDG_DATA_HOME HOME="$(mktemp -d)" RGD_KEYRING=file sh

rgd env list --repo . --dir examples/resources                    # 空的：环境都属于某个产品
rgd env list --repo . --dir examples/resources --product shop     # 商城的三个环境
rgd enable shop-test-db --repo . --dir examples/resources --product shop   # 测试库的通道是可选的
rgd env show shop-test-mysql --repo . --dir examples/resources --product shop
rgd sync --repo . --dir examples/resources --product shop --plan  # 地图，以及不给 AI 的两个工具
rgd sync --repo . --dir examples/resources --product shop
cat ~/.claude/skills/rgd-environments/SKILL.md
rgd uninstall
exit
```

你的 shell 里设了 `OPENCODE_*` 变量的，也用 `env -u` 去掉。要加 `--product shop`，是因为示例里的环境都属于某个产品；登录了服务端时，产品来自你的成员身份。`shop-test-db` 是可选的，`rgd enable` 之后它才作为库的通道出现在地图里。

## 检查规则

看环境以及引用环境的东西的规则有：`envcreds`、`envref`、`envtier`，以及 `dangerous` 的两个键 `destructive_sql`、`prod_target`。全部规则、各自抓什么、有什么限制，见 [docs/checks.zh-CN.md](checks.zh-CN.md)。

## 已知限制

- **还没有访问能力。** 预发、生产不给 AI 任何工具，也没有授权；共享凭据只记下来，不下发。两样都随后续版本的环境访问一起来。
- **`prod_target`、`envtier` 只知道给它看的东西。** `rgd check` 和导入仓库时，只和同一仓库里的环境比；只在网页上登记的生产环境，只和上传或网页登记的资源比，不和仓库里的 Skill 比。见 [docs/checks.zh-CN.md](checks.zh-CN.md#限制)。
- **Windows 仍是预览**，和 0.1.0 一样：GitHub Actions 的 Windows 上还有测试失败，也还没在真实的 Windows 电脑上验证过。
