package resp

import (
	"context"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// invite is a stored invite. domain.Invite's JSON form leaves its IDs out.
type invite struct {
	domain.Invite
	CompanyID uuid.UUID `json:"company_id"`
	TeamID    uuid.UUID `json:"team_id"`
}

func (i invite) read() *domain.Invite {
	out := i.Invite
	out.CompanyID, out.TeamID = i.CompanyID, i.TeamID
	return &out
}

// CreateInvite implements store.Store.
func (s *Store) CreateInvite(ctx context.Context, ni domain.NewInvite) (*domain.Invite, error) {
	if err := checkSlugs(store.Req("key name", &ni.KeyName)); err != nil {
		return nil, err
	}
	co, err := s.company(ctx, ni.CompanySlug)
	if err != nil {
		return nil, err
	}
	team, err := loadOrg[domain.Team](ctx, s, co.ID, teamKind, ni.TeamSlug)
	if err != nil {
		return nil, err
	}
	inv := invite{
		ID: uuid.New(), KeyName: ni.KeyName, Role: ni.Role,
		CompanyID: co.ID, CompanySlug: co.Slug, TeamID: team.ID, TeamSlug: team.Slug,
		CreatedAt: time.Now().UTC(), ExpiresAt: ni.ExpiresAt.UTC(),
	}
	nameKey := inviteNameKey(ni.KeyName)
	err = s.update(ctx, func(tx *redis.Tx) (change, error) {
		key, err := watched[apiKey](ctx, tx, apiKeyKey(ni.KeyName))
		if err != nil {
			return nil, err
		}
		if key != nil {
			return nil, fmt.Errorf("key name %q is already used: %w", ni.KeyName, domain.ErrConflict)
		}
		lastID, err := watched[uuid.UUID](ctx, tx, nameKey)
		if err != nil {
			return nil, err
		}
		if lastID != nil {
			last, err := watched[invite](ctx, tx, invitePrefix+lastID.String())
			if err != nil {
				return nil, err
			}
			if last != nil && last.CheckOpen(time.Now()) == nil {
				return nil, fmt.Errorf("there is already an open invite for key name %q: %w", ni.KeyName, domain.ErrConflict)
			}
		}
		return func(p redis.Pipeliner) {
			s.putInvite(ctx, p, inv)
			p.Set(ctx, inviteCodeKey(ni.CodeHash), encode(inv.ID), 0)
			p.Set(ctx, nameKey, encode(inv.ID), 0)
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return inv.read(), nil
}

func (s *Store) putInvite(ctx context.Context, p redis.Pipeliner, inv invite) {
	s.putListed(ctx, p, invitePrefix, inv.ID.String(), encode(inv))
}

// ListOpenInvites implements store.Store.
func (s *Store) ListOpenInvites(ctx context.Context) ([]domain.Invite, error) {
	stored, err := listAll[invite](ctx, s, invitePrefix, "")
	if err != nil {
		return nil, err
	}
	out := []domain.Invite{}
	now := time.Now()
	for _, i := range stored {
		if i.CheckOpen(now) == nil {
			out = append(out, *i.read())
		}
	}
	slices.SortFunc(out, func(a, b domain.Invite) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// inviteID returns the ID of the invite with the given code, which never changes.
func (s *Store) inviteID(ctx context.Context, code domain.SecretHash) (uuid.UUID, error) {
	id, err := load[uuid.UUID](ctx, s.rdb, inviteCodeKey(code))
	if err != nil {
		return uuid.Nil, err
	}
	if id == nil {
		return uuid.Nil, fmt.Errorf("invite: %w", domain.ErrNotFound)
	}
	return *id, nil
}

// FindInvite implements store.Store.
func (s *Store) FindInvite(ctx context.Context, code domain.SecretHash) (*domain.Invite, error) {
	id, err := s.inviteID(ctx, code)
	if err != nil {
		return nil, err
	}
	inv, err := load[invite](ctx, s.rdb, invitePrefix+id.String())
	if err != nil {
		return nil, err
	}
	if inv == nil {
		return nil, fmt.Errorf("invite: %w", domain.ErrNotFound)
	}
	return inv.read(), nil
}

// UseInvite implements store.Store.
func (s *Store) UseInvite(ctx context.Context, code, secret domain.SecretHash) (*domain.APIKey, error) {
	id, err := s.inviteID(ctx, code)
	if err != nil {
		return nil, err
	}
	var k apiKey
	err = s.update(ctx, func(tx *redis.Tx) (change, error) {
		inv, err := watched[invite](ctx, tx, invitePrefix+id.String())
		if err != nil {
			return nil, err
		}
		if inv == nil {
			return nil, fmt.Errorf("invite: %w", domain.ErrNotFound)
		}
		now := time.Now().UTC()
		if err := inv.CheckOpen(now); err != nil {
			return nil, err
		}
		k = apiKey{
			ID: uuid.New(), Name: inv.KeyName, Role: inv.Role,
			CompanyID: inv.CompanyID, CompanySlug: inv.CompanySlug, TeamID: inv.TeamID, TeamSlug: inv.TeamSlug,
			CreatedAt: now, Hash: hex.EncodeToString(secret[:]),
		}
		addKey, err := s.addAPIKey(ctx, tx, k)
		if err != nil {
			return nil, err
		}
		inv.UsedAt = &now
		return func(p redis.Pipeliner) {
			addKey(p)
			s.putInvite(ctx, p, *inv)
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return k.read(), nil
}

// CancelInvite implements store.Store.
func (s *Store) CancelInvite(ctx context.Context, id uuid.UUID) (*domain.Invite, error) {
	var out *domain.Invite
	err := s.update(ctx, func(tx *redis.Tx) (change, error) {
		inv, err := watched[invite](ctx, tx, invitePrefix+id.String())
		if err != nil {
			return nil, err
		}
		if inv == nil {
			return nil, fmt.Errorf("invite %s: %w", id, domain.ErrNotFound)
		}
		if inv.UsedAt != nil {
			return nil, fmt.Errorf("this invite has already been used, so revoke key %q instead: %w", inv.KeyName, domain.ErrConflict)
		}
		if inv.CanceledAt == nil {
			now := time.Now().UTC()
			inv.CanceledAt = &now
		}
		out = inv.read()
		return func(p redis.Pipeliner) { s.putInvite(ctx, p, *inv) }, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
