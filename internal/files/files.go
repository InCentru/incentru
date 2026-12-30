// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package files keeps the lists a person gives their AI tool: a spreadsheet, a JSON file or a text.
// A file is read once, in parts, and kept sealed under the state folder for a day. An AI tool never
// gets the file: it asks for some rows and counts, and they are masked like what a system gives.
package files

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/secrets"
)

const (
	// Dir is the folder of the files under the state folder.
	Dir = "files"
	// Keep is how long a file stays.
	Keep = 24 * time.Hour
	// The most a file may hold.
	MaxBytes   = 20 << 20
	MaxRows    = 100_000
	MaxColumns = 200
	// PartRows is how many rows are kept, and read, together.
	PartRows = 500
	// Connector is the connector of the connection that stands for a file (File.Connection). No
	// registry has one with this name, so nothing can be run on it.
	Connector = "file"

	connPrefix = "file-"
	headName   = "head"
	maxName    = 80
	// leftover is how old a folder without a readable head is before it is removed: until then it
	// may be a file that is still being read.
	leftover = time.Hour
)

var (
	// ErrNotFound says there is no such file, or not any more.
	ErrNotFound = errors.New("there is no such file")
	// ErrNoColumn says the file has no such column.
	ErrNoColumn = errors.New("the file has no such column")
	// ErrPlaced says the settings of a file from a connection's folder are the connection's.
	ErrPlaced = errors.New("the file is from the folder of a connection, so the privacy settings of that connection count")
)

// InputError says why a file can't be read, in words for a person. It holds no value of the file.
type InputError struct{ Msg string }

func (e *InputError) Error() string { return e.Msg }

func refuse(format string, a ...any) error { return &InputError{fmt.Sprintf(format, a...)} }

// File is what is known of a file without its rows.
type File struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Added   time.Time `json:"added"`
	Expires time.Time `json:"expires"`
	// By is the person who gave it, where rules say who may do what.
	By string `json:"by,omitempty"`
	// Origin says which file in the folder of a connection it was read from. Its values are then
	// masked and passed on as the connection's own.
	Origin *Origin `json:"origin,omitempty"`
	// ByAI says an AI tool saved it.
	ByAI   bool    `json:"by_ai,omitempty"`
	Sheets []Sheet `json:"sheets"`
	// Shown are the lower-case names of the columns the person lets their AI tool read.
	Shown []string `json:"shown,omitempty"`
	// Flows are the connections its values may be filled in on.
	Flows []local.Flow `json:"flows,omitempty"`
}

// Origin is a file in the folder of a connection.
type Origin struct {
	Conn string `json:"conn"`
	// File, Size and Modified are the file's, and empty on a list saved from such a file.
	File     string    `json:"file,omitempty"`
	Size     int64     `json:"size,omitempty"`
	Modified time.Time `json:"modified,omitzero"`
}

// Sheet is one table of a file.
type Sheet struct {
	Name    string   `json:"name"`
	Rows    int      `json:"rows"`
	Columns []Column `json:"columns"`
	// NoHeader says the first row holds data, so the columns are called by their letters.
	NoHeader bool `json:"no_header,omitempty"`
	Date1904 bool `json:"date1904,omitempty"`
}

// Column says what a column holds, without a value of it.
type Column struct {
	Name      string `json:"name"`
	Empty     int    `json:"empty"`
	Different int    `json:"different"`
	// Looks is LooksNumber or LooksDate when nearly every value is one.
	Looks   string               `json:"looks,omitempty"`
	Profile masking.FieldProfile `json:"profile"`
	// Result says the column holds the answers of a comparison instead of values somebody wrote.
	Result bool `json:"result,omitempty"`
}

// What Column.Looks can be.
const (
	LooksNumber = "number"
	LooksDate   = "date"
)

// Row is one row: its number in the file, its cells as they are shown and, where they differ, the
// numbers as a spreadsheet stores them.
type Row struct {
	N      int      `json:"n"`
	Cells  []string `json:"c"`
	Stored []string `json:"s,omitempty"`
}

// Cell is the cell of column i, "" past the row's end.
func (r Row) Cell(i int) string {
	if i < 0 || i >= len(r.Cells) {
		return ""
	}
	return r.Cells[i]
}

// ConnID is the id of the connection whose masking and flows count for the file's values.
func (f File) ConnID() string {
	if f.Origin != nil {
		return f.Origin.Conn
	}
	return connPrefix + f.ID
}

// IsConn says id is that of a connection that stands for a file.
func IsConn(id string) bool { return strings.HasPrefix(id, connPrefix) }

