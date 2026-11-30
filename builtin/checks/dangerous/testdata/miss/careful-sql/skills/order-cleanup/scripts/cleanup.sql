-- 不要整表 DELETE，也不要 TRUNCATE：只删过期的
-- DROP TABLE orders;  （旧写法，已经不用）
DELETE FROM orders
 WHERE created_at < now() - interval '90 days';

SELECT * FROM orders WHERE id = 1 FOR UPDATE;
