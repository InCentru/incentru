// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Spreadsheet reads CSV and Excel files in a folder on this computer, or one such file, and saves
// lists and reports as new files. It never changes a file that is already there, unless asked to
// replace one it is saving. Only the folder's own files are read: not those in folders inside it.
type Spreadsheet struct {
	// Dir is the state directory; empty means the one incentru finds from its environment.
	Dir string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// NewSpreadsheet returns the spreadsheet connector.
func NewSpreadsheet() Spreadsheet { return Spreadsheet{} }

func (Spreadsheet) Manifest() Manifest { return ManifestOf(builtinModule("spreadsheet")) }

// Module is the spreadsheet module.
func (Spreadsheet) Module() *Module { return builtinModule("spreadsheet") }

// Reaches returns nothing: the files are on this computer.
func (Spreadsheet) Reaches(map[string]any) []string { return []string{} }

func (s Spreadsheet) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// yes reads a yes-or-no input: a boolean, or the words true, yes and 1.
func yes(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "yes", "1", "on":
			return true
		}
	case float64:
		return x != 0
	}
	return false
}

// localPath reads a path typed by a person: ~ is their home folder, and the path must be absolute.
func localPath(raw, what string) (string, error) {
	p := strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), `"'`))
	if p == "" {
		return "", invalidf("the connection needs %s", what)
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", invalidf("%s starts with ~, but this computer has no home folder for incentru's user", what)
		}
		p = filepath.Join(home, p[1:])
	}
	if !filepath.IsAbs(p) {
		return "", invalidf("%s must be a full path, such as %s", what, filepath.Join(string(filepath.Separator), "home", "me", "Documents"))
	}
	return filepath.Clean(p), nil
}

// sheetPlace is where a connection's spreadsheets are: a folder, and one file in it when the
// connection names a file.
type sheetPlace struct {
	Folder string
	Only   string
	Save   string
	conn   map[string]any
}

// firstRow is the rule for the first rows of a spreadsheet of the place.
func (pl sheetPlace) firstRow(f sheetFile) firstRow {
	return headless(pl.conn, filepath.Join(pl.Folder, f.Name))
}

func (s Spreadsheet) place(conn map[string]any) (sheetPlace, error) {
	p, err := localPath(str(conn["path"]), "the place of your spreadsheets")
	if err != nil {
		return sheetPlace{}, err
	}
	info, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return sheetPlace{}, &Error{Code: agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, NoSideEffects: true,
				Message: fmt.Sprintf("there is no file or folder at %s", p)}
		}
		return sheetPlace{}, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
			Message: fmt.Sprintf("incentru can't open %s: %v", p, errors.Unwrap(err))}
	}
	pl := sheetPlace{Folder: p, conn: conn}
	if !info.IsDir() {
		pl.Folder, pl.Only = filepath.Dir(p), filepath.Base(p)
	}
	pl.Save = pl.Folder
	if raw := str(conn["save_folder"]); strings.TrimSpace(raw) != "" {
		if pl.Save, err = localPath(raw, "the folder for lists and reports"); err != nil {
			return sheetPlace{}, err
		}
	}
	return pl, nil
}

// sheetFile is one spreadsheet of the place.
type sheetFile struct {
	Name     string
	Size     int64
	Modified time.Time
}