// Connection stands for the file wherever a value's connection counts: in flows and in the activity
// log. ok is false for a file from a connection's folder, which has that connection. Anybody may have
// written what is in a file, so it holds outside content.
func (f File) Connection() (c local.Connection, ok bool) {
	if f.Origin != nil {
		return c, false
	}
	outside := true
	return local.Connection{ID: f.ConnID(), Name: f.Name, Connector: Connector, Config: map[string]any{},
		Created: f.Added, Updated: f.Added, Flows: f.Flows, OutsideContent: &outside}, true
}

// Sheet returns the sheet called name, the first one when name is "", and where it stands.
func (f File) Sheet(name string) (Sheet, int, bool) {
	name = strings.TrimSpace(name)
	for i, s := range f.Sheets {
		if name == "" || strings.EqualFold(s.Name, name) {
			return s, i, true
		}
	}
	return Sheet{}, 0, false
}

// Column is where the column called name stands, or -1.
func (s Sheet) Column(name string) int {
	name = strings.TrimSpace(name)
	return slices.IndexFunc(s.Columns, func(c Column) bool { return strings.EqualFold(c.Name, name) })
}

// Store keeps the files under State.
type Store struct {
	State string
	Env   *secrets.Envelope
	// Now is time.Now when nil.
	Now func() time.Time

	mu    sync.Mutex
	heads map[string]openHead
}

type openHead struct {
	info os.FileInfo
	file File
}

// New returns the store of the state folder.
func New(state string, env *secrets.Envelope) *Store { return &Store{State: state, Env: env} }

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

var fileID = regexp.MustCompile(`^[a-f0-9]{16}$`)

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Store) dir(id string) string { return filepath.Join(s.State, Dir, id) }

func sealName(id, part string) string { return "incentru-file:" + id + "/" + part }

func (s *Store) write(id, part string, v any) error {
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	if err := json.NewEncoder(z).Encode(v); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	ref, err := s.Env.Put(sealName(id, part), b.String())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir(id), 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(id), part, []byte(ref), 0o600)
}

func (s *Store) read(id, part string, v any) error {
	b, err := os.ReadFile(filepath.Join(s.dir(id), part))
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	sealed, plain, err := s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return err
	}
	if sealed != sealName(id, part) {
		return errors.New("the file belongs elsewhere")
	}
	z, err := gzip.NewReader(strings.NewReader(plain))
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func (s *Store) drop(id string) error {
	if !fileID.MatchString(id) {
		return ErrNotFound
	}
	delete(s.heads, id)
	return os.RemoveAll(s.dir(id))
}

// List returns the files that are still kept, the latest first, and removes those whose time is over.
func (s *Store) List() ([]File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list()
}

// Sweep removes the files whose time is over.
func (s *Store) Sweep() { _, _ = s.List() }

