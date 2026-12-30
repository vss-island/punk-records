package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vss-island/punk-records/internal/domain"
)

func (a *App) runAttention(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk attention")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	scopeType := fs.String("scope", "", "Scope to check: team (default), unit, function, or company")
	reason := fs.String("reason", "", "Only this reason: unverified, unused, or expiring")
	limit := fs.Int("limit", 10, "Maximum number of facts for each reason")
	jsonOut := fs.Bool("json", false, "Output results as JSON")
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
	res, err := client.Attention(ctx, domain.AttentionInput{
		Context:   cfg.DefaultContext,
		ScopeType: domain.ScopeType(strings.TrimSpace(*scopeType)),
		Reason:    domain.AttentionReason(strings.TrimSpace(*reason)),
		Limit:     *limit,
	})
	if err != nil {
		return err
	}
	if *jsonOut {
		return writeIndentedJSON(a.Stdout, res)
	}
	for i, g := range res.Groups {
		if i > 0 {
			_, _ = fmt.Fprintln(a.Stdout)
		}
		a.printAttentionGroup(g, res.UsesRecordedSince)
	}
	return nil
}

func (a *App) printAttentionGroup(g domain.AttentionGroup, since time.Time) {
	title, advice := string(g.Reason), ""
	switch g.Reason {
	case domain.AttentionUnverified:
		title = "Used but never verified"
		advice = "Searches return these. Check each one, then run punk verify <fact-id> --confirm, or replace or archive it."
	case domain.AttentionUnused:
		title = fmt.Sprintf("Unused for %d days", domain.AttentionUnusedDays)
		advice = "Archive what nobody needs. To keep a fact, check it and run punk verify <fact-id> --confirm."
	case domain.AttentionExpiring:
		title = fmt.Sprintf("Expiring within %d days", domain.AttentionExpiringDays)
		advice = "Let these go, or store one again with --supersedes <fact-id> and a new --ttl-hours, or none."
	}
	if g.Total == 0 {
		printText(a.Stdout, "%s: none\n", title)
		first := since.AddDate(0, 0, domain.AttentionUnusedDays)
		if g.Reason == domain.AttentionUnused && first.After(time.Now()) {
			printText(a.Stdout, "   punkd can't tell before %s: it has recorded uses since %s.\n",
				first.UTC().Format(time.DateOnly), since.UTC().Format(time.DateOnly))
		}
		return
	}
	printText(a.Stdout, "%s: %d", title, g.Total)
	if len(g.Facts) < g.Total {
		printText(a.Stdout, ", showing %d", len(g.Facts))
	}
	printText(a.Stdout, "\n%s\n", advice)
	for i, item := range g.Facts {
		f := item.Fact
		printText(a.Stdout, "%d. [%s:%s] %s\n   id=%s", i+1, f.Scope.Type(), f.ScopeSlug, f.Content, f.ID)
		if item.LastUsed != "" {
			printText(a.Stdout, " used=%s", item.LastUsed)
		}
		a.printTagsAndProvenance(f)
	}
}
