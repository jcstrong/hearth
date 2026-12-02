-- Non-HTML live HTTP services and user suppress/restore overrides for candidates.
-- non_html: 1 when the port's root answered HTTP (200..499) without a web page.
-- visibility: '' (auto), 'other' (user suppressed into 发现·其他), 'normal' (user restored to 发现).
ALTER TABLE candidates ADD COLUMN non_html INTEGER NOT NULL DEFAULT 0;
ALTER TABLE candidates ADD COLUMN visibility TEXT NOT NULL DEFAULT '';
