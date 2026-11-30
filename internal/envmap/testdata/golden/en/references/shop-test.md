# shop-test 商城测试环境

商城的集成测试环境，每天 02:00 从主干自动部署

- **Tier**: Test
- **What you can do**: Query the database (read-only)

## Addresses

- **运营后台**: https://shop-test.example.com/admin
- **接口文档**: https://shop-test.example.com/api/docs

## Shared accounts

- **运营管理员**: `ops-admin`

Only the user names are here. When a password is needed, ask the person to sign in or to set it; never ask them to send it to you.

## Servers

### shop-test-app01 商城测试应用服务器

跑 shop-api 和定时任务 shop-job

- **Host**: `app01.shop-test.example.com`
- **System**: linux
- **Role**: 应用服务器（shop-api、shop-job）
- **Reached through**: `shop-test-bastion`
- **People sign in with**: An SSH key
- **Sign-in user**: `deploy`
- **What you can do**: Described only: nothing connects the AI to it
- **Directories worth looking at**:
  - `/var/log/shop/` — 应用日志，按天切分

## Databases

### shop-test-mysql 商城测试库

订单、商品、用户

- **Engine**: MySQL 8.0
- **Host**: `mysql.shop-test.example.com`
- **Port**: 3306
- **Database name**: `shop`
- **Reached through**: `shop-test-bastion`
- **Read-only account**: `ai_ro`
- **Read-write account**: `shop_app` (never used by the AI)
- **Channel (MCP server)**: `shop-db`
- **Most rows per query**: 200
- **Query timeout**: 30s
- **What you can do**: Query the database (read-only)
- **Notes on the tables**:
  - 金额字段都是「分」，整数
  - 软删除：deleted_at 不为空的行当作不存在

### shop-test-pg 商城测试报表库

- **Engine**: PostgreSQL
- **Host**: `pg.shop-test.example.com`
- **Database name**: `report`
- **Read-only account**: `report_ro`
- **Channel (MCP server)**: `shop-report-db`
- **What you can do**: Query the database (read-only) once the person sets `SHOP_TEST_PG_RO`

### shop-test-redis 商城测试缓存

- **Engine**: Redis
- **Host**: `redis.shop-test.example.com`
- **What you can do**: **Never connect, under any circumstances**

## Rules

- 测试数据一律以 e2e- 开头，用完自己清理
- 运营后台的口令是 the secret SHOP_TEST_OPS_PASSWORD，找使用者要

## Depends on

- [shop-staging](shop-staging.md) — 上线前在预发验证
- `pay-test` — 下单走支付测试环境
- **短信网关沙箱**: https://sms-sandbox.example.com — 验证码固定 000000
