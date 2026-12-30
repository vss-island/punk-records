package cli

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
)

func (a *App) runSearch(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk search")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	teamOnly := fs.Bool("team-only", false, "Restrict search strictly to the caller's team")
	scopesRaw := fs.String("scopes", "", "Comma-separated scopes to search (team,unit,function,company)")
	tagsRaw := fs.String("tags", "", "Comma-separated required tags")
	limit := fs.Int("limit", 10, "Maximum number of results")
	minSim := fs.Float64("min-similarity", 0, "Minimum cosine similarity threshold in [0, 1]")
	jsonOut := fs.Bool("json", false, "Output results as JSON")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		return errors.New("search query is required: punk search [flags] <query>")
	}

	client, cfg, err := a.resolveClientAndContext(cf)
	if err != nil {
		return err
	}

	var scopes []domain.ScopeType
	for _, s := range splitCSV(*scopesRaw) {
		scopes = append(scopes, domain.ScopeType(s))
	}
	seen := visitedFlags(fs)
	var minSimPtr *float64
	if seen["min-similarity"] {
		v := *minSim
		minSimPtr = &v
	}

	results, err := client.SearchFacts(ctx, domain.SearchFactsInput{
		Context:       cfg.DefaultContext,
		Query:         query,
		Scopes:        scopes,
		TeamOnly:      *teamOnly,
		Tags:          splitCSV(*tagsRaw),
		Limit:         *limit,
		MinSimilarity: minSimPtr,
	})
	if err != nil {
		return err
	}

	if *jsonOut {
		return writeIndentedJSON(a.Stdout, map[string]any{"results": results})
	}
	if len(results) == 0 {
		_, _ = fmt.Fprintln(a.Stdout, "No matching facts found.")
		return nil
	}
	for i, r := range results {
		printText(a.Stdout, "%d. [%s:%s | score=%.3f sim=%.3f] %s\n   id=%s",
			i+1, r.Fact.Scope.Type(), r.Fact.ScopeSlug, r.FinalScore, r.Similarity, r.Fact.Content, r.Fact.ID)
		a.printTagsAndProvenance(r.Fact)
	}
	return nil
}

