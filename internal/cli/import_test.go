package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vss-island/punk-records/internal/domain"
	"pgregory.net/rapid"
)

// storeAll answers batch requests as a punkd that stores every fact, and other
// requests with nothing.
func storeAll(r request) (int, string) {
	var batch struct{ Facts []json.RawMessage }
	if json.Unmarshal(r.body, &batch) != nil {
		return http.StatusBadRequest, `{"error":"not a batch"}`
	}
	return http.StatusOK, `{"results":[` + strings.TrimSuffix(strings.Repeat(`{"status":"active"},`, len(batch.Facts)), ",") + `]}`
}

// imported returns what punk sent to store.
func imported(t *testing.T, requests []request) []domain.StoreFactInput {
	t.Helper()
	var all []domain.StoreFactInput
	for _, r := range requests {
		var batch struct{ Facts []domain.StoreFactInput }
		if err := json.Unmarshal(r.body, &batch); err != nil || r.uri != "/api/v1/facts/batch" {
			t.Fatalf("sent %s %s: %v", r, r.body, err)
		}
		all = append(all, batch.Facts...)
	}
	return all
}

// A record names its own scope, and takes from the caller's settings only what
// it leaves out and what is meant for it.
func TestImportDecidesWhereEachFactGoes(t *testing.T) {
	env := map[string]string{
		"PUNK_COMPANY": "acme", "PUNK_TEAM": "checkout", "PUNK_UNIT": "payments", "PUNK_FUNCTION": "eng",
		"PUNK_USER": "alice", "PUNK_AGENT": "claude", "PUNK_SESSION_ID": "s-1",
	}
	for record, want := range map[string]domain.CallerContext{
		`{}`:                                                                      {TeamSlug: "checkout"},
		`{"scope_type":"team"}`:                                                   {TeamSlug: "checkout"},
		`{"scope_slug":"web"}`:                                                    {TeamSlug: "web"},
		`{"team":"web","scope_slug":"ignored"}`:                                   {TeamSlug: "web"},
		`{"team":" web ","unit":"sales"}`:                                         {TeamSlug: "web", UnitSlug: "sales"},
		`{"scope_type":"unit"}`:                                                   {TeamSlug: "checkout", UnitSlug: "payments"},
		`{"scope_type":"unit","team":"web"}`:                                      {TeamSlug: "web"},
		`{"scope_type":"unit","unit":"sales"}`:                                    {UnitSlug: "sales"},
		`{"scope_type":"unit","scope_slug":"s"}`:                                  {UnitSlug: "s"},
		`{"scope_type":"unit","unit":"sales","scope_slug":"s"}`:                   {UnitSlug: "sales"},
		`{"scope_type":"function"}`:                                               {FunctionSlug: "eng"},
		`{"scope_type":"function","function":"design"}`:                           {FunctionSlug: "design"},
		`{"scope_type":"function","scope_slug":"design"}`:                         {FunctionSlug: "design"},
		`{"scope_type":"function","function":"design","scope_slug":"s"}`:          {FunctionSlug: "design"},
		`{"scope_type":"company"}`:                                                {},
		`{"scope_type":"company","scope_slug":"globex"}`:                          {CompanySlug: "globex"},
		`{"scope_type":"company","company":"globex","scope_slug":"s"}`:            {CompanySlug: "globex"},
		`{"company":"globex","team":"web"}`:                                       {CompanySlug: "globex", TeamSlug: "web"},
		`{"company":"globex","scope_type":"unit","team":"web"}`:                   {CompanySlug: "globex", TeamSlug: "web"},
		`{"created_by":"bob","source_agent":"cursor","source_session_id":"s-2"}`:  {TeamSlug: "checkout", User: "bob", Agent: "cursor", SessionID: "s-2"},
		`{"company":"globex","scope_type":"function","scope_slug":" research  "}`: {CompanySlug: "globex", FunctionSlug: "research"},
	} {
		if want.CompanySlug == "" {
			want.CompanySlug = "acme"
		}
		if want.User == "" {
			want.User, want.Agent, want.SessionID = "alice", "claude", "s-1"
		}
		run, requests := stubPunkd(t, env, storeAll)
		stdin := strings.TrimSuffix(record, "}") + `,"content":"x"}`
		stdin = strings.Replace(stdin, "{,", "{", 1)
		if code, _, errOut := run(stdin, "import", "-f", "-", "--allow-cross-company"); code != 0 {
			t.Errorf("%s: %s", record, errOut)
			continue
		}
		if got := imported(t, *requests); len(got) != 1 || got[0].Context != want {
			t.Errorf("%s\nstored as %+v\nwant      %+v", record, got, want)
		}
	}

	// The caller's own team is no team of another company.
	for record, want := range map[string]string{
		`{"company":"globex","content":"x"}`:                         "team scope requires team",
		`{"company":"globex","scope_type":"unit","content":"x"}`:     "unit scope requires unit",
		`{"company":"globex","scope_type":"function","content":"x"}`: "function scope requires function",
	} {
		run, requests := stubPunkd(t, env, storeAll)
		if code, _, errOut := run(record, "import", "-f", "-", "--allow-cross-company"); code != 1 || !strings.Contains(errOut, "fact #1: "+want) || len(*requests) > 0 {
			t.Errorf("%s: code %d, %q, sent %v", record, code, errOut, *requests)
		}
	}
}

