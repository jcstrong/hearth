-- 只增不改。Web Push 订阅；endpoint 是浏览器的推送服务给的专用地址，p256dh / auth 是加密密钥，三者都不外传。
CREATE TABLE push_subscriptions (
  id          TEXT PRIMARY KEY,
  endpoint    TEXT NOT NULL UNIQUE,
  p256dh      TEXT NOT NULL,
  auth        TEXT NOT NULL,
  name        TEXT NOT NULL,
  client      TEXT NOT NULL DEFAULT '',
  user_agent  TEXT NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL,
  last_ok_at  INTEGER,
  last_error  TEXT
);

-- 投递的重试队列：还没送达、值得再试的推送行停在 pending，到 next_attempt_at 由 serve 重放；
-- subscription_id 把一行投递指回它的订阅。
ALTER TABLE deliveries ADD COLUMN next_attempt_at INTEGER;
ALTER TABLE deliveries ADD COLUMN subscription_id TEXT;
CREATE INDEX deliveries_retry ON deliveries(outlet, status, next_attempt_at);
CREATE INDEX deliveries_subscription ON deliveries(subscription_id);
