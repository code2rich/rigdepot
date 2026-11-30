# shop-test 商城测试环境

商城的集成测试环境，每天 02:00 从主干自动部署

- **级别**：测试
- **你能做什么**：查库（只读）

## 地址

- **运营后台**：https://shop-test.example.com/admin
- **接口文档**：https://shop-test.example.com/api/docs

## 共用账号

- **运营管理员**：`ops-admin`

这里只有用户名。需要口令时，请使用者自己登录或去配，不要让使用者把口令发给你。

## 服务器

### shop-test-app01 商城测试应用服务器

跑 shop-api 和定时任务 shop-job

- **主机**：`app01.shop-test.example.com`
- **系统**：linux
- **用途**：应用服务器（shop-api、shop-job）
- **经跳板**：`shop-test-bastion`
- **人的登录方式**：SSH 密钥
- **登录用户**：`deploy`
- **你能做什么**：只有描述，没有给 AI 的连接通道
- **常看的目录**：
  - `/var/log/shop/` — 应用日志，按天切分

## 数据库

### shop-test-mysql 商城测试库

订单、商品、用户

- **引擎**：MySQL 8.0
- **主机**：`mysql.shop-test.example.com`
- **端口**：3306
- **库名**：`shop`
- **经跳板**：`shop-test-bastion`
- **只读账号**：`ai_ro`
- **读写账号**：`shop_app`（AI 不用）
- **通道（MCP）**：`shop-db`
- **单次最多返回行数**：200
- **单次查询超时**：30s
- **你能做什么**：查库（只读）
- **表的说明**：
  - 金额字段都是「分」，整数
  - 软删除：deleted_at 不为空的行当作不存在

### shop-test-pg 商城测试报表库

- **引擎**：PostgreSQL
- **主机**：`pg.shop-test.example.com`
- **库名**：`report`
- **只读账号**：`report_ro`
- **通道（MCP）**：`shop-report-db`
- **你能做什么**：查库（只读），需要使用者先配密钥 `SHOP_TEST_PG_RO`

### shop-test-redis 商城测试缓存

- **引擎**：Redis
- **主机**：`redis.shop-test.example.com`
- **你能做什么**：**禁止连接，任何情况下都不要尝试**

## 规矩

- 测试数据一律以 e2e- 开头，用完自己清理
- 运营后台的口令是 密钥 SHOP_TEST_OPS_PASSWORD，找使用者要

## 依赖

- [shop-staging](shop-staging.md) — 上线前在预发验证
- `pay-test` — 下单走支付测试环境
- **短信网关沙箱**：https://sms-sandbox.example.com — 验证码固定 000000
