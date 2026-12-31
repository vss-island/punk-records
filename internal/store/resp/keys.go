package resp

import (
	"context"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// apiKey is a stored API key. domain.APIKey's JSON form leaves its IDs out.
type apiKey struct {
	domain.APIKey
	CompanyID uuid.UUID `json:"company_id"`
	TeamID    uuid.UUID `json:"team_id"`
	Hash      string    `json:"hash"`
}

func (k apiKey) read() *domain.APIKey {
	out := k.APIKey
	out.CompanyID, out.TeamID = k.CompanyID, k.TeamID
	return &out
}

// CreateAPIKey implements store.Store.
func (s *Store) CreateAPIKey(ctx context.Context, nk domain.NewAPIKey) (*domain.APIKey, error) {
	if err := checkSlugs(store.Req("key name", &nk.Name)); err != nil {
		return nil, err
	}
	k := apiKey{
		ID:        uuid.New(),
		Name:      nk.Name,
		Role:      nk.Role,
		CreatedAt: time.Now().UTC(),
		Hash:      hex.EncodeToString(nk.SecretHash[:]),
	}
	if nk.Role != domain.RoleAdmin {
		co, err := s.company(ctx, nk.CompanySlug)
		if err != nil {
			return nil, err
		}
		team, err := loadOrg[domain.Team](ctx, s, co.ID, teamKind, nk.TeamSlug)
		if err != nil {
			return nil, err
		}
		k.CompanyID, k.CompanySlug, k.TeamID, k.TeamSlug = co.ID, co.Slug, team.ID, team.Slug
	}
	err := s.update(ctx, func(tx *redis.Tx) (change, error) { return s.addAPIKey(ctx, tx, k) })
	if err != nil {
		return nil, err
	}
	return k.read(), nil
}

// addAPIKey plans to store k, unless its name or secret is already used.
func (s *Store) addAPIKey(ctx context.Context, tx *redis.Tx, k apiKey) (change, error) {
	hashKey := apiKeyHashPrefix + k.Hash
	if err := tx.Watch(ctx, apiKeyKey(k.Name), hashKey).Err(); err != nil {
		return nil, err
	}
	for what, key := range map[string]string{"name " + fmt.Sprintf("%q", k.Name): apiKeyKey(k.Name), "secret": hashKey} {
		used, err := tx.Exists(ctx, key).Result()
		if err != nil {
			return nil, err
		}
		if used != 0 {
			return nil, fmt.Errorf("key %s is already used: %w", what, domain.ErrConflict)
		}
	}
	return func(p redis.Pipeliner) {
		s.putListed(ctx, p, apiKeyPrefix, k.Name, encode(k))
		p.Set(ctx, hashKey, encode(k.Name), 0)
	}, nil
}

// ListAPIKeys implements store.Store.
func (s *Store) ListAPIKeys(ctx context.Context) ([]domain.APIKey, error) {
	stored, err := listAll[apiKey](ctx, s, apiKeyPrefix, "")
	if err != nil {
		return nil, err
	}
	out := make([]domain.APIKey, len(stored))
	for i, k := range stored {
		out[i] = *k.read()
	}
	return out, nil
}

// FindAPIKey implements store.Store.
func (s *Store) FindAPIKey(ctx context.Context, hash domain.SecretHash) (*domain.APIKey, error) {
	name, err := load[string](ctx, s.rdb, apiKeyHashKey(hash))
	if err != nil {
		return nil, err
	}
	if name != nil {
		k, err := load[apiKey](ctx, s.rdb, apiKeyKey(*name))
		if err != nil {
			return nil, err
		}
		if k != nil && k.RevokedAt == nil {
			return k.read(), nil
		}
	}
	return nil, fmt.Errorf("api key: %w", domain.ErrNotFound)
}

// RevokeAPIKey implements store.Store.
func (s *Store) RevokeAPIKey(ctx context.Context, name string) (*domain.APIKey, error) {
	var out *domain.APIKey
	err := s.update(ctx, func(tx *redis.Tx) (change, error) {
		k, err := watched[apiKey](ctx, tx, apiKeyKey(name))
		if err != nil {
			return nil, err
		}
		if k == nil {
			return nil, fmt.Errorf("key %q: %w", name, domain.ErrNotFound)
		}
		if k.RevokedAt == nil {
			now := time.Now().UTC()
			k.RevokedAt = &now
		}
		out = k.read()
		return func(p redis.Pipeliner) { s.putListed(ctx, p, apiKeyPrefix, name, encode(k)) }, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