// Every file format holds the same facts.
func TestImportFormats(t *testing.T) {
	const a, b = `{"scope_type":"company","content":"one"}`, `{"scope_type":"company","content":"two"}`
	for name, file := range map[string]string{
		"JSONL":                  a + "\n" + b + "\n",
		"JSONL with blank lines": "\n# a comment\n\n" + a + "\r\n\n  # another\n" + b,
		"JSON array":             "[\n" + a + ",\n" + b + "]",
		"JSON wrapper":           "{\n\"facts\": [" + a + "," + b + "]}",
		"YAML list":              "# a comment\n- {scope_type: company, content: one}\n- scope_type: company\n  content: two\n",
		"YAML wrapper":           "facts:\n  - {scope_type: company, content: one}\n  - {scope_type: company, content: two}\n",
	} {
		run, requests := stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, storeAll)
		code, out, errOut := run(file, "import", "-f", "-")
		if code != 0 || out != "Imported 2 fact(s): 2 stored, 0 deduplicated, 0 superseded; companies: acme\n" {
			t.Errorf("%s: code %d, %q, %q", name, code, out, errOut)
			continue
		}
		got := imported(t, *requests)
		if got[0].Content != "one" || got[1].Content != "two" || got[0].DedupMode != domain.DedupSkip {
			t.Errorf("%s: stored %+v", name, got)
		}
	}

	for name, tc := range map[string]struct{ file, want string }{
		"empty":                 {" \n", "facts input is empty"},
		"comments alone":        {"# nothing\n\n", "no facts found"},
		"a word":                {"hello", "unsupported facts document"},
		"broken YAML":           {"- a: [", "parse YAML facts"},
		"a broken array":        {`[{"content":"x"}`, "parse JSON array"},
		"an unknown field":      {`{"facts":[{"nope":1}]}`, "parse JSON facts wrapper"},
		"an unknown YAML field": {"facts: [{nope: 1}]", "parse YAML facts wrapper"},
		"a bad third line":      {"# comment\n" + a + "\n{nope}\n", "parse JSONL line 3"},
		"a fact without text":   {a + "\n" + `{"scope_type":"company"}`, "fact #2"},
		"a TTL too long":        {fmt.Sprintf(`{"scope_type":"company","content":"x","ttl_hours":%d}`, domain.MaxTTLHours+1), "ttl_hours must be between 1 and 876000, got 876001"},
		"a TTL of 0":            {`{"scope_type":"company","content":"x","ttl_hours":0}`, "ttl_hours must be between"},
		"a bad source":          {`{"scope_type":"company","content":"x","sources":[{"path":"a"}]}`, "fact #1"},
	} {
		run, requests := stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, storeAll)
		if code, _, errOut := run(tc.file, "import", "-f", "-"); code != 1 || !strings.Contains(errOut, tc.want) || len(*requests) > 0 {
			t.Errorf("%s: code %d, %q, sent %v; want %q and nothing sent", name, code, errOut, *requests, tc.want)
		}
	}
	for _, ttl := range []int{1, domain.MaxTTLHours} {
		run, _ := stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, storeAll)
		if code, _, errOut := run(fmt.Sprintf(`{"scope_type":"company","content":"x","ttl_hours":%d}`, ttl), "import", "-f", "-"); code != 0 {
			t.Errorf("ttl_hours %d: %s", ttl, errOut)
		}
	}
}

