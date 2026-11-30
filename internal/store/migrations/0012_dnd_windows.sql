-- 只增不改。
-- 免打扰从单时段改成多时段：dnd.windows 是时段的列表（JSON 数组，每项 {"start","end"}，本机时间），dnd.enabled 仍是总开关。
-- 存量的单时段在这里转成一个时段；旧键 dnd.start、dnd.end 不保留，读的时候只有一处真相。
INSERT INTO settings (key, value)
  SELECT 'dnd.windows', json_array(json_object('start', s.value, 'end', e.value))
  FROM settings s
  JOIN settings e ON e.key = 'dnd.end'
  WHERE s.key = 'dnd.start'
    AND NOT EXISTS (SELECT 1 FROM settings WHERE key = 'dnd.windows');
DELETE FROM settings WHERE key IN ('dnd.start', 'dnd.end');
