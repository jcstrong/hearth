ALTER TABLE apps ADD COLUMN icon_def TEXT;

CREATE TABLE layouts (
  id         TEXT PRIMARY KEY,
  version    INTEGER NOT NULL,
  items      TEXT NOT NULL,
  hidden     TEXT NOT NULL DEFAULT '[]',
  updated_by TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE theme (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  params     TEXT NOT NULL,
  version    INTEGER NOT NULL,
  updated_by TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE palettes (
  id         TEXT PRIMARY KEY,
  kind       TEXT NOT NULL,
  name       TEXT NOT NULL,
  def        TEXT NOT NULL,
  created_by TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE changes (
  seq         INTEGER PRIMARY KEY AUTOINCREMENT,
  id          TEXT NOT NULL UNIQUE,
  actor       TEXT NOT NULL,
  kind        TEXT NOT NULL,
  target      TEXT NOT NULL,
  summary     TEXT NOT NULL,
  before      TEXT,
  after       TEXT,
  created_at  INTEGER NOT NULL,
  revert_of   TEXT,
  reverted_by TEXT
);
CREATE INDEX changes_by_target ON changes(target, seq);