// One line may be longer than bufio.Scanner takes by default.
func TestImportLongLine(t *testing.T) {
	long := strings.Repeat("word ", 40_000)
	for _, before := range []string{"", "# comment\n"} {
		run, requests := stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, storeAll)
		if code, _, errOut := run(before+`{"scope_type":"company","content":"`+long+`"}`, "import", "-f", "-"); code != 0 {
			t.Errorf("%q first: %s", before, errOut)
		} else if got := imported(t, *requests); got[0].Content != long {
			t.Errorf("%q first: stored %d bytes of %d", before, len(got[0].Content), len(long))
		}
	}
}

func TestImportCountsWhatBecameOfEachFact(t *testing.T) {
	facts := strings.Repeat(`{"scope_type":"company","content":"x"}`+"\n", 5)
	run, _ := stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, always(`{"results":[{"status":"active"},{"status":"active","superseded_id":"`+someID+
		`"},{"status":"active","deduplicated":true},{"status":"proposed"},{"status":"proposed","deduplicated":true}]}`))
	if code, out, errOut := run(facts, "import", "-f", "-"); code != 0 || errOut != "" ||
		out != "Imported 5 fact(s): 2 stored, 2 deduplicated, 1 superseded; companies: acme\n1 more fact(s) wait for a maintainer's review (punk review)\n" {
		t.Errorf("code %d, %q, %q", code, out, errOut)
	}
	if code, out, _ := run(facts, "import", "-f", "-", "--json"); code != 0 || !sameJSON(t, []byte(out), `{"total":5,"stored":2,"deduplicated":2,"superseded":1,"proposed":1}`) {
		t.Errorf("--json: code %d, %s", code, out)
	}
	if code, out, _ := run(facts, "import", "-f", "-", "--dry-run"); code != 0 || out != "Valid import file (dry-run): 5 fact(s); companies: acme\n" {
		t.Errorf("--dry-run: code %d, %s", code, out)
	}
	if code, out, _ := run(facts, "import", "-f", "-", "--dry-run", "--json"); code != 0 || !sameJSON(t, []byte(out), `{"total":5,"stored":0,"deduplicated":0,"superseded":0,"proposed":0}`) {
		t.Errorf("--dry-run --json: code %d, %s", code, out)
	}
}

