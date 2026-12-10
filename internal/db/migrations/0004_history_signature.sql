-- Persist the SNAP signature trace (without secrets) on history entries.

ALTER TABLE history ADD COLUMN signature TEXT;
