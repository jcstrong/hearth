-- 只增不改。
-- 发布时指定「不暴露到 tailnet」的应用记在这里：远程访问的对账据此跳过它，不再取决于发布那一刻 Tailscale 是否可用。
ALTER TABLE apps ADD COLUMN no_expose INTEGER NOT NULL DEFAULT 0;

-- 删除应用时 Tailscale 连不上，它的 serve 条目会被留在原地：这里把那一行标成遗留，远程访问的对账只清理标了的。
-- 不用「已软删除的记录」来认遗留，是因为正常删除也留记录，之后用户在同一个端口手动建的条目会被误当成遗留清掉。
ALTER TABLE exposures ADD COLUMN orphan INTEGER NOT NULL DEFAULT 0;
