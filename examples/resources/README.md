# 示例资源仓库

「示例科技」的虚构资源，三个用途共用这一份：开发环境默认连它、文档里的例子指向它、端到端测试用它。格式见资源仓库格式 v1。

| 资源 | 类型 | 看点 |
| --- | --- | --- |
| `skills/unit-testing` | Skill | 带 `.env.example`（本机配置项，其中一项引用个人密钥）和 `references/` |
| `skills/code-review` | Skill | 最简单的形态：`SKILL.md` 加 `meta.yaml` |
| `skills/release-notes` | Skill | 带脚本 `scripts/`，英文的 `i18n` |
| `mcp/jira` | MCP（http） | 密钥在 `headers` 里用 `${secret:JIRA_API_TOKEN}` 引用 |
| `mcp/gitlab` | MCP（stdio） | 密钥在 `env` 里用 `${secret:GITLAB_TOKEN}` 引用；包写死版本号 |
| `workflows/change-to-merge` | 工作流 | 两步：补单元测试、提交前自查。三种检查项（AI 自查、命令、人确认）、`forbid`、`then: confirm`；有斜杠命令的工具里是 `/rgd-change-to-merge`，没有的以 Skill 下发；步骤由 `rgd flow next` 一步一步发放。可选，`rgd enable change-to-merge` 后同步 |
| `agents/backend-developer` | Agent | 自带技能 `skills/api-development`，绑定 `unit-testing` 和 `eng-handbook`，依赖 MCP `gitlab`；`memory/`、`workspace/` 只留在本机，更新时不覆盖。可选 |
| `knowledge/eng-handbook` | 知识库 | 只存指针（仓库、分支、目录）；正文由命令行用各人自己的 git 权限拉到本机，不经过平台。可选；地址是虚构的，启用后同步会报拉取失败 |
| `envs/shop-dev`、`envs/shop-test`、`envs/pay-test`、`envs/shop-staging` | 环境 | 四个级别里的开发、测试、预发各有：入口地址、共用的测试账号（口令是引用，`rigdepot.yaml` 里标 `shared: true`）、依赖、给 AI 的规矩。生产不在仓库里：生产的地址不想进 Git，在网页上登记。环境、服务器、数据库不单独落到工具里，汇总成一份环境地图 |
| `servers/shop-test-bastion`、`servers/shop-test-app` | 服务器 | 应用服务器经跳板机（`via`）到达；登录用各人自己的 SSH 私钥；常看的目录；只读档的命令白名单 |
| `servers/pay-test-app`、`servers/shop-staging-app` | 服务器 | 用 SSH 证书登录，不登记口令；预发的档位是 `none` |
| `databases/shop-test-mysql` | 数据库 | 经跳板机；只读账号给 AI，读写账号写明 `ai: false`；表的说明；行数和超时 |
| `databases/shop-dev-mysql`、`databases/pay-test-pg`、`databases/shop-staging-mysql` | 数据库 | MySQL 和 PostgreSQL；预发库的档位是 `none`，写账号写明 `ai: false` |
| `mcp/shop-test-db` | MCP（stdio） | 商城测试库的通道：`env`、`database` 绑定环境和库，地址和库名与库的描述一致；`query` 标了 `statement: sql`，`execute` 标了 `writes: true`。测试环境里单一入口不给 AI 写工具和没标注的工具。可选 |
| `mcp/shop-staging-db` | MCP（stdio） | 商城预发库的通道，没有写工具。绑定预发的 MCP 现在一个工具都不给 AI；也因为它，`rigdepot.yaml` 写了 `requires.rgd: ">=0.2.0"`。可选 |

密钥的值永远不在仓库里：仓库只写名字（`rigdepot.yaml` 的 `secrets`），资源只引用名字。没有服务端时（M0），命令行把引用写成各工具原生的「从环境变量取」，使用者在自己的环境里设好同名变量即可。

这个仓库对全部检查规则零问题；故意犯错的那一份在 `../resources-broken/`。
