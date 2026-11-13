-- Binds the CSRF token to its session (security review S9). Additive; sessions created
-- before this column existed keep the cookie/header comparison until they expire (12 h).
-- Old app versions ignore the column.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS csrf_hash TEXT NOT NULL DEFAULT '';
