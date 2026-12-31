package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

func (s *Store) ListCurrent(ctx context.Context, companyID uuid.UUID) ([]domain.CurrentFact, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, scope_type, team_id, unit_id, function_id, summary_added_at FROM facts
		WHERE company_id = $1 AND status = 'active' AND (expires_at IS NULL OR expires_at > now())
	`, companyID)
	if err != nil {
		return nil, mapPGError(err)
	}
	out := []domain.CurrentFact{}
	var (
		id                         uuid.UUID
		scopeType                  string
		teamID, unitID, functionID *uuid.UUID
		summaryAddedAt             *time.Time
	)
	_, err = pgx.ForEachRow(rows, []any{&id, &scopeType, &teamID, &unitID, &functionID, &summaryAddedAt}, func() error {
		scope, err := domain.ScopeFromColumns(domain.ScopeType(scopeType), teamID, unitID, functionID)
		out = append(out, domain.CurrentFact{ID: id, Scope: scope, SummaryAddedAt: summaryAddedAt})
		return err
	})
	if err != nil {
		return nil, mapPGError(err)
	}
	return out, nil
}

func (s *Store) Lifecycles(ctx context.Context, companyID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]store.Lifecycle, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, status, superseded_by, COALESCE(expires_at <= now(), false) FROM facts
		WHERE company_id = $1 AND id = ANY($2)
	`, companyID, ids)
	if err != nil {
		return nil, mapPGError(err)
	}
	out := map[uuid.UUID]store.Lifecycle{}
	var (
		id           uuid.UUID
		status       string
		supersededBy *uuid.UUID
		expired      bool
	)
	_, err = pgx.ForEachRow(rows, []any{&id, &status, &supersededBy, &expired}, func() error {
		out[id] = store.Lifecycle{Status: domain.FactStatus(status), SupersededBy: supersededBy, Expired: expired}
		return nil
	})
	if err != nil {
		return nil, mapPGError(err)
	}
	return out, nil
}