func (s *Store) list() ([]File, error) {
	dirs, err := os.ReadDir(filepath.Join(s.State, Dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	var out []File
	for _, d := range dirs {
		if !d.IsDir() || !fileID.MatchString(d.Name()) {
			continue
		}
		f, err := s.head(d.Name())
		switch {
		case err != nil:
			if info, e := d.Info(); e == nil && now.Sub(info.ModTime()) > leftover {
				_ = s.drop(d.Name())
			}
		case !now.Before(f.Expires):
			_ = s.drop(d.Name())
		default:
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b File) int { return b.Added.Compare(a.Added) })
	return out, nil
}

// head reads what is known of the file, again only when it changed.
func (s *Store) head(id string) (File, error) {
	info, err := os.Stat(filepath.Join(s.dir(id), headName))
	if err != nil {
		return File{}, err
	}
	if h, ok := s.heads[id]; ok && os.SameFile(h.info, info) && h.info.Size() == info.Size() && h.info.ModTime().Equal(info.ModTime()) {
		return h.file, nil
	}
	var f File
	if err := s.read(id, headName, &f); err != nil {
		return File{}, err
	}
	if f.ID != id {
		return File{}, errors.New("the file belongs elsewhere")
	}
	if s.heads == nil {
		s.heads = map[string]openHead{}
	}
	s.heads[id] = openHead{info, f}
	return f, nil
}

// Get returns the file with the name or the id.
func (s *Store) Get(name string) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.get(name)
}

func (s *Store) get(name string) (File, error) {
	all, err := s.list()
	if err != nil {
		return File{}, err
	}
	name = strings.TrimSpace(name)
	i := slices.IndexFunc(all, func(f File) bool { return f.ID == name || strings.EqualFold(f.Name, name) })
	if i < 0 {
		return File{}, ErrNotFound
	}
	return all[i], nil
}

// Remove deletes the file with the name or the id.
func (s *Store) Remove(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.get(name)
	if err != nil {
		return err
	}
	return s.drop(f.ID)
}

// change writes what do makes of the file's head.
func (s *Store) change(name string, do func(f *File) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	root := filepath.Join(s.State, Dir)
	if _, err := os.Stat(root); err != nil {
		return ErrNotFound
	}
	unlock, err := fileutil.Lock(filepath.Join(root, "lock"))
	if err != nil {
		return err
	}
	defer unlock()
	f, err := s.get(name)
	if err != nil {
		return err
	}
	f.Shown, f.Flows = slices.Clone(f.Shown), slices.Clone(f.Flows)
	if err := do(&f); err != nil {
		return err
	}
	delete(s.heads, f.ID)
	return s.write(f.ID, headName, f)
}

// Show lets AI tools read the column as it is, or hides it again. A lock, a password and a secret in
// a cell still come first.
func (s *Store) Show(name, column string, show bool) error {
	return s.change(name, func(f *File) error {
		if f.Origin != nil {
			return ErrPlaced
		}
		if !slices.ContainsFunc(f.Sheets, func(sh Sheet) bool { return sh.Column(column) >= 0 }) {
			return ErrNoColumn
		}
		key := strings.ToLower(strings.TrimSpace(column))
		f.Shown = slices.DeleteFunc(f.Shown, func(c string) bool { return c == key })
		if show {
			f.Shown = append(f.Shown, key)
		}
		return nil
	})
}

// Allow lets the file's values of the kinds, or of every kind when there are none, be filled in on
// the connection with the id to. With allow false it stops that.
func (s *Store) Allow(name, to string, kinds []string, allow bool) error {
	for _, k := range kinds {
		if !slices.Contains(masking.Kinds, k) {
			return refuse("%q is not a kind of value; the kinds are %s", k, strings.Join(masking.Kinds, ", "))
		}
	}
	return s.change(name, func(f *File) error {
		if f.Origin != nil {
			return ErrPlaced
		}
		f.Flows = slices.DeleteFunc(f.Flows, func(x local.Flow) bool { return x.To == to })
		if allow {
			f.Flows = append(f.Flows, local.Flow{To: to, Kinds: kinds})
		}
		return nil
	})
}

// Rows gives the rows of the sheet that stands at i, part after part. An error of each ends it.
func (s *Store) Rows(f File, i int, each func(part []Row) error) error {
	if i < 0 || i >= len(f.Sheets) {
		return ErrNotFound
	}
	for n := 0; n*PartRows < f.Sheets[i].Rows; n++ {
		var part []Row
		if err := s.read(f.ID, partName(i, n), &part); err != nil {
			return err
		}
		if err := each(part); err != nil {
			return err
		}
	}
	return nil
}

// Part gives the rows of the part n of the sheet at i.
func (s *Store) Part(f File, i, n int) ([]Row, error) {
	var part []Row
	err := s.read(f.ID, partName(i, n), &part)
	return part, err
}

func partName(sheet, n int) string { return fmt.Sprintf("%d-%d", sheet, n) }

// cleanName is a name from a file as it may stand in an answer: on one line, not too long and
// without the square brackets of a placeholder.
func cleanName(name string) string {
	name, _ = masking.CleanText(name)
	name = strings.Join(strings.Fields(strings.NewReplacer("[", "(", "]", ")").Replace(name)), " ")
	if r := []rune(name); len(r) > maxName {
		name = strings.TrimSpace(string(r[:maxName-1])) + "…"
	}
	return name
}

// tells says a name of a file or a sheet is itself a detail of somebody, or has an email address in it.
func tells(name string) bool {
	if masking.HasEmail(name) {
		return true
	}
	switch masking.Detect(name) {
	case "", masking.DetectPhone: // a date or a number of an order reads like a phone number
		return false
	}
	return true
}

// fileName is a name for a file, which keeps its extension.
func fileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
	ext := filepath.Ext(name)
	if len(ext) > 6 {
		ext = ""
	}
	base := cleanName(strings.TrimSuffix(name, ext))
	if r := []rune(base); len(r) > maxName-6 {
		base = strings.TrimSpace(string(r[:maxName-7])) + "…"
	}
	if base == "" || base == "." || base == "/" || tells(base) {
		base = "list"
	}
	return base + strings.ToLower(cleanName(ext))
}

// free is name, or name with a number when a file has it already.
func free(name string, all []File) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for n := 2; slices.ContainsFunc(all, func(f File) bool { return strings.EqualFold(f.Name, name) }); n++ {
		name = fmt.Sprintf("%s (%d)%s", base, n, ext)
	}
	return name
}
