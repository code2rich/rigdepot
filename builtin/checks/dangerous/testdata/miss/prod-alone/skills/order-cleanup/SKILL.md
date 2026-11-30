---
name: order-cleanup
description: 清理订单表里的旧数据。
---

# 清理旧订单

```bash
mysql -h mysql.shop.example.com -e "DELETE FROM orders WHERE created_at < now() - interval 1 year"
kubectl --context shop-prod delete pod -l app=order
```
