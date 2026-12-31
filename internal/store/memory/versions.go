package memory

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

func (s *Store) ListCurrent(_ context.Context, companyID uuid.UUID) ([]domain.CurrentFact, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	out := []domain.CurrentFact{}
	for id, rec := range s.facts {
		if f := rec.fact; f.CompanyID == companyID && f.Status == domain.StatusActive && !expired(f, now) {
			out = append(out, domain.CurrentFact{ID: id, Scope: f.Scope, SummaryAddedAt: f.SummaryAddedAt})
		}
	}
	return out, nil
}

func (s *Store) Lifecycles(_ context.Context, companyID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]store.Lifecycle, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	out := map[uuid.UUID]store.Lifecycle{}
	for _, id := range ids {
		if rec, ok := s.facts[id]; ok && rec.fact.CompanyID == companyID {
			f := rec.fact
			out[id] = store.Lifecycle{Status: f.Status, SupersededBy: f.SupersededBy, Expired: expired(f, now)}
		}
	}
	return out, nil
}
