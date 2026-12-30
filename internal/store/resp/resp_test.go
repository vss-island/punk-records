package resp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

func TestParseURL(t *testing.T) {
	for raw, want := range map[string]struct {
		addr, user, password string
		db                   int
		usesBranch           bool
	}{
		"redis://localhost:8089":              {addr: "localhost:8089"},
		"redis://:secret@localhost:6379/3":    {addr: "localhost:6379", password: "secret", db: 3},
		"rediss://try-1:secret@tortoise:8089": {addr: "tortoise:8089", user: "try-1", password: "secret"},
		// The client would never send this user, so the store has to.
		"redis://try-1@localhost:8089": {addr: "localhost:8089", usesBranch: true},
	} {
		opts, err := parseURL(raw)
		if err != nil {
			t.Errorf("%s: %v", raw, err)
			continue
		}
		if opts.Addr != want.addr || opts.Username != want.user || opts.Password != want.password || opts.DB != want.db ||
			(opts.OnConnect != nil) != want.usesBranch || (opts.TLSConfig != nil) != strings.HasPrefix(raw, "rediss") {
			t.Errorf("%s: got %s, user %q, password %q, sends a branch: %v", raw, opts.Addr, opts.Username, opts.Password, opts.OnConnect != nil)
		}
	}
	for _, raw := range []string{"", "localhost:8089", "http://:secret@localhost:8089", "redis://:secret@local host"} {
		if _, err := parseURL(raw); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: got %v, want an error without the token", raw, err)
		}
	}
}

// Stored facts in this form exist, so punkd must go on reading it. If this has
// to change, change format too.
func TestStoredFormStaysTheSame(t *testing.T) {
	id := func(n byte) uuid.UUID { return uuid.UUID{15: n} }
	at := time.Date(2026, 12, 28, 1, 2, 3, 4005, time.UTC)
	later, old := at.Add(time.Hour), id(4)
	f := domain.Fact{
		ID: id(1), CompanyID: id(2), Scope: domain.TeamScope(id(3)), ScopeSlug: "checkout",
		Content: "limit is 3", Tags: []string{"a", "x \"y\""}, Confidence: 1, ScopeWide: true, Status: domain.StatusActive,
		ExpiresAt: &later, EmbeddingModel: "m", EmbeddingDim: 2, CreatedAt: at, UpdatedAt: at,
	}
	const (
		company = "00000000-0000-0000-0000-000000000002"
		scope   = company + "/team:00000000-0000-0000-0000-000000000003"
		oldest  = "18f54535aa78bda5/00000000-0000-0000-0000-000000000001"
		newest  = "670abaca5587425a/00000000-0000-0000-0000-000000000001"
	)
	proposed := f
	proposed.Status = domain.StatusProposed
	var names []string
	for list, name := range entryNames(proposed) {
		names = append(names, list+name)
	}
	slices.Sort(names)
	for name, tc := range map[string]struct{ got, want string }{
		"record": {string(encode(record{Fact: f, Replaces: &old})), `{"fact":{"id":"00000000-0000-0000-0000-000000000001","company_id":"` + company + `",` +
			`"scope_type":"team","team_id":"00000000-0000-0000-0000-000000000003","scope_slug":"checkout","content":"limit is 3","tags":["a","x \"y\""],` +
			`"confidence":1,"scope_wide":true,"status":"active","expires_at":"2026-12-28T02:02:03.000004005Z","embedding_model":"m","embedding_dim":2,` +
			`"created_at":"2026-12-28T01:02:03.000004005Z","updated_at":"2026-12-28T01:02:03.000004005Z"},"replaces":"00000000-0000-0000-0000-000000000004"}`},
		"key":        {factKey(f.CompanyID, f.ID), "punk/fact/" + company + "/00000000-0000-0000-0000-000000000001"},
		"used":       {usedKey(f.CompanyID, f.ID) + " " + string(encode(at.Truncate(24*time.Hour))), "punk/used/" + company + "/00000000-0000-0000-0000-000000000001 \"2026-12-28T00:00:00Z\""},
		"entries":    {strings.Join(names, " "), "punk/list/" + scope + "/proposed/" + newest + " punk/live/" + company + "/" + oldest + " punk/proposed/" + company + "/" + oldest},
		"sets":       {strings.Join(vectorSets(f), " "), "punk/all/" + scope + "/2/m punk/wide/" + scope + "/2/m"},
		"attributes": {string(attributesOf(f)), `{"status":"active","tags":["a","x+%22y%22"],"expires":1798423323000004,"verified":false}`},
		"no tags":    {string(attributesOf(domain.Fact{Status: domain.StatusProposed})), `{"status":"proposed","tags":[],"expires":9000000000000000,"verified":false}`},
	} {
		if tc.got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", name, tc.got, tc.want)
		}
	}
	if !json.Valid(encode(record{Fact: f})) {
		t.Error("a record is not JSON")
	}
}

