package resp

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// ListCurrent implements store.Store. A fact retired between the two reads is
// left out, and one that replaced it then may be too.
func (s *Store) ListCurrent(ctx context.Context, companyID uuid.UUID) ([]domain.CurrentFact, error) {
	now := time.Now()
	var keys []string
	err := s.scan(ctx, pageOf{list: livePrefix(companyID), limit: maxPage}, func(it item) (bool, error) {
		e, err := decodeEntry(it)
		if err != nil {
			return false, err
		}
		if expired(e.ExpiresAt, now) {
			return true, nil
		}
		id, _, err := parsePosition(it.name)
		keys = append(keys, factKey(companyID, id))
		return true, err
	})
	if err != nil {
		return nil, err
	}
	records, err := loadAll[record](ctx, s, keys)
	if err != nil {
		return nil, err
	}
	out := []domain.CurrentFact{}
	for _, r := range records {
		if r != nil && r.Fact.Status == domain.StatusActive { // not one that waits for review
			out = append(out, domain.CurrentFact{ID: r.Fact.ID, Scope: r.Fact.Scope, SummaryAddedAt: r.Fact.SummaryAddedAt})
		}
	}
	return out, nil
}

// Lifecycles implements store.Store.
func (s *Store) Lifecycles(ctx context.Context, companyID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]store.Lifecycle, error) {
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = factKey(companyID, id)
	}
	records, err := loadAll[record](ctx, s, keys)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := map[uuid.UUID]store.Lifecycle{}
	for i, r := range records {
		if r != nil {
			out[ids[i]] = store.Lifecycle{Status: r.Fact.Status, SupersededBy: r.Fact.SupersededBy, Expired: expired(r.Fact.ExpiresAt, now)}
		}
	}
	return out, nil
}
