package resp

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/vss-island/punk-records/internal/store"
)

// RecordUses reads before it writes, and not in a transaction. If two punkd write
// a fact in the same moment, the earlier day can stay until the next use: a day
// apart at midnight, or more after an outage. That is close enough here.
//
// It records nothing on a Tortoise branch. If a branch and main both used a
// fact, on different days, merging the branch would be a conflict.
func (s *Store) RecordUses(ctx context.Context, day time.Time, facts []store.FactRef) error {
	if s.onBranch {
		return nil
	}
	day = store.DayOf(day)
	for facts := range slices.Chunk(facts, maxPage) {
		keys := make([]string, len(facts))
		for i, f := range facts {
			keys[i] = usedKey(f.CompanyID, f.ID)
		}
		old, err := loadAll[time.Time](ctx, s, keys)
		if err != nil {
			return err
		}
		err = retryBusy(ctx, func() error {
			cmds, err := s.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
				for i, key := range keys {
					if old[i] == nil || old[i].Before(day) {
						p.Set(ctx, key, encode(day), 0)
					}
				}
				return nil
			})
			return firstError(cmds, err)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) LastUses(ctx context.Context, companyID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]time.Time, error) {
	out := map[uuid.UUID]time.Time{}
	for ids := range slices.Chunk(ids, maxPage) {
		keys := make([]string, len(ids))
		for i, id := range ids {
			keys[i] = usedKey(companyID, id)
		}
		days, err := loadAll[time.Time](ctx, s, keys)
		if err != nil {
			return nil, err
		}
		for i, day := range days {
			if day != nil {
				out[ids[i]] = *day
			}
		}
	}
	return out, nil
}

// UsesRecordedSince is now on a Tortoise branch, which records no uses.
func (s *Store) UsesRecordedSince(ctx context.Context) (time.Time, error) {
	if s.onBranch {
		return time.Now().UTC(), nil
	}
	since, err := load[time.Time](ctx, s.rdb, usedSinceKey)
	if err != nil {
		return time.Time{}, err
	}
	if since == nil {
		return time.Time{}, fmt.Errorf("%q is missing", usedSinceKey)
	}
	return *since, nil
}
