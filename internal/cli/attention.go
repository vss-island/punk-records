package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vss-island/punk-records/internal/api"
	"github.com/vss-island/punk-records/internal/domain"
)

func (a *App) runAttention(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk attention")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	scopeType := fs.String("scope", "", "Scope to check: team (default), unit, function, or company")
	reason := fs.String("reason", "", "Only this reason: unverified, unused, expiring, or duplicate")
	limit := fs.Int("limit", domain.AttentionDefaultLimit, "Maximum number of facts for each reason")
	minSim := fs.Float64("min-similarity", domain.AttentionMinSimilarity, "Similarity in [0, 1] from which two facts count as near-duplicates")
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
	input := domain.AttentionInput{
		Context:   cfg.DefaultContext,
		ScopeType: domain.ScopeType(strings.TrimSpace(*scopeType)),
		Reason:    domain.AttentionReason(strings.TrimSpace(*reason)),
		Limit:     *limit,
	}
	if visitedFlags(fs)["min-similarity"] {
		input.MinSimilarity = minSim
	}
	res, err := client.Attention(ctx, input)
	if err != nil {
		return err
	}
	for i := range res.Groups {
		g := &res.Groups[i]
		if !*jsonOut && i > 0 {
			_, _ = fmt.Fprintln(a.Stdout)
		}
		if g.Next != "" {
			_, _ = fmt.Fprintln(a.Stderr, "Comparing all facts of the scope. This can take a while.")
			if err := addNextParts(ctx, client, input, g); err != nil {
				return err
			}
		}
		if !*jsonOut {
			a.printAttentionGroup(*g, res.UsesRecordedSince)
		}
	}
	if *jsonOut {
		return writeIndentedJSON(a.Stdout, res)
	}
	return nil
}

// addNextParts asks for the parts that g lacks, and keeps as many of the most
// similar facts as punkd would.
func addNextParts(ctx context.Context, client *api.Client, input domain.AttentionInput, g *domain.AttentionGroup) error {
	input.Reason = g.Reason
	limit := input.Limit
	if limit <= 0 {
		limit = domain.AttentionDefaultLimit
	}
	limit = min(limit, domain.AttentionMaxLimit)
	for g.Next != "" {
		input.After = g.Next
		res, err := client.Attention(ctx, input)
		if err != nil {
			return err
		}
		if len(res.Groups) != 1 || res.Groups[0].Next == g.Next {
			return errors.New("unexpected answer from punkd: no next part of the near-duplicates")
		}
		part := res.Groups[0]
		g.Facts = append(g.Facts, part.Facts...)
		slices.SortStableFunc(g.Facts, func(a, b domain.AttentionFact) int { return cmp.Compare(b.Similarity, a.Similarity) })
		g.Facts = g.Facts[:min(limit, len(g.Facts))]
		g.Total += part.Total
		g.Next = part.Next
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
	case domain.AttentionDuplicate:
		title = "Near-duplicates of older facts"
		advice = "Archive one of the two, or store a merged fact with --supersedes <fact-id> and archive the other. To keep both, verify both."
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
		if older := item.SimilarTo; older != nil {
			printText(a.Stdout, "   %.3f similar to: %s\n   id=%s", item.Similarity, older.Content, older.ID)
			a.printTagsAndProvenance(*older)
		}
	}
}
