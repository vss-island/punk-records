// Package resp is a store.Store backed by a server that speaks the Redis
// protocol, RESP, and has its commands for vectors, such as Redis or Tortoise
// (ADR-0029).
package resp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
	"github.com/vss-island/punk-records/internal/store"
)

const (
	// maxPage is the most keys or search results that are read at
	// once, which is the limit of Tortoise.
	maxPage = 1000
	// spare is how many entries of a list are read beyond those needed, because
	// some may have expired. A second page would take longer, and be from a later
	// moment.
	spare = 50
	// maxBusyRetries is how often a request is sent again that the server was
	// too busy for. It has no effect until the server takes it.
	maxBusyRetries = 6
	// defaultReadTimeout leaves time for the first search of a large scope, for
	// which Tortoise reads the vectors from disk. RESP_URL can set read_timeout instead.
	defaultReadTimeout = 30 * time.Second
)

// Store keeps organizations and facts in a server that speaks RESP.
type Store struct {
	rdb   *redis.Client
	lists lists
	// onBranch is whether this is a Tortoise branch other than main. See RecordUses.
	onBranch bool
}

var _ store.Store = (*Store)(nil)

// The client logs lost connections. Without this it writes plain text between
// the JSON lines of punkd's log.
func init() { redis.SetLogger(clientLogger{}) }

type clientLogger struct{}

func (clientLogger) Printf(ctx context.Context, format string, v ...any) {
	slog.WarnContext(ctx, fmt.Sprintf(format, v...))
}

// New connects to the server at rawURL, such as redis://user:password@localhost:6379.
// For Tortoise, the user is a branch and the password a token.
// It fails if that server can't do what the store needs, or holds data that
// this version can't read.
func New(ctx context.Context, rawURL string) (*Store, error) {
	opts, err := parseURL(rawURL)
	if err != nil {
		return nil, err
	}
	s := &Store{rdb: redis.NewClient(opts)}
	if err := s.prepare(ctx, namesBranch(rawURL)); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// namesBranch reports whether a URL that parseURL took names a Tortoise branch
// other than main. With a password, Tortoise takes the user "default" for main,
// as Redis clients send it when they were given only a password.
func namesBranch(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	user := u.User.Username()
	if password, _ := u.User.Password(); password != "" && user == "default" {
		return false
	}
	return user != "" && user != "main"
}

// parseURL's errors leave the URL out, because it can hold a token.
func parseURL(rawURL string) (*redis.Options, error) {
	opts, err := redis.ParseURL(rawURL)
	if err != nil {
		return nil, errors.New("invalid RESP_URL: use redis://host:port, or rediss:// with TLS")
	}
	opts.Protocol = 2
	// Tortoise has neither command, and the store needs neither.
	opts.DisableIdentity = true
	opts.MaintNotificationsConfig = &maintnotifications.Config{Mode: maintnotifications.ModeDisabled}
	// The client would also repeat writes that got no answer, though they may
	// have been saved, and transactions on a new connection that watches nothing.
	opts.MaxRetries = -1
	opts.ContextTimeoutEnabled = true
	if opts.ReadTimeout == 0 {
		opts.ReadTimeout = defaultReadTimeout
	}
	// The client only sends the user along with a password. Without this, a
	// Tortoise branch without a token would be ignored, and main used instead.
	// Redis refuses the command, as it can't sign a user in without a password.
	if opts.Username != "" && opts.Password == "" {
		branch := opts.Username
		opts.Username = ""
		opts.OnConnect = func(ctx context.Context, cn *redis.Conn) error {
			return cn.Do(ctx, "BRANCH.USE", branch).Err()
		}
	}
	return opts, nil
}

// prepare checks the server and the format of what is stored there.
func (s *Store) prepare(ctx context.Context, onBranch bool) error {
	if err := s.Ping(ctx); err != nil {
		return fmt.Errorf("connect to the server at RESP_URL: %w", err)
	}
	if _, err := s.do(ctx, "VCARD", probeSet); err != nil {
		return fmt.Errorf("the server at RESP_URL has no vector sets; use Redis 8.2 or later, or Tortoise: %w", err)
	}
	s.lists = scannedKeys{}
	probe := pageOf{list: companyPrefix, tag: "probe", limit: 1}
	s.onBranch = onBranch
	if _, err := s.do(ctx, s.lists.page(probe)...); err != nil {
		s.lists = sortedSets{}
		s.onBranch = false // Redis has users, not branches
		if _, otherErr := s.do(ctx, s.lists.page(probe)...); otherErr != nil {
			return fmt.Errorf("the server at RESP_URL can't list facts in order: %w", errors.Join(err, otherErr))
		}
	}
	if _, err := s.do(ctx, "SET", formatKey, format, "NX"); err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("write to the server at RESP_URL: %w", err)
	}
	stored, err := s.do(ctx, "GET", formatKey)
	if err != nil {
		return fmt.Errorf("read the format of the stored facts: %w", err)
	}
	if stored != format {
		return fmt.Errorf("the facts at RESP_URL are stored in format %q, and this punkd only reads %q; run the version of punkd that wrote them", stored, format)
	}
	if !s.onBranch {
		if _, err := s.do(ctx, "SET", usedSinceKey, encode(time.Now().UTC()), "NX"); err != nil && !errors.Is(err, redis.Nil) {
			return fmt.Errorf("write to the server at RESP_URL: %w", err)
		}
	}
	// Redis reads the options of a search only if the set exists, and its first
	// versions with vector sets lack some.
	vector := []byte{0, 0, 0x80, 0x3f} // 1 as a float32
	if _, err := s.do(ctx, vectorAdd(probeSet, vector, "probe", []byte("{}"))...); err != nil {
		return fmt.Errorf("store a vector at RESP_URL: %w", err)
	}
	if _, err := s.do(ctx, vectorSearch(probeSet, "FP32", vector, 1, "1 == 1")...); err != nil {
		return fmt.Errorf("the server at RESP_URL can't search as the store needs; use Redis 8.2 or later, or Tortoise: %w", err)
	}
	return nil
}

