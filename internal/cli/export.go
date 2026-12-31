package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vss-island/punk-records/internal/api"
	"github.com/vss-island/punk-records/internal/domain"
)

func (a *App) runExport(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk export")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	scopeType := fs.String("scope", "", "Single scope to export: team (default), unit, function, or company")
	allScopes := fs.Bool("all-scopes", false, "Export active facts across every scope in the company")
	tag := fs.String("tag", "", "Optional tag filter")
	output := fs.String("output", "", "Output file path (defaults to stdout)")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	if err := requireNoPositionalArgs(fs); err != nil {
		return err
	}

	client, cfg, err := a.resolveClientAndContext(cf)
	if err != nil {
		return err
	}
	company := cfg.DefaultContext.CompanySlug
	if company == "" {
		return errors.New("company slug is required (set --company or PUNK_COMPANY)")
	}

	queries := []domain.ListFactsInput{{
		Context:   cfg.DefaultContext,
		ScopeType: domain.ScopeType(strings.TrimSpace(*scopeType)),
	}}
	if *allScopes {
		org, err := client.GetOrgHierarchy(ctx, company)
		if err != nil {
			return err
		}
		queries = everyScope(org)
	}
	for i := range queries {
		queries[i].Tag = strings.TrimSpace(*tag)
	}

	outPath := strings.TrimSpace(*output)
	if outPath == "" {
		_, err := exportFacts(ctx, client, a.Stdout, company, queries)
		return err
	}
	exported := 0
	if err := writeFileAtomically(outPath, func(w io.Writer) (err error) {
		exported, err = exportFacts(ctx, client, w, company, queries)
		return err
	}); err != nil {
		return err
	}
	printText(a.Stdout, "Exported %d fact(s) to %s\n", exported, outPath)
	return nil
}

// everyScope returns a listing for each scope of org.
func everyScope(org *domain.OrgHierarchy) []domain.ListFactsInput {
	company := org.Company.Slug
	queries := make([]domain.ListFactsInput, 0, 1+len(org.Units)+len(org.Teams)+len(org.Functions))
	add := func(t domain.ScopeType, slug string) { queries = append(queries, scopeListing(company, t, slug)) }
	add(domain.ScopeCompany, company)
	for _, u := range org.Units {
		add(domain.ScopeUnit, u.Slug)
	}
	for _, t := range org.Teams {
		add(domain.ScopeTeam, t.Slug)
	}
	for _, fn := range org.Functions {
		add(domain.ScopeFunction, fn.Slug)
	}
	return queries
}

// scopeListing returns a listing of one scope of company.
func scopeListing(company string, t domain.ScopeType, slug string) domain.ListFactsInput {
	in := domain.ListFactsInput{Context: domain.CallerContext{CompanySlug: company}, ScopeType: t}
	switch t {
	case domain.ScopeUnit:
		in.Context.UnitSlug = slug
	case domain.ScopeTeam:
		in.Context.TeamSlug = slug
	case domain.ScopeFunction:
		in.Context.FunctionSlug = slug
	case domain.ScopeCompany:
	}
	return in
}

// eachFact calls do with every fact that q lists, page by page.
func eachFact(ctx context.Context, client *api.Client, q domain.ListFactsInput, do func(domain.Fact) error) error {
	const pageSize = 200
	q.Limit = pageSize
	for {
		page, err := client.ListFacts(ctx, q)
		if err != nil {
			return err
		}
		for _, f := range page {
			if err := do(f); err != nil {
				return err
			}
		}
		if len(page) < pageSize {
			return nil
		}
		q.Offset += pageSize
	}
}

// exportFacts writes every fact that queries list to w as JSONL, and returns how many.
func exportFacts(ctx context.Context, client *api.Client, w io.Writer, company string, queries []domain.ListFactsInput) (int, error) {
	now := time.Now().UTC()
	enc := json.NewEncoder(w)
	exported := 0
	for _, q := range queries {
		err := eachFact(ctx, client, q, func(f domain.Fact) error {
			if err := enc.Encode(factToRecord(f, company, now)); err != nil {
				return err
			}
			exported++
			return nil
		})
		if err != nil {
			return exported, err
		}
	}
	return exported, nil
}

// factToRecord returns f as `punk export` writes it, with the time it has left at now.
func factToRecord(f domain.Fact, company string, now time.Time) portableFact {
	return portableFact{
		Company:         company,
		ScopeType:       string(f.Scope.Type()),
		ScopeSlug:       f.ScopeSlug,
		Content:         f.Content,
		Summary:         f.Summary,
		Tags:            f.Tags,
		Metadata:        f.Metadata,
		Sources:         f.Sources,
		Confidence:      float32(f.Confidence),
		ScopeWide:       f.ScopeWide,
		TTLHours:        ttlHoursLeft(f.ExpiresAt, now),
		CreatedBy:       f.CreatedBy,
		SourceAgent:     f.SourceAgent,
		SourceSessionID: f.SourceSessionID,
	}
}

// ttlHoursLeft is the time from now to expiresAt in hours, rounded up, or nil
// if there is no expiry or it has passed.
func ttlHoursLeft(expiresAt *time.Time, now time.Time) *int {
	if expiresAt == nil || !expiresAt.After(now) {
		return nil
	}
	hours := math.Ceil(expiresAt.Sub(now).Hours())
	return new(min(max(int(hours), 1), domain.MaxTTLHours))
}

// writeFileAtomically creates or replaces the file at path with what write
// writes. If anything fails, path is left as it was.
func writeFileAtomically(path string, write func(io.Writer) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".punk-export-*.tmp")
	if err != nil {
		return err
	}
	// Once the file is renamed or closed, these do nothing.
	defer func() { _ = os.Remove(tmp.Name()) }()
	defer func() { _ = tmp.Close() }()

	if err := write(tmp); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close export file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write export file %s: %w", path, err)
	}
	return nil
}
