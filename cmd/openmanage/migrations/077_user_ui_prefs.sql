-- Pillar 11 (docs/updateplan-build.md S8a): per-user UI preferences. The first key is
-- simple_mode; the object leaves room for later display preferences without another column.
--
-- Additive and restart-safe: an older app ignores the column and every user keeps the default
-- empty object, which means simple mode off. Rollback loses only the saved preference.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS ui_prefs JSONB NOT NULL DEFAULT '{}'::jsonb
    CHECK (jsonb_typeof(ui_prefs) = 'object');
