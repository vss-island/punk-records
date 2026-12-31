-- When a summary was added to a fact stored without one, and the named key that
-- did (ADR-0037). The key is empty for PUNK_API_KEY, which has no name.
ALTER TABLE facts
    ADD COLUMN IF NOT EXISTS summary_added_at     TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS summary_added_by_key TEXT NOT NULL DEFAULT '';
