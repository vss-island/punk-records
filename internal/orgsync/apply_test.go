package orgsync

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/vss-island/punk-records/internal/domain"
)

// recorder notes every upsert, in order, and fails the one named by failAt.
type recorder struct {
	calls  []string
	failAt string
}

var errRefused = errors.New("refused")

func (r *recorder) upsert(parts ...string) error {
	call := strings.Join(parts, " ")
	r.calls = append(r.calls, call)
	if call == r.failAt {
		return errRefused
	}
	return nil
}

func (r *recorder) UpsertCompany(_ context.Context, slug, name string) (*domain.Company, error) {
	return &domain.Company{}, r.upsert("company", slug, name)
}

func (r *recorder) UpsertUnit(_ context.Context, company, slug, name string) (*domain.Unit, error) {
	return &domain.Unit{}, r.upsert("unit", company, slug, name)
}

func (r *recorder) UpsertTeam(_ context.Context, company, unit, slug, name string) (*domain.Team, error) {
	return &domain.Team{}, r.upsert("team", company, unit, slug, name)
}

func (r *recorder) UpsertFunction(_ context.Context, company, slug, name string) (*domain.Function, error) {
	return &domain.Function{}, r.upsert("function", company, slug, name)
}

// messyManifest pads every field and leaves out every name it can.
const messyManifest = `
company: {slug: " acme "}
units:
  - slug: " payments "
    name: " Payments Unit "
    teams:
      - {slug: " checkout ", name: "  "}
      - {slug: refunds, name: " Refunds "}
  - slug: growth
teams:
  - {unit_slug: " growth ", slug: " onboarding "}
functions:
  - {slug: " engineering "}
  - {slug: product, name: " Product "}
`

var messyCalls = []string{
	"company acme acme",
	"unit acme payments Payments Unit",
	"team acme payments checkout checkout",
	"team acme payments refunds Refunds",
	"unit acme growth growth",
	"team acme growth onboarding onboarding",
	"function acme engineering engineering",
	"function acme product Product",
}

func TestApplyTrimsAndNamesEverything(t *testing.T) {
	spec, err := Parse([]byte(messyManifest))
	if err != nil {
		t.Fatal(err)
	}
	var r recorder
	got, err := Apply(context.Background(), &r, spec)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.calls, messyCalls) {
		t.Errorf("upserts:\n%s\nwant:\n%s", strings.Join(r.calls, "\n"), strings.Join(messyCalls, "\n"))
	}
	if want := (ApplySummary{Company: "acme", Units: 2, Teams: 3, Functions: 2}); *got != want {
		t.Errorf("summary = %+v, want %+v", *got, want)
	}
}

// Whichever upsert fails, Apply stops there and says which entity it was.
func TestApplyStopsAtTheFirstFailure(t *testing.T) {
	for i, call := range messyCalls {
		spec, err := Parse([]byte(messyManifest))
		if err != nil {
			t.Fatal(err)
		}
		r := recorder{failAt: call}
		summary, err := Apply(context.Background(), &r, spec)
		fields := strings.Fields(call)
		kind, slug := fields[0], fields[2]
		switch kind {
		case "company":
			slug = "acme"
		case "team":
			slug = fields[3]
		}
		if summary != nil || !errors.Is(err, errRefused) || !strings.Contains(err.Error(), kind+` "`+slug+`"`) {
			t.Errorf("failing %q: got %+v, %v; want an error that names %s %q", call, summary, err, kind, slug)
		}
		if !slices.Equal(r.calls, messyCalls[:i+1]) {
			t.Errorf("failing %q: went on to %v", call, r.calls[i:])
		}
	}
}

func TestApplyChecksTheSpecFirst(t *testing.T) {
	for name, spec := range map[string]*OrgSpec{
		"nil":               nil,
		"duplicate at last": {Company: EntitySpec{Slug: "acme"}, Functions: []EntitySpec{{Slug: "eng"}, {Slug: "eng"}}},
	} {
		var r recorder
		if _, err := Apply(context.Background(), &r, spec); err == nil || len(r.calls) > 0 {
			t.Errorf("%s: got %v after %v, want an error before any upsert", name, err, r.calls)
		}
	}
}

// What `org show --format yaml` prints has each team under its own unit.
func TestFromHierarchy(t *testing.T) {
	got := FromHierarchy(&domain.OrgHierarchy{
		Company:   domain.Company{Slug: "acme", Name: "Acme"},
		Units:     []domain.Unit{{Slug: "growth", Name: "Growth"}, {Slug: "payments", Name: "Payments"}},
		Teams:     []domain.Team{{Slug: "checkout", Name: "Checkout", UnitSlug: "payments"}, {Slug: "refunds", Name: "Refunds", UnitSlug: "payments"}},
		Functions: []domain.Function{{Slug: "eng", Name: "Engineering"}},
	})
	want := &OrgSpec{
		Company: EntitySpec{Slug: "acme", Name: "Acme"},
		Units: []UnitSpec{
			{Slug: "growth", Name: "Growth"},
			{Slug: "payments", Name: "Payments", Teams: []EntitySpec{{Slug: "checkout", Name: "Checkout"}, {Slug: "refunds", Name: "Refunds"}}},
		},
		Functions: []EntitySpec{{Slug: "eng", Name: "Engineering"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if got := FromHierarchy(nil); got != nil {
		t.Errorf("no hierarchy: got %+v, want nil", got)
	}
}
