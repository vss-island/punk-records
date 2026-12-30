package domain

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNeedAttention(t *testing.T) {
	const day = 24 * time.Hour
	now := time.Date(2027, 6, 15, 12, 0, 0, 0, time.UTC)
	ago := func(days int) time.Time { return now.Add(-time.Duration(days) * day) }
	at := func(days int) *time.Time { v := ago(days); return &v }

	uses := map[uuid.UUID]time.Time{}
	var facts []Fact
	add := func(name string, created int, used int, verified, expires *time.Time) {
		id := uuid.New()
		facts = append(facts, Fact{ID: id, Content: name, CreatedAt: ago(created), LastVerifiedAt: verified, ExpiresAt: expires})
		if used >= 0 {
			uses[id] = ago(used).Truncate(day)
		}
	}
	const never = -1
	add("used long ago", 300, 100, nil, nil)
	add("used today", 300, 0, nil, nil)
	add("used last week", 300, 7, nil, nil)
	add("used last week, older", 301, 7, nil, nil)
	add("used and verified", 300, 0, at(200), nil)
	add("never used", 200, never, nil, nil)
	add("never used, verified lately", 200, never, at(10), nil)
	add("never used, verified long ago", 200, never, at(95), nil)
	add("new", 5, never, nil, nil)
	add("just under 90 days", 89, never, nil, nil)
	add("used 60 days ago", 300, 60, nil, nil)
	add("expires in 10 days", 50, 40, nil, at(-10))
	add("expires tomorrow", 60, 40, nil, at(-1))
	add("expires in 20 days", 50, 40, nil, at(-20))
	add("was only for 20 days", 15, never, nil, at(-5))
	add("was for 30 days, less the time to embed", 25, never, nil, at(-5))
	facts[len(facts)-1].CreatedAt = ago(25).Add(2 * time.Second)
	add("approved lately", 200, never, nil, nil)
	facts[len(facts)-1].ReviewedAt = at(10)

	for _, tc := range []struct {
		name   string
		reason AttentionReason
		since  time.Time
		want   []string
	}{
		{"unverified", AttentionUnverified, ago(400), []string{"used today", "used last week, older", "used last week"}},
		{"unused", AttentionUnused, ago(400), []string{"never used", "used long ago", "never used, verified long ago"}},
		{"unused, recorded for less than 90 days", AttentionUnused, ago(89), nil},
		{"expiring", AttentionExpiring, ago(1), []string{"expires tomorrow", "was for 30 days, less the time to embed", "expires in 10 days"}},
		{"unknown reason", "boring", ago(400), nil},
	} {
		var got []string
		for _, f := range NeedAttention(tc.reason, facts, uses, tc.since, now) {
			got = append(got, f.Content)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestParseAttentionReason(t *testing.T) {
	for _, r := range AttentionReasons() {
		if got, err := ParseAttentionReason(" " + string(r) + " "); err != nil || got != r {
			t.Errorf("%s: got %q, %v", r, got, err)
		}
	}
	if _, err := ParseAttentionReason("boring"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("got %v, want ErrInvalidInput", err)
	}
}
