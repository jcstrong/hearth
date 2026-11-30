-- 只增不改。应用自己的预览设置：preview_url 是交互预览加载的地址（空表示与打开应用的地址相同），
-- preview_orientation 是预览的画幅方向（auto / portrait / landscape，空即 auto）。
ALTER TABLE apps ADD COLUMN preview_url TEXT NOT NULL DEFAULT '';
ALTER TABLE apps ADD COLUMN preview_orientation TEXT NOT NULL DEFAULT '';
