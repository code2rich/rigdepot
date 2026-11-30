---
name: order-cleanup
description: 清理测试库里的过期订单时使用
---

# 清理过期订单

1. 跑脚本 `scripts/cleanup.sql`，它只删 90 天前的订单。
2. 跑完以后更新统计：

   ```sql
   update order_stats
      set total = (SELECT count(*) FROM orders)
    where day = current_date
   ```

不需要的步骤可以从列表里删掉（delete from the list），然后更新设置（update the settings）。
