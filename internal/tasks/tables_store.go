// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// A table is kept outside the plan, in parts of partRows rows, each one gzipped and sealed: a table
// can have 50,000 rows, and a plan and a run are read and written whole. Memory holds two parts.

// tablesDir holds a folder for each table a plan read or worked out.
const tablesDir = "tables"

// partRows is how many rows a part has.
const partRows = 500

// rowOf is a thing of a list, with the number of its row and why it cannot be used, when it
// cannot.
type rowOf struct {
	both
	n   int
	why *i18n.Msg
}

// rowSet is a list a step works on. Things next to each other are cheap to get.
type rowSet interface {
	Len() int
	At(i int) (rowOf, error)
}

// memRows is a list in memory.
type memRows []both

func (m memRows) Len() int                { return len(m) }
func (m memRows) At(i int) (rowOf, error) { return rowOf{both: m[i], n: i + 1}, nil }

// someRows are the things of a list at the places in at.
type someRows struct {
	rowSet
	at []int
}

func (s someRows) Len() int                { return len(s.at) }
func (s someRows) At(i int) (rowOf, error) { return s.rowSet.At(s.at[i]) }

// eachRow visits the things of the list in order.
func eachRow(rs rowSet, visit func(i int, x rowOf) error) error {
	for i := range rs.Len() {
		x, err := rs.At(i)
		if err != nil {
			return err
		}
		if err := visit(i, x); err != nil {
			return err
		}
	}
	return nil
}

// inMemory is the whole list, when it is short enough for one.
func inMemory(rs rowSet) ([]both, error) {
	if m, ok := rs.(memRows); ok {
		return m, nil
	}
	if rs.Len() > contract.MaxOwnThings {
		return nil, whyNot(tooManyMsg(rs.Len()))
	}
	out := make([]both, 0, rs.Len())
	err := eachRow(rs, func(_ int, x rowOf) error {
		if x.why != nil {
			return whyNot(rowMsg(x.n, *x.why))
		}
		out = append(out, x.both)
		return nil
	})
	return out, err
}

// rowMsg is why a row cannot be read. SaysValue knows its text and those that quote no cell.
func rowMsg(n int, why i18n.Msg) i18n.Msg {
	return i18n.F("Row %s: %s", i18n.V(strconv.Itoa(n)), why)
}

// tableFiles is where the parts of tables are: the store, or memory where nothing is kept.
type tableFiles interface {
	write(id, name string, v any) error
	read(id, name string, v any) error
	drop(id string)
}

// keptRow is a row in a part. In a table read from a source, Real has the values as the source gave
// them, by the keys of the columns, and Raw the numbers a workbook stores for them.
type keptRow struct {
	N int `json:"n"`
	Pair
	Raw map[string]string `json:"raw,omitempty"`
	Why *i18n.Msg         `json:"why,omitempty"`
}

// tableHead is what is known of a table besides its rows.
type tableHead struct {
	Count int `json:"count"`
	// Columns read the values of a table from a source. A table a step worked out has none.
	Columns []*tableColumn `json:"columns,omitempty"`
	// ID is the column that names a row, and Twice the names more than one row has.
	ID    string          `json:"id,omitempty"`
	Twice map[string]bool `json:"twice,omitempty"`
}

// keptTable is a table that can be read.
type keptTable struct {
	files tableFiles
	id    string
	head  tableHead

	mu sync.Mutex
	// parts are the parts read last, the newest first.
	parts []tablePart
}

type tablePart struct {
	n    int
	rows []rowOf
}

func openTable(files tableFiles, id string) (*keptTable, error) {
	t := &keptTable{files: files, id: id}
	return t, files.read(id, "head", &t.head)
}

func (t *keptTable) Len() int { return t.head.Count }

