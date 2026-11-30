<p align="right"><a href="checks.md">English</a> · <b>简体中文</b></p>

# 检查规则

`rgd check` 对资源仓库做入库检查；服务端导入仓库、收到上传或网页登记时跑的是同一套规则。发现分两级：**必须修复**（资源不能发布）和**建议修复**。

```sh
rgd check examples/resources                  # 一个仓库，或仓库里的一个资源目录
rgd check --rules envcreds,envtier .          # 只跑部分规则
rgd check --strict .                          # 建议修复也算不通过（退出码 4）
```

只查一个资源时，仓库里其余的资源照样读来作对照：`envref`、`envtier`、`dangerous` 这类规则要看它周围的环境。退出码 4 表示有必须修复的发现（`--strict` 时任何发现都算）。每条规则在 [examples/resources-broken/](../examples/resources-broken) 下有一个恰好违反它的小仓库。

## 全部规则

| 规则 | 级别 | 抓什么 |
| --- | --- | --- |
| `structure` | 必须修复 | 不符合仓库格式的资源，比如 `SKILL.md` 里的 `name` 和目录名不一致 |
| `secrets` | 必须修复 | 任何资源里写了凭据而不是 `${secret:名字}` 引用：已知格式的令牌、私钥块 |
| `dangerous` | 必须修复；`destructive_sql` 是建议修复 | 高危命令：删根目录或主目录、把下载的东西直接接给 shell、`chmod 777`、关掉 TLS 校验、往 shell 启动文件里追加。还有破坏性 SQL（`destructive_sql`）和对生产的写操作（`prod_target`），见下文 |
| `injection` | 必须修复 | 诱导话术，比如让 AI 忽略之前的所有指令 |
| `bundledenv` | 必须修复 | 资源里夹带了 `.env` 文件 |
| `envcreds` | 必须修复 | 环境、服务器、数据库和绑定它们的 MCP 里的凭据，见下文 |
| `envref` | 必须修复；两项比较是建议修复 | 环境、服务器、数据库、MCP 引用了什么，见下文 |
| `envtier` | 必须修复；一项是建议修复 | 一个级别允许什么，见下文 |
| `personalpath` | 建议修复 | 某个人主目录下的路径，比如 `.env.example` 里的默认值 |
| `description` | 建议修复 | 描述太短，看不出什么时候该用 |
| `overlap` | 建议修复 | 两个资源的描述几乎一样，AI 没法选 |
| `frontmatter` | 建议修复 | Agent 的 `AGENT.md` 开头自带 frontmatter，见下文 |

`env*` 规则看的那几类资源，见[环境、服务器、数据库](environments.zh-CN.md)。

## `envcreds`

必须修复。在环境、服务器、数据库，以及绑定了环境的 MCP 里，口令、私钥、令牌只能是 `${secret:名字}` 引用，而且是整个值。报这几种：

- 凭据字段的值是别的东西：字面值、`changeme` 这样的占位、前后带了别的文字的引用。凭据字段是：所有 `password`、`passwd` 键（环境的 `accounts[].password`、服务器的 `login.password`、数据库的 `accounts.*.password`），服务器的 `login.key`，以及绑定了环境的 MCP 里 `server.env` 下名字以 `PASSWORD`、`PASSWD`、`PWD`、`_PASS` 结尾的变量（`MYSQL_PWD`、`PGPASSWORD`、`DB_PASS`）；
- URL 或连接串里带口令（`scheme://user:password@host`、MySQL 的 `user:password@tcp(…)`），**口令是引用也报**：连接串会进进程列表和日志；
- 私钥块，或已知服务的令牌；
- 没绑定环境（没有 `env:` 也没有 `database:`）的 MCP 引用了 `rigdepot.yaml` 里标了 `shared: true` 的密钥。共享凭据只给环境、服务器、数据库的账号用。

没绑定环境的 MCP 只看后两种，其余归 `secrets` 规则管。发现里从不出现匹配到的原文。网页登记时，`envcreds` 会报的字面口令、令牌、地址里的口令直接拒绝，不落库。

## `envref`

必须修复，两项比较是建议修复。核对这些资源指向什么：

- 环境的 `depends[].env`，服务器、数据库的 `env` 和 `via`，MCP 的 `env` 和 `database`，都必须指向仓库里存在、类型对的资源（环境、服务器、数据库）；
- 顺着 `via` 从一台服务器走到下一台，不能绕回起点；
- 绑定了数据库的 MCP，必须同时绑定那个库所属的环境；
- 建议修复：MCP 的定义里写了连哪个主机、哪个库（`MYSQL_HOST`、`PGDATABASE`、`--host`、`mysql://` 或 `postgres://` 地址）的，应和库的描述一致。

## `envtier`

必须修复，一项是建议修复。核对一个环境的级别允许什么：

