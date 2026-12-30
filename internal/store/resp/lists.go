package resp

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"
)

// lists keeps values in lists that are read in the order of their names. This is
// the only thing that servers do in different ways.
//
// A list is a prefix of keys that ends with "/", and names have no NUL.
type lists interface {
	// put adds a value to a list, or replaces the one with its name.
	put(ctx context.Context, p redis.Pipeliner, list, name string, value []byte)
	drop(ctx context.Context, p redis.Pipeliner, list, name string)
	// page is the command that reads r.
	page(r pageOf) []any
	// parse reads the answer to page. next is the start of the next page, or empty
	// on the last one.
	parse(r pageOf, reply any) (items []item, next string, err error)
}

// pageOf is what to read of a list at once.
type pageOf struct {
	list string
	// start is where to begin, or empty for the first value.
	start string
	// tag leaves out entries without it if the server can do that, so the caller
	// has to check it too. Empty reads all.
	tag string
	// limit is how many values are enough, at most maxPage. There can be more.
	limit int
}

// item is a value with its name in a list.
type item struct {
	name  string
	value []byte
}

// scannedKeys are lists in Tortoise, which can read keys in order. Each value is
// at the key list + name.
type scannedKeys struct{}

func (scannedKeys) put(ctx context.Context, p redis.Pipeliner, list, name string, value []byte) {
	p.Set(ctx, list+name, value, 0)
}

func (scannedKeys) drop(ctx context.Context, p redis.Pipeliner, list, name string) {
	p.Del(ctx, list+name)
}

func (scannedKeys) page(r pageOf) []any {
	args := []any{"KV.SCAN", "PREFIX", r.list, "LIMIT", r.limit}
	if r.start != "" {
		args = append(args, "START", r.start)
	}
	// Tortoise refuses other text, which no stored tag has.
	if r.tag != "" && utf8.ValidString(r.tag) {
		args = append(args, "WHERE", "tags", r.tag)
	}
	return args
}

// parse reads the key to go on from, if any, and a list of keys with their
// values and versions.
func (scannedKeys) parse(r pageOf, reply any) (items []item, next string, err error) {
	unexpected := fmt.Errorf("unexpected answer to KV.SCAN: %T", reply)
	page, ok := reply.([]any)
	if !ok || len(page) != 2 {
		return nil, "", unexpected
	}
	next, _ = page[0].(string) // nil on the last page
	rows, ok := page[1].([]any)
	if !ok {
		return nil, "", unexpected
	}
	for _, row := range rows {
		fields, ok := row.([]any)
		if !ok || len(fields) < 2 {
			return nil, "", unexpected
		}
		key, keyOK := fields[0].(string)
		value, valueOK := fields[1].(string)
		if !keyOK || !valueOK {
			return nil, "", unexpected
		}
		items = append(items, item{name: strings.TrimPrefix(key, r.list), value: []byte(value)})
	}
	return items, next, nil
}

// sortedSets are lists in Redis: sorted sets in which all scores are 0, so that
// their members sort as text. A member is a name, a NUL, and the value, so one
// command reads both.
type sortedSets struct{}

// sortedSetKey differs from list, which could be the key of a value.
func sortedSetKey(list string) string { return "punk/sorted/" + strings.TrimPrefix(list, "punk/") }

func (s sortedSets) put(ctx context.Context, p redis.Pipeliner, list, name string, value []byte) {
	s.drop(ctx, p, list, name)
	p.ZAdd(ctx, sortedSetKey(list), redis.Z{Member: name + "\x00" + string(value)})
}

// drop doesn't need the value, which another version of punkd could have
// encoded in another way.
func (sortedSets) drop(ctx context.Context, p redis.Pipeliner, list, name string) {
	p.ZRemRangeByLex(ctx, sortedSetKey(list), "["+name+"\x00", "("+name+"\x01")
}

// size is how many members to read. Redis can't look for a tag, so many of them may
// lack it.
func (sortedSets) size(r pageOf) int {
	if r.tag != "" {
		return maxPage
	}
	return r.limit
}

func (s sortedSets) page(r pageOf) []any {
	from := "-"
	if r.start != "" {
		from = "[" + r.start
	}
	return []any{"ZRANGE", sortedSetKey(r.list), from, "+", "BYLEX", "LIMIT", 0, s.size(r)}
}

func (s sortedSets) parse(r pageOf, reply any) (items []item, next string, err error) {
	rows, ok := reply.([]any)
	if !ok {
		return nil, "", fmt.Errorf("unexpected answer to ZRANGE: %T", reply)
	}
	for _, row := range rows {
		member, _ := row.(string)
		name, value, ok := strings.Cut(member, "\x00")
		if !ok {
			return nil, "", fmt.Errorf("unexpected member %q in a list", member)
		}
		items = append(items, item{name: name, value: []byte(value)})
	}
	if len(items) == s.size(r) {
		next = items[len(items)-1].name + "\x01"
	}
	return items, next, nil
}
