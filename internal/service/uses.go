package service

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// usedResults is how many of a search's first results count as used. All ten
// would make nearly every fact look used (ADR-0031).
const usedResults = 3

// useNotes holds which facts were used until SaveUses stores it, so that no
// search waits for a write or fails because of one.
type useNotes struct {
	saving sync.Mutex // held while notes are stored, so that only one caller does

	mu      sync.Mutex
	pending map[store.FactRef]time.Time // the day to store
	saved   map[store.FactRef]time.Time // the day stored last, to store each only once
}

func newUseNotes() *useNotes {
	return &useNotes{pending: map[store.FactRef]time.Time{}, saved: map[store.FactRef]time.Time{}}
}

func (n *useNotes) note(now time.Time, used []domain.ScoredFact) {
	day := store.DayOf(now)
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, u := range used {
		ref := store.FactRef{CompanyID: u.Fact.CompanyID, ID: u.Fact.ID}
		if n.saved[ref].Before(day) && n.pending[ref].Before(day) {
			n.pending[ref] = day
		}
	}
}

// SaveUses stores which facts searches have returned near the top since the
// last call. What it can't store is kept for the next one.
func (s *Service) SaveUses(ctx context.Context) error {
	n := s.uses
	n.saving.Lock()
	defer n.saving.Unlock()

	n.mu.Lock()
	byDay := map[time.Time][]store.FactRef{}
	for ref, day := range n.pending {
		byDay[day] = append(byDay[day], ref)
	}
	// Days before today are of no more use, and would add up.
	today := store.DayOf(time.Now())
	for ref, day := range n.saved {
		if day.Before(today) {
			delete(n.saved, ref)
		}
	}
	n.mu.Unlock()

	for day, refs := range byDay {
		if err := s.store.RecordUses(ctx, day, refs); err != nil {
			return err
		}
		n.mu.Lock()
		for _, ref := range refs {
			n.saved[ref] = day
			// A search may have noted a later day in the meantime.
			if n.pending[ref].Equal(day) {
				delete(n.pending, ref)
			}
		}
		n.mu.Unlock()
	}
	return nil
}

// KeepSavingUses calls SaveUses at every interval, and once more when ctx is
// done, for which it takes up to timeout. It returns after that.
func (s *Service) KeepSavingUses(ctx context.Context, interval, timeout time.Duration) {
	save := func() {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		if err := s.SaveUses(saveCtx); err != nil {
			slog.Warn("could not save which facts were used; trying again later", "error", err)
		}
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			save()
		case <-ctx.Done():
			save()
			return
		}
	}
}
