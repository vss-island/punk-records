package memory

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/store"
)

func (s *Store) RecordUses(_ context.Context, day time.Time, facts []store.FactRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	day = store.DayOf(day)
	for _, f := range facts {
		if _, ok := s.facts[f.ID]; ok && s.uses[f.ID].Before(day) {
			s.uses[f.ID] = day
		}
	}
	return nil
}

func (s *Store) LastUses(_ context.Context, companyID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[uuid.UUID]time.Time{}
	for _, id := range ids {
		if day, ok := s.uses[id]; ok && s.facts[id].fact.CompanyID == companyID {
			out[id] = day
		}
	}
	return out, nil
}

// UsesRecordedSince is when s was created.
func (s *Store) UsesRecordedSince(context.Context) (time.Time, error) { return s.created, nil }
