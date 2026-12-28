-- Marks facts that answer general questions about their scope (ADR-0025).
-- Existing facts are unmarked, so their searches don't change.
ALTER TABLE facts
    ADD COLUMN IF NOT EXISTS scope_wide BOOLEAN NOT NULL DEFAULT false;

-- Marked facts are few, and every search looks them up in up to four scopes.
CREATE INDEX IF NOT EXISTS idx_facts_scope_wide
    ON facts (company_id, scope_type, team_id, unit_id, function_id)
    WHERE status = 'active' AND scope_wide;
