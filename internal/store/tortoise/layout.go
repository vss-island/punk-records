package tortoise

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/vss96/punk-records/internal/domain"
)

// What is stored, in keys that all start with "punk/". A change that an older
// or newer punkd would misread needs another format.
//
//	punk/format                                     format
//	punk/company/<slug>                             domain.Company
//	punk/company-id/<company>                       its slug
//	punk/org/<company>/<unit|team|function>/<slug>  domain.Unit, Team, or Function
//	punk/org-id/<company>/<scope>                   the slug of that unit, team, or function
//	punk/api-key/<name>                             apiKey
//	punk/api-key-hash/<hash>                        its name
//	punk/fact/<company>/<fact>                      record
//
// Slugs and the parent of a fact never change, and nothing of this is deleted.
// These entries list facts in the order of their keys, and are kept in step
// with the facts in the same transaction:
//
//	punk/list/<company>/<scope>/<status>/<newest first>  entry, of every fact
//	punk/live/<company>/<oldest first>                   entry, of active and proposed facts
//	punk/proposed/<company>/<oldest first>               entry, of proposed facts
//
// The embeddings of active and proposed facts are in sets of vectors, one for
// each scope and model, with attributes to filter by. Facts marked as
// scope-wide are also in a second set, so that searches for only those are fast:
//
//	punk/<all|wide>/<company>/<scope>/<dimensions>/<model>  <newest first>
const (
	format    = "1"
	formatKey = "punk/format"

	companyPrefix = "punk/company/"
	apiKeyPrefix  = "punk/api-key/"
)

// The kinds of org entities below a company, named like the scopes they are.
const (
	unitKind     = string(domain.ScopeUnit)
	teamKind     = string(domain.ScopeTeam)
	functionKind = string(domain.ScopeFunction)
)

func companyKey(slug string) string    { return companyPrefix + slug }
func companyIDKey(id uuid.UUID) string { return "punk/company-id/" + id.String() }
func apiKeyKey(name string) string     { return apiKeyPrefix + name }
func factKey(company, id uuid.UUID) string {
	return "punk/fact/" + company.String() + "/" + id.String()
}

func apiKeyHashKey(hash domain.SecretHash) string {
	return "punk/api-key-hash/" + hex.EncodeToString(hash[:])
}

func orgPrefix(company uuid.UUID, kind string) string {
	return "punk/org/" + company.String() + "/" + kind + "/"
}

// scopeSlugKey is where the slug of a scope is.
func scopeSlugKey(company uuid.UUID, scope domain.Scope) string {
	if scope.Type() == domain.ScopeCompany {
		return companyIDKey(company)
	}
	return "punk/org-id/" + company.String() + "/" + scope.String()
}

func listPrefix(company uuid.UUID, scope domain.Scope, status domain.FactStatus) string {
	return "punk/list/" + company.String() + "/" + scope.String() + "/" + string(status) + "/"
}

func livePrefix(company uuid.UUID) string     { return "punk/live/" + company.String() + "/" }
func proposedPrefix(company uuid.UUID) string { return "punk/proposed/" + company.String() + "/" }

func vectorSet(company uuid.UUID, scope domain.Scope, model string, dim int, scopeWide bool) string {
	kind := "all"
	if scopeWide {
		kind = "wide"
	}
	return "punk/" + kind + "/" + company.String() + "/" + scope.String() + "/" + strconv.Itoa(dim) + "/" + model
}

// vectorSets are the sets that f is in while it is live.
func vectorSets(f domain.Fact) []string {
	sets := []string{vectorSet(f.CompanyID, f.Scope, f.EmbeddingModel, f.EmbeddingDim, false)}
	if f.ScopeWide {
		sets = append(sets, vectorSet(f.CompanyID, f.Scope, f.EmbeddingModel, f.EmbeddingDim, true))
	}
	return sets
}

// oldestFirst and newestFirst name f so that names sort by its age, and those of
// facts from the same moment by ID. Tortoise orders equally similar vectors by
// name, so with the second one it cuts off the oldest of them.
func oldestFirst(f domain.Fact) string { return position(f.CreatedAt.UnixNano(), f.ID) }
func newestFirst(f domain.Fact) string {
	return position(math.MaxInt64-f.CreatedAt.UnixNano(), f.ID)
}

func position(n int64, id uuid.UUID) string { return fmt.Sprintf("%016x/%s", n, id) }

// parsePosition returns the ID and the number of a name from position.
func parsePosition(name string) (uuid.UUID, int64, error) {
	number, id, _ := strings.Cut(name, "/")
	n, err := strconv.ParseInt(number, 16, 64)
	if err != nil {
		return uuid.Nil, 0, fmt.Errorf("unexpected name %q of a fact: %w", name, err)
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, 0, fmt.Errorf("unexpected name %q of a fact: %w", name, err)
	}
	return parsed, n, nil
}

