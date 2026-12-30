package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/vss-island/punk-records/internal/store"
)

func (s *Store) SimilarOlder(ctx context.Context, q store.SimilarOlderQuery) (map[uuid.UUID][]store.SimilarFact, error) {
	args := []any{q.CompanyID, q.Facts, q.MinSimilarity, q.PerFact}
	scopeCond, err := scopeCondition(q.Scope, &args)
	if err != nil {
		return nil, err
	}
	// No index serves a CTE, so every distance is exact, as for duplicates of a
	// new fact (ADR-0011). CASE keeps pgvector from comparing two lengths.
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		WITH scope AS MATERIALIZED (
			SELECT f.id, f.created_at, f.embedding_model AS model, f.embedding_dim AS dim, f.embedding
			FROM facts f
			WHERE f.company_id = $1 AND f.status = 'active' AND (f.expires_at IS NULL OR f.expires_at > now()) AND %s
		)
		SELECT id, older, similarity FROM (
			SELECT f.id, o.id AS older, o.similarity,
			       row_number() OVER (PARTITION BY f.id ORDER BY o.similarity DESC, o.created_at DESC, o.id) AS place
			FROM scope f
			CROSS JOIN LATERAL (
				SELECT o.id, o.created_at, CASE WHEN o.model = f.model AND o.dim = f.dim THEN 1.0 - (o.embedding <=> f.embedding) END AS similarity
				FROM scope o WHERE (o.created_at, o.id) < (f.created_at, f.id)
			) o
			WHERE f.id = ANY($2) AND o.similarity >= $3
		) ranked
		WHERE place <= $4
		ORDER BY id, place
	`, scopeCond), args...)
	if err != nil {
		return nil, mapPGError(err)
	}
	out := map[uuid.UUID][]store.SimilarFact{}
	var (
		id    uuid.UUID
		other store.SimilarFact
	)
	_, err = pgx.ForEachRow(rows, []any{&id, &other.ID, &other.Similarity}, func() error {
		out[id] = append(out[id], other)
		return nil
	})
	return out, mapPGError(err)
}
