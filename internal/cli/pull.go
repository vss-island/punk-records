package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/api"
	"github.com/vss-island/punk-records/internal/domain"
)

// defaultCopy is where `punk pull` keeps its copy.
const defaultCopy = "punk-facts.jsonl"

// copyFormat changes when an older or newer punk would misread a copy.
const copyFormat = 1

// maxShownChanges is how many facts of each kind of change are listed.
const maxShownChanges = 20

// copyHeader is the first line of a copy.
type copyHeader struct {
	Format   int       `json:"punk_copy"`
	PulledAt time.Time `json:"pulled_at"`
	// The versions were read before the facts, so if the facts changed in
	// between, the next pull finds another version and reads them again.
	domain.FactVersions
}

// copiedFact is one of the other lines. It has only what never changes without
// a new version of the scope, so no verification.
type copiedFact struct {
	ID         uuid.UUID        `json:"id"`
	ScopeType  domain.ScopeType `json:"scope_type"`
	ScopeSlug  string           `json:"scope_slug"`
	Summary    string           `json:"summary,omitempty"`
	Content    string           `json:"content"`
	Tags       []string         `json:"tags,omitempty"`
	Sources    []domain.Source  `json:"sources,omitempty"`
	Confidence float32          `json:"confidence"`
	ScopeWide  bool             `json:"scope_wide,omitempty"`
	CreatedAt  time.Time        `json:"created_at"`
	CreatedBy  string           `json:"created_by,omitempty"`
	ExpiresAt  *time.Time       `json:"expires_at,omitempty"`
}

// factsCopy is a local copy of the current facts of a company.
type factsCopy struct {
	header copyHeader
	facts  []copiedFact
}

type scopeName struct {
	typ  domain.ScopeType
	slug string
}

func (c *factsCopy) byScope() map[scopeName][]copiedFact {
	out := map[scopeName][]copiedFact{}
	for _, f := range c.facts {
		name := scopeName{f.ScopeType, f.ScopeSlug}
		out[name] = append(out[name], f)
	}
	return out
}

func (a *App) runPull(ctx context.Context, args []string) error {
	fs := a.newFlagSet("punk pull")
	var cf commonFlags
	a.bindCommonFlags(fs, &cf)
	path := fs.String("file", defaultCopy, "Where the copy is")
	check := fs.Bool("check", false, "Only report what changed, and exit with 1 if anything did")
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

	old, err := readCopy(*path)
	if err != nil {
		return err
	}
	if old == nil && *check {
		return fmt.Errorf("there is no copy at %s yet; run punk pull without --check first", *path)
	}
	if old != nil && old.header.Company != company {
		return fmt.Errorf("%s has the facts of company %s, not %s; choose another --file", *path, old.header.Company, company)
	}

	latest, err := pullFacts(ctx, client, company, old)
	if err != nil {
		return err
	}
	if latest == nil {
		printText(a.Stdout, "Up to date: %d fact(s) of %s in %s\n", len(old.facts), company, *path)
		return nil
	}
	if old == nil {
		if err := latest.write(*path); err != nil {
			return err
		}
		printText(a.Stdout, "Copied %d fact(s) of %s to %s\n", len(latest.facts), company, *path)
		if !latest.whole() {
			printText(a.Stdout, "%s\n", pullAgain)
		}
		return nil
	}

	changes, err := findChanges(ctx, client, company, old, latest)
	if err != nil {
		return err
	}
	if !*check {
		if err := latest.write(*path); err != nil {
			return err
		}
	}
	if *check && len(changes) == 0 && !latest.whole() {
		return errors.New("facts changed while they were read, so a change may have been missed; run the check again")
	}
	if len(changes) == 0 && latest.whole() { // such as after a new team without facts
		printText(a.Stdout, "Up to date: %d fact(s) of %s in %s\n", len(latest.facts), company, *path)
		return nil
	}
	if !*check {
		printText(a.Stdout, "Updated %s: %d fact(s) of %s\n", *path, len(latest.facts), company)
	}
	a.printChanges(changes)
	if *check {
		return fmt.Errorf("%s is out of date; run punk pull to update it", *path)
	}
	if !latest.whole() {
		printText(a.Stdout, "%s\n", pullAgain)
	}
	return nil
}

