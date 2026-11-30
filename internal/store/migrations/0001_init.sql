CREATE TABLE apps (
  id          TEXT PRIMARY KEY,
  host_id     TEXT NOT NULL DEFAULT 'local',
  name        TEXT NOT NULL,
  icon        TEXT,
  kind        TEXT NOT NULL DEFAULT 'app',
  local_url   TEXT,
  remote_url  TEXT,
  owner       TEXT NOT NULL DEFAULT 'unknown',
  source      TEXT NOT NULL,
  status      TEXT NOT NULL DEFAULT 'active',
  managed     INTEGER NOT NULL DEFAULT 0,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL,
  deleted_at  INTEGER
);

CREATE TABLE events (
  id       INTEGER PRIMARY KEY AUTOINCREMENT,
  ts       INTEGER NOT NULL,
  type     TEXT NOT NULL,
  ref      TEXT,
  summary  TEXT NOT NULL,
  payload  TEXT
);

CREATE TABLE settings (
  key    TEXT PRIMARY KEY,
  value  TEXT NOT NULL
);
