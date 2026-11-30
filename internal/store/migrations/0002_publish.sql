ALTER TABLE apps ADD COLUMN description TEXT;
ALTER TABLE apps ADD COLUMN workdir TEXT;
ALTER TABLE apps ADD COLUMN port INTEGER;
ALTER TABLE apps ADD COLUMN notify_key TEXT;
CREATE UNIQUE INDEX apps_notify_key ON apps(notify_key) WHERE notify_key IS NOT NULL;

CREATE TABLE exposures (
  id          TEXT PRIMARY KEY,
  app_id      TEXT NOT NULL REFERENCES apps(id),
  kind        TEXT NOT NULL,
  remote_port INTEGER NOT NULL,
  target      TEXT NOT NULL,
  url         TEXT NOT NULL,
  managed     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  deleted_at  INTEGER
);
CREATE INDEX exposures_app ON exposures(app_id);