// pullFacts returns a new copy, which takes the scopes that haven't changed from
// old. It is nil if nothing has. old is nil if there is no copy yet.
func pullFacts(ctx context.Context, client *api.Client, company string, old *factsCopy) (*factsCopy, error) {
	known, oldVersions, oldFacts := "", map[scopeName]string{}, map[scopeName][]copiedFact{}
	if old != nil {
		known, oldFacts = old.header.Version, old.byScope()
		for _, s := range old.header.Scopes {
			name := scopeName{s.ScopeType, s.ScopeSlug}
			if s.Facts != len(oldFacts[name]) {
				known = "" // lines are missing, or changed on the server during the last pull
				continue
			}
			oldVersions[name] = s.Version
		}
	}

	versions, err := client.FactVersions(ctx, domain.CallerContext{CompanySlug: company}, known)
	if errors.Is(err, domain.ErrInvalidInput) {
		// An older punkd takes "versions" for the ID of a fact.
		return nil, fmt.Errorf("%w (punk pull needs punkd v0.10.0 or later)", err)
	}
	if err != nil || versions == nil {
		return nil, err
	}

	out := &factsCopy{header: copyHeader{Format: copyFormat, PulledAt: time.Now().UTC().Truncate(time.Second), FactVersions: *versions}}
	for i, s := range versions.Scopes {
		name := scopeName{s.ScopeType, s.ScopeSlug}
		if oldVersions[name] == s.Version {
			out.facts = append(out.facts, oldFacts[name]...)
			continue
		}
		if s.Facts == 0 {
			continue
		}
		facts, whole, err := listScope(ctx, client, scopeListing(company, s.ScopeType, s.ScopeSlug))
		if err != nil {
			return nil, err
		}
		for _, f := range facts {
			out.facts = append(out.facts, copyFact(f, s))
		}
		if !whole { // so the next pull has to read this scope again
			out.header.Version, out.header.Scopes[i].Version = "", ""
		}
	}
	return out, nil
}

// listPageSize is how many facts listScope asks for at a time.
const listPageSize = 200

// listScope returns every fact that q lists. If whole is false, facts that were
// current all along may be missing, because others were retired between two pages.
//
// Without this, a fact stored and archived during the listing could take the
// place of a missing one, and neither their number nor the version would show it.
func listScope(ctx context.Context, client *api.Client, q domain.ListFactsInput) (facts []domain.Fact, whole bool, err error) {
	q.Limit = listPageSize
	seen := map[uuid.UUID]bool{}
	whole = true
	for last := uuid.Nil; ; {
		page, err := client.ListFacts(ctx, q)
		if err != nil {
			return nil, false, err
		}
		// Each page starts with the last fact of the one before, unless the list moved.
		if last != uuid.Nil && (len(page) == 0 || page[0].ID != last) {
			whole = false
		}
		for _, f := range page {
			if !seen[f.ID] {
				seen[f.ID] = true
				facts = append(facts, f)
			}
		}
		if len(page) < listPageSize {
			return facts, whole, nil
		}
		last = page[listPageSize-1].ID
		q.Offset += listPageSize - 1
	}
}

func copyFact(f domain.Fact, s domain.ScopeVersion) copiedFact {
	return copiedFact{
		ID: f.ID, ScopeType: s.ScopeType, ScopeSlug: s.ScopeSlug, Summary: f.Summary, Content: f.Content, Tags: f.Tags,
		Sources: f.Sources, Confidence: float32(f.Confidence), ScopeWide: f.ScopeWide,
		CreatedAt: f.CreatedAt, CreatedBy: f.CreatedBy, ExpiresAt: f.ExpiresAt,
	}
}

// pullAgain is what to do about a copy that isn't whole.
const pullAgain = "Facts changed while they were read, so some may be missing; run punk pull again to add them"

// whole reports whether c has every fact that its versions stand for.
func (c *factsCopy) whole() bool { return c.header.Version != "" }

// keep adds a fact of an older copy, and makes the next pull read its scope again.
func (c *factsCopy) keep(f copiedFact) {
	c.facts = append(c.facts, f)
	c.header.Version = ""
	for i, s := range c.header.Scopes {
		if s.ScopeType == f.ScopeType && s.ScopeSlug == f.ScopeSlug {
			c.header.Scopes[i].Version = ""
		}
	}
}

// change is a fact that differs between two copies.
type change struct {
	kind string
	fact copiedFact
	// by is the fact that replaced it, if the new copy has it.
	by *copiedFact
}

// The kinds of changes, in the order they are listed.
const (
	changeReplaced = "Replaced"
	changeArchived = "Archived"
	changeExpired  = "Expired"
	changeMissing  = "No longer on this server"
	changeAdded    = "Added"
	changeTitled   = "Given a title"
)

