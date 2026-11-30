<p align="right"><b>English</b> · <a href="checks.zh-CN.md">简体中文</a></p>

# Check rules

`rgd check` runs the intake checks on a resource repository, and the server runs the same rules when it imports a repository or takes an upload or a registration on the web. A finding is either **must fix**, which stops the resource from being published, or **advisory**.

```sh
rgd check examples/resources                  # a repository, or one resource directory in it
rgd check --rules envcreds,envtier .          # only some rules
rgd check --strict .                          # advisory findings fail too (exit code 4)
```

When you check one resource, the rest of the repository is still read for comparison: rules such as `envref`, `envtier` and `dangerous` look at the environments around it. Exit code 4 means a must-fix finding (or any finding with `--strict`). Every rule has a small repository under [examples/resources-broken/](../examples/resources-broken) that breaks exactly that rule.

## Every rule

| Rule | Level | Catches |
| --- | --- | --- |
| `structure` | Must fix | A resource that does not follow the repository format, such as a `SKILL.md` whose `name` is not the directory's. |
| `secrets` | Must fix | A credential written into any resource instead of a `${secret:NAME}` reference: known token formats, private key blocks. |
| `dangerous` | Must fix; `destructive_sql` advisory | Dangerous commands: deleting the root or home directory, piping a download into a shell, `chmod 777`, switching off TLS checks, appending to shell startup files. Also destructive SQL (`destructive_sql`) and writes aimed at production (`prod_target`), below. |
| `injection` | Must fix | Prompt injection, such as telling the AI to ignore its previous instructions. |
| `bundledenv` | Must fix | A `.env` file inside a resource. |
| `envcreds` | Must fix | Credentials in environments, servers, databases and the MCP servers bound to them. Below. |
| `envref` | Must fix; two comparisons advisory | What environments, servers, databases and MCP servers refer to. Below. |
| `envtier` | Must fix; one item advisory | What a tier allows. Below. |
| `personalpath` | Advisory | A path in someone's home directory, such as a default in `.env.example`. |
| `description` | Advisory | A description too short to tell when to use the resource. |
| `overlap` | Advisory | Two resources whose descriptions are nearly the same, so the AI cannot choose. |
| `frontmatter` | Advisory | An agent's `AGENT.md` that starts with front matter of its own. Below. |

[Environments, servers and databases](environments.md) explains the resources the `env*` rules look at.

## `envcreds`

Must fix. In an environment, a server, a database, or an MCP server bound to an environment, a password, a private key or a token can only be a `${secret:NAME}` reference that is the whole value. Reported:

