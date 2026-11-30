-- 只增不改。发现采纳的应用记下它的子来源，服务下线后端口 / Docker 标识不丢。
ALTER TABLE apps ADD COLUMN container TEXT;
ALTER TABLE apps ADD COLUMN image TEXT;
ALTER TABLE apps ADD COLUMN process TEXT;
ALTER TABLE apps ADD COLUMN icon_slug TEXT;

-- 同一容器或同一进程的其余端口并入主候选，JSON 数组，如 [8096, 8920]。
ALTER TABLE candidates ADD COLUMN alt_ports TEXT NOT NULL DEFAULT '[]';
