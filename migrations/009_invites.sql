-- One-time invites to create an API key (ADR-0034). Only the SHA-256 of an
-- invite's code is stored.
CREATE TABLE IF NOT EXISTS invites (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    key_name    TEXT NOT NULL,
    role        TEXT NOT NULL CHECK (role IN ('member', 'maintainer')),
    company_id  UUID NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    team_id     UUID NOT NULL,
    code_hash   BYTEA NOT NULL UNIQUE CHECK (octet_length(code_hash) = 32),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL,
    used_at     TIMESTAMPTZ NULL,
    canceled_at TIMESTAMPTZ NULL,
    FOREIGN KEY (company_id, team_id) REFERENCES teams(company_id, id) ON DELETE CASCADE
);
