-- Record the effective proxy label ("direct", "env", or proxy name) on each history entry.

ALTER TABLE history ADD COLUMN proxy TEXT NOT NULL DEFAULT '';
