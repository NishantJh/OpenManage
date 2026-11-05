-- Alert delivery (plan.md Section 1). Additive and re-runnable. Two push-service kinds
-- (ntfy, Gotify) join the chat destinations, and monitoring can name one destination for
-- device status alerts. No row means no alerts. Rollback: older apps ignore the column but
-- reject reading rows of the new kinds only if they list them; delete those rows first.
ALTER TABLE chat_destinations DROP CONSTRAINT IF EXISTS chat_destinations_kind_check;
ALTER TABLE chat_destinations ADD CONSTRAINT chat_destinations_kind_check
    CHECK (kind IN ('telegram', 'discord', 'ntfy', 'gotify'));
ALTER TABLE monitoring_settings
    ADD COLUMN IF NOT EXISTS alert_destination_id UUID REFERENCES chat_destinations(id) ON DELETE SET NULL;
