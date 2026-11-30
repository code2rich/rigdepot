---
name: order-cleanup
description: 清理下单时留下的临时表。
---

# 清理临时表

```bash
mysql -h mysql.shop.example.com -u shop_app -e "DROP TABLE orders_tmp"
```
