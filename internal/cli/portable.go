package cli

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/vss-island/punk-records/internal/domain"
	"go.yaml.in/yaml/v3"
)

// portableFact is the portable JSONL/YAML record format used by `punk export` and `punk import`.
type portableFact struct {
	Company   string         `json:"company,omitempty" yaml:"company,omitempty"`
	ScopeType string         `json:"scope_type,omitempty" yaml:"scope_type,omitempty"`
	ScopeSlug string         `json:"scope_slug,omitempty" yaml:"scope_slug,omitempty"`
	Team      string         `json:"team,omitempty" yaml:"team,omitempty"`
	Unit      string         `json:"unit,omitempty" yaml:"unit,omitempty"`
	Function  string         `json:"function,omitempty" yaml:"function,omitempty"`
	Content   string         `json:"content" yaml:"content"`
	Summary   string         `json:"summary,omitempty" yaml:"summary,omitempty"`
	Tags      []string       `json:"tags,omitempty" yaml:"tags,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	// Verification isn't carried: an import is a new write, not a check.
	Sources         []domain.Source `json:"sources,omitempty" yaml:"sources,omitempty"`
	Confidence      float32         `json:"confidence,omitempty" yaml:"confidence,omitempty"`
	ScopeWide       bool            `json:"scope_wide,omitempty" yaml:"scope_wide,omitempty"`
	TTLHours        *int            `json:"ttl_hours,omitempty" yaml:"ttl_hours,omitempty"`
	CreatedBy       string          `json:"created_by,omitempty" yaml:"created_by,omitempty"`
	SourceAgent     string          `json:"source_agent,omitempty" yaml:"source_agent,omitempty"`
	SourceSessionID string          `json:"source_session_id,omitempty" yaml:"source_session_id,omitempty"`
}

func validateStoreInput(in domain.StoreFactInput) error {
	if strings.TrimSpace(in.Content) == "" {
		return errors.New("content is required")
	}
	if strings.TrimSpace(in.Context.CompanySlug) == "" {
		return errors.New("company slug is required (set company in record, --company, or PUNK_COMPANY)")
	}
	var st domain.ScopeType
	if in.ScopeType != "" {
		parsed, err := domain.ParseScopeType(string(in.ScopeType))
		if err != nil {
			return err
		}
		st = parsed
	}
	if _, err := domain.ParseConfidence(in.Confidence); err != nil {
		return err
	}
	if in.TTLHours != nil && (*in.TTLHours < 1 || *in.TTLHours > domain.MaxTTLHours) {
		return fmt.Errorf("ttl_hours must be between 1 and %d, got %d", domain.MaxTTLHours, *in.TTLHours)
	}
	switch st {
	case "", domain.ScopeTeam:
		if strings.TrimSpace(in.Context.TeamSlug) == "" {
			return errors.New("team scope requires team or scope_slug (or PUNK_TEAM)")
		}
	case domain.ScopeUnit:
		if strings.TrimSpace(in.Context.UnitSlug) == "" && strings.TrimSpace(in.Context.TeamSlug) == "" {
			return errors.New("unit scope requires unit, scope_slug, or team")
		}
	case domain.ScopeFunction:
		if strings.TrimSpace(in.Context.FunctionSlug) == "" {
			return errors.New("function scope requires function or scope_slug (or PUNK_FUNCTION)")
		}
	case domain.ScopeCompany:
	}
	// punkd checks this too; checking here keeps the secret on this machine and
	// stops a bad file before any of its facts are stored.
	if err := in.RejectSecrets(); err != nil {
		return err
	}
	_, err := domain.ParseSources(in.Sources)
	return err
}

// recordToStoreInput fills the gaps in rec from the operator's defaults. The
// record's own company and provenance win, so the caller must check the company.
func recordToStoreInput(rec portableFact, defaults domain.CallerContext, dedup domain.DedupMode) domain.StoreFactInput {
	scopeType := domain.ScopeType(strings.TrimSpace(rec.ScopeType))
	recCompany := strings.TrimSpace(rec.Company)
	recTeam := strings.TrimSpace(rec.Team)
	recUnit := strings.TrimSpace(rec.Unit)
	recFunc := strings.TrimSpace(rec.Function)

	if slug := strings.TrimSpace(rec.ScopeSlug); slug != "" {
		switch scopeType {
		case domain.ScopeTeam, "":
			if recTeam == "" {
				recTeam = slug
			}
		case domain.ScopeUnit:
			if recUnit == "" {
				recUnit = slug
			}
		case domain.ScopeFunction:
			if recFunc == "" {
				recFunc = slug
			}
		case domain.ScopeCompany:
			if recCompany == "" {
				recCompany = slug
			}
		}
	}

	company := cmp.Or(recCompany, defaults.CompanySlug)
	sameCompany := company == defaults.CompanySlug

	// Build a clean caller context containing only the company, the org slug(s)
	// relevant to this record's target scope, and provenance, so unrelated
	// shell env defaults (like PUNK_UNIT or another company's PUNK_TEAM) never collide.
	caller := domain.CallerContext{
		CompanySlug: company,
		User:        cmp.Or(strings.TrimSpace(rec.CreatedBy), defaults.User),
		Agent:       cmp.Or(strings.TrimSpace(rec.SourceAgent), defaults.Agent),
		SessionID:   cmp.Or(strings.TrimSpace(rec.SourceSessionID), defaults.SessionID),
	}

	switch scopeType {
	case "", domain.ScopeTeam:
		caller.TeamSlug = recTeam
		if caller.TeamSlug == "" && sameCompany {
			caller.TeamSlug = defaults.TeamSlug
		}
		if recUnit != "" {
			caller.UnitSlug = recUnit
		}
	case domain.ScopeUnit:
		caller.UnitSlug = recUnit
		caller.TeamSlug = recTeam
		if caller.UnitSlug == "" && caller.TeamSlug == "" && sameCompany {
			caller.UnitSlug = defaults.UnitSlug
			caller.TeamSlug = defaults.TeamSlug
		}
	case domain.ScopeFunction:
		caller.FunctionSlug = recFunc
		if caller.FunctionSlug == "" && sameCompany {
			caller.FunctionSlug = defaults.FunctionSlug
		}
	case domain.ScopeCompany:
		// Company scope requires only CompanySlug.
	default:
		// Preserve explicit record slugs; invalid scopeType is rejected by validation.
		caller.TeamSlug = recTeam
		caller.UnitSlug = recUnit
		caller.FunctionSlug = recFunc
	}

	return domain.StoreFactInput{
		Context:    caller,
		ScopeType:  scopeType,
		Content:    rec.Content,
		Summary:    rec.Summary,
		Tags:       rec.Tags,
		Metadata:   rec.Metadata,
		Sources:    rec.Sources,
		Confidence: rec.Confidence,
		ScopeWide:  rec.ScopeWide,
		TTLHours:   rec.TTLHours,
		DedupMode:  dedup,
	}
}

// parsePortableFacts parses JSONL (one JSON object per line, with optional leading `#`
// comments), a JSON array, a single JSON object, a `{facts: [...]}` JSON/YAML wrapper,
// or a YAML list. Unknown fields are rejected in every format.
func parsePortableFacts(raw []byte) ([]portableFact, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("facts input is empty")
	}

	firstLine := firstNonCommentLine(raw)
	if firstLine == "" {
		return nil, errors.New("no facts found in input")
	}

	var (
		list []portableFact
		err  error
	)
	switch firstLine[0] {
	case '[':
		if err = decodeStrictJSON(raw, &list); err != nil {
			err = fmt.Errorf("parse JSON array: %w", err)
		}
	case '{':
		list, err = parseJSONFacts(raw)
	default:
		list, err = parseYAMLFacts(raw)
	}
	if err != nil {
		return nil, err
	}
	return validatePortableFacts(list)
}