func (a *App) runStore(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk store")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	scopeType := fs.String("scope", "", "Target scope: team (default), unit, function, or company")
	summary := fs.String("summary", "", "Optional short summary")
	tagsRaw := fs.String("tags", "", "Comma-separated tags")
	confidence := fs.Float64("confidence", 0, "Confidence score in (0, 1] (default 1.0)")
	scopeWide := fs.Bool("scope-wide", false, "The fact answers general questions about its scope, not only about one service in it")
	ttlHours := fs.Int("ttl-hours", 0, "Optional TTL in hours (1 to 876000)")
	dedupMode := fs.String("dedup", "", "Near-duplicate mode: allow (default), skip, or supersede")
	supersedes := fs.String("supersedes", "", "Optional UUID of an active fact in the same scope superseded by this one")
	var sources []domain.Source
	fs.Func("source", "Evidence for the fact: a URL, or host/repo:path@commit with a full commit ID (repeatable)", func(raw string) error {
		src, err := parseSourceFlag(raw)
		if err == nil {
			sources = append(sources, src)
		}
		return err
	})
	jsonOut := fs.Bool("json", false, "Output result as JSON")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	content := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if content == "" {
		return errors.New("fact content is required: punk store [flags] <content>")
	}

	var supersedesID *uuid.UUID
	if strings.TrimSpace(*supersedes) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*supersedes))
		if err != nil {
			return fmt.Errorf("invalid --supersedes UUID: %w", err)
		}
		supersedesID = &parsed
	}
	seen := visitedFlags(fs)
	var ttlPtr *int
	if seen["ttl-hours"] {
		v := *ttlHours
		ttlPtr = &v
	}

	client, cfg, err := a.resolveClientAndContext(cf)
	if err != nil {
		return err
	}

	res, err := client.StoreFact(ctx, domain.StoreFactInput{
		Context:          cfg.DefaultContext,
		ScopeType:        domain.ScopeType(strings.TrimSpace(*scopeType)),
		Content:          content,
		Summary:          *summary,
		Tags:             splitCSV(*tagsRaw),
		Sources:          sources,
		Confidence:       float32(*confidence),
		ScopeWide:        *scopeWide,
		TTLHours:         ttlPtr,
		SupersedesFactID: supersedesID,
		DedupMode:        domain.DedupMode(strings.TrimSpace(*dedupMode)),
	})
	if err != nil {
		return err
	}

	if *jsonOut {
		return writeIndentedJSON(a.Stdout, res)
	}
	proposed := res.Fact.Status == domain.StatusProposed
	if res.Deduplicated && proposed {
		printText(a.Stdout, "Not stored: nearly the same fact already waits for review: %s [%s:%s]: %s\n",
			res.Fact.ID, res.Fact.Scope.Type(), res.Fact.ScopeSlug, res.Fact.Content)
		return nil
	}
	if res.Deduplicated {
		printText(a.Stdout, "Deduplicated against %s [%s:%s]: %s\n",
			res.Fact.ID, res.Fact.Scope.Type(), res.Fact.ScopeSlug, res.Fact.Content)
		return nil
	}
	verb, advice := "Stored", "; archive any that is redundant or outdated"
	if proposed {
		verb, advice = "Proposed", ""
	}
	printText(a.Stdout, "%s %s [%s:%s]: %s",
		verb, res.Fact.ID, res.Fact.Scope.Type(), res.Fact.ScopeSlug, res.Fact.Content)
	if res.SupersededID != nil {
		printText(a.Stdout, " (superseded %s)", *res.SupersededID)
	}
	if res.Fact.Supersedes != nil {
		printText(a.Stdout, " (to supersede %s)", *res.Fact.Supersedes)
	}
	_, _ = fmt.Fprintln(a.Stdout)
	if proposed {
		_, _ = fmt.Fprintln(a.Stdout, "It waits for a maintainer's review (punk review), and searches leave it out until then.")
	}
	if dups := res.NearDuplicates(); len(dups) > 0 {
		printText(a.Stdout, "Closest near-duplicates in this scope, active when checked%s:\n", advice)
		for _, d := range dups {
			printText(a.Stdout, "- [sim=%.3f] %s\n   id=%s\n", d.Similarity, d.Fact.Content, d.Fact.ID)
			a.printProvenance(d.Fact)
		}
	}
	return nil
}

// ambiguousSource matches https://host/repo:path@commit, which is also a valid
// URL of a page. A short commit matches too.
var ambiguousSource = regexp.MustCompile(`^https?://[^/?#]+/[^:?#]+:.+@[0-9a-fA-F]{7,64}$`)

// parseSourceFlag parses a --source value. It only splits it; punkd checks the parts.
func parseSourceFlag(raw string) (domain.Source, error) {
	raw = strings.TrimSpace(raw)
	// Sources can't be changed after the store, so don't guess.
	if ambiguousSource.MatchString(raw) {
		return domain.Source{}, errors.New(`could be a file or a URL: for a file, start with the host, such as github.com/acme/app:internal/db.go@<full commit ID>; for a URL, write the last "@" as "%40"`)
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return domain.Source{URL: raw}, nil
	}
	repo, rest, ok := strings.Cut(raw, ":")
	at := strings.LastIndex(rest, "@") // a path may hold "@", a commit can't
	if !ok || at < 0 {
		return domain.Source{}, errors.New("want a URL or host/repo:path@commit, such as github.com/acme/app:internal/db.go@<full commit ID>")
	}
	return domain.Source{Repo: repo, Path: rest[:at], Commit: rest[at+1:]}, nil
}

