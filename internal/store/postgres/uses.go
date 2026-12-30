package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/vss-island/punk-records/internal/store"
)

func (s *Store) RecordUses(ctx context.Context, day time.Time, facts []store.FactRef) error {
	ids := make([]uuid.UUID, len(facts))
	for i, f := range facts {
		ids[i] = f.ID
	}
	// The join leaves out unknown facts. The order keeps two punkd that write
	// the same facts from waiting for each other.
	_, err := s.pool.Exec(ctx, `
		INSERT INTO fact_uses (fact_id, last_used)
		SELECT id, $2::date FROM facts WHERE id = ANY($1) ORDER BY id
		ON CONFLICT (fact_id) DO UPDATE SET last_used = EXCLUDED.last_used
		WHERE fact_uses.last_used < EXCLUDED.last_used
	`, ids, store.DayOf(day))
	return mapPGError(err)
}

func (s *Store) LastUses(ctx context.Context, companyID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]time.Time, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.fact_id, u.last_used FROM fact_uses u JOIN facts f ON f.id = u.fact_id
		WHERE f.company_id = $1 AND u.fact_id = ANY($2)
	`, companyID, ids)
	if err != nil {
		return nil, mapPGError(err)
	}
	out := map[uuid.UUID]time.Time{}
	var (
		id  uuid.UUID
		day time.Time
	)
	_, err = pgx.ForEachRow(rows, []any{&id, &day}, func() error {
		out[id] = day
		return nil
	})
	return out, mapPGError(err)
}

// UsesRecordedSince is when the migration that added the table ran.
func (s *Store) UsesRecordedSince(ctx context.Context) (time.Time, error) {
	var since time.Time
	err := s.pool.QueryRow(ctx, "SELECT applied_at FROM schema_migrations WHERE version = '008_fact_uses.sql'").Scan(&since)
	return since.UTC(), mapPGError(err)
}
