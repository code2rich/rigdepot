-- 每次跑之前先清掉临时表
DROP TABLE IF EXISTS tmp_orders_expired;

CREATE TABLE tmp_orders_expired AS
SELECT id FROM orders WHERE created_at < now() - interval '90 days';
