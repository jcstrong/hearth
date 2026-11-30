CREATE TABLE IF NOT EXISTS app_integration_secrets (
    app_id     TEXT NOT NULL,
    name       TEXT NOT NULL,
    secret     TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (app_id, name)
);
