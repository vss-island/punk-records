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
	add := func(t domain.ScopeType, caller domain.CallerContext) {
		queries = append(queries, domain.ListFactsInput{Context: caller, ScopeType: t})
	}
	add(domain.ScopeCompany, domain.CallerContext{CompanySlug: company})
	for _, u := range org.Units {
		add(domain.ScopeUnit, domain.CallerContext{CompanySlug: company, UnitSlug: u.Slug})
	}
	for _, t := range org.Teams {
		add(domain.ScopeTeam, domain.CallerContext{CompanySlug: company, TeamSlug: t.Slug})
	}
	for _, fn := range org.Functions {
		add(domain.ScopeFunction, domain.CallerContext{CompanySlug: company, FunctionSlug: fn.Slug})
	}
	return queries
}

// exportFacts writes every fact that queries list to w as JSONL, and returns how many.
func exportFacts(ctx context.Context, client *api.Client, w io.Writer, company string, queries []domain.ListFactsInput) (int, error) {
	const pageSize = 200
	now := time.Now().UTC()
	enc := json.NewEncoder(w)
	exported := 0
	for _, q := range queries {
		q.Limit = pageSize
		for {
			page, err := client.ListFacts(ctx, q)
			if err != nil {
				return exported, err
			}
			for _, f := range page {
				if err := enc.Encode(factToRecord(f, company, now)); err != nil {
					return exported, err
				}
				exported++
			}
			if len(page) < pageSize {
				break
			}
			q.Offset += pageSize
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
