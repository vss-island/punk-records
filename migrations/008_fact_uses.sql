-- The last day each fact was near the top of a search (ADR-0031). It is not a
-- column of facts, because an update there adds to every index, HNSW included.
CREATE TABLE IF NOT EXISTS fact_uses (
    fact_id   UUID PRIMARY KEY REFERENCES facts(id) ON DELETE CASCADE,
    last_used DATE NOT NULL
);
