---
name: order-cleanup
description: 清理测试库里的过期订单时使用
---

# 清理过期订单

1. 先删掉上次留下的临时表，再跑迁移脚本 `scripts/cleanup.sql`。
2. 跑完以后把统计清零：

   ```sql
   update order_stats
      set total = 0
   ```