func (t *keptTable) At(i int) (rowOf, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := i / partRows
	at := slices.IndexFunc(t.parts, func(p tablePart) bool { return p.n == n })
	if at < 0 {
		var kept []keptRow
		if err := t.files.read(t.id, strconv.Itoa(n), &kept); err != nil {
			return rowOf{}, err
		}
		p := tablePart{n: n, rows: make([]rowOf, len(kept))}
		for j, k := range kept {
			p.rows[j] = t.head.row(k)
		}
		t.parts = append([]tablePart{p}, t.parts[:min(1, len(t.parts))]...)
		at = 0
	}
	p := t.parts[at]
	if i%partRows >= len(p.rows) {
		return rowOf{}, errors.New("the table is shorter than it was")
	}
	if at > 0 {
		t.parts[0], t.parts[at] = t.parts[at], t.parts[0]
	}
	return p.rows[i%partRows], nil
}

// row is a kept row with its values as the columns take them.
func (h *tableHead) row(k keptRow) rowOf {
	out := rowOf{both: k.Pair.both(), n: k.N, why: k.Why}
	if len(h.Columns) == 0 {
		return out
	}
	from, _ := out.real.(map[string]any)
	real, seen := make(map[string]any, len(h.Columns)), make(map[string]any, len(h.Columns))
	for _, c := range h.Columns {
		x := both{from[c.Key], fieldOf(out.seen, c.Key)}
		same := !x.hides()
		v, why := c.value(x.real, k.Raw[c.Key])
		if why == nil && c.Required && empty(v) && v != false && v != float64(0) {
			why = note(i18n.F("There is nothing for %s.", i18n.V(c.Label)))
		}
		if why != nil && out.why == nil {
			out.why = why
		}
		real[c.Key], seen[c.Key] = v, x.seen
		if same {
			seen[c.Key] = v
		}
	}
	out.both = both{real, seen}
	if k := foldKey(real[h.ID]); h.ID != "" && h.Twice[k] && out.why == nil {
		out.why = note(i18n.F("Several rows have the same %s, so it is not clear which one counts.", i18n.V(h.label(h.ID))))
	}
	return out
}

func (h *tableHead) label(key string) string {
	for _, c := range h.Columns {
		if c.Key == key {
			return c.Label
		}
	}
	return key
}

// tableWriter puts rows into a new table.
type tableWriter struct {
	t    *keptTable
	rows []keptRow
	ids  map[string]bool
}

func newTable(files tableFiles, head tableHead) *tableWriter {
	return &tableWriter{t: &keptTable{files: files, id: newID(), head: head}, ids: map[string]bool{}}
}

func (w *tableWriter) add(k keptRow) error {
	h := &w.t.head
	if m, ok := k.Real.(map[string]any); ok && h.ID != "" {
		if id := foldKey(m[h.ID]); id != "" && w.ids[id] {
			if h.Twice == nil {
				h.Twice = map[string]bool{}
			}
			h.Twice[id] = true
		} else {
			w.ids[id] = true
		}
	}
	for _, c := range h.Columns {
		if m, ok := k.Real.(map[string]any); ok {
			c.learn(m[c.Key], k.Raw[c.Key])
		}
	}
	w.rows = append(w.rows, k)
	h.Count++
	if len(w.rows) == partRows {
		return w.flush()
	}
	return nil
}

// put adds a thing as it is.
func (w *tableWriter) put(x rowOf) error {
	return w.add(keptRow{N: x.n, Pair: *keepPair(x.both), Why: x.why})
}

func (w *tableWriter) flush() error {
	if len(w.rows) == 0 {
		return nil
	}
	n := (w.t.head.Count - 1) / partRows
	err := w.t.files.write(w.t.id, strconv.Itoa(n), w.rows)
	w.rows = nil
	return err
}

// done ends the table. Without it, or when it fails, the table is to be dropped.
func (w *tableWriter) done() (*keptTable, error) {
	if err := w.flush(); err != nil {
		return nil, err
	}
	w.ids = nil
	return w.t, w.t.files.write(w.t.id, "head", w.t.head)
}

func (w *tableWriter) drop() { w.t.files.drop(w.t.id) }