- a credential field whose value is anything else: a literal, a placeholder such as `changeme`, or a reference with other text around it. The credential fields are every `password` or `passwd` key (an environment's `accounts[].password`, a server's `login.password`, a database's `accounts.*.password`), a server's `login.key`, and, in an MCP server bound to an environment, the variables under `server.env` whose names end in `PASSWORD`, `PASSWD`, `PWD` or `_PASS` (`MYSQL_PWD`, `PGPASSWORD`, `DB_PASS`);
- a URL or connection string with a password in it (`scheme://user:password@host`, MySQL's `user:password@tcp(…)`), **even when the password is a reference**: a connection string ends up in process lists and logs;
- a private key block, or a token of a known service;
- an MCP server not bound to an environment (no `env:` or `database:`) that refers to a secret marked `shared: true` in `rigdepot.yaml`. Shared credentials are for the accounts of environments, servers and databases.

In an MCP server that is not bound to an environment, only the last two are looked for; the rest is the `secrets` rule's. A finding never repeats what it matched. On the web, a registration that `envcreds` would report for a literal, a token or a password in an address is refused outright and not stored.

## `envref`

Must fix, except two advisory comparisons. Checks what these resources name:

- an environment's `depends[].env`, a server's and a database's `env` and `via`, an MCP server's `env` and `database` must each name a resource of the repository of the right kind (an environment, a server, a database);
- following `via` from server to server must not come back to where it started;
- an MCP server bound to a database must be bound to that database's environment too;
- advisory: where the MCP server's definition says which host and database it connects to (`MYSQL_HOST`, `PGDATABASE`, `--host`, a `mysql://` or `postgres://` address), they should be the ones the database describes.

## `envtier`

Must fix, except one advisory item. Checks what the tier of an environment allows:

- servers and databases of a `prod` environment have the level `none`;
- on `staging` the highest level is `read`;
- a database's write account says `ai: false` on `staging` and `prod` (advisory on `dev` and `test`);
- a database the AI reads (`access.level: read`, or no level on `dev` and `test`, where read is the default for MySQL and PostgreSQL) has a read-only account in `accounts.read`;
- an MCP server bound to `staging` or `prod` has no tool that writes (`writes: true`);
- a repository with such an MCP server says `requires.rgd: ">=0.2.0"` or later in `rigdepot.yaml`, because an older `rgd` does not know `env` and would deliver the server like any other.

## `dangerous`: `destructive_sql`

Advisory. SQL that destroys data, in any text file of any resource:

- `DROP` (a table, database, schema …) and `TRUNCATE`;
- `DELETE` and `UPDATE` **without** a `WHERE`.

Keywords match in any case; a statement may run over several lines and have comments between its keywords. It counts only when it is written as SQL, not in prose. It is advisory because migrations drop temporary tables all the time (`DROP TABLE IF EXISTS tmp_orders` is reported too, as a reminder), and whether a statement is a mistake depends on the database it reaches.

## `dangerous`: `prod_target`

Must fix. In a skill, a workflow or an agent, **one line** that names production and writes to it or destroys something there.

Production is what the repository says it is: the codes of the environments of tier `prod`, and the host names of those environments (from their `urls`) and of their servers and databases. A host name matches as a whole name in any case (`db.shop.example.com` matches in `user@db.shop.example.com:3306`, not in `xdb.shop.example.com`); an environment code matches as a whole word (`shop-prod` matches in `--context=shop-prod`, not in `shop-prod-mysql`).

What counts as writing, on that same line:

| | |
| --- | --- |
| SQL | `DROP`, `TRUNCATE`, `DELETE`, `UPDATE … SET`, `INSERT` / `REPLACE` / `MERGE … INTO`, `ALTER`, `CREATE`, `RENAME TABLE` / `USER`, `GRANT`, `REVOKE` (with or without `WHERE`) |
| Redis, MongoDB | `FLUSHALL`, `FLUSHDB`; `redis-cli` with `del`, `set`, `hset`, `lpush`, `expire`, `config set` and the like; `.drop(…)`, `.deleteMany(…)`, `.insertOne(…)`, `.updateMany(…)`, `.bulkWrite(…)` and the like |
| Files and machines | `rm`, `find … -delete`, `truncate -s`, `dd of=`, `mkfs`, `shred`, `wipefs`, `rsync --delete`, `kill -9`, `pkill`, `killall`, `shutdown`, `reboot`, `systemctl stop` / `restart` / `reload` / `disable` / `mask` / `kill`, `service … stop` / `restart` |
| Clusters and infrastructure | `kubectl delete` / `apply` / `create` / `replace` / `patch` / `edit` / `scale` / `set` / `drain` / `cordon` / `taint` / `label` / `annotate` / `rollout restart`; `helm install` / `upgrade` / `uninstall` / `rollback`; `docker rm` / `rmi` / `stop` / `kill` / `restart` / `prune` / `down`; `terraform apply` / `destroy` / `import` / `taint` / `state rm` |
| HTTP | `curl -X POST` / `PUT` / `PATCH` / `DELETE`, `curl -d` / `--data` / `-F` / `-T` / `--json`; `http POST …`; `wget --method=POST`, `--post-data` and the like |
| Copies | `scp` or `rsync` whose destination is a production host (copying *from* production is reading) |

Reading production (`SELECT`, `kubectl get`, `tail -f`) is not reported by this rule; whether the AI may even do that is the environment map's business.

A skill line such as this is reported, when the repository has a `prod` environment whose database is `mysql.shop.example.com`:

```text
mysql -h mysql.shop.example.com -e "UPDATE orders SET status = 'paid' WHERE id = 42"
```

### Limits

- **Only the same line.** The rule looks at one line at a time. A command split over lines, with the host on one and the write on the next, is not reported:

  ```text
  mysql -h mysql.shop.example.com \
    -e "UPDATE orders SET status = 'paid' WHERE id = 42"
  ```

  Neither is a step that names production in one sentence and gives the command in the next.
- **Only production it is shown.** `rgd check` and a repository import know the `prod` environments of the same repository. A resource uploaded or registered on the web is compared with the published resources, web-registered production included; a repository's skills are not compared with a production environment that exists only on the web. A resource checked with no environments around it gets nothing from this rule.
- It is a check for mistakes, not a gate: a host written another way (an IP address, a shell variable) is not recognised.

## `frontmatter`

Advisory. An agent's entry (`AGENT.md`, or what `agent.yaml` names) that starts with YAML front matter of its own, typically copied from a tool's agent file (`name`, `description`, `tools`, `model` …). The delivered file's front matter is written from `meta.yaml`, so this block is left out and none of its keys reach a tool. Put the name and the description into `meta.yaml` (`name`, `summary`, `when`) and delete the block; settings for one tool are not carried over.
