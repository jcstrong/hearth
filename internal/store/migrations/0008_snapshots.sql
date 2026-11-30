-- 只增不改。主屏装修状态的自动快照：state 是去掉版本号的完整内容，按内容哈希去重。
CREATE TABLE snapshots (
  id         TEXT PRIMARY KEY,
  hash       TEXT NOT NULL UNIQUE,
  state      TEXT NOT NULL,
  summary    TEXT NOT NULL,
  origin     TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
