ALTER TABLE apps ADD COLUMN notify_note TEXT NOT NULL DEFAULT '';
ALTER TABLE notifications ADD COLUMN dedupe_key TEXT;
CREATE INDEX notifications_dedupe ON notifications(app_id, dedupe_key, created_at) WHERE dedupe_key IS NOT NULL;
