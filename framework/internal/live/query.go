package live

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"sync"
)

// Reads is what a live function read while it ran: tables, and the keys it
// named.
type Reads struct {
	mu     sync.Mutex
	tables map[string]bool
	keys   map[string]bool
	all    bool // read something the engine cannot track, so every change calls it again
}

type readsKey struct{}

func newReads() *Reads { return &Reads{tables: map[string]bool{}, keys: map[string]bool{}} }

func readsOf(ctx context.Context) *Reads {
	r, _ := ctx.Value(readsKey{}).(*Reads)
	return r
}

func (r *Reads) reads(tables map[string]bool) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.all {
		return true
	}
	for t := range r.tables {
		if tables[t] {
			return true
		}
	}
	return false
}

func (r *Reads) watches(keys map[string]bool) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.keys {
		if keys[k] {
			return true
		}
	}
	return false
}

// Watch records that the live function running in ctx depends on keys:
// Changed with one of them calls it again. Outside a live function it does
// nothing.
func Watch(ctx context.Context, keys ...string) {
	r := readsOf(ctx)
	if r == nil {
		return
	}
	r.mu.Lock()
	for _, k := range keys {
		r.keys[k] = true
	}
	r.mu.Unlock()
}

// Query runs a SELECT on db and returns each row as a JSON object, keyed by
// column name in the order the query gives them. In a live function, it
// records the tables the query reads, so a write to one calls the function
// again.
func Query(ctx context.Context, db *sql.DB, query string, args []any) ([]json.RawMessage, error) {
	if r := readsOf(ctx); r != nil {
		tables, all := tablesRead(ctx, db, query, args)
		r.mu.Lock()
		for t := range tables {
			r.tables[t] = true
		}
		r.all = r.all || all
		r.mu.Unlock()
	}
	return rowsJSON(ctx, db, query, args)
}

// tablesRead finds which tables a query reads. EXPLAIN lists the b-trees a
// statement opens by root page; sqlite_schema maps a root page to its
// table, and an index's to the table it indexes. This sees through joins,
// views, and subqueries. A query that opens something it cannot name, such
// as a virtual table, counts as reading everything.
func tablesRead(ctx context.Context, db *sql.DB, query string, args []any) (map[string]bool, bool) {
	rows, err := db.QueryContext(ctx, "EXPLAIN "+query, args...)
	if err != nil {
		// The query itself will fail and report why; until it is fixed, any
		// change might be the one that fixes it.
		return nil, true
	}
	defer rows.Close()
	var pages []int64
	for rows.Next() {
		var addr, p1, p2, p3, p5 int64
		var opcode string
		var p4, comment any
		if err := rows.Scan(&addr, &opcode, &p1, &p2, &p3, &p4, &p5, &comment); err != nil {
			return nil, true
		}
		switch opcode {
		case "OpenRead", "ReopenIdx":
			if p3 != 0 { // a database other than main, such as temp
				return nil, true
			}
			pages = append(pages, p2)
		case "VOpen":
			return nil, true
		}
	}
	if rows.Err() != nil {
		return nil, true
	}
	byPage := map[int64]string{}
	schema, err := db.QueryContext(ctx, "SELECT rootpage, tbl_name FROM sqlite_schema WHERE rootpage > 0")
	if err != nil {
		return nil, true
	}
	defer schema.Close()
	for schema.Next() {
		var page int64
		var table string
		if err := schema.Scan(&page, &table); err != nil {
			return nil, true
		}
		byPage[page] = table
	}
	tables := map[string]bool{}
	for _, p := range pages {
		t, ok := byPage[p]
		if !ok {
			return nil, true
		}
		tables[t] = true
	}
	return tables, false
}

func rowsJSON(ctx context.Context, db *sql.DB, query string, args []any) ([]json.RawMessage, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	keys := make([][]byte, len(cols))
	for i, c := range cols {
		k, _ := json.Marshal(c)
		keys[i] = k
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	out := []json.RawMessage{}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		var b bytes.Buffer
		b.WriteByte('{')
		for i, v := range vals {
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(keys[i])
			b.WriteByte(':')
			enc, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}
			b.Write(enc)
		}
		b.WriteByte('}')
		out = append(out, b.Bytes())
	}
	return out, rows.Err()
}

func isNilSlice(v any) bool {
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Slice && rv.IsNil()
}
