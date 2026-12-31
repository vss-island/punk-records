package memory

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
)

func (s *Store) CreateInvite(_ context.Context, ni domain.NewInvite) (*domain.Invite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	co, err := s.companyLocked(ni.CompanySlug)
	if err != nil {
		return nil, err
	}
	team, err := s.teamLocked(co.ID, ni.TeamSlug)
	if err != nil {
		return nil, err
	}
	if _, ok := s.keys[ni.KeyName]; ok {
		return nil, fmt.Errorf("key name %q is already used: %w", ni.KeyName, domain.ErrConflict)
	}
	now := time.Now().UTC()
	for _, other := range s.invites {
		if other.KeyName == ni.KeyName && other.CheckOpen(now) == nil {
			return nil, fmt.Errorf("there is already an open invite for key name %q: %w", ni.KeyName, domain.ErrConflict)
		}
	}
	inv := domain.Invite{
		ID: uuid.New(), KeyName: ni.KeyName, Role: ni.Role,
		CompanyID: co.ID, CompanySlug: co.Slug, TeamID: team.ID, TeamSlug: team.Slug,
		CreatedAt: now, ExpiresAt: ni.ExpiresAt.UTC(),
	}
	s.invites[ni.CodeHash] = inv
	return &inv, nil
}

func (s *Store) ListOpenInvites(_ context.Context) ([]domain.Invite, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []domain.Invite{}
	now := time.Now()
	for _, inv := range s.invites {
		if inv.CheckOpen(now) == nil {
			out = append(out, inv)
		}
	}
	slices.SortFunc(out, func(a, b domain.Invite) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (s *Store) FindInvite(_ context.Context, code domain.SecretHash) (*domain.Invite, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	inv, ok := s.invites[code]
	if !ok {
		return nil, fmt.Errorf("invite: %w", domain.ErrNotFound)
	}
	return &inv, nil
}

func (s *Store) UseInvite(_ context.Context, code, secret domain.SecretHash) (*domain.APIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, ok := s.invites[code]
	if !ok {
		return nil, fmt.Errorf("invite: %w", domain.ErrNotFound)
	}
	now := time.Now().UTC()
	if err := inv.CheckOpen(now); err != nil {
		return nil, err
	}
	if _, ok := s.keys[inv.KeyName]; ok {
		return nil, fmt.Errorf("key name %q is already used: %w", inv.KeyName, domain.ErrConflict)
	}
	k := domain.APIKey{
		ID: uuid.New(), Name: inv.KeyName, Role: inv.Role,
		CompanyID: inv.CompanyID, CompanySlug: inv.CompanySlug, TeamID: inv.TeamID, TeamSlug: inv.TeamSlug,
		CreatedAt: now,
	}
	s.keys[k.Name] = keyRecord{key: k, hash: secret}
	inv.UsedAt = &now
	s.invites[code] = inv
	return &k, nil
}

func (s *Store) CancelInvite(_ context.Context, id uuid.UUID) (*domain.Invite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for code, inv := range s.invites {
		if inv.ID != id {
			continue
		}
		if inv.UsedAt != nil {
			return nil, fmt.Errorf("this invite has already been used, so revoke key %q instead: %w", inv.KeyName, domain.ErrConflict)
		}
		if inv.CanceledAt == nil {
			now := time.Now().UTC()
			inv.CanceledAt = &now
			s.invites[code] = inv
		}
		return &inv, nil
	}
	return nil, fmt.Errorf("invite %s: %w", id, domain.ErrNotFound)
}
