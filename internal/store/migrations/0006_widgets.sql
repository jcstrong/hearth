-- 新增组件托管版本、结构化模板数据缓存与浏览器实测溢出反馈表。
CREATE TABLE widget_versions (
  app_id      TEXT NOT NULL REFERENCES apps(id),
  widget_name TEXT NOT NULL,
  version     INTEGER NOT NULL,
  entry       TEXT NOT NULL,
  files       INTEGER NOT NULL,
  bytes       INTEGER NOT NULL,
  created_at  INTEGER NOT NULL,
  PRIMARY KEY (app_id, widget_name, version)
);

CREATE TABLE widget_data (
  app_id      TEXT NOT NULL REFERENCES apps(id),
  widget_name TEXT NOT NULL,
  payload     TEXT NOT NULL,
  source_mode TEXT NOT NULL,
  fetched_at  INTEGER NOT NULL,
  expires_at  INTEGER NOT NULL,
  last_error  TEXT,
  error_at    INTEGER,
  PRIMARY KEY (app_id, widget_name)
);

CREATE TABLE widget_reports (
  app_id      TEXT NOT NULL REFERENCES apps(id),
  widget_name TEXT NOT NULL,
  size        TEXT NOT NULL,
  device      TEXT NOT NULL,
  overflow_x  INTEGER NOT NULL,
  overflow_y  INTEGER NOT NULL,
  empty       INTEGER NOT NULL DEFAULT 0,
  viewport    TEXT,
  reported_at INTEGER NOT NULL,
  PRIMARY KEY (app_id, widget_name, size, device)
);
