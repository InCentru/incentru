// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package files

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/masking"
)

const (
	// maxUnzipped is the most an Excel workbook may take once unpacked. It is unpacked in memory.
	maxUnzipped = 128 << 20
	// profiled is how many columns are profiled together, so that every row of a part counts, and
	// counted how many have their different values counted together.
	profiled = 20
	counted  = 16
	// PlainColumn is the column of a text without columns.
	PlainColumn = "line"
)

// Options say how a file is read and whose it is.
type Options struct {
	// Replace names a file to remove only once the new one has been read.
	Replace string
	// NoHeader says the first row holds data. Without it, a first row with an email address, a phone
	// number or the like in it counts as data too.
	NoHeader bool
	By       string
	Origin   *Origin
}

// Add reads the file called name from r and keeps it. Its name gives the format: .csv, .tsv, .xlsx,
// .xlsm, .json, .jsonl or .txt. A file over a limit is refused whole.
func (s *Store) Add(ctx context.Context, name string, r io.Reader, o Options) (File, error) {
	ctx, job := doing.Start(ctx, s.State, doing.Work{Kind: doing.File})
	defer job.End()

	w := s.newWriter(File{By: o.By, Origin: o.Origin})
	w.job, w.ctx = job, ctx
	limited := &limitReader{r: r, left: MaxBytes}
	err := w.read(ctx, fileName(name), limited, o.NoHeader)
	if limited.left < 0 {
		err = refuse("%s is larger than %d MB, which is the most a file may have.", fileName(name), MaxBytes>>20)
	}
	if err != nil {
		_ = s.drop1(w.f.ID)
		var said *connector.Error
		if errors.As(err, &said) {
			return File{}, &InputError{said.Message}
		}
		return File{}, err
	}
	return w.done(fileName(name), o.Replace)
}

// Made is a list to keep as a new file.
type Made struct {
	Name string
	// Columns keep what is known of their values from the file they come from. Different and Empty are
	// counted again.
	Columns []Column
	By      string
	// Of is the file the rows come from: its values stay masked as they are there.
	Of File
}

// Create keeps the rows that each gives as a new file.
func (s *Store) Create(m Made, rows func(add func(cells []string) error) error) (File, error) {
	f := File{By: m.By, ByAI: true, Shown: slices.Clone(m.Of.Shown), Flows: slices.Clone(m.Of.Flows)}
	if m.Of.Origin != nil {
		f.Origin = &Origin{Conn: m.Of.Origin.Conn}
	}
	w := s.newWriter(f)
	w.given = true
	name := fileName(m.Name)
	cols := slices.Clone(m.Columns)
	for i := range cols {
		cols[i].Empty, cols[i].Different = 0, 0
	}
	w.start(strings.TrimSuffix(name, filepath.Ext(name)))
	w.sheet().Columns = cols
	n := 0
	err := rows(func(cells []string) error {
		n++
		return w.row(Row{N: n + 1, Cells: cells})
	})
	if err == nil {
		err = w.end()
	}
	if err != nil {
		_ = s.drop1(w.f.ID)
		return File{}, err
	}
	return w.done(name, "")
}

func (s *Store) drop1(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drop(id)
}

type limitReader struct {
	r    io.Reader
	left int64
}

func (l *limitReader) Read(b []byte) (int, error) {
	if l.left < 0 {
		return 0, errors.New("too large")
	}
	n, err := l.r.Read(b)
	if l.left -= int64(n); l.left < 0 {
		return 0, errors.New("too large")
	}
	return n, err
}

// writer puts the rows of a file into parts as they are read.
type writer struct {
	job   *doing.Job
	ctx   context.Context // nil when the rows come from this program
	s     *Store
	f     File
	rows  []Row
	total int
	looks []looks
	// given says what the columns hold is known already.
	given bool
}

type looks struct{ filled, numbers, dates int }

func (s *Store) newWriter(f File) *writer {
	f.ID = newID()
	return &writer{s: s, f: f}
}

func (w *writer) sheet() *Sheet { return &w.f.Sheets[len(w.f.Sheets)-1] }

func (w *writer) start(name string) {
	if name = cleanName(name); tells(name) {
		name = fmt.Sprintf("Sheet %d", len(w.f.Sheets)+1)
	}
	w.f.Sheets = append(w.f.Sheets, Sheet{Name: name})
	w.looks = nil
}

// column adds a column and returns where it stands.
func (w *writer) column(name string) (int, error) {
	sh := w.sheet()
	if len(sh.Columns) >= MaxColumns {
		return 0, refuse("The file has more than %d columns, which is the most a file may have.", MaxColumns)
	}
	if name = cleanName(name); name == "" || masking.IsValue(name) {
		name = fmt.Sprintf("Column %d", len(sh.Columns)+1)
	}
	free := name
	for n := 2; sh.Column(free) >= 0; n++ {
		free = fmt.Sprintf("%s (%d)", name, n)
	}
	sh.Columns = append(sh.Columns, Column{Name: free})
	return len(sh.Columns) - 1, nil
}