// do runs one command, again if the server is too busy.
func (s *Store) do(ctx context.Context, args ...any) (reply any, err error) {
	err = retryBusy(ctx, func() (err error) {
		reply, err = s.rdb.Do(ctx, args...).Result()
		return err
	})
	return reply, err
}

// Close closes the connections to the server.
func (s *Store) Close() error { return s.rdb.Close() }

// Ping checks that the server answers, and lets this client read. A plain PING
// would succeed even if a Tortoise branch is gone.
func (s *Store) Ping(ctx context.Context) error {
	_, err := s.do(ctx, "EXISTS", formatKey)
	return err
}

// getter is a client, or a transaction on one connection.
type getter interface {
	Get(ctx context.Context, key string) *redis.StringCmd
}

// load reads the JSON value at key. It returns nil if there is none.
func load[T any](ctx context.Context, from getter, key string) (*T, error) {
	var raw []byte
	err := retryBusy(ctx, func() (err error) {
		raw, err = from.Get(ctx, key).Bytes()
		return err
	})
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decode[T](key, raw)
}

// loadAll reads the JSON values at keys, nil where there is none. Each is read
// by itself, as together they could be larger than one answer may be.
func loadAll[T any](ctx context.Context, s *Store, keys []string) ([]*T, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	var cmds []redis.Cmder
	err := retryBusy(ctx, func() (err error) {
		cmds, err = s.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
			for _, key := range keys {
				p.Get(ctx, key)
			}
			return nil
		})
		// The error is that of the first command that failed, so a missing key
		// can hide a real one behind it.
		return firstError(cmds, err)
	})
	if err != nil {
		return nil, err
	}
	out := make([]*T, len(keys))
	for i, cmd := range cmds {
		raw, err := cmd.(*redis.StringCmd).Bytes()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if out[i], err = decode[T](keys[i], raw); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func decode[T any](key string, raw []byte) (*T, error) {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("decode %q: %w", key, err)
	}
	return &v, nil
}

// encode never fails for the types this package stores: whatever a caller can
// make unencodable, such as metadata, is checked before.
func encode(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("resp: encode %T: %v", v, err))
	}
	return raw
}