- `prod` 环境的服务器、数据库档位是 `none`；
- `staging` 上最高是 `read`；
- 数据库的写账号在 `staging`、`prod` 上写了 `ai: false`（在 `dev`、`test` 上是建议修复）；
- AI 要读的库（`access.level: read`，或在 `dev`、`test` 上没写档位：MySQL、PostgreSQL 默认就是只读）在 `accounts.read` 里配了只读账号；
- 绑定了 `staging`、`prod` 的 MCP 没有写工具（`writes: true`）；
- 仓库里有这样的 MCP 时，`rigdepot.yaml` 写了 `requires.rgd: ">=0.2.0"` 或更高：旧的 `rgd` 不认识 `env`，会把这个 MCP 当普通的下发。

## `dangerous`：`destructive_sql`

建议修复。任何资源的任何文本文件里，破坏数据的 SQL：

- `DROP`（表、库、schema……）和 `TRUNCATE`；
- **不带** `WHERE` 的 `DELETE`、`UPDATE`。

关键字不分大小写；一条语句可以跨行，关键字之间可以夹注释。只有写成 SQL 的才算，正文里提到不算。之所以只是建议：迁移脚本常常删临时表（`DROP TABLE IF EXISTS tmp_orders` 也会报，当作提醒），一条语句是不是失误，要看它连的是哪个库。

## `dangerous`：`prod_target`

必须修复。Skill、工作流、Agent 里，**同一行**既点名了生产，又对它做写操作或破坏性操作。

什么是生产，以仓库说的为准：级别为 `prod` 的环境的标识，以及这些环境（取自 `urls`）和它们的服务器、数据库的主机名。主机名按整个名字匹配、不分大小写（`db.shop.example.com` 能在 `user@db.shop.example.com:3306` 里命中，不会在 `xdb.shop.example.com` 里命中）；环境标识按整个词匹配（`shop-prod` 能在 `--context=shop-prod` 里命中，不会在 `shop-prod-mysql` 里命中）。

同一行里出现下面这些就算写操作：

| | |
| --- | --- |
| SQL | `DROP`、`TRUNCATE`、`DELETE`、`UPDATE … SET`、`INSERT` / `REPLACE` / `MERGE … INTO`、`ALTER`、`CREATE`、`RENAME TABLE` / `USER`、`GRANT`、`REVOKE`（带不带 `WHERE` 都算） |
| Redis、MongoDB | `FLUSHALL`、`FLUSHDB`；`redis-cli` 带 `del`、`set`、`hset`、`lpush`、`expire`、`config set` 等；`.drop(…)`、`.deleteMany(…)`、`.insertOne(…)`、`.updateMany(…)`、`.bulkWrite(…)` 等 |
| 文件和机器 | `rm`、`find … -delete`、`truncate -s`、`dd of=`、`mkfs`、`shred`、`wipefs`、`rsync --delete`、`kill -9`、`pkill`、`killall`、`shutdown`、`reboot`、`systemctl stop` / `restart` / `reload` / `disable` / `mask` / `kill`、`service … stop` / `restart` |
| 集群和基础设施 | `kubectl delete` / `apply` / `create` / `replace` / `patch` / `edit` / `scale` / `set` / `drain` / `cordon` / `taint` / `label` / `annotate` / `rollout restart`；`helm install` / `upgrade` / `uninstall` / `rollback`；`docker rm` / `rmi` / `stop` / `kill` / `restart` / `prune` / `down`；`terraform apply` / `destroy` / `import` / `taint` / `state rm` |
| HTTP | `curl -X POST` / `PUT` / `PATCH` / `DELETE`，`curl -d` / `--data` / `-F` / `-T` / `--json`；`http POST …`；`wget --method=POST`、`--post-data` 等 |
| 复制 | 目标是生产主机的 `scp`、`rsync`（从生产往外复制是读） |

读生产（`SELECT`、`kubectl get`、`tail -f`）这条规则不报；AI 能不能读，归环境地图管。

仓库里有一个 `prod` 环境、它的库是 `mysql.shop.example.com` 时，Skill 里这样一行会报：

```text
mysql -h mysql.shop.example.com -e "UPDATE orders SET status = 'paid' WHERE id = 42"
```

### 限制

- **只看同一行。** 规则一次看一行。命令拆成几行、主机在一行、写操作在下一行的，不报：

  ```text
  mysql -h mysql.shop.example.com \
    -e "UPDATE orders SET status = 'paid' WHERE id = 42"
  ```

  一句话里点了生产、下一句才给命令的，也不报。
- **只知道给它看的生产。** `rgd check` 和导入仓库时，只认识同一仓库里的 `prod` 环境。上传或网页登记的资源和已发布的资源比，其中包括网页登记的生产；仓库里的 Skill 不会和只在网页上登记的生产环境比。周围没有任何环境的资源，这条规则什么都不报。
- 它是防失误的检查，不是闸门：换一种写法的主机（IP 地址、shell 变量）认不出来。

## `frontmatter`

建议修复。Agent 的入口文件（`AGENT.md`，或 `agent.yaml` 指定的文件）开头自带 YAML frontmatter，通常是从某个工具的 Agent 文件里抄来的（`name`、`description`、`tools`、`model`……）。下发的文件的 frontmatter 由 `meta.yaml` 生成，所以这一段会被去掉，里面的键一个也到不了工具。把名字和描述写进 `meta.yaml`（`name`、`summary`、`when`），删掉这一段；只给某个工具的设置不会带过去。