// A long import and a long re-embedding say how far they are, but not at the end.
func TestLongRunsShowProgress(t *testing.T) {
	run, requests := stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, storeAll)
	code, _, errOut := run(strings.Repeat(`{"scope_type":"company","content":"x"}`+"\n", 200), "import", "-f", "-")
	if code != 0 || len(imported(t, *requests)) != 200 || errOut != "104 of 200 facts done\n" {
		t.Errorf("import: code %d, %d requests, %q", code, len(*requests), errOut)
	}

	left := 250
	run, _ = stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, func(request) (int, string) {
		done := min(left, 60)
		left -= done
		return http.StatusOK, fmt.Sprintf(`{"reembedded":%d,"remaining":%d,"model":"m","dimensions":8}`, done, left)
	})
	code, out, errOut := run("", "reembed")
	if code != 0 || out != "acme: re-embedded 250 fact(s) with m (8 dimensions)\n" || errOut != "acme: 120 done, 130 left\nacme: 240 done, 10 left\n" {
		t.Errorf("reembed: code %d, %q, %q", code, out, errOut)
	}
	run, _ = stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, always(`{"reembedded":0,"remaining":3}`))
	if code, _, errOut := run("", "reembed"); code != 1 || !strings.Contains(errOut, "re-embedded nothing, though facts remain") {
		t.Errorf("a punkd that makes no headway: code %d, %q", code, errOut)
	}
}

// What `punk export` writes, `punk import` stores again as it was.
func TestExportThenImportKeepsTheFact(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	rapid.Check(t, func(t *rapid.T) {
		text := rapid.StringMatching(`[a-z"\\#{}:\n\t é]{0,20}`)
		slug := rapid.StringMatching(`[a-z]{1,8}`)
		scope := rapid.SampledFrom([]string{"company", "unit", "team", "function"}).Draw(t, "scope")
		company := slug.Draw(t, "company")
		raw, err := json.Marshal(map[string]any{
			"scope_type": "company", "scope_slug": company, "content": "x" + text.Draw(t, "content"), "summary": text.Draw(t, "summary"),
			"created_by": slug.Draw(t, "user"), "source_agent": slug.Draw(t, "agent"), "source_session_id": slug.Draw(t, "session"),
			"confidence": float32(rapid.IntRange(1, 100).Draw(t, "confidence")) / 100, "scope_wide": rapid.Bool().Draw(t, "scope-wide"),
			"tags": rapid.SliceOfN(slug, 1, 3).Draw(t, "tags"), "metadata": map[string]any{"k": text.Draw(t, "metadata")},
			"sources": []map[string]string{{"url": "https://wiki.test/" + slug.Draw(t, "url")}},
		})
		var fact domain.Fact
		if err == nil {
			err = json.Unmarshal(raw, &fact)
		}
		if err != nil {
			t.Fatal(err)
		}
		hours := rapid.IntRange(1, domain.MaxTTLHours).Draw(t, "hours")
		expires := now.Add(time.Duration(hours) * time.Hour)
		fact.ExpiresAt = &expires

		record := factToRecord(fact, company, now)
		slugOfScope := company
		if scope != "company" {
			slugOfScope = slug.Draw(t, "slug")
		}
		record.ScopeType, record.ScopeSlug = scope, slugOfScope
		line, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		back, err := parsePortableFacts(line)
		if err != nil || len(back) != 1 {
			t.Fatalf("%s read back as %v, %v", line, back, err)
		}
		// Settings of whoever imports it that must not get in.
		got := recordToStoreInput(back[0], domain.CallerContext{CompanySlug: "other", TeamSlug: "other", User: "other", Agent: "other", SessionID: "other"}, domain.DedupSkip)
		want := domain.StoreFactInput{
			Context:   domain.CallerContext{CompanySlug: company, User: fact.CreatedBy, Agent: fact.SourceAgent, SessionID: fact.SourceSessionID},
			ScopeType: domain.ScopeType(scope), Content: fact.Content, Summary: fact.Summary, Tags: fact.Tags, Metadata: fact.Metadata,
			Sources: fact.Sources, Confidence: float32(fact.Confidence), ScopeWide: fact.ScopeWide, TTLHours: &hours, DedupMode: domain.DedupSkip,
		}
		switch scope {
		case "unit":
			want.Context.UnitSlug = slugOfScope
		case "team":
			want.Context.TeamSlug = slugOfScope
		case "function":
			want.Context.FunctionSlug = slugOfScope
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s\nstored as %+v\nwant      %+v", line, got, want)
		}
	})
}