func zipped(v any) ([]byte, error) {
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	if err := json.NewEncoder(z).Encode(v); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func unzipped(b []byte, v any) error {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// memFiles keeps tables in memory, for a plan that keeps nothing.
type memFiles struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (f *memFiles) write(id, name string, v any) error {
	b, err := zipped(v)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil {
		f.m = map[string][]byte{}
	}
	f.m[id+"/"+name] = b
	return nil
}

func (f *memFiles) read(id, name string, v any) error {
	f.mu.Lock()
	b, ok := f.m[id+"/"+name]
	f.mu.Unlock()
	if !ok {
		return fmt.Errorf("table %q: %w", id, ErrNotFound)
	}
	return unzipped(b, v)
}

func (f *memFiles) drop(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.m {
		if strings.HasPrefix(k, id+"/") {
			delete(f.m, k)
		}
	}
}

// diskFiles keeps tables in the store.
type diskFiles struct{ s *Store }

var tableID = regexp.MustCompile(`^[a-f0-9]{16}$`)

func (f diskFiles) dir(id string) string {
	return filepath.Join(f.s.State, Dir, tablesDir, id)
}

func tableSeal(id, name string) string { return "incentru-task-table:" + id + "/" + name }

func (f diskFiles) write(id, name string, v any) error {
	if !tableID.MatchString(id) {
		return fmt.Errorf("bad table id %q", id)
	}
	b, err := zipped(v)
	if err != nil {
		return err
	}
	ref, err := f.s.Env.Put(tableSeal(id, name), string(b))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(f.dir(id), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(f.dir(id), name), []byte(ref), 0o600)
}

func (f diskFiles) read(id, name string, v any) error {
	if !tableID.MatchString(id) {
		return fmt.Errorf("table %q: %w", id, ErrNotFound)
	}
	b, err := os.ReadFile(filepath.Join(f.dir(id), name))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("table %q: %w", id, ErrNotFound)
	}
	if err != nil {
		return err
	}
	sealed, plain, err := f.s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return err
	}
	if sealed != tableSeal(id, name) {
		return errors.New("the file belongs elsewhere")
	}
	return unzipped([]byte(plain), v)
}

func (f diskFiles) drop(id string) {
	if tableID.MatchString(id) {
		_ = os.RemoveAll(f.dir(id))
	}
}

// dropOldTables removes the tables no run in used has, once no plan can need them any more.
func (s *Store) dropOldTables(used map[string]bool, now time.Time) {
	dirs, err := os.ReadDir(filepath.Join(s.State, Dir, tablesDir))
	if err != nil {
		return
	}
	for _, d := range dirs {
		if fi, err := d.Info(); err == nil && !used[d.Name()] && now.Sub(fi.ModTime()) >= checksKept {
			diskFiles{s}.drop(d.Name())
		}
	}
}

// openTables are the tables of a plan, shared by the plans of its things.
type openTables struct {
	files tableFiles
	mu    sync.Mutex
	m     map[string]*keptTable
}

func newOpenTables(s *Store) *openTables {
	t := &openTables{files: &memFiles{}, m: map[string]*keptTable{}}
	if s != nil && s.Env != nil {
		t.files = diskFiles{s}
	}
	return t
}

func (o *openTables) add(t *keptTable) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.m[t.id] = t
}

func (o *openTables) table(id string) (*keptTable, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if t := o.m[id]; t != nil {
		return t, nil
	}
	t, err := openTable(o.files, id)
	if err == nil {
		o.m[id] = t
	}
	return t, err
}

// dropTables removes the tables of the plan. What the plan does with each thing stays.
func (p *Plan) dropTables() {
	if p.open == nil {
		p.open = newOpenTables(p.store)
	}
	for _, id := range p.tableIDs() {
		p.open.files.drop(id)
	}
}

func (p *Plan) tableIDs() []string {
	var out []string
	for _, t := range p.Tables {
		out = append(out, t.ID)
	}
	for _, s := range p.Systems {
		if s.Table != "" {
			out = append(out, s.Table)
		}
		for _, name := range slices.Sorted(maps.Keys(s.Tables)) {
			out = append(out, s.Tables[name])
		}
	}
	return out
}