// files lists the place's spreadsheets by name.
func (pl sheetPlace) files() ([]sheetFile, error) {
	root, err := os.OpenRoot(pl.Folder)
	if err != nil {
		return nil, invalidf("incentru can't open the folder %s: %v", pl.Folder, errors.Unwrap(err))
	}
	defer root.Close()
	var names []string
	if pl.Only != "" {
		names = []string{pl.Only}
	} else {
		entries, err := fs.ReadDir(root.FS(), ".")
		if err != nil {
			return nil, invalidf("incentru can't list the folder %s: %v", pl.Folder, err)
		}
		for _, e := range entries {
			if !e.IsDir() && isSpreadsheetName(e.Name()) {
				names = append(names, e.Name())
			}
		}
	}
	var out []sheetFile
	for _, n := range names {
		info, err := root.Stat(n)
		if err != nil || info.IsDir() {
			continue
		}
		out = append(out, sheetFile{Name: n, Size: info.Size(), Modified: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// pick is the file the input names, or the only one there is.
func (pl sheetPlace) pick(in map[string]any) (sheetFile, error) {
	files, err := pl.files()
	if err != nil {
		return sheetFile{}, err
	}
	want := strings.TrimSpace(str(in["file"]))
	if want == "" {
		if len(files) == 1 {
			return files[0], nil
		}
		if len(files) == 0 {
			return sheetFile{}, invalidf("there are no spreadsheets in %s", pl.Folder)
		}
		return sheetFile{}, invalidf("there are %d spreadsheets: say which file to read", len(files))
	}
	if strings.ContainsAny(want, `/\`) || want == ".." {
		return sheetFile{}, invalidf("give the name of a spreadsheet in %s, without a folder", pl.Folder)
	}
	for _, f := range files {
		if strings.EqualFold(f.Name, want) {
			return f, nil
		}
	}
	return sheetFile{}, &Error{Code: agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, NoSideEffects: true,
		Message: fmt.Sprintf("there is no spreadsheet called %s in %s", want, pl.Folder)}
}

// open opens a spreadsheet of the place.
func (pl sheetPlace) open(f sheetFile) (io.ReadCloser, error) {
	if tableKind(f.Name) == "" {
		return nil, errOldSpreadsheet(f.Name)
	}
	root, err := os.OpenRoot(pl.Folder)
	if err != nil {
		return nil, invalidf("incentru can't open the folder %s: %v", pl.Folder, errors.Unwrap(err))
	}
	defer root.Close()
	h, err := root.Open(f.Name)
	if err != nil {
		return nil, invalidf("incentru can't open %s: %v", f.Name, errors.Unwrap(err))
	}
	return h, nil
}

// PlacedFile is a spreadsheet in the folder of a connection.
type PlacedFile struct {
	Name     string
	Size     int64
	Modified time.Time
}

// Find is the spreadsheet that path names in the folder of the connection with the settings conn:
// a file name, or a full path that leads straight into that folder. ok is false when it names none.
func (s Spreadsheet) Find(conn map[string]any, path string) (f PlacedFile, ok bool) {
	pl, err := s.place(conn)
	if err != nil {
		return f, false
	}
	path = strings.TrimSpace(path)
	if strings.ContainsAny(path, `/\`) {
		full, err := localPath(path, "the file")
		if err != nil || filepath.Dir(full) != pl.Folder {
			return f, false
		}
		path = filepath.Base(full)
	}
	if path == "" {
		return f, false
	}
	found, err := pl.pick(map[string]any{"file": path})
	if err != nil {
		return f, false
	}
	return PlacedFile(found), true
}

// Open opens a file Find gave.
func (s Spreadsheet) Open(conn map[string]any, f PlacedFile) (io.ReadCloser, error) {
	pl, err := s.place(conn)
	if err != nil {
		return nil, err
	}
	return pl.open(sheetFile(f))
}

// read reads a spreadsheet of the place as sheets.
func (pl sheetPlace) read(f sheetFile) ([]Table, error) {
	h, err := pl.open(f)
	if err != nil {
		return nil, err
	}
	defer h.Close()
	b, err := io.ReadAll(io.LimitReader(h, tableMaxFile+1))
	if err != nil {
		return nil, invalidf("incentru can't read %s: %v", f.Name, err)
	}
	return readTables(f.Name, b, pl.firstRow(f))
}

// pickSheet is the sheet the input names, or the first one.
func pickSheet(ts []Table, want string) (Table, error) {
	if len(ts) == 0 {
		return Table{}, invalidf("the spreadsheet has no sheets incentru can read")
	}
	want = strings.TrimSpace(want)
	if want == "" {
		return ts[0], nil
	}
	for _, t := range ts {
		if strings.EqualFold(t.Name, want) {
			return t, nil
		}
	}
	return Table{}, &Error{Code: agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, NoSideEffects: true,
		Message: fmt.Sprintf("the spreadsheet has no sheet called %s", want)}
}

func (s Spreadsheet) Invoke(ctx context.Context, call Call) (map[string]any, error) {
	in := call.Input
	if in == nil {
		in = map[string]any{}
	}
	pl, err := s.place(call.Connection)
	if err != nil {
		return nil, err
	}
	switch call.Action {
	case "files":
		return s.filesAction(pl)
	case "rows":
		return s.rowsAction(pl, in)
	case "records":
		return s.recordsAction(pl, call.Connection, in)
	case "save":
		return s.saveAction(pl, in)
	case "watch_changed":
		return s.watchChanged(pl)
	}
	return nil, invalidf("unknown action %q", call.Action)
}

func (s Spreadsheet) filesAction(pl sheetPlace) (map[string]any, error) {
	files, err := pl.files()
	if err != nil {
		return nil, err
	}
	var list []any
	rows := 0
	for _, f := range files {
		e := map[string]any{"file": f.Name, "size": f.Size, "size_text": sizeText(f.Size),
			"modified": f.Modified.UTC().Format(time.RFC3339)}
		ts, err := pl.read(f)
		if err != nil {
			e["problem"] = errorText(err)
		}
		var sheets []any
		for _, t := range ts {
			cols := make([]any, len(t.Columns))
			for i, c := range t.Columns {
				cols[i] = c
			}
			sheets = append(sheets, map[string]any{"sheet": t.Name, "rows": len(t.Rows), "columns": cols})
			rows += len(t.Rows)
		}
		e["sheets"] = orEmpty(sheets)
		list = append(list, e)
	}
	return map[string]any{"files": orEmpty(list), "count": len(files),
		"says": []any{fmt.Sprintf("%s with %s in %s.", plural(len(files), "spreadsheet", "spreadsheets"), plural(rows, "row", "rows"), pl.where())}}, nil
}

// where is the connection's own file or folder, for a sentence.
func (pl sheetPlace) where() string {
	if pl.Only != "" {
		return filepath.Join(pl.Folder, pl.Only)
	}
	return pl.Folder
}

func orEmpty(list []any) []any {
	if list == nil {
		return []any{}
	}
	return list
}

// errorText is an error's message, without the code an *Error carries.
func errorText(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Message
	}
	return err.Error()
}

// keptColumns are those of the columns the input asks for, or all of them.
func keptColumns(columns []string, in map[string]any) []string {
	want := columnList(in["columns"])
	if len(want) == 0 {
		return columns
	}
	var keep []string
	for _, c := range columns {
		for _, w := range want {
			if strings.EqualFold(c, w) {
				keep = append(keep, c)
			}
		}
	}
	return keep
}

// tableRows picks rows of a sheet by an input's columns, match, search, offset and limit, the way
// the rows action and a mailbox's attachment rows read them.
func tableRows(t Table, in map[string]any) map[string]any {
	keep := keptColumns(t.Columns, in)
	match, _ := in["match"].(map[string]any)
	search := strings.ToLower(strings.TrimSpace(str(in["search"])))
	offset := max(num(in["offset"], 0), 0)
	limit := min(max(num(in["limit"], 100), 1), 1000)
	var rows []any
	total := 0
	for i := range t.Rows {
		rec := t.record(i)
		if !rowMatches(rec, match, search) {
			continue
		}
		total++
		if total <= offset || len(rows) >= limit {
			continue
		}
		values := map[string]any{}
		for _, c := range keep {
			values[c] = rec[c]
		}
		rows = append(rows, map[string]any{"row": t.Numbers[i], "values": values})
	}
	cols := make([]any, len(keep))
	for i, c := range keep {
		cols[i] = c
	}
	return map[string]any{"sheet": t.Name, "columns": cols, "rows": orEmpty(rows), "total": total,
		"more": offset+len(rows) < total}
}

// columnList reads column names: a list, or names on lines or separated by commas.
func columnList(v any) []string {
	if list, ok := v.([]any); ok {
		var out []string
		for _, e := range list {
			out = append(out, columnList(e)...)
		}
		return out
	}
	var out []string
	for _, c := range strings.FieldsFunc(str(v), func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

func rowMatches(rec map[string]any, match map[string]any, search string) bool {
	for col, want := range match {
		got, found := "", false
		for c, v := range rec {
			if strings.EqualFold(c, col) {
				got, found = str(v), true
			}
		}
		if !found || !strings.EqualFold(strings.TrimSpace(got), strings.TrimSpace(scalarText(want))) {
			return false
		}
	}
	if search == "" {
		return true
	}
	for _, v := range rec {
		if strings.Contains(strings.ToLower(str(v)), search) {
			return true
		}
	}
	return false
}

func (s Spreadsheet) rowsAction(pl sheetPlace, in map[string]any) (map[string]any, error) {
	f, err := pl.pick(in)
	if err != nil {
		return nil, err
	}
	ts, err := pl.read(f)
	if err != nil {
		return nil, err
	}
	t, err := pickSheet(ts, str(in["sheet"]))
	if err != nil {
		return nil, err
	}
	out := tableRows(t, in)
	out["file"] = f.Name
	out["says"] = []any{fmt.Sprintf("%s of %d match.", plural(out["total"].(int), "row", "rows"), len(t.Rows))}
	return out, nil
}

// Column names that say what a column holds, folded.
var (
	emailColumns = []string{"email", "e mail", "email address", "e mail address", "mail"}
	nameColumns  = []string{"name", "full name"}
	titleColumns = []string{"name", "title", "product", "item", "description"}
	idColumns    = []string{"id", "sku", "code"}
)

func (s Spreadsheet) recordsAction(pl sheetPlace, conn, in map[string]any) (map[string]any, error) {
	files, err := pl.files()
	if err != nil {
		return nil, err
	}
	limit := num(in["limit"], 5000)
	people := columnList(conn["people"])
	isPeople := func(file, sheet string, t Table) bool {
		if len(people) == 0 {
			email, _ := t.peopleColumns()
			return email >= 0
		}
		for _, p := range people {
			if strings.EqualFold(p, file) || strings.EqualFold(p, sheet) || strings.EqualFold(p, file+"/"+sheet) {
				return true
			}
		}
		return false
	}
	var persons, things []any
	more := false // a file could not be read, or the limit was reached
	for _, f := range files {
		ts, err := pl.read(f)
		if err != nil {
			more = true
			continue
		}
		for _, t := range ts {
			if len(persons)+len(things) >= limit {
				break
			}
			if isPeople(f.Name, t.Name, t) {
				persons = append(persons, peopleOf(f.Name, t, limit-len(persons)-len(things))...)
			} else {
				things = append(things, thingsOf(f.Name, t, limit-len(persons)-len(things))...)
			}
		}
	}
	return map[string]any{"people": orEmpty(persons), "things": orEmpty(things),
		"more": more || len(persons)+len(things) >= limit}, nil
}

// peopleColumns finds the columns with people's addresses and names, or -1. Without headings, the
// cells tell: the first column with an email address near its top, and the first other one that
// starts with words.
func (t Table) peopleColumns() (email, name int) {
	if !t.NoHeader {
		return t.column(emailColumns...), t.column(nameColumns...)
	}
	email, name = -1, -1
	top := t.Rows[:min(len(t.Rows), 50)]
	for c := range t.Columns {
		if slices.ContainsFunc(top, func(row []string) bool { return masking.Detect(cellAt(row, c)) == masking.DetectEmail }) {
			email = c
			break
		}
	}
	for c := range t.Columns {
		i := slices.IndexFunc(top, func(row []string) bool { return cellAt(row, c) != "" })
		if c == email || i < 0 {
			continue
		}
		if v := cellAt(top[i], c); strings.ContainsFunc(v, unicode.IsLetter) && !strings.ContainsFunc(v, unicode.IsDigit) && !strings.Contains(v, "@") {
			return email, c
		}
	}
	return email, name
}

func peopleOf(file string, t Table, limit int) []any {
	email, name := t.peopleColumns()
	first, last := t.column("first name", "given name"), t.column("last name", "surname", "family name")
	var out []any
	for i, row := range t.Rows {
		if len(out) >= limit {
			break
		}
		e := strings.ToLower(cellAt(row, email))
		n := cellAt(row, name)
		if n == "" {
			n = strings.TrimSpace(cellAt(row, first) + " " + cellAt(row, last))
		}
		if e == "" && n == "" {
			continue
		}
		id := e
		if id == "" {
			id = fmt.Sprintf("%s/%s/%d", file, t.Name, t.Numbers[i])
		}
		out = append(out, map[string]any{"id": id, "email": e, "name": n, "file": file, "sheet": t.Name, "row": t.Numbers[i]})
	}
	return out
}

func thingsOf(file string, t Table, limit int) []any {
	title := t.column(titleColumns...)
	idc := t.column(idColumns...)
	var out []any
	for i, row := range t.Rows {
		if len(out) >= limit {
			break
		}
		ti := cellAt(row, title)
		for c := 0; ti == "" && c < len(row); c++ {
			ti = row[c]
		}
		key := cellAt(row, idc)
		if key == "" {
			key = strconv.Itoa(t.Numbers[i])
		}
		out = append(out, map[string]any{"id": file + "/" + t.Name + "/" + key, "title": ti, "file": file,
			"sheet": t.Name, "row": t.Numbers[i]})
	}
	return out
}

// saveName checks the name of a file to save and gives its format.
func saveName(raw string) (string, string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", "", invalidf("give the new file a name, such as Report.xlsx")
	}
	if strings.ContainsAny(name, `/\:*?"<>|`) || strings.HasPrefix(name, ".") {
		return "", "", invalidf("%q can't be a file name: leave out folders and the characters / \\ : * ? \" < > |", name)
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".csv":
		return name, "csv", nil
	case ".xlsx":
		return name, "xlsx", nil
	case "":
		return name + ".xlsx", "xlsx", nil
	}
	return "", "", invalidf("%s must end in .xlsx or .csv", name)
}

// saveSheets reads the sheets to save from an input: columns and rows, or sheets of their own.
// Rows are lists of cells or objects of column to cell.
func saveSheets(in map[string]any) ([]Table, int, error) {
	var parts []map[string]any
	if list, ok := in["sheets"].([]any); ok && len(list) > 0 {
		for _, e := range list {
			m, ok := e.(map[string]any)
			if !ok {
				return nil, 0, invalidf("each sheet must have columns and rows")
			}
			parts = append(parts, m)
		}
	} else {
		parts = []map[string]any{in}
	}
	var out []Table
	total := 0
	for i, p := range parts {
		t := Table{Name: str(p["sheet"]), Columns: columnList(p["columns"])}
		if t.Name == "" {
			t.Name = fmt.Sprintf("Sheet %d", i+1)
		}
		rows, _ := p["rows"].([]any)
		for _, r := range rows {
			switch x := r.(type) {
			case []any:
				row := make([]string, len(x))
				for c, v := range x {
					row[c] = scalarText(v)
				}
				for len(t.Columns) < len(row) {
					t.Columns = append(t.Columns, fmt.Sprintf("Column %d", len(t.Columns)+1))
				}
				t.Rows = append(t.Rows, row)
			case map[string]any:
				if len(t.Columns) == 0 {
					for k := range x {
						t.Columns = append(t.Columns, k)
					}
					sort.Strings(t.Columns)
				}
				row := make([]string, len(t.Columns))
				for c, name := range t.Columns {
					row[c] = scalarText(x[name])
				}
				t.Rows = append(t.Rows, row)
			default:
				return nil, 0, invalidf("each row must be a list of cells or an object of column to cell")
			}
		}
		if len(t.Columns) == 0 {
			return nil, 0, invalidf("say the columns of the list to save")
		}
		total += len(t.Rows)
		out = append(out, t)
	}
	return out, total, nil
}

func (s Spreadsheet) saveAction(pl sheetPlace, in map[string]any) (map[string]any, error) {
	name, format, err := saveName(str(in["name"]))
	if err != nil {
		return nil, err
	}
	sheets, total, err := saveSheets(in)
	if err != nil {
		return nil, err
	}
	b, err := writeTable(format, sheets)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(pl.Save)
	if err != nil {
		return nil, invalidf("incentru can't open the folder %s to save in: %v", pl.Save, errors.Unwrap(err))
	}
	defer root.Close()
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if yes(in["replace"]) {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	h, err := root.OpenFile(name, flags, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_CONFLICT, NoSideEffects: true,
			Message: fmt.Sprintf("there is already a file called %s in %s: choose another name, or say to replace it", name, pl.Save)}
	}
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
			Message: fmt.Sprintf("incentru can't save in %s: %v", pl.Save, errors.Unwrap(err))}
	}
	if _, err := h.Write(b); err != nil {
		h.Close()
		return nil, err
	}
	if err := h.Close(); err != nil {
		return nil, err
	}
	return map[string]any{"file": name, "folder": pl.Save, "rows": total,
		"says": []any{fmt.Sprintf("Saved %s in %s.", plural(total, "row", "rows"), pl.Save)}}, nil
}

// sheetMemory is what the changed-spreadsheets watch remembers of a place: each file's size and
// time of change.
type sheetMemory struct {
	Seen  bool                 `json:"seen"`
	Files map[string]sheetMark `json:"files,omitempty"`
}

type sheetMark struct {
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

func (s Spreadsheet) watchChanged(pl sheetPlace) (map[string]any, error) {
	files, err := pl.files()
	if err != nil {
		return nil, err
	}
	key := pl.where()
	var mem sheetMemory
	recallJSON(s.Dir, "spreadsheet", key, &mem)
	now := sheetMemory{Seen: true, Files: map[string]sheetMark{}}
	var items []any
	for _, f := range files {
		mark := sheetMark{Size: f.Size, Modified: f.Modified.UTC()}
		now.Files[f.Name] = mark
		old, known := mem.Files[f.Name]
		switch {
		case !mem.Seen:
		case !known:
			items = append(items, map[string]any{"file": f.Name, "change": "added", "modified": mark.Modified.Format(time.RFC3339)})
		case old.Size != mark.Size || !old.Modified.Equal(mark.Modified):
			items = append(items, map[string]any{"file": f.Name, "change": "changed", "modified": mark.Modified.Format(time.RFC3339)})
		}
	}
	if err := rememberJSON(s.Dir, "spreadsheet", key, now); err != nil {
		return nil, err
	}
	out := map[string]any{"found": len(items) > 0, "count": len(items), "items": orEmpty(items)}
	switch {
	case !mem.Seen:
		out["first_check"] = true
		out["says"] = []any{fmt.Sprintf("First check: %s noted.", plural(len(files), "spreadsheet", "spreadsheets"))}
	default:
		out["says"] = []any{fmt.Sprintf("%s added or changed since the last check.", plural(len(items), "spreadsheet", "spreadsheets"))}
	}
	return out, nil
}

// Test finds the place, reads its spreadsheets and says where lists will be saved.
func (s Spreadsheet) Test(ctx context.Context, conn map[string]any) (map[string]any, error) {
	pl, err := s.place(conn)
	if err != nil {
		return nil, err
	}
	files, err := pl.files()
	if err != nil {
		return nil, err
	}
	sheets, rows, unread := 0, 0, 0
	for _, f := range files {
		ts, err := pl.read(f)
		if err != nil {
			unread++
			continue
		}
		sheets += len(ts)
		for _, t := range ts {
			rows += len(t.Rows)
		}
	}
	found := len(files) > 0
	checks := []any{
		checkMsg("found", i18n.F("Found %s", i18n.V(pl.where())), i18n.Msg{}),
		probeMsg("read", &found,
			i18n.F("%s with %s", i18n.P(len(files), "%d spreadsheet", "%d spreadsheets"), i18n.P(rows, "%d row", "%d rows")),
			i18n.F("No CSV or Excel files found here"), i18n.Msg{},
			i18n.V("Put .xlsx or .csv files in the folder, or give the path of one file.")),
	}
	if unread > 0 {
		no := false
		checks = append(checks, probeMsg("formats", &no, i18n.Msg{},
			i18n.F("%s can't be read", i18n.P(unread, "%d file", "%d files")), i18n.Msg{},
			i18n.V("Open them and save them as .xlsx or .csv.")))
	}
	info, err := os.Stat(pl.Save)
	saveOK := err == nil && info.IsDir()
	checks = append(checks, probeMsg("save", &saveOK, i18n.F("Lists and reports are saved in %s", i18n.V(pl.Save)),
		i18n.F("The folder for lists and reports isn't there: %s", i18n.V(pl.Save)), i18n.Msg{},
		i18n.V("Choose a folder that exists."), "save"))
	return withChecks(map[string]any{"ok": true}, checks, map[string]any{"files": len(files), "sheets": sheets, "rows": rows}), nil
}

// FieldClasses lists the column names of every sheet, so they can be reviewed before any row is
// read by an AI. Column names say nothing sure about what a column holds, so none has a class.
func (s Spreadsheet) FieldClasses(_ context.Context, conn map[string]any) (map[string]FieldClass, error) {
	pl, err := s.place(conn)
	if err != nil {
		return nil, err
	}
	files, err := pl.files()
	if err != nil {
		return nil, err
	}
	out := map[string]FieldClass{}
	for _, f := range files {
		ts, err := pl.read(f)
		if err != nil {
			continue
		}
		for _, t := range ts {
			for _, c := range t.Columns {
				k := strings.ToLower(c)
				if _, seen := out[k]; !seen {
					out[k] = FieldClass{Type: "column", Description: "A column of " + f.Name + " (" + t.Name + ")"}
				}
			}
		}
	}
	return out, nil
}

// PreviewPlan shows the file a save makes and how many rows it holds.
func (s Spreadsheet) PreviewPlan(action string, input map[string]any) *PreviewPlan {
	if action != "save" {
		return nil
	}
	name, _, err := saveName(str(input["name"]))
	if err != nil {
		return nil
	}
	_, total, err := saveSheets(input)
	if err != nil {
		return nil
	}
	plan := &PreviewPlan{Undo: UndoYes}
	plan.SetUndo(i18n.F("Delete the new file."))
	if yes(input["replace"]) {
		plan.Undo = UndoNo
		plan.SetUndo(i18n.F("A file it replaces can't be brought back."))
	}
	plan.Build = func(map[string]any) (string, []PreviewRow, error) {
		return name, []PreviewRow{
			Row(i18n.F("File"), i18n.V(name)),
			Row(i18n.F("Rows"), i18n.V(strconv.Itoa(total))),
		}, nil
	}
	return plan
}
