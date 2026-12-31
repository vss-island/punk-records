package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/vss-island/punk-records/internal/domain"
)

// inviteColumns selects a domain.Invite from invites i joined with
// inviteJoins. scanInvite reads the columns in this order.
const inviteColumns = `i.id, i.key_name, i.role, i.company_id, co.slug, i.team_id, t.slug, i.created_at, i.expires_at, i.used_at, i.canceled_at`

const inviteJoins = `JOIN companies co ON co.id = i.company_id
		JOIN teams t ON t.id = i.team_id`

func scanInvite(row rowScanner) (i domain.Invite, err error) {
	err = row.Scan(&i.ID, &i.KeyName, &i.Role, &i.CompanyID, &i.CompanySlug, &i.TeamID, &i.TeamSlug, &i.CreatedAt, &i.ExpiresAt, &i.UsedAt, &i.CanceledAt)
	return i, err
}

func (s *Store) CreateInvite(ctx context.Context, ni domain.NewInvite) (*domain.Invite, error) {
	resolved, err := s.ResolveContext(ctx, domain.CallerContext{CompanySlug: ni.CompanySlug, TeamSlug: ni.TeamSlug})
	if err != nil {
		return nil, err
	}
	if resolved.Team == nil {
		return nil, fmt.Errorf("an invite needs a team: %w", domain.ErrInvalidInput)
	}
	var inv domain.Invite
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// A second invite for the name waits here, and then sees the first. The
		// lock has its own statement, since one sees only what was there when it began.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('invite ' || $1, 0))`, ni.KeyName); err != nil {
			return err
		}
		inv, err = scanInvite(tx.QueryRow(ctx, `
		WITH i AS (
			INSERT INTO invites (key_name, role, company_id, team_id, code_hash, expires_at)
			SELECT $1, $2, $3, $4, $5, $6
			WHERE NOT EXISTS (SELECT 1 FROM api_keys WHERE name = $1)
			  AND NOT EXISTS (SELECT 1 FROM invites WHERE key_name = $1 AND used_at IS NULL AND canceled_at IS NULL AND expires_at > now())
			RETURNING *
		)
		SELECT `+inviteColumns+` FROM i `+inviteJoins,
			ni.KeyName, string(ni.Role), resolved.CompanyID, resolved.Team.ID, ni.CodeHash[:], ni.ExpiresAt))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("key name %q is already used, or has an open invite: %w", ni.KeyName, domain.ErrConflict)
	}
	if err != nil {
		return nil, mapPGError(err)
	}
	return &inv, nil
}

func (s *Store) ListOpenInvites(ctx context.Context) ([]domain.Invite, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+inviteColumns+` FROM invites i `+inviteJoins+`
		WHERE i.used_at IS NULL AND i.canceled_at IS NULL AND i.expires_at > now()
		ORDER BY i.created_at, i.id`)
	if err != nil {
		return nil, mapPGError(err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Invite, error) { return scanInvite(row) })
	if err != nil {
		return nil, mapPGError(err)
	}
	return out, nil
}

func (s *Store) FindInvite(ctx context.Context, code domain.SecretHash) (*domain.Invite, error) {
	return findInvite(ctx, s.pool, `i.code_hash = $1`, code[:])
}

// findInvite reads the one invite that where selects, or returns ErrNotFound.
func findInvite(ctx context.Context, q rowQuerier, where string, arg any) (*domain.Invite, error) {
	inv, err := scanInvite(q.QueryRow(ctx, `SELECT `+inviteColumns+` FROM invites i `+inviteJoins+` WHERE `+where, arg))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("invite: %w", domain.ErrNotFound)
	}
	if err != nil {
		return nil, mapPGError(err)
	}
	return &inv, nil
}

func (s *Store) UseInvite(ctx context.Context, code, secret domain.SecretHash) (*domain.APIKey, error) {
	var key *domain.APIKey
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The lock makes the second of two uses wait, and then see the first.
		inv, err := findInvite(ctx, tx, `i.code_hash = $1 FOR UPDATE OF i`, code[:])
		if err != nil {
			return err
		}
		if err := inv.CheckOpen(time.Now()); err != nil {
			return err
		}
		key, err = insertAPIKey(ctx, tx, domain.NewAPIKey{Name: inv.KeyName, Role: inv.Role, SecretHash: secret}, &inv.CompanyID, &inv.TeamID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE invites SET used_at = now() WHERE id = $1`, inv.ID)
		return mapPGError(err)
	})
	if err != nil {
		return nil, err
	}
	return key, nil
}

func (s *Store) CancelInvite(ctx context.Context, id uuid.UUID) (*domain.Invite, error) {
	if _, err := s.pool.Exec(ctx, `UPDATE invites SET canceled_at = now() WHERE id = $1 AND used_at IS NULL AND canceled_at IS NULL`, id); err != nil {
		return nil, mapPGError(err)
	}
	inv, err := findInvite(ctx, s.pool, `i.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if inv.UsedAt != nil {
		return nil, fmt.Errorf("this invite has already been used, so revoke key %q instead: %w", inv.KeyName, domain.ErrConflict)
	}
	return inv, nil
}