// firstError returns the first error that is more than a missing key, one from
// the server being too busy before any other. err is that of the whole pipeline.
func firstError(cmds []redis.Cmder, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, redis.Nil) {
		err = nil
	}
	for _, cmd := range cmds {
		cmdErr := cmd.Err()
		if isBusy(cmdErr) {
			return cmdErr
		}
		if err == nil && !errors.Is(cmdErr, redis.Nil) {
			err = cmdErr
		}
	}
	return err
}

// isBusy reports whether the server refused a command only for now. Redis is
// also LOADING its data for a while after it starts.
func isBusy(err error) bool {
	return err != nil && (redis.HasErrorPrefix(err, "BUSY") || redis.HasErrorPrefix(err, "LOADING"))
}

// retryBusy runs do until the server is not too busy for it, a few times at most.
func retryBusy(ctx context.Context, do func() error) error {
	for attempt := 0; ; attempt++ {
		err := do()
		if !isBusy(err) || attempt == maxBusyRetries {
			return err
		}
		if waitErr := wait(ctx, attempt); waitErr != nil {
			return errors.Join(err, waitErr)
		}
	}
}

// wait sleeps for longer the more attempts there were, up to about a second.
func wait(ctx context.Context, attempt int) error {
	longest := 20 * time.Millisecond << min(attempt, 6)
	timer := time.NewTimer(longest/2 + rand.N(longest/2))
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// change queues what a transaction writes.
type change func(p redis.Pipeliner)

// update makes the changes that plan returns, all or none. If a key that plan
// watched has changed by then, it starts again, so plan must watch each key
// before it reads it. Another writer got through each time, so this ends.
func (s *Store) update(ctx context.Context, plan func(tx *redis.Tx) (change, error)) error {
	for conflicts := 0; ; conflicts++ {
		err := retryBusy(ctx, func() error {
			return s.rdb.Watch(ctx, func(tx *redis.Tx) error {
				write, err := plan(tx)
				if err != nil {
					return err
				}
				cmds, err := tx.TxPipelined(ctx, func(p redis.Pipeliner) error {
					write(p)
					return nil
				})
				return firstError(cmds, err)
			})
		})
		if !errors.Is(err, redis.TxFailedErr) {
			return err
		}
		if err := wait(ctx, min(conflicts, 2)); err != nil {
			return err
		}
	}
}

// watched reads the JSON value at key, which must not change until the
// transaction is done.
func watched[T any](ctx context.Context, tx *redis.Tx, key string) (*T, error) {
	if err := tx.Watch(ctx, key).Err(); err != nil {
		return nil, err
	}
	// Not load, which tries again if the server is busy: update does.
	raw, err := tx.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decode[T](key, raw)
}

// scan calls each with the items of a list, in the order of their names, until it
// returns false or there are no more. r is the first page to read. Items beyond it
// are read later than those before them.
func (s *Store) scan(ctx context.Context, r pageOf, each func(item) (bool, error)) error {
	for {
		reply, err := s.do(ctx, s.lists.page(r)...)
		if err != nil {
			return err
		}
		items, next, err := s.lists.parse(r, reply)
		if err != nil {
			return err
		}
		for _, it := range items {
			if more, err := each(it); err != nil || !more {
				return err
			}
		}
		if next == "" {
			return nil
		}
		// The first page was too small, so there may be much to go through.
		r.start, r.limit = next, maxPage
	}
}

// readAll reads several things at one moment.
func (s *Store) readAll(ctx context.Context, commands [][]any) ([]any, error) {
	// Redis serves others during a search, but not during one in a transaction.
	if len(commands) == 1 {
		reply, err := s.do(ctx, commands[0]...)
		return []any{reply}, err
	}
	var cmds []redis.Cmder
	err := retryBusy(ctx, func() (err error) {
		cmds, err = s.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
			for _, args := range commands {
				p.Do(ctx, args...)
			}
			return nil
		})
		return firstError(cmds, err)
	})
	if err != nil {
		return nil, err
	}
	replies := make([]any, 0, len(commands))
	for _, cmd := range cmds {
		reply, err := cmd.(*redis.Cmd).Result()
		if err != nil {
			return nil, err
		}
		replies = append(replies, reply)
	}
	return replies, nil
}