func TestPositionsSortByAge(t *testing.T) {
	older := domain.Fact{ID: uuid.New(), CreatedAt: time.Now()}
	newer := domain.Fact{ID: uuid.New(), CreatedAt: older.CreatedAt.Add(1)}
	if oldestFirst(older) >= oldestFirst(newer) || newestFirst(newer) >= newestFirst(older) {
		t.Errorf("positions don't sort by age: %s, %s", oldestFirst(older), oldestFirst(newer))
	}
	if id, _, err := parsePosition(newestFirst(older)); err != nil || id != older.ID {
		t.Errorf("parsePosition = %s, %v; want %s", id, err, older.ID)
	}
	if _, _, err := parsePosition("nonsense"); err == nil {
		t.Error("parsePosition accepted nonsense")
	}
}

// fakeServer answers commands with what answer returns, in the form of the
// Redis protocol, and returns its URL.
func fakeServer(t *testing.T, answer func(command []string) string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				for r := bufio.NewReader(conn); ; {
					command, err := readCommand(r)
					if err != nil {
						return
					}
					if _, err := io.WriteString(conn, answer(command)); err != nil {
						return
					}
				}
			}()
		}
	}()
	return "redis://" + l.Addr().String()
}

func readCommand(r *bufio.Reader) ([]string, error) {
	number := func() (int, error) {
		line, err := r.ReadString('\n')
		if err != nil {
			return 0, err
		}
		return strconv.Atoi(strings.TrimSpace(line[1:]))
	}
	count, err := number()
	if err != nil {
		return nil, err
	}
	command := make([]string, count)
	for i := range command {
		size, err := number()
		if err != nil {
			return nil, err
		}
		text := make([]byte, size+2)
		if _, err := io.ReadFull(r, text); err != nil {
			return nil, err
		}
		command[i] = string(text[:size])
	}
	command[0] = strings.ToUpper(command[0])
	return command, nil
}

// A server without what the store needs, or with a later format, is refused with
// the reason, and nothing is written to one without vectors or ordered lists.
func TestNewRefusesOtherServers(t *testing.T) {
	for name, tc := range map[string]struct {
		unknown      []string
		format, want string
		writes       bool
	}{
		"no vectors":           {unknown: []string{"VCARD"}, want: "has no vector sets; use Redis 8.2"},
		"no lists":             {unknown: []string{"KV.SCAN", "ZRANGE"}, want: "can't list facts in order"},
		"old Redis 8":          {unknown: []string{"KV.SCAN", "VSIM"}, format: "1", want: "can't search as the store needs; use Redis 8.2", writes: true},
		"facts of a new punkd": {format: "2", want: `stored in format "2"`, writes: true},
	} {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			var wrote bool
			url := fakeServer(t, func(command []string) string {
				if slices.Contains(tc.unknown, command[0]) {
					return "-ERR unknown command\r\n"
				}
				switch command[0] {
				case "KV.SCAN":
					return "*2\r\n$-1\r\n*0\r\n"
				case "GET":
					return fmt.Sprintf("$%d\r\n%s\r\n", len(tc.format), tc.format)
				case "SET":
					mu.Lock()
					defer mu.Unlock()
					wrote = true
					return "$-1\r\n"
				case "HELLO":
					return "*0\r\n"
				}
				return ":0\r\n"
			})
			_, err := New(t.Context(), url)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("New = %v, want an error with %q", err, tc.want)
			}
			mu.Lock()
			defer mu.Unlock()
			if wrote != tc.writes {
				t.Errorf("wrote to the server: %v, want %v", wrote, tc.writes)
			}
		})
	}
}