// parseJSONFacts parses a single JSON object, {"facts": [...]}, or JSONL (with
// optional # comments).
func parseJSONFacts(raw []byte) ([]portableFact, error) {
	// Try a single JSON document first, which may be pretty-printed. One that
	// starts with a comment can only be JSONL.
	doc := bytes.TrimSpace(raw)
	var probe map[string]json.RawMessage
	if doc[0] != '{' || decodeStrictJSON(doc, &probe) != nil {
		return parseJSONLFacts(raw)
	}
	if _, hasFacts := probe["facts"]; hasFacts {
		var wrapper struct {
			Facts []portableFact `json:"facts"`
		}
		if err := decodeStrictJSON(doc, &wrapper); err != nil {
			return nil, fmt.Errorf("parse JSON facts wrapper: %w", err)
		}
		return wrapper.Facts, nil
	}
	var single portableFact
	if err := decodeStrictJSON(doc, &single); err != nil {
		return nil, fmt.Errorf("parse JSON fact: %w", err)
	}
	return []portableFact{single}, nil
}

// parseJSONLFacts parses one JSON object per line, skipping blank and # comment lines.
func parseJSONLFacts(raw []byte) ([]portableFact, error) {
	var list []portableFact
	scanner := newLineScanner(raw)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var rec portableFact
		if err := decodeStrictJSON([]byte(line), &rec); err != nil {
			return nil, fmt.Errorf("parse JSONL line %d: %w", lineNo, err)
		}
		list = append(list, rec)
	}
	return list, scanner.Err()
}

// parseYAMLFacts parses a YAML sequence of facts or a mapping {facts: [...]}.
func parseYAMLFacts(raw []byte) ([]portableFact, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("parse YAML facts: %w", err)
	}
	if len(root.Content) == 0 {
		return nil, errors.New("no facts found in input")
	}
	switch root.Content[0].Kind {
	case yaml.MappingNode:
		var wrapper struct {
			Facts []portableFact `yaml:"facts"`
		}
		if err := decodeStrictYAML(raw, &wrapper); err != nil {
			return nil, fmt.Errorf("parse YAML facts wrapper: %w", err)
		}
		return wrapper.Facts, nil
	case yaml.SequenceNode:
		var list []portableFact
		if err := decodeStrictYAML(raw, &list); err != nil {
			return nil, fmt.Errorf("parse YAML facts: %w", err)
		}
		return list, nil
	default:
		return nil, errors.New("unsupported facts document: expected JSONL, JSON array, or YAML list/mapping")
	}
}

// newLineScanner scans the lines of raw, which may be up to 4 MiB long each.
func newLineScanner(raw []byte) *bufio.Scanner {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	return scanner
}

func firstNonCommentLine(raw []byte) string {
	scanner := newLineScanner(raw)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return line
	}
	return ""
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON data")
	}
	return nil
}

func decodeStrictYAML(raw []byte, dst any) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("facts file must contain a single YAML document")
	}
	return nil
}

func validatePortableFacts(list []portableFact) ([]portableFact, error) {
	if len(list) == 0 {
		return nil, errors.New("no facts found in input")
	}
	for i, f := range list {
		if strings.TrimSpace(f.Content) == "" {
			return nil, fmt.Errorf("fact #%d has empty content", i+1)
		}
	}
	return list, nil
}