// findChanges compares two copies, and asks punkd what became of the facts that
// only the old one has. Those that are still current are added to latest.
func findChanges(ctx context.Context, client *api.Client, company string, old, latest *factsCopy) ([]change, error) {
	before, after := map[uuid.UUID]copiedFact{}, map[uuid.UUID]copiedFact{}
	for _, f := range old.facts {
		before[f.ID] = f
	}
	for _, f := range latest.facts {
		after[f.ID] = f
	}

	var changes []change
	var gone []uuid.UUID
	for _, f := range old.facts {
		if _, ok := after[f.ID]; !ok {
			gone = append(gone, f.ID)
		}
	}
	replacements := map[uuid.UUID]bool{}
	for ids := range slices.Chunk(gone, domain.MaxCheckedFacts) {
		checked, err := client.CheckFacts(ctx, domain.CheckFactsInput{Context: domain.CallerContext{CompanySlug: company}, IDs: ids})
		if err != nil {
			return nil, err
		}
		for _, c := range checked {
			ch := change{fact: before[c.ID]}
			switch c.State {
			case domain.StateSuperseded:
				ch.kind = changeReplaced
				if c.ReplacedBy != nil {
					if by, ok := after[*c.ReplacedBy]; ok {
						ch.by = &by
						replacements[by.ID] = true
					}
				}
			case domain.StateArchived:
				ch.kind = changeArchived
			case domain.StateExpired:
				ch.kind = changeExpired
			case domain.StateCurrent, domain.StateProposed:
				// Missed because the list changed while it was read. Without it, the
				// next pull would call it new, or not tell that it was retired.
				latest.keep(ch.fact)
				continue
			default:
				ch.kind = changeMissing
			}
			changes = append(changes, ch)
		}
	}
	for _, f := range latest.facts {
		if was, ok := before[f.ID]; !ok && !replacements[f.ID] {
			changes = append(changes, change{kind: changeAdded, fact: f})
		} else if ok && was.Summary != f.Summary {
			changes = append(changes, change{kind: changeTitled, fact: f})
		}
	}
	return changes, nil
}

func (a *App) printChanges(changes []change) {
	for _, kind := range []string{changeReplaced, changeArchived, changeExpired, changeMissing, changeAdded, changeTitled} {
		total := 0
		for _, c := range changes {
			if c.kind == kind {
				total++
			}
		}
		if total == 0 {
			continue
		}
		printText(a.Stdout, "%s: %d\n", kind, total)
		shown := 0
		for _, c := range changes {
			if c.kind != kind {
				continue
			}
			if shown++; shown > maxShownChanges {
				printText(a.Stdout, "- and %d more\n", total-maxShownChanges)
				break
			}
			printText(a.Stdout, "- [%s:%s] %s\n   id=%s\n", c.fact.ScopeType, c.fact.ScopeSlug, c.fact.label(), c.fact.ID)
			if c.by != nil {
				printText(a.Stdout, "   now: %s\n   id=%s\n", c.by.label(), c.by.ID)
			}
		}
	}
}

// label is the summary of f, or the start of its content.
func (f copiedFact) label() string {
	if f.Summary != "" {
		return f.Summary
	}
	const most = 120
	if r := []rune(f.Content); len(r) > most {
		return string(r[:most]) + "..."
	}
	return f.Content
}

// readCopy reads the copy at path. It is nil if there is no file.
func readCopy(path string) (*factsCopy, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	c := &factsCopy{}
	// The file is about to be replaced, so make sure that it is a copy.
	if err := dec.Decode(&c.header); err != nil || c.header.Format == 0 {
		return nil, fmt.Errorf("%s is not a copy made by punk pull; choose another --file", path)
	}
	if c.header.Format != copyFormat {
		return nil, fmt.Errorf("%s was made by another version of punk; delete it to make a new copy", path)
	}
	for {
		var f copiedFact
		err := dec.Decode(&f)
		if errors.Is(err, io.EOF) {
			return c, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%s is damaged; delete it to make a new copy: %w", path, err)
		}
		c.facts = append(c.facts, f)
	}
}

func (c *factsCopy) write(path string) error {
	return writeFileAtomically(path, func(w io.Writer) error {
		enc := json.NewEncoder(w)
		// People and agents search the file, so keep "<", ">" and "&" as they are.
		enc.SetEscapeHTML(false)
		if err := enc.Encode(c.header); err != nil {
			return err
		}
		for _, f := range c.facts {
			if err := enc.Encode(f); err != nil {
				return err
			}
		}
		return nil
	})
}