// record is a stored fact.
type record struct {
	Fact domain.Fact `json:"fact"`
	// Replaces is the fact that this one superseded. Unlike Fact.Supersedes, it
	// is also set for facts that were never proposed, and only once it is true.
	Replaces *uuid.UUID `json:"replaces,omitempty"`
}

// entry has what listings select facts by.
type entry struct {
	Tags      []string   `json:"tags,omitempty"`
	Model     string     `json:"model"`
	Dim       int        `json:"dim"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// attributes has what searches select and weigh facts by. A filter never
// matches a vector that lacks a field it names, so none is left out.
type attributes struct {
	Status   domain.FactStatus `json:"status"`
	Tags     []string          `json:"tags"`
	Expires  int64             `json:"expires"` // in microseconds since 1970
	Verified bool              `json:"verified"`
}

// neverExpires is later than any expiry (see domain.MaxTTLHours), and small
// enough to be exact as the float64 that filters calculate with.
const neverExpires = 9_000_000_000_000_000

func attributesOf(f domain.Fact) []byte {
	a := attributes{Status: f.Status, Tags: f.Tags, Expires: neverExpires, Verified: f.LastVerifiedAt != nil}
	if a.Tags == nil {
		a.Tags = []string{}
	}
	if f.ExpiresAt != nil {
		a.Expires = min(f.ExpiresAt.UnixMicro(), neverExpires)
	}
	return encode(a)
}

// filter selects the unexpired facts of a status that have all tags.
func filter(status domain.FactStatus, tags []string, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, ".status == %s and .expires > %d", quote(string(status)), now.UnixMicro())
	for _, tag := range tags {
		fmt.Fprintf(&b, " and %s in .tags", quote(tag))
	}
	return b.String()
}

var quoteReplacer = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// quote writes text for a filter, where only these two characters are special.
func quote(text string) string { return `"` + quoteReplacer.Replace(text) + `"` }

func isLive(f domain.Fact) bool {
	return f.Status == domain.StatusActive || f.Status == domain.StatusProposed
}

func putRecord(ctx context.Context, p redis.Pipeliner, r record) {
	p.Set(ctx, factKey(r.Fact.CompanyID, r.Fact.ID), encode(r), 0)
}

// putEntries lists f where its status belongs, and dropEntries takes it out.
func putEntries(ctx context.Context, p redis.Pipeliner, f domain.Fact) {
	value := encode(entry{Tags: f.Tags, Model: f.EmbeddingModel, Dim: f.EmbeddingDim, ExpiresAt: f.ExpiresAt})
	for _, key := range entryKeys(f) {
		p.Set(ctx, key, value, 0)
	}
}

func dropEntries(ctx context.Context, p redis.Pipeliner, f domain.Fact) { p.Del(ctx, entryKeys(f)...) }

func entryKeys(f domain.Fact) []string {
	keys := []string{listPrefix(f.CompanyID, f.Scope, f.Status) + newestFirst(f)}
	if isLive(f) {
		keys = append(keys, livePrefix(f.CompanyID)+oldestFirst(f))
	}
	if f.Status == domain.StatusProposed {
		keys = append(keys, proposedPrefix(f.CompanyID)+oldestFirst(f))
	}
	return keys
}

func putVectors(ctx context.Context, p redis.Pipeliner, f domain.Fact, emb domain.Embedding) {
	for _, set := range vectorSets(f) {
		p.Do(ctx, "VADD", set, "FP32", vectorBytes(emb), newestFirst(f), "SETATTR", attributesOf(f))
	}
}

func dropVectors(ctx context.Context, p redis.Pipeliner, f domain.Fact) {
	for _, set := range vectorSets(f) {
		p.Do(ctx, "VREM", set, newestFirst(f))
	}
}

func putAttributes(ctx context.Context, p redis.Pipeliner, f domain.Fact) {
	for _, set := range vectorSets(f) {
		p.Do(ctx, "VSETATTR", set, newestFirst(f), attributesOf(f))
	}
}

// vectorBytes is emb as little-endian float32s, the FP32 form of Redis.
func vectorBytes(emb domain.Embedding) []byte {
	vector := emb.Vector()
	out := make([]byte, 0, 4*len(vector))
	for _, v := range vector {
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(v))
	}
	return out
}

func decodeEntry(it item) (entry, error) {
	var e entry
	if err := json.Unmarshal(it.value, &e); err != nil {
		return entry{}, fmt.Errorf("decode %q: %w", it.key, err)
	}
	return e, nil
}
