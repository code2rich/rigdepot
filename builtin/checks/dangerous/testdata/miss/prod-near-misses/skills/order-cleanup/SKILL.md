---
name: order-cleanup
description: 清理下单时留下的测试数据，查看生产的订单量。
---

# 清理测试数据

测试库上删掉某一单：

```bash
mysql -h mysql.shop-test.example.com -e "DELETE FROM orders WHERE id = 42"
kubectl --context shop-test delete pod -l app=order
```

生产只看不改，地址是 mysql.shop.example.com：

```bash
mysql -h mysql.shop.example.com -e "SELECT count(*) FROM orders"
kubectl --context shop-prod get pods -l app=order
scp deploy@app01.shop.example.com:/var/log/shop/app.log ./app.log
ssh deploy@app01.shop.example.com tail -n 200 /var/log/shop/app.log
```

名字像生产、其实不是的：

```bash
mysql -h mysql.shop.example.com.cn -e "DELETE FROM orders WHERE id = 42"
mysql -h xmysql.shop.example.com -e "DELETE FROM orders WHERE id = 42"
kubectl --context shop-prod-canary delete pod -l app=order
echo $SHOP_PROD_URL && rm -f ./orders.csv
```