func (w *writer) row(r Row) error {
	if w.ctx != nil && w.ctx.Err() != nil {
		return context.Cause(w.ctx)
	}
	if w.total++; w.total > MaxRows {
		return refuse("The file has more than %d rows, which is the most a file may have.", MaxRows)
	}
	w.sheet().Rows++
	if w.rows = append(w.rows, r); len(w.rows) == PartRows {
		return w.flush()
	}
	return nil
}

func (w *writer) flush() error {
	w.job.Progress(w.total, 0)
	if len(w.rows) == 0 {
		return nil
	}
	sh := w.sheet()
	for len(w.looks) < len(sh.Columns) {
		w.looks = append(w.looks, looks{})
	}
	for from := 0; from < len(sh.Columns); from += profiled {
		cols := sh.Columns[from:min(from+profiled, len(sh.Columns))]
		sample := make([]any, len(w.rows))
		for i, r := range w.rows {
			row := make(map[string]any, len(cols))
			for c := range cols {
				cell := r.Cell(from + c)
				row[cols[c].Name] = cell
				if cell != "" {
					w.looks[from+c].add(cell)
				}
			}
			sample[i] = row
		}
		if w.given {
			continue
		}
		found := masking.ProfileResult(sample)
		for c := range cols {
			cols[c].Profile = cols[c].Profile.Add(found[strings.ToLower(cols[c].Name)])
		}
	}
	err := w.s.write(w.f.ID, partName(len(w.f.Sheets)-1, (sh.Rows-1)/PartRows), w.rows)
	w.rows = w.rows[:0]
	return err
}

var (
	numberRE = regexp.MustCompile(`^[-+]?[0-9][0-9 .,]*$`)
	dateRE   = regexp.MustCompile(`^(?:\d{4}[-./]\d{1,2}[-./]\d{1,2}|\d{1,2}[-./]\d{1,2}[-./]\d{2,4})(?:[T ].*)?$`)
)

func (l *looks) add(cell string) {
	l.filled++
	switch {
	case dateRE.MatchString(cell):
		l.dates++
	case numberRE.MatchString(cell):
		l.numbers++
	}
}

func (l looks) word() string {
	switch most := func(n int) bool { return n > 0 && n*10 >= l.filled*9 }; {
	case most(l.dates):
		return LooksDate
	case most(l.numbers):
		return LooksNumber
	}
	return ""
}

