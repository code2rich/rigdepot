<p align="right"><b>English</b> · <a href="environments.zh-CN.md">简体中文</a></p>

# Environments, servers and databases

An AI coding tool often gets stuck on where things are rather than on code: which database is the test one, where a server keeps its logs, which environment is production and what must never be done there. From 0.2, a resource repository can describe the team's environments, servers and databases. Every person gets one generated skill, the **environment map**, that tells the AI what exists, what each thing is for and what it may and must not do with it.

This version only describes. It adds no new way for the AI to reach anything: the one way in is an MCP server you already deliver, and `rgd` now gives the AI fewer of its tools the closer the environment is to production.

## Contents

- [The three kinds](#the-three-kinds)
- [An environment](#an-environment)
- [A server](#a-server)
- [A database](#a-database)
- [The channel: an MCP server bound to a database](#the-channel-an-mcp-server-bound-to-a-database)
- [Secrets are references, always](#secrets-are-references-always)
- [What the AI may do, by tier](#what-the-ai-may-do-by-tier)
- [The environment map](#the-environment-map)
- [How the database tools reach the AI](#how-the-database-tools-reach-the-ai)
- [Looking at your map: `rgd env`](#looking-at-your-map-rgd-env)
- [Registering on the web](#registering-on-the-web)
- [Trying it with the sample repository](#trying-it-with-the-sample-repository)
- [Check rules](#check-rules)
- [Known limitations](#known-limitations)

## The three kinds

| Kind | File | What it is |
| --- | --- | --- |
| Environment | `envs/<code>.yaml` | Things deployed and used together, with a **tier**: `dev`, `test`, `staging` or `prod`. Entry points, shared test accounts, what it depends on, rules for the AI. |
| Server | `servers/<code>.yaml` | A machine the AI may need to look at, or a bastion to reach others through. It belongs to one environment (`env`) and may be reached through another server (`via`). |
| Database | `databases/<code>.yaml` | A database the AI may need to query. It belongs to one environment and may be reached through a server. |

All three are descriptions: where something is, what it is for, how a person reaches it and what must not be done. None of them holds a password. Codes are unique across the whole repository, as for every other kind. The tier is one of the four fixed values; a repository cannot add its own, because the check rules and the single entry decide by it what production is.

Environments, servers and databases are never delivered on their own. Together they become the environment map. The examples below are the sample repository's, [examples/resources](../examples/resources), whose texts are in Chinese.

A repository that uses them says so in `rigdepot.yaml`, because an `rgd` older than 0.2 does not know them:

```yaml
requires:
  rgd: ">=0.2.0"
```

With an MCP server bound to a staging or production environment it is required (the check rule `envtier` stops a repository without it): an older `rgd` would deliver that server like any other, without filtering its tools. Through a server, an `rgd` older than 0.2.0 does not get the MCP servers bound to a `test`, `staging` or `prod` environment at all; the server log says which it left out.

## An environment

[`envs/shop-test.yaml`](../examples/resources/envs/shop-test.yaml):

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

| Field | |
| --- | --- |
| `tier` | Required. `dev`, `test`, `staging` or `prod`. |
| `urls` | Entry points for people and the AI, each with a `name`, a `url` and an optional `note`. |
| `accounts` | Shared test accounts only, never a person's own: `name`, `user`, `password` (a reference). The map shows the user name, never the password. |
| `depends` | Each item is either `env:` (another environment of the repository) or `name:` with `url:` (something outside it), with an optional `note`. |
| `rules` | Plain text the AI is told to keep to, copied into the map as written. It is advice, not a gate. |
| `meta` | As for every kind; `scope` (`org` or a product code) decides whose map the environment is in. |

A production environment can be described too, so that the AI knows it is production and keeps away. Many teams would rather not have production addresses in Git; register those on the web instead ([below](#registering-on-the-web)).

## A server

[`servers/shop-test-app.yaml`](../examples/resources/servers/shop-test-app.yaml):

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

| Field | |
| --- | --- |
| `env` | Required. The environment it belongs to; its tier comes from there. |
| `host` | A host name or address, without a scheme, user or port. `os` is `linux`, `windows` or `macos`; `role` is free text. |
| `via` | Optional. Another server of the repository to reach this one through. Following `via` must not come back to where it started. |
| `login` | How a person signs in: `method` is `ssh-key`, `ssh-cert`, `password` or `none`; `user`; and `key` or `password` as a reference where there is one. |
| `paths` | Directories worth looking at, with a note each. |
| `access` | What the AI will be allowed to do there once access can be granted (a later version): `level` is `none`, `read` or `exec`; `allow` can narrow the read-only command list, never widen it. Without `level`, the default of the tier applies. |

## A database

[`databases/shop-test-mysql.yaml`](../examples/resources/databases/shop-test-mysql.yaml):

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

| Field | |
| --- | --- |
| `env`, `via` | As for a server. |
| `engine` | `postgres`, `mysql`, `sqlite`, `redis`, `mongodb` or `other`. Only `postgres` and `mysql` can have a level other than `none`: their SQL can be classified. |
| `host`, `port`, `database`, `version` | Where it is. |
| `accounts.read` | The read-only account the AI uses. A database the AI reads must have one: the account itself is the hardest limit there is. |
| `accounts.write` | Optional, for people to know it exists. On staging and production it must say `ai: false`; on dev and test that is advised. |
| `notes` | A few sentences about the tables, for the AI. |
| `access` | `level` is `none`, `read` or `write`; `max_rows` and `timeout` (such as `30s`) limit one query. Without `level`, the default of the tier applies (`read` on dev and test for MySQL and PostgreSQL, `none` above). |

## The channel: an MCP server bound to a database

A description alone connects nothing. The AI reaches a database through an ordinary MCP server, typically a community MySQL or PostgreSQL server, with two new optional fields and a mark on its tools. [`mcp/shop-test-db.yaml`](../examples/resources/mcp/shop-test-db.yaml):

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

- `env` binds the server to an environment: `rgd` filters its tools by that environment's tier ([next section](#what-the-ai-may-do-by-tier)).
- `database` says which database it is the channel of. The database must belong to the same environment. Its host and database name are written twice, once here and once in the database; the check rule `envref` advises when they differ.
- `tools[].statement` names the argument that carries the SQL. A tool marked `writes: true` changes something. In a test environment, a tool with neither mark is treated as one that writes.

## Secrets are references, always

A password, a private key or a token is written as `${secret:NAME}`, and the reference is the **whole value**:

```yaml
password: "${secret:SHOP_TEST_DB_RO}"                         # yes
password: "changeme"                                         # no: a literal
url: "mysql://ai_ro:${secret:SHOP_TEST_DB_RO}@mysql.shop-test.example.com/shop"   # no: inside an address
```

An address with a password in it ends up in process lists and logs, even when the password is a reference. The fields that take a reference are an environment's `accounts[].password`, a server's `login.key` and `login.password`, a database's `accounts.read.password` and `accounts.write.password`, and an MCP server's `server.env` and `headers` as before. Host names, database names and user names are not secrets and are written as they are.

Every secret is named in `rigdepot.yaml`. A secret marked `shared: true` is meant for the accounts of environments, servers and databases, and may only be used by an MCP server bound to an environment:

```yaml
secrets:
  SHOP_TEST_DB_RO:
    label: 商城测试库只读口令
    shared: true
    howto: 由商城测试环境的维护人在网页上填
```

In this version `shared` is only recorded: a value filled in once and handed to the people who are granted access comes with environment access in a later version. Until then, **every person sets the value for themselves**, signed in to the server, with `rgd secret set`:

```sh
rgd secret set SHOP_TEST_DB_RO     # asks for the value without echoing it; sealed for this computer
```

The value is never written into a tool's configuration or the map. `rgd` fills it in when it starts the database's MCP server.

## What the AI may do, by tier

| Tier | In the map | Connection details in the map | Tools of an MCP server bound to it | Writes |
| --- | --- | --- | --- | --- |
| `dev` | Yes | Yes | Every tool, as for an unbound server | As the account allows |
| `test` | Yes | Yes | Only tools marked with `statement` and not with `writes: true`; the AI gets read-only tools | Not through `rgd` |
| `staging` | Yes, "not open to the AI for now" | No | None | No |
| `prod` | Yes, "the AI must never connect" | No | None | Never, for anyone |

- "Connection details" are the shared accounts' user names, a server's bastion and sign-in, a database's port, bastion, accounts, channels and limits. For staging and production, and for any server or database whose level is `none`, the map, `rgd env` and the server's `GET /me/envmap` leave them out and keep only what the thing is and where it is.
- Staging opens with a later version, through a time-limited grant someone else approves. Writing to production never opens, administrators included: the AI writes a change script for your own change process instead.
- A tool that is not given is neither listed nor callable. The AI is told why, in the single entry and in `rgd mcp call` alike, and `rgd sync --plan` lists each hidden tool with the reason.

## The environment map

The map is one skill, `rgd-environments`, made from every environment, server and database the person gets:

```text
rgd-environments/
├── SKILL.md             one table: environment, tier, one sentence, what you can do; the general rules
└── references/
    ├── shop-dev.md      one page per environment: addresses, account names, servers, databases, rules, dependencies
    ├── shop-test.md
    └── shop-staging.md
```

- One skill rather than one per environment: every skill's description stays in the AI's context, so one line costs less than dozens. The AI reads a page under `references/` when it needs it.
- It is different for each person ("what you can do" depends on their products and what they turned on). It is recorded under the virtual resource `env/rigdepot`, has no version and is rewritten only when what it says changes. Without any environment, server or database there is no map, and one written before is removed.
- It never holds a password, a key, a token or a `${secret:…}` reference, and never shows how to connect by hand (no `mysql -h …`): it sends the AI to the tools Rigdepot gave it. It is written in the repository's language (`locale` in `rigdepot.yaml`).
- An agent's `binds` can name environments, servers and databases. They have nothing of their own in the tools, so the agent's instructions name them by their code (`shop-test`: an environment) and send it to `rgd-environments`. Binding one says the agent works with it; it grants no access.

Where it lands, in each of the three tools:

| Tool | Where |
| --- | --- |
| Claude Code | `~/.claude/skills/rgd-environments/` |
| Codex | `~/.agents/skills/rgd-environments/` |
| OpenCode | It reads Claude Code's skills directory, so it uses the same copy. |

## How the database tools reach the AI

An MCP server bound to an environment of `test` or above is never connected to a tool natively. It is reached only through `rgd`, which filters its tools:

- **Signed in to a server** (the default `mcp.mode`, `single-entry`): through the single entry, `rgd mcp serve`, the one MCP server `rigdepot` in each tool's configuration. The AI sees the tool as `shop-test-db__query` (in Claude Code, `mcp__rigdepot__shop-test-db__query`).
- **Signed in, with `mcp.mode = direct`**: each MCP server gets an entry of its own that starts `rgd mcp run <code>`, which passes every message through and cannot filter. So a server bound to `test` gets no such entry and arrives as the on-demand skill described next, whose calls go through `rgd mcp call`. `rgd mcp run` itself does not start a server bound to `test` or above, whoever runs it (an entry an older sync wrote, or the AI in a shell): it answers that the tools are reached through `rgd mcp serve` or `rgd mcp call`.
- **With `--repo` only** (no server): as an on-demand skill, `rgd-shop-test-db`, that tells the AI to run `rgd mcp call shop-test-db <tool> '<JSON>'` and lists only the tools it is given. The database's secret comes from the server, so until the person signs in and sets it, the call answers what is missing and how to set it.

A server whose tools are all hidden, such as one bound to staging, is not delivered at all. MCP servers bound to `dev`, and servers not bound to any environment, are delivered as before.

## Looking at your map: `rgd env`

```sh
rgd env list                          # your environments by tier, with their servers, databases and what the AI can do
rgd env list --tier test              # only one tier: dev, test, staging or prod
rgd env show shop-test                # one environment with its servers and databases
rgd env show shop-test-mysql          # one server or database
```

The source is chosen as for `rgd sync`: `--repo` (with `--branch`, `--dir`, `--product`) when given; otherwise the server you are signed in to (`GET /me/envmap`); otherwise `repo.url`. Read from a repository, the list is worked out the way a sync writes the map, filtered by `--product` and what you turned on with `rgd enable`, but it cannot tell which secrets you have set. From the server it also says which secrets are missing, with the `rgd secret set` command to run.

`--json` prints one document: `rgd.envs/v1` for `list` and `rgd.env/v1` for `show`, with the same fields as `GET /me/envmap`.

| Exit code | When |
| --- | --- |
| 0 | Done, an empty map included. |
| 1 | The server is older than 0.2 and has no environment map (use `--repo`), or another failure. |
| 2 | `--tier` is not one of the four; `show` names nothing in your map; there is nothing to read from (no server, no `--repo`, no `repo.url`). |
| 6 | Not signed in, or the sign-in is no longer valid. |
| 7 | The server or the repository cannot be reached. |
| 8 | The repository needs a newer `rgd`. |

## Registering on the web

On the server's console, the *Environments* page lists your environments by tier, and whoever may register resources can register an environment, a server or a database there, as for an MCP server, instead of in Git. That suits production, whose addresses you may not want in a repository.

- A registered resource can refer only to **published** resources: its `env`, `via`, `depends[].env`, and an MCP server's `env` and `database`, must name something already published, of the right kind.
- The form has no password box. Credentials can only be chosen as `${secret:NAME}`; a literal password, a token or a password inside an address is refused (`resource.plaintext_secret`) and never stored.
- A personal resource (scope `me`, registered for yourself) can only be a `dev` environment, or a server or database of one (`resource.personal_env_not_dev`).
- Members see the environments of the whole organisation and of their own products only.
- What is registered on the web is not written back to Git.

## Trying it with the sample repository

The sample repository has four environments of two products: `shop-dev`, `shop-test` and `shop-staging` of the shop, and `pay-test` of payments. Run this in a shell with an empty home, so that nothing touches your real AI tools:

```sh
cd rigdepot
env -u CLAUDE_CONFIG_DIR -u CODEX_HOME -u XDG_CONFIG_HOME -u XDG_DATA_HOME HOME="$(mktemp -d)" RGD_KEYRING=file sh

rgd env list --repo . --dir examples/resources                    # empty: the environments belong to products
rgd env list --repo . --dir examples/resources --product shop     # the shop's three environments
rgd enable shop-test-db --repo . --dir examples/resources --product shop   # the test database's channel is optional
rgd env show shop-test-mysql --repo . --dir examples/resources --product shop
rgd sync --repo . --dir examples/resources --product shop --plan  # the map, and the two tools the AI is not given
rgd sync --repo . --dir examples/resources --product shop
cat ~/.claude/skills/rgd-environments/SKILL.md
rgd uninstall
exit
```

If any `OPENCODE_*` variable is set in your shell, take it out with `env -u` as well. `--product shop` is needed because every environment in the sample belongs to a product; signed in to a server, your products come from your membership instead. `shop-test-db` is optional, so it is only in the map as the database's channel after `rgd enable`.

## Check rules

Six rules look at environments and what refers to them: `envcreds`, `envref`, `envtier`, and the keys `destructive_sql` and `prod_target` of `dangerous`. [docs/checks.md](checks.md) lists every rule, what each catches and its limits.

## Known limitations

- **No access yet.** Staging and production give the AI no tool, and nothing grants access; shared credentials are recorded but not handed out. Both come with environment access in a later version.
- **`prod_target` and `envtier` only know what they are shown.** `rgd check` and a repository import compare with the environments of the same repository; a production environment registered only on the web is compared with an uploaded or web-registered resource, not with a repository's skills. See [docs/checks.md](checks.md#limits).
- **Windows is still a preview**, as in 0.1.0: some tests still fail on GitHub Actions' Windows runner, and nothing has been verified on a real Windows machine.
