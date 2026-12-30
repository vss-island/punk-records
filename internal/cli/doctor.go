package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	"github.com/vss-island/punk-records/internal/api"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/version"
)

// doctorReport prints the outcome of each check and remembers if any failed.
type doctorReport struct {
	out    io.Writer
	failed bool
}

// check reports the check called name, which passed if err is nil. detail is
// shown when it passed, and hint, if any, when it failed.
func (r *doctorReport) check(name string, err error, detail, hint string) {
	if err == nil {
		printText(r.out, "[OK]   %-14s %s\n", name, detail)
		return
	}
	r.failed = true
	printText(r.out, "[FAIL] %-14s %v\n", name, err)
	if hint != "" {
		printText(r.out, "       hint: %s\n", hint)
	}
}

func (a *App) runDoctor(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk doctor")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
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

	report := &doctorReport{out: a.Stdout}
	err = client.Health(ctx)
	report.check("healthz", err, cfg.ServerURL+"/healthz reachable", "Verify punkd is running and PUNK_URL is correct")
	if urlErr := (*url.Error)(nil); errors.As(err, &urlErr) && urlErr.Timeout() {
		return errors.New("punkd did not answer in time, so the other checks were skipped")
	}
	report.check("readyz", client.Ready(ctx), "storage backend ready", "Check punkd logs and DATABASE_URL connectivity")
	checkVersion(ctx, report, client)

	if cfg.DefaultContext.CompanySlug == "" {
		checkAuth(ctx, report, client)
		printText(a.Stdout, "[WARN] %-14s PUNK_COMPANY is not set; skipping org context and search checks\n", "context")
	} else if org := checkOrg(ctx, report, client, cfg.DefaultContext.CompanySlug); org != nil {
		checkCallerContext(report, org, cfg.DefaultContext)
		checkSearch(ctx, report, client, org.Company.Slug)
	}

	if report.failed {
		return errors.New("one or more doctor checks failed")
	}
	return nil
}

// checkVersion warns if punkd and punk are different releases.
func checkVersion(ctx context.Context, report *doctorReport, client *api.Client) {
	server, err := client.Version(ctx)
	switch {
	case err == nil && !version.Mismatch(server, version.Short()):
		report.check("version", nil, fmt.Sprintf("punkd %s, punk %s", server, version.Short()), "")
	case err == nil:
		printText(report.out, "[WARN] %-14s punkd is %s but punk is %s; use one version of both, and upgrade punkd first\n", "version", server, version.Short())
	case errors.Is(err, domain.ErrNotFound):
		printText(report.out, "[WARN] %-14s punkd is older than v0.4.0; upgrade it before punk and punk-mcp\n", "version")
	} // any other error also fails the checks that follow, which say what to do
}

// authHint returns the hint for err: how to set a key if punkd refused it, or else otherwise.
func authHint(err error, otherwise string) string {
	if errors.Is(err, domain.ErrUnauthorized) {
		return "Set PUNK_API_KEY (or --api-key) to punkd's PUNK_API_KEY, or to a key from `punk keys create`"
	}
	return otherwise
}

// checkAuth checks that punkd accepts the caller's key, for a caller with no company set.
func checkAuth(ctx context.Context, report *doctorReport, client *api.Client) {
	companies, err := client.ListCompanies(ctx)
	detail := "authenticated (no companies seeded yet)"
	if len(companies) > 0 {
		slugs := make([]string, 0, len(companies))
		for _, c := range companies {
			slugs = append(slugs, c.Slug)
		}
		detail = fmt.Sprintf("authenticated (%d company(ies): %s)", len(slugs), strings.Join(slugs, ", "))
	}
	report.check("auth", err, detail, authHint(err, "Verify punkd is reachable"))
}

// checkOrg checks that the company can be read, and returns its hierarchy, or nil if it can't.
func checkOrg(ctx context.Context, report *doctorReport, client *api.Client, company string) *domain.OrgHierarchy {
	org, err := client.GetOrgHierarchy(ctx, company)
	if err != nil {
		report.check("org", err, "", authHint(err, "Seed your org with `punk org apply -f org.yaml` or check PUNK_API_KEY"))
		return nil
	}
	report.check("org", nil, fmt.Sprintf("company=%s (%d units, %d teams, %d functions)",
		org.Company.Slug, len(org.Units), len(org.Teams), len(org.Functions)), "")
	return org
}

// checkCallerContext checks that the team, unit, and function the caller set, if any, are in org.
func checkCallerContext(report *doctorReport, org *domain.OrgHierarchy, caller domain.CallerContext) {
	notFound := func(kind, slug string) error {
		return fmt.Errorf("%s %q not found in company %q", kind, slug, org.Company.Slug)
	}

	teamUnit := "" // the unit of the caller's team
	if slug := caller.TeamSlug; slug != "" {
		i := slices.IndexFunc(org.Teams, func(t domain.Team) bool { return t.Slug == slug })
		if i >= 0 {
			teamUnit = org.Teams[i].UnitSlug
			report.check("team", nil, fmt.Sprintf("%s (unit=%s)", slug, teamUnit), "")
		} else {
			report.check("team", notFound("team", slug), "", "Add the team via `punk org apply` or update PUNK_TEAM")
		}
	}

	if slug := caller.UnitSlug; slug != "" {
		switch {
		case !slices.ContainsFunc(org.Units, func(u domain.Unit) bool { return u.Slug == slug }):
			report.check("unit", notFound("unit", slug), "", "Update PUNK_UNIT or omit it (team implies unit)")
		case teamUnit != "" && teamUnit != slug:
			report.check("unit", fmt.Errorf("unit %q disagrees with team %q (unit %q)", slug, caller.TeamSlug, teamUnit),
				"", "Unset PUNK_UNIT; it is derived automatically from PUNK_TEAM")
		default:
			report.check("unit", nil, slug, "")
		}
	}

	if slug := caller.FunctionSlug; slug != "" {
		if slices.ContainsFunc(org.Functions, func(fn domain.Function) bool { return fn.Slug == slug }) {
			report.check("function", nil, slug, "")
		} else {
			report.check("function", notFound("function", slug), "", "Add the function via `punk org apply` or update PUNK_FUNCTION")
		}
	}
}

// checkSearch checks that searches work, which needs the embedding provider.
func checkSearch(ctx context.Context, report *doctorReport, client *api.Client, company string) {
	// Any search embeds its query, and this one reads only company facts.
	_, err := client.SearchFacts(ctx, domain.SearchFactsInput{
		Context: domain.CallerContext{CompanySlug: company},
		Scopes:  []domain.ScopeType{domain.ScopeCompany},
		Query:   "punk doctor",
		Limit:   1,
	})
	report.check("search", err, "embedding provider answers", "Check punkd's log and its EMBEDDING_* settings; with Ollama, check that it runs and has the model")
}
