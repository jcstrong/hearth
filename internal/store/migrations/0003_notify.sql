CREATE TABLE notifications (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  app_id           TEXT,
  title            TEXT NOT NULL,
  body             TEXT NOT NULL DEFAULT '',
  url              TEXT,
  group_name       TEXT,
  requested_level  TEXT NOT NULL,
  level            TEXT NOT NULL,
  dnd_applied      INTEGER NOT NULL DEFAULT 0,
  digested_at      INTEGER,
  ingress          TEXT NOT NULL,
  created_at       INTEGER NOT NULL
);
CREATE INDEX notifications_created ON notifications(created_at);
CREATE INDEX notifications_app ON notifications(app_id, created_at);
CREATE INDEX notifications_pending_digest ON notifications(dnd_applied, digested_at);

CREATE TABLE deliveries (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  notification_id  INTEGER NOT NULL REFERENCES notifications(id),
  outlet           TEXT NOT NULL,
  device           TEXT NOT NULL,
  status           TEXT NOT NULL,
  attempts         INTEGER NOT NULL,
  error            TEXT,
  delivered_at     INTEGER
);
CREATE INDEX deliveries_notification ON deliveries(notification_id);

CREATE TABLE bark_refs (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  file        TEXT NOT NULL,
  line        INTEGER NOT NULL,
  kind        TEXT NOT NULL,
  snippet     TEXT NOT NULL,
  key_hint    TEXT,
  status      TEXT NOT NULL DEFAULT 'discovered',
  scanned_at  INTEGER NOT NULL,
  UNIQUE(file, line, kind)
);
