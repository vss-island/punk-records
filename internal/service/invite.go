package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
)

// CreateInvite creates a one-time invite for a key with this name, role, and
// team, and returns it with its code, which is not stored (ADR-0034).
func (s *Service) CreateInvite(ctx context.Context, input domain.CreateKeyInput) (*domain.CreatedInvite, error) {
	if err := s.principal.CheckAdmin(); err != nil {
		return nil, err
	}
	name, err := domain.ParseKeyName(input.Name)
	if err != nil {
		return nil, err
	}
	role, err := domain.ParseRole(input.Role)
	if err != nil {
		return nil, err
	}
	if role == domain.RoleAdmin {
		return nil, fmt.Errorf("an invite can't create an admin key: %w", domain.ErrInvalidInput)
	}
	company, team := strings.TrimSpace(input.CompanySlug), strings.TrimSpace(input.TeamSlug)
	if company == "" || team == "" {
		return nil, fmt.Errorf("an invite needs a company and a team: %w", domain.ErrInvalidInput)
	}
	code := domain.NewInviteCode()
	invite, err := s.store.CreateInvite(ctx, domain.NewInvite{
		KeyName:     name,
		Role:        role,
		CompanySlug: company,
		TeamSlug:    team,
		CodeHash:    domain.HashSecret(code),
		ExpiresAt:   time.Now().Add(domain.InviteLifetime),
	})
	if err != nil {
		return nil, err
	}
	return &domain.CreatedInvite{Invite: *invite, Code: code}, nil
}

// ListOpenInvites lists the invites that can still be used.
func (s *Service) ListOpenInvites(ctx context.Context) ([]domain.Invite, error) {
	if err := s.principal.CheckAdmin(); err != nil {
		return nil, err
	}
	return s.store.ListOpenInvites(ctx)
}

// CancelInvite closes an open invite for good.
func (s *Service) CancelInvite(ctx context.Context, id uuid.UUID) (*domain.Invite, error) {
	if err := s.principal.CheckAdmin(); err != nil {
		return nil, err
	}
	return s.store.CancelInvite(ctx, id)
}

// LookUpInvite returns the open invite with the given code. Knowing the code is
// all it takes, whoever s acts for.
func (s *Service) LookUpInvite(ctx context.Context, code string) (*domain.Invite, error) {
	hash, err := domain.ParseInviteCode(code)
	if err != nil {
		return nil, err
	}
	invite, err := s.store.FindInvite(ctx, hash)
	if err != nil {
		return nil, unknownInvite(err)
	}
	if err := invite.CheckOpen(time.Now()); err != nil {
		return nil, err
	}
	return invite, nil
}

// UseInvite creates the key that the invite with the given code is for, and
// closes the invite. Like LookUpInvite, it needs only the code.
func (s *Service) UseInvite(ctx context.Context, code string) (*domain.CreatedKey, error) {
	hash, err := domain.ParseInviteCode(code)
	if err != nil {
		return nil, err
	}
	secret := domain.NewSecret()
	key, err := s.store.UseInvite(ctx, hash, domain.HashSecret(secret))
	if err != nil {
		return nil, unknownInvite(err)
	}
	return &domain.CreatedKey{Key: *key, Secret: secret}, nil
}

func unknownInvite(err error) error {
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("there is no such invite: %w", domain.ErrNotFound)
	}
	return err
}