// A transaction that the server was too busy for, or that lost to another writer,
// is planned again from the start, and one that got no answer never is.
func TestUpdateStartsAgain(t *testing.T) {
	for name, tc := range map[string]struct {
		answers []string // to EXEC, one after the other
		plans   int
		fails   bool
	}{
		"busy":              {answers: []string{"-BUSY try again later\r\n", "*1\r\n+OK\r\n"}, plans: 2},
		"starting":          {answers: []string{"-LOADING Redis is loading\r\n", "*1\r\n+OK\r\n"}, plans: 2},
		"a conflict":        {answers: []string{"*-1\r\n", "*-1\r\n", "*1\r\n+OK\r\n"}, plans: 3},
		"always busy":       {answers: slices.Repeat([]string{"-BUSY try again later\r\n"}, maxBusyRetries+1), plans: maxBusyRetries + 1, fails: true},
		"a refusal":         {answers: []string{"-ERR no\r\n"}, plans: 1, fails: true},
		"an unclear result": {answers: []string{"-FAILED Datastore error\r\n"}, plans: 1, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			url := fakeServer(t, func(command []string) string {
				switch command[0] {
				case "HELLO":
					return "*0\r\n"
				case "SET":
					return "+QUEUED\r\n"
				case "EXEC":
					mu.Lock()
					defer mu.Unlock()
					if len(tc.answers) == 0 {
						return "-ERR one EXEC too many\r\n"
					}
					answer := tc.answers[0]
					tc.answers = tc.answers[1:]
					return answer
				}
				return "+OK\r\n"
			})
			opts, err := parseURL(url)
			if err != nil {
				t.Fatal(err)
			}
			s := &Store{rdb: redis.NewClient(opts)}
			defer func() { _ = s.Close() }()
			plans := 0
			err = s.update(t.Context(), func(tx *redis.Tx) (change, error) {
				plans++
				if err := tx.Watch(t.Context(), "k").Err(); err != nil {
					return nil, err
				}
				return func(p redis.Pipeliner) { p.Set(t.Context(), "k", "v", 0) }, nil
			})
			mu.Lock()
			defer mu.Unlock()
			if plans != tc.plans || (err != nil) != tc.fails || len(tc.answers) != 0 {
				t.Errorf("%d plans, %v, and %d answers left; want %d plans, failure %v", plans, err, len(tc.answers), tc.plans, tc.fails)
			}
		})
	}
}

func TestWaitEndsWithTheRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := wait(ctx, 6); !errors.Is(err, context.Canceled) {
		t.Errorf("wait = %v, want context.Canceled", err)
	}
}

// A server that is busy for a moment is still ready.
func TestPingWaitsForABusyServer(t *testing.T) {
	var asked atomic.Int32
	url := fakeServer(t, func(command []string) string {
		switch {
		case command[0] == "HELLO":
			return "*0\r\n"
		case asked.Add(1) == 1:
			return "-BUSY try again later\r\n"
		}
		return ":1\r\n"
	})
	opts, err := parseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{rdb: redis.NewClient(opts)}
	defer func() { _ = s.Close() }()
	if err := s.Ping(t.Context()); err != nil || asked.Load() != 2 {
		t.Errorf("Ping = %v after %d requests, want success after 2", err, asked.Load())
	}
}

// A fact that is verified between the search and the read of the facts it found
// comes with the verification that its score is for.
func TestSearchShowsFactsAsScored(t *testing.T) {
	now := time.Now().UTC()
	emb, err := domain.NewEmbedding("m", []float32{1, 0}, 2)
	if err != nil {
		t.Fatal(err)
	}
	f := domain.Fact{ID: uuid.New(), CompanyID: uuid.New(), Scope: domain.CompanyScope(), Status: domain.StatusActive, CreatedAt: now}
	attributes := string(attributesOf(f))
	f.LastVerifiedAt, f.LastVerifiedBy = &now, "ada"
	verified := string(encode(record{Fact: f}))
	bulk := func(text string) string { return fmt.Sprintf("$%d\r\n%s\r\n", len(text), text) }
	url := fakeServer(t, func(command []string) string {
		switch command[0] {
		case "HELLO":
			return "*0\r\n"
		case "VSIM":
			return "*3\r\n" + bulk(newestFirst(f)) + bulk("1") + bulk(attributes)
		}
		return bulk(verified)
	})
	opts, err := parseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{rdb: redis.NewClient(opts)}
	defer func() { _ = s.Close() }()
	q := store.SimilarInScopeQuery(f.CompanyID, f.Scope, emb, 0, 1)
	q.UnverifiedWeight = 0.5
	found, err := s.Search(t.Context(), q)
	if err != nil || len(found) != 1 {
		t.Fatalf("Search = %v, %v; want one fact", found, err)
	}
	if got := found[0]; got.VerificationWeight != 0.5 || got.Fact.LastVerifiedAt != nil || got.Fact.LastVerifiedBy != "" {
		t.Errorf("weight %v with a fact verified at %v by %q", got.VerificationWeight, got.Fact.LastVerifiedAt, got.Fact.LastVerifiedBy)
	}
}

func TestNamesBranch(t *testing.T) {
	for url, want := range map[string]bool{
		"redis://localhost:6379":               false,
		"redis://:token@localhost:6379":        false,
		"redis://main@localhost:6379":          false,
		"redis://main:token@localhost:6379":    false,
		"redis://default:token@localhost:6379": false, // what Tortoise takes for main
		"redis://default@localhost:6379":       true,  // sent as BRANCH.USE default
		"redis://try-1@localhost:6379":         true,
		"redis://try-1:token@localhost:6379":   true,
	} {
		if got := namesBranch(url); got != want {
			t.Errorf("namesBranch(%q) = %v, want %v", url, got, want)
		}
	}
}
