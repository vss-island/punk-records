package resp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// maxSlugBytes keeps every key with a slug well below the 16 KiB that Tortoise allows.
const maxSlugBytes = 8 << 10

// checkSlugs trims the required slugs and names in place and refuses what can't
// be part of a key.
func checkSlugs(fields ...store.Field) error {
	if err := store.RequireTrimmed(fields...); err != nil {
		return err
	}
	return checkKeyText(fields)
}

func checkOptionalSlugs(fields ...store.Field) error {
	if err := store.TrimOptional(fields...); err != nil {
		return err
	}
	return checkKeyText(fields)
}

func checkKeyText(fields []store.Field) error {
	for _, f := range fields {
		if !utf8.ValidString(*f.Value) || strings.Contains(*f.Value, "\x00") || len(*f.Value) > maxSlugBytes {
			return fmt.Errorf("%s must be UTF-8 text without NUL of at most %d bytes: %w", f.Name, maxSlugBytes, domain.ErrInvalidInput)
		}
	}
	return nil
}

// upsert stores what create returns as slug in list, and slug under the key
// idKey names, or replaces an existing value with what rename makes of it.
func upsert[T any](ctx context.Context, s *Store, list, slug string, create func() T, idKey func(T) string, rename func(*T)) (*T, error) {
	var out T
	err := s.update(ctx, func(tx *redis.Tx) (change, error) {
		old, err := watched[T](ctx, tx, list+slug)
		if err != nil {
			return nil, err
		}
		if old != nil {
			rename(old)
			out = *old
			return func(p redis.Pipeliner) { s.putListed(ctx, p, list, slug, encode(out)) }, nil
		}
		out = create()
		return func(p redis.Pipeliner) {
			s.putListed(ctx, p, list, slug, encode(out))
			p.Set(ctx, idKey(out), slug, 0)
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UpsertCompany implements store.Store.
func (s *Store) UpsertCompany(ctx context.Context, slug, name string) (*domain.Company, error) {
	if err := checkSlugs(store.Req("company slug", &slug), store.Req("company name", &name)); err != nil {
		return nil, err
	}
	return upsert(ctx, s, companyPrefix, slug,
		func() domain.Company {
			return domain.Company{ID: uuid.New(), Slug: slug, Name: name, CreatedAt: time.Now().UTC()}
		},
		func(c domain.Company) string { return companyIDKey(c.ID) },
		func(c *domain.Company) { c.Name = name })
}

// ListCompanies implements store.Store.
func (s *Store) ListCompanies(ctx context.Context) ([]domain.Company, error) {
	return listAll[domain.Company](ctx, s, companyPrefix, "")
}

// UpsertUnit implements store.Store.
func (s *Store) UpsertUnit(ctx context.Context, companySlug, slug, name string) (*domain.Unit, error) {
	if err := checkSlugs(store.Req("company slug", &companySlug), store.Req("unit slug", &slug), store.Req("unit name", &name)); err != nil {
		return nil, err
	}
	co, err := s.company(ctx, companySlug)
	if err != nil {
		return nil, err
	}
	return upsert(ctx, s, orgPrefix(co.ID, unitKind), slug,
		func() domain.Unit {
			return domain.Unit{ID: uuid.New(), CompanyID: co.ID, Slug: slug, Name: name, CreatedAt: time.Now().UTC()}
		},
		func(u domain.Unit) string { return scopeSlugKey(co.ID, domain.UnitScope(u.ID)) },
		func(u *domain.Unit) { u.Name = name })
}

// ListUnits implements store.Store.
func (s *Store) ListUnits(ctx context.Context, companySlug string) ([]domain.Unit, error) {
	return listOrg[domain.Unit](ctx, s, companySlug, unitKind)
}

// UpsertTeam implements store.Store.
func (s *Store) UpsertTeam(ctx context.Context, companySlug, unitSlug, slug, name string) (*domain.Team, error) {
	if err := checkSlugs(store.Req("company slug", &companySlug), store.Req("unit slug", &unitSlug), store.Req("team slug", &slug), store.Req("team name", &name)); err != nil {
		return nil, err
	}
	co, err := s.company(ctx, companySlug)
	if err != nil {
		return nil, err
	}
	unit, err := loadOrg[domain.Unit](ctx, s, co.ID, unitKind, unitSlug)
	if err != nil {
		return nil, err
	}
	return upsert(ctx, s, orgPrefix(co.ID, teamKind), slug,
		func() domain.Team {
			return domain.Team{ID: uuid.New(), CompanyID: co.ID, UnitID: unit.ID, UnitSlug: unit.Slug, Slug: slug, Name: name, CreatedAt: time.Now().UTC()}
		},
		func(t domain.Team) string { return scopeSlugKey(co.ID, domain.TeamScope(t.ID)) },
		func(t *domain.Team) { t.Name, t.UnitID, t.UnitSlug = name, unit.ID, unit.Slug })
}

// ListTeams implements store.Store.
func (s *Store) ListTeams(ctx context.Context, companySlug string) ([]domain.Team, error) {
	return listOrg[domain.Team](ctx, s, companySlug, teamKind)
}

// UpsertFunction implements store.Store.
func (s *Store) UpsertFunction(ctx context.Context, companySlug, slug, name string) (*domain.Function, error) {
	if err := checkSlugs(store.Req("company slug", &companySlug), store.Req("function slug", &slug), store.Req("function name", &name)); err != nil {
		return nil, err
	}
	co, err := s.company(ctx, companySlug)
	if err != nil {
		return nil, err
	}
	return upsert(ctx, s, orgPrefix(co.ID, functionKind), slug,
		func() domain.Function {
			return domain.Function{ID: uuid.New(), CompanyID: co.ID, Slug: slug, Name: name, CreatedAt: time.Now().UTC()}
		},
		func(f domain.Function) string { return scopeSlugKey(co.ID, domain.FunctionScope(f.ID)) },
		func(f *domain.Function) { f.Name = name })
}

// ListFunctions implements store.Store.
func (s *Store) ListFunctions(ctx context.Context, companySlug string) ([]domain.Function, error) {
	return listOrg[domain.Function](ctx, s, companySlug, functionKind)
}

// GetOrgHierarchy implements store.Store. The first maxPage units, teams, and
// functions are all from one moment.
func (s *Store) GetOrgHierarchy(ctx context.Context, companySlug string) (*domain.OrgHierarchy, error) {
	if err := checkSlugs(store.Req("company slug", &companySlug)); err != nil {
		return nil, err
	}
	co, err := s.company(ctx, companySlug)
	if err != nil {
		return nil, err
	}
	kinds := []string{unitKind, teamKind, functionKind}
	commands := make([][]any, len(kinds))
	for i, kind := range kinds {
		commands[i] = s.lists.page(pageOf{list: orgPrefix(co.ID, kind), limit: maxPage})
	}
	replies, err := s.readAll(ctx, commands)
	if err != nil {
		return nil, err
	}
	h := &domain.OrgHierarchy{Company: *co}
	if h.Units, err = listRest[domain.Unit](ctx, s, orgPrefix(co.ID, unitKind), replies[0]); err != nil {
		return nil, err
	}
	if h.Teams, err = listRest[domain.Team](ctx, s, orgPrefix(co.ID, teamKind), replies[1]); err != nil {
		return nil, err
	}
	if h.Functions, err = listRest[domain.Function](ctx, s, orgPrefix(co.ID, functionKind), replies[2]); err != nil {
		return nil, err
	}
	return h, nil
}

// ResolveContext implements store.Store. A company's ID never changes, so
// reading it first and the rest at one moment is as good as one read.
func (s *Store) ResolveContext(ctx context.Context, caller domain.CallerContext) (domain.ResolvedContext, error) {
	companySlug, teamSlug, unitSlug, funcSlug := caller.CompanySlug, caller.TeamSlug, caller.UnitSlug, caller.FunctionSlug
	if err := checkSlugs(store.Req("company slug", &companySlug)); err != nil {
		return domain.ResolvedContext{}, err
	}
	if err := checkOptionalSlugs(
		store.Opt("team slug", &teamSlug),
		store.Opt("unit slug", &unitSlug),
		store.Opt("function slug", &funcSlug),
	); err != nil {
		return domain.ResolvedContext{}, err
	}
	co, err := s.company(ctx, companySlug)
	if err != nil {
		return domain.ResolvedContext{}, err
	}
	res := domain.ResolvedContext{CompanyID: co.ID, CompanySlug: co.Slug}

	// The team's record names its unit, so nothing here is read in two steps.
	if teamSlug != "" {
		team, err := loadOrg[domain.Team](ctx, s, co.ID, teamKind, teamSlug)
		if err != nil {
			return domain.ResolvedContext{}, err
		}
		if err := store.CheckTeamUnit(team.Slug, team.UnitSlug, unitSlug); err != nil {
			return domain.ResolvedContext{}, err
		}
		res.Team = &domain.OrgRef{ID: team.ID, Slug: team.Slug}
		res.Unit = &domain.OrgRef{ID: team.UnitID, Slug: team.UnitSlug}
	} else if unitSlug != "" {
		unit, err := loadOrg[domain.Unit](ctx, s, co.ID, unitKind, unitSlug)
		if err != nil {
			return domain.ResolvedContext{}, err
		}
		res.Unit = &domain.OrgRef{ID: unit.ID, Slug: unit.Slug}
	}
	if funcSlug != "" {
		fn, err := loadOrg[domain.Function](ctx, s, co.ID, functionKind, funcSlug)
		if err != nil {
			return domain.ResolvedContext{}, err
		}
		res.Function = &domain.OrgRef{ID: fn.ID, Slug: fn.Slug}
	}
	return res, nil
}

func (s *Store) company(ctx context.Context, slug string) (*domain.Company, error) {
	co, err := load[domain.Company](ctx, s.rdb, companyKey(slug))
	if err == nil && co == nil {
		err = fmt.Errorf("company %q: %w", slug, domain.ErrNotFound)
	}
	return co, err
}

func loadOrg[T any](ctx context.Context, s *Store, company uuid.UUID, kind, slug string) (*T, error) {
	v, err := load[T](ctx, s.rdb, orgPrefix(company, kind)+slug)
	if err == nil && v == nil {
		err = fmt.Errorf("%s %q: %w", kind, slug, domain.ErrNotFound)
	}
	return v, err
}

func listOrg[T any](ctx context.Context, s *Store, companySlug, kind string) ([]T, error) {
	if err := checkSlugs(store.Req("company slug", &companySlug)); err != nil {
		return nil, err
	}
	co, err := s.company(ctx, companySlug)
	if err != nil {
		return nil, err
	}
	return listAll[T](ctx, s, orgPrefix(co.ID, kind), "")
}

// listAll decodes everything in a list, from start on.
func listAll[T any](ctx context.Context, s *Store, list, start string) ([]T, error) {
	out := []T{}
	err := s.scan(ctx, pageOf{list: list, start: start, limit: maxPage}, func(it item) (bool, error) {
		v, err := decode[T](list+it.name, it.value)
		if err != nil {
			return false, err
		}
		out = append(out, *v)
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// listRest is listAll for which the first page has been read.
func listRest[T any](ctx context.Context, s *Store, list string, firstPage any) ([]T, error) {
	items, next, err := s.lists.parse(pageOf{list: list, limit: maxPage}, firstPage)
	if err != nil {
		return nil, err
	}
	out := make([]T, len(items))
	for i, it := range items {
		if err := json.Unmarshal(it.value, &out[i]); err != nil {
			return nil, fmt.Errorf("decode %q: %w", list+it.name, err)
		}
	}
	if next == "" {
		return out, nil
	}
	rest, err := listAll[T](ctx, s, list, next)
	return append(out, rest...), err
}
