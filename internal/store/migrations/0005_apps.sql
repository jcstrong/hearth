-- 只增不改：旧数据在本迁移里补齐。
ALTER TABLE apps ADD COLUMN url TEXT;
ALTER TABLE apps ADD COLUMN widgets TEXT NOT NULL DEFAULT '[]';
ALTER TABLE apps ADD COLUMN integrations TEXT NOT NULL DEFAULT '[]';
ALTER TABLE apps ADD COLUMN static_version INTEGER;
ALTER TABLE apps ADD COLUMN muted_until INTEGER;
ALTER TABLE apps ADD COLUMN health TEXT NOT NULL DEFAULT 'unknown';
ALTER TABLE apps ADD COLUMN health_checked_at INTEGER;
UPDATE apps SET kind = 'service' WHERE kind = 'app';

ALTER TABLE notifications ADD COLUMN muted INTEGER NOT NULL DEFAULT 0;

CREATE TABLE static_versions (
  app_id     TEXT NOT NULL REFERENCES apps(id),
  version    INTEGER NOT NULL,
  entry      TEXT NOT NULL,
  files      INTEGER NOT NULL,
  bytes      INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (app_id, version)
);

CREATE TABLE candidates (
  id          TEXT PRIMARY KEY,
  source      TEXT NOT NULL,
  port        INTEGER NOT NULL,
  bind        TEXT NOT NULL,
  bind_ip     TEXT,
  name        TEXT NOT NULL,
  title       TEXT,
  process     TEXT,
  container   TEXT,
  image       TEXT,
  icon_slug   TEXT,
  url         TEXT,
  local_url   TEXT NOT NULL,
  remote_url  TEXT,
  app_id      TEXT,
  first_seen  INTEGER NOT NULL,
  last_seen   INTEGER NOT NULL,
  gone        INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX candidates_live ON candidates(gone, last_seen);