// end closes the sheet: it counts each column's empty cells and different values, some columns at a
// time, so that the memory it takes doesn't grow with the file.
func (w *writer) end() error {
	if err := w.flush(); err != nil {
		return err
	}
	at := len(w.f.Sheets) - 1
	sh := w.sheet()
	for i := range w.looks {
		sh.Columns[i].Looks = w.looks[i].word()
		sh.Columns[i].Empty = sh.Rows - w.looks[i].filled
	}
	seed := maphash.MakeSeed()
	for from := 0; from < len(sh.Columns); from += counted {
		cols := sh.Columns[from:min(from+counted, len(sh.Columns))]
		seen := make([]map[uint64]struct{}, len(cols))
		for c := range seen {
			seen[c] = map[uint64]struct{}{}
		}
		err := w.s.Rows(w.f, at, func(part []Row) error {
			for _, r := range part {
				for c := range cols {
					if cell := r.Cell(from + c); cell != "" {
						seen[c][maphash.String(seed, cell)] = struct{}{}
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		for c := range cols {
			cols[c].Different = len(seen[c])
		}
	}
	return nil
}

// done keeps the file under a name no other file has.
func (w *writer) done(name, replace string) (File, error) {
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	all, err := w.s.list()
	if err != nil {
		return File{}, err
	}
	if w.ctx != nil && w.ctx.Err() != nil {
		_ = w.s.drop(w.f.ID)
		return File{}, context.Cause(w.ctx)
	}
	var old string
	if replace != "" {
		if i := slices.IndexFunc(all, func(f File) bool { return f.ID == replace || strings.EqualFold(f.Name, replace) }); i >= 0 {
			old = all[i].ID
			all = slices.Delete(all, i, i+1)
		}
	}
	w.f.Name = free(name, all)
	w.f.Added = w.s.now().UTC()
	w.f.Expires = w.f.Added.Add(Keep)
	if err := w.s.write(w.f.ID, headName, w.f); err != nil {
		_ = w.s.drop(w.f.ID)
		return File{}, err
	}
	if old != "" {
		if err := w.s.drop(old); err != nil {
			_ = w.s.drop(w.f.ID)
			return File{}, err
		}
	}
	return w.f, nil
}

// holdsData says the first row of a table has a value in it that no column is named by.
func holdsData(first []string) bool {
	return slices.ContainsFunc(first, masking.IsValue)
}

func (w *writer) read(ctx context.Context, name string, r io.Reader, noHeader bool) error {
	var err error
	switch ext := strings.ToLower(filepath.Ext(name)); ext {
	case ".csv", ".tsv", ".xlsx", ".xlsm":
		err = w.table(ctx, name, r, noHeader)
	case ".json", ".jsonl", ".ndjson":
		err = w.json(ctx, strings.TrimSuffix(name, filepath.Ext(name)), connector.PlainReader(r))
	case ".txt":
		b := connector.PlainReader(r)
		if separated(b) {
			err = w.table(ctx, strings.TrimSuffix(name, filepath.Ext(name))+".csv", b, noHeader)
		} else {
			err = w.lines(ctx, strings.TrimSuffix(name, filepath.Ext(name)), b)
		}
	default:
		return refuse("%s is in a format incentru doesn't read. Give a .csv, .tsv, .xlsx, .xlsm, .json or .txt file.", name)
	}
	if err != nil {
		return err
	}
	if w.total == 0 {
		return refuse("%s has no rows.", name)
	}
	return nil
}

// table reads a spreadsheet.
func (w *writer) table(ctx context.Context, name string, r io.Reader, noHeader bool) error {
	asked, data := false, false
	o := connector.SheetOptions{MaxUnzipped: maxUnzipped, NoHeader: func(first []string) bool {
		asked, data = true, noHeader || holdsData(first)
		return data
	}}
	open := false
	var at map[string]int // where each column of the sheet in hand stands
	err := connector.StreamSheets(ctx, name, r, o, func(part map[string]any) error {
		if !open {
			sheet, _ := part["sheet"].(string)
			w.start(sheet)
			w.sheet().NoHeader = asked && data
			at, open, asked, data = map[string]int{}, true, false, false
		}
		names, _ := part["columns"].([]any)
		for _, x := range names {
			if n, _ := x.(string); n != "" {
				if _, there := at[n]; !there {
					i, err := w.column(n)
					if err != nil {
						return err
					}
					at[n] = i
				}
			}
		}
		if part[connector.Date1904Key] == true {
			w.sheet().Date1904 = true
		}
		rows, _ := part["rows"].([]any)
		for _, x := range rows {
			m, _ := x.(map[string]any)
			values, _ := m["values"].(map[string]any)
			stored, _ := m[connector.StoredKey].(map[string]any)
			n, _ := m["row"].(int)
			out := Row{N: n, Cells: make([]string, len(w.sheet().Columns))}
			for k, v := range values {
				if i, ok := at[k]; ok {
					out.Cells[i], _ = v.(string)
				}
			}
			for k, v := range stored {
				if i, ok := at[k]; ok && v != out.Cells[i] {
					if out.Stored == nil {
						out.Stored = make([]string, len(out.Cells))
					}
					out.Stored[i], _ = v.(string)
				}
			}
			if err := w.row(out); err != nil {
				return err
			}
		}
		if part["more"] != true {
			open = false
			return w.end()
		}
		return nil
	})
	// The workbook's empty sheets hold nothing to ask for. The others keep their place, which names
	// their parts, so only those at the end are left out.
	for len(w.f.Sheets) > 1 && w.sheet().Rows == 0 {
		w.f.Sheets = w.f.Sheets[:len(w.f.Sheets)-1]
	}
	return err
}

// separated says the first lines of a text have the same number of the same separator.
func separated(b *bufio.Reader) bool {
	head, err := b.Peek(8 << 10)
	lines := strings.Split(string(head), "\n")
	if err == nil { // the last line is cut
		lines = lines[:len(lines)-1]
	}
	lines = slices.DeleteFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "" })
	lines = lines[:min(len(lines), 5)]
	if len(lines) < 2 {
		return false
	}
	for _, sep := range []string{"\t", ";", ","} {
		n := strings.Count(lines[0], sep)
		if n > 0 && !slices.ContainsFunc(lines, func(l string) bool { return strings.Count(l, sep) != n }) {
			return true
		}
	}
	return false
}

// lines reads a text without columns: a row for each line that is not empty.
func (w *writer) lines(ctx context.Context, name string, b *bufio.Reader) error {
	w.start(name)
	w.sheet().NoHeader = true
	if _, err := w.column(PlainColumn); err != nil {
		return err
	}
	for n := 1; ; n++ {
		line, err := b.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if cell := strings.TrimSpace(line); cell != "" {
			if err := w.row(Row{N: n, Cells: []string{cell}}); err != nil {
				return err
			}
		}
		if err != nil {
			return w.end()
		}
	}
}

// Number is the number the cell holds as a spreadsheet stores it, else as it is written.
func (r Row) Number(i int) (float64, bool) {
	text := r.Cell(i)
	if i >= 0 && i < len(r.Stored) && r.Stored[i] != "" {
		text = r.Stored[i]
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	return n, err == nil
}
