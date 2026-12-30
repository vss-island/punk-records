package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vss-island/punk-records/internal/api"
	"github.com/vss-island/punk-records/internal/domain"
)

func (a *App) runImport(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk import")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	filePath := fs.String("f", "", "Path to JSONL, JSON, or YAML facts file (or - for stdin)")
	dedupMode := fs.String("dedup", "skip", "Near-duplicate mode: skip (default), allow, or supersede")
	dryRun := fs.Bool("dry-run", false, "Parse and validate facts without storing")
	allowCrossCompany := fs.Bool("allow-cross-company", false, "Allow facts for companies other than the one set by --company or PUNK_COMPANY")
	jsonOut := fs.Bool("json", false, "Output summary as JSON")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	if err := requireNoPositionalArgs(fs); err != nil {
		return err
	}
	if strings.TrimSpace(*filePath) == "" {
		return errors.New("-f <file> is required (use - to read from stdin)")
	}
	dedup, err := domain.ParseDedupMode(*dedupMode)
	if err != nil {
		return err
	}

	raw, err := readInputFile(*filePath, a.Stdin)
	if err != nil {
		return fmt.Errorf("read %s: %w", *filePath, err)
	}
	records, err := parsePortableFacts(raw)
	if err != nil {
		return err
	}

	client, cfg, err := a.resolveClientAndContext(cf)
	if err != nil {
		return err
	}

	// Errors give a fact's position, never its content, which may hold a secret.
	inputs := make([]domain.StoreFactInput, len(records))
	operatorCompany := cfg.DefaultContext.CompanySlug
	var companies []string // in file order
	for i, rec := range records {
		in := recordToStoreInput(rec, cfg.DefaultContext, dedup)
		if err := validateStoreInput(in); err != nil {
			return fmt.Errorf("fact #%d: %w", i+1, err)
		}
		// Slugs match exactly, as they do in the stores; both are already trimmed.
		company := in.Context.CompanySlug
		if operatorCompany != "" && company != operatorCompany && !*allowCrossCompany {
			return fmt.Errorf("fact #%d: company %q is not %q, the company set by --company or PUNK_COMPANY; pass --allow-cross-company to import it anyway",
				i+1, company, operatorCompany)
		}
		if !slices.Contains(companies, company) {
			companies = append(companies, company)
		}
		inputs[i] = in
	}

	if *dryRun {
		if *jsonOut {
			return writeIndentedJSON(a.Stdout, importSummary{Total: len(inputs)})
		}
		printText(a.Stdout, "Valid import file (dry-run): %d fact(s); companies: %s\n", len(inputs), strings.Join(companies, ", "))
		return nil
	}

	summary, err := a.importFacts(ctx, client, inputs)
	if err != nil {
		return err
	}
	if *jsonOut {
		return writeIndentedJSON(a.Stdout, summary)
	}
	printText(a.Stdout, "Imported %d fact(s): %d stored, %d deduplicated, %d superseded; companies: %s\n",
		summary.Total, summary.Stored, summary.Deduplicated, summary.Superseded, strings.Join(companies, ", "))
	if summary.Proposed > 0 {
		printText(a.Stdout, "%d more fact(s) wait for a maintainer's review (punk review)\n", summary.Proposed)
	}
	return nil
}

// importSummary counts what became of the facts of an import.
type importSummary struct {
	Total        int `json:"total"`
	Stored       int `json:"stored"`
	Deduplicated int `json:"deduplicated"`
	Superseded   int `json:"superseded"`
	Proposed     int `json:"proposed"` // wait for review, and not counted as stored
}

func (s *importSummary) add(res domain.StoredFact) {
	switch {
	case res.Deduplicated:
		s.Deduplicated++
	case res.Status == domain.StatusProposed:
		s.Proposed++
	default:
		s.Stored++
		if res.SupersededID != nil {
			s.Superseded++
		}
	}
}

// importFacts stores inputs in batches, reporting progress on stderr.
func (a *App) importFacts(ctx context.Context, client *api.Client, inputs []domain.StoreFactInput) (importSummary, error) {
	summary := importSummary{Total: len(inputs)}
	for start := 0; start < len(inputs); {
		n := importBatchLen(inputs[start:])
		results, err := client.StoreFacts(ctx, inputs[start:start+n])
		if err != nil {
			if failed, ok := errors.AsType[*domain.BatchError](err); ok {
				return summary, fmt.Errorf("fact #%d: %w", start+failed.Index+1, failed.Err)
			}
			return summary, fmt.Errorf("facts #%d to #%d: %w", start+1, start+n, err)
		}
		for _, res := range results {
			summary.add(res)
		}
		start += n
		if start < len(inputs) && showProgress(start-n, start) {
			printText(a.Stderr, "%d of %d facts done\n", start, len(inputs))
		}
	}
	return summary, nil
}

// importBatchBytes keeps a batch well under punkd's 2 MiB request limit.
const importBatchBytes = 1 << 20

// showProgress reports whether a long run that went from prev to done facts
// should say so: about every 100 facts.
func showProgress(prev, done int) bool { return prev/100 != done/100 }

// importBatchLen is how many of inputs, at least one, go in the next request.
func importBatchLen(inputs []domain.StoreFactInput) int {
	size := 0
	for i, in := range inputs {
		b, err := json.Marshal(in)
		if err != nil {
			return max(i, 1) // the request reports it
		}
		size += len(b)
		if i > 0 && (i == domain.DefaultBatchFacts || size > importBatchBytes) {
			return i
		}
	}
	return len(inputs)
}
