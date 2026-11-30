# shop-prod 商城生产

- **Tier**: Production
- **What you can do**: **Never connect, under any circumstances**

> This is production. Never connect to it, not even to read; this page gives no way to. A change to production data is a change script that goes through the team's own change process.

## Addresses

- **运营后台**: https://admin.shop.example.com/

## Servers

### shop-prod-app01 商城生产应用服务器

- **Host**: `app01.shop.example.com`
- **System**: linux
- **Role**: shop-api
- **What you can do**: **Never connect, under any circumstances**

## Databases

### shop-prod-mysql 商城生产库

- **Engine**: MySQL
- **Host**: `mysql.shop.example.com`
- **Database name**: `shop`
- **What you can do**: **Never connect, under any circumstances**

## Rules

- 生产的变更一律走变更流程