func (a *App) runList(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk list")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	scopeType := fs.String("scope", "", "Scope to list: team (default), unit, function, or company")
	tag := fs.String("tag", "", "Optional tag filter")
	limit := fs.Int("limit", 50, "Maximum number of facts")
	offset := fs.Int("offset", 0, "Pagination offset")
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

	facts, err := client.ListFacts(ctx, domain.ListFactsInput{
		Context:   cfg.DefaultContext,
		ScopeType: domain.ScopeType(strings.TrimSpace(*scopeType)),
		Tag:       strings.TrimSpace(*tag),
		Limit:     *limit,
		Offset:    *offset,
	})
	if err != nil {
		return err
	}

	if *jsonOut {
		return writeIndentedJSON(a.Stdout, map[string]any{"facts": facts})
	}
	if len(facts) == 0 {
		_, _ = fmt.Fprintln(a.Stdout, "No active facts found.")
		return nil
	}
	for i, f := range facts {
		printText(a.Stdout, "%d. [%s:%s] %s\n   id=%s",
			i+1, f.Scope.Type(), f.ScopeSlug, f.Content, f.ID)
		a.printTagsAndProvenance(f)
	}
	return nil
}

func (a *App) runGet(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk get")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	jsonOut := fs.Bool("json", false, "Output the fact as JSON")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	id, err := factIDArg(fs)
	if err != nil {
		return err
	}

	client, cfg, err := a.resolveClientAndContext(cf)
	if err != nil {
		return err
	}
	f, err := client.GetFact(ctx, cfg.DefaultContext, id)
	if err != nil {
		return err
	}
	if *jsonOut {
		return writeIndentedJSON(a.Stdout, f)
	}

	printText(a.Stdout, "[%s:%s | %s] %s\n   id=%s", f.Scope.Type(), f.ScopeSlug, f.Status, f.Content, f.ID)
	a.printTagsAndProvenance(*f)
	if f.Summary != "" {
		printText(a.Stdout, "   summary: %s\n", f.Summary)
	}
	if f.SupersededBy != nil {
		printText(a.Stdout, "   superseded by %s\n", *f.SupersededBy)
	}
	if f.Supersedes != nil {
		label := "superseded"
		switch f.Status {
		case domain.StatusProposed:
			label = "proposed to supersede"
		case domain.StatusArchived: // rejected, or approved and archived later
			label = "was proposed to supersede"
		}
		printText(a.Stdout, "   %s %s\n", label, *f.Supersedes)
	}
	if len(f.Sources) > 1 { // the line above names only the first
		for _, s := range f.Sources {
			printText(a.Stdout, "   source: %s\n", sourceLabel(s))
		}
	}
	a.printHistory(*f)
	return nil
}

// printHistory lists the versions of a fact that replaced another or was replaced.
func (a *App) printHistory(f domain.Fact) {
	if len(f.History) == 0 {
		return
	}
	printText(a.Stdout, "\nHistory, oldest first")
	if f.HistoryOmitted > 0 {
		printText(a.Stdout, " (%d left out, before the first or between the last two)", f.HistoryOmitted)
	}
	printText(a.Stdout, ":\n")
	for _, v := range f.History {
		mark, more := "", ""
		if v.ID == f.ID {
			mark = " (this one)"
		}
		if v.ContentTruncated {
			more = "..."
		}
		printText(a.Stdout, "- [%s]%s %s%s\n   id=%s\n", v.Status, mark, v.Content, more, v.ID)
		a.printProvenance(domain.Fact{
			CreatedAt: v.CreatedAt, CreatedBy: v.CreatedBy, CreatedByKey: v.CreatedByKey,
			SourceAgent: v.SourceAgent, ExpiresAt: v.ExpiresAt,
		})
	}
}

func (a *App) runArchive(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk archive")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	jsonOut := fs.Bool("json", false, "Output result as JSON")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	id, err := factIDArg(fs)
	if err != nil {
		return err
	}

	client, cfg, err := a.resolveClientAndContext(cf)
	if err != nil {
		return err
	}
	if err := client.ArchiveFact(ctx, cfg.DefaultContext, id); err != nil {
		return err
	}
	if *jsonOut {
		return writeIndentedJSON(a.Stdout, map[string]string{"id": id.String(), "status": "archived"})
	}
	printText(a.Stdout, "Archived fact %s\n", id)
	return nil
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
