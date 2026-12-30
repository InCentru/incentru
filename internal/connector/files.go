// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Files looks at files in a file server (SFTP), web storage (WebDAV), S3-compatible storage or a
// folder on this computer: what is there, how much space it takes, old and large files, whether
// the newest backup is there and recent. It uploads reports as new files; it deletes nothing.
// What it remembers between checks (files seen, SFTP host keys) is kept under the state directory.
type Files struct {
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// RootCAs are the authorities a server's certificate must chain to; nil means the system's.
	RootCAs *x509.CertPool
	// Dir is the state directory; empty means the one incentru finds from its environment.
	Dir string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// NewFiles returns the files connector with the guarded dialer.
func NewFiles() Files { return Files{Dial: GuardedDial} }

func (Files) Manifest() Manifest { return ManifestOf(builtinModule("files")) }

// Module is the files module.
func (Files) Module() *Module { return builtinModule("files") }

func (f Files) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// Limits on how much one action reads.
const (
	filesWalkMax    = 100_000
	filesRememberMx = 50_000
	filesTimeout    = 30 * time.Second
)

// fileEntry is a file or folder, its path relative to the connection's folder, with / between
// folders.
type fileEntry struct {
	Path     string
	Size     int64
	Modified time.Time
	Folder   bool
}

func (e fileEntry) name() string { return path.Base(e.Path) }

func (e fileEntry) row() map[string]any {
	r := map[string]any{"path": e.Path, "name": e.name(), "folder": e.Folder,
		"modified": e.Modified.UTC().Format(time.RFC3339)}
	if !e.Folder {
		r["size"], r["size_text"] = e.Size, sizeText(e.Size)
	}
	return r
}

// fileStore is where a connection's files are. Paths are relative to the connection's folder;
// "" is that folder.
type fileStore interface {
	// List gives the files and folders in dir.
	List(ctx context.Context, dir string) ([]fileEntry, error)
	// Get opens the file at p.
	Get(ctx context.Context, p string) (io.ReadCloser, error)
	// Put writes a file at p from r, of size bytes, replacing one that is there.
	Put(ctx context.Context, p string, r io.Reader, size int64) error
	Close() error
}

// fileWalker is a store that lists every file under a folder in one go, faster than folder by
// folder. fn returns false to stop.
type fileWalker interface {
	Walk(ctx context.Context, dir string, fn func(fileEntry) bool) error
}

// fileAddress is a connection's address, read.
type fileAddress struct {
	// Kind is local, sftp, webdav or s3.
	Kind string
	URL  *url.URL
	// Folder is the folder on this computer, for a local address.
	Folder string
}

// over names how incentru reaches the files, for a sentence.
func (a fileAddress) over() string { return a.overMsg().English() }

// overMsg is over in a form any language can be made from.
func (a fileAddress) overMsg() i18n.Msg {
	switch a.Kind {
	case "sftp":
		return i18n.V("SFTP")
	case "webdav":
		return i18n.V("WebDAV")
	case "s3":
		return i18n.V("S3")
	}
	return i18n.F("this computer")
}

func parseFileAddress(raw string) (fileAddress, error) {
	a := strings.TrimSpace(raw)
	if a == "" {
		return fileAddress{}, invalidf("the connection needs the address of the files")
	}
	if !strings.Contains(a, "://") {
		dir, err := localPath(a, "the address of the files")
		if err != nil {
			return fileAddress{}, invalidf("%q is not an address incentru knows: use sftp://, https:// or s3://, or the full path of a folder on this computer", a)
		}
		return fileAddress{Kind: "local", Folder: dir}, nil
	}
	u, err := url.Parse(a)
	if err != nil || u.Host == "" {
		return fileAddress{}, invalidf("%q is not a file server address", a)
	}
	switch strings.ToLower(u.Scheme) {
	case "sftp":
		return fileAddress{Kind: "sftp", URL: u}, nil
	case "https", "http":
		return fileAddress{Kind: "webdav", URL: u}, nil
	case "s3":
		return fileAddress{Kind: "s3", URL: u}, nil
	}
	return fileAddress{}, invalidf("%q is not an address incentru knows: use sftp://, https:// or s3://, or the full path of a folder on this computer", a)
}

// Reaches returns the host of the address; for Amazon S3, the hosts of its service.
func (Files) Reaches(conn map[string]any) []string {
	a, err := parseFileAddress(str(conn["address"]))
	if err != nil {
		return nil
	}
	switch a.Kind {
	case "local":
		return []string{}
	case "s3":
		if ep := str(conn["endpoint"]); strings.TrimSpace(ep) != "" {
			return hosts(ep)
		}
		bucket := strings.ToLower(a.URL.Host)
		out := []string{"s3.amazonaws.com", bucket + ".s3.amazonaws.com"}
		if r := strings.ToLower(strings.TrimSpace(str(conn["region"]))); r != "" {
			out = append(out, "s3."+r+".amazonaws.com", bucket+".s3."+r+".amazonaws.com")
		}
		return out
	}
	return hosts(a.URL.String())
}

// open connects to the connection's files.
func (f Files) open(ctx context.Context, conn map[string]any) (fileStore, fileAddress, error) {
	a, err := parseFileAddress(str(conn["address"]))
	if err != nil {
		return nil, a, err
	}
	var s fileStore
	switch a.Kind {
	case "local":
		s, err = openLocalStore(a.Folder)
	case "sftp":
		s, err = f.openSFTP(ctx, a.URL, conn)
	case "webdav":
		s, err = f.openWebDAV(ctx, a.URL, conn)
	case "s3":
		s, err = f.openS3(a.URL, conn)
	}
	return s, a, err
}

// cleanRel reads a path relative to the connection's folder; one that leaves it is refused.
func cleanRel(p string) (string, error) {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	p = strings.Trim(p, "/")
	if p == "" || p == "." {
		return "", nil
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return "", invalidf("%q leaves the connection's folder: give a folder inside it", p)
		}
	}
	return path.Clean(p), nil
}

// walk lists every file and folder under dir, folder by folder unless the store can do it in one
// go, and stops after max entries. It says whether it stopped.
func walk(ctx context.Context, s fileStore, dir string, max int, fn func(fileEntry)) (bool, error) {
	n := 0
	if w, ok := s.(fileWalker); ok {
		cut := false
		err := w.Walk(ctx, dir, func(e fileEntry) bool {
			if n >= max {
				cut = true
				return false
			}
			n++
			fn(e)
			return true
		})
		return cut, err
	}
	queue := []string{dir}
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		d := queue[0]
		queue = queue[1:]
		entries, err := s.List(ctx, d)
		if err != nil {
			if d == dir {
				return false, err
			}
			continue // a folder that can't be read is left out
		}
		for _, e := range entries {
			if n >= max {
				return true, nil
			}
			n++
			fn(e)
			if e.Folder {
				queue = append(queue, e.Path)
			}
		}
	}
	return false, nil
}

func (f Files) Invoke(ctx context.Context, call Call) (map[string]any, error) {
	in := call.Input
	if in == nil {
		in = map[string]any{}
	}
	switch call.Action {
	case "list", "usage", "old_files", "large_files", "latest_backup", "read_table", "upload", "watch_backup_old", "watch_new_files":
	default:
		return nil, invalidf("unknown action %q", call.Action)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	s, a, err := f.open(ctx, call.Connection)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	switch call.Action {
	case "list":
		return f.listAction(ctx, s, in)
	case "usage":
		return f.usageAction(ctx, s, in)
	case "old_files":
		return f.oldFiles(ctx, s, in)
	case "large_files":
		return f.largeFiles(ctx, s, in)
	case "latest_backup":
		return f.latestBackup(ctx, s, call.Connection, in)
	case "read_table":
		return f.readTable(ctx, s, call.Connection, in)
	case "upload":
		return f.upload(ctx, s, in)
	case "watch_backup_old":
		return f.watchBackupOld(ctx, s, call.Connection, in)
	}
	return f.watchNewFiles(ctx, s, a, call.Connection)
}

// tableFile opens the spreadsheet the input names.
func tableFile(ctx context.Context, s fileStore, in map[string]any) (string, io.ReadCloser, error) {
	p, err := cleanRel(str(in["path"]))
	switch {
	case err != nil:
		return "", nil, err
	case p == "":
		return "", nil, invalidf("'path' is required: the file to read, such as exports/people.csv")
	case tableKind(p) == "":
		return "", nil, errOldSpreadsheet(p)
	}
	r, err := s.Get(ctx, p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, NoSideEffects: true, Message: fmt.Sprintf("there is no file at %s", p)}
	}
	if err != nil {
		return "", nil, filesFailure("reading the file", err)
	}
	return p, r, nil
}

func (f Files) readTable(ctx context.Context, s fileStore, conn, in map[string]any) (map[string]any, error) {
	p, r, err := tableFile(ctx, s, in)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, tableMaxFile+1))
	if err != nil {
		return nil, filesFailure("reading the file", err)
	}
	ts, err := readTables(p, b, headless(conn, p))
	if err != nil {
		return nil, err
	}
	t, err := pickSheet(ts, str(in["sheet"]))
	if err != nil {
		return nil, err
	}
	out := tableRows(t, in)
	out["path"] = p
	out["says"] = []any{fmt.Sprintf("%s of %d match.", plural(out["total"].(int), "row", "rows"), len(t.Rows))}
	return out, nil
}

// Stream gives the rows of a spreadsheet as they arrive.
func (f Files) Stream(ctx context.Context, call Call, each func(map[string]any) error) (bool, error) {
	if call.Action != "read_table" {
		return false, nil
	}
	s, _, err := f.open(ctx, call.Connection)
	if err != nil {
		return true, err
	}
	defer s.Close()
	p, r, err := tableFile(ctx, s, call.Input)
	if err != nil {
		return true, err
	}
	defer r.Close()
	return true, streamTable(ctx, p, r, call.Input, headless(call.Connection, p), func(part map[string]any) error {
		part["path"] = p
		return each(part)
	})
}

func (f Files) listAction(ctx context.Context, s fileStore, in map[string]any) (map[string]any, error) {
	dir, err := cleanRel(str(in["folder"]))
	if err != nil {
		return nil, err
	}
	limit := min(max(num(in["limit"], 200), 1), 5000)
	var entries []fileEntry
	if yes(in["recursive"]) {
		_, err = walk(ctx, s, dir, limit+1, func(e fileEntry) { entries = append(entries, e) })
	} else {
		entries, err = s.List(ctx, dir)
	}
	if err != nil {
		return nil, filesFailure("listing the folder", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	more := len(entries) > limit
	if more {
		entries = entries[:limit]
	}
	rows := make([]any, len(entries))
	for i, e := range entries {
		rows[i] = e.row()
	}
	return map[string]any{"entries": rows, "count": len(rows), "more": more}, nil
}

func (f Files) usageAction(ctx context.Context, s fileStore, in map[string]any) (map[string]any, error) {
	dir, err := cleanRel(str(in["folder"]))
	if err != nil {
		return nil, err
	}
	var files, folders int
	var bytes int64
	cut, err := walk(ctx, s, dir, filesWalkMax, func(e fileEntry) {
		if e.Folder {
			folders++
			return
		}
		files++
		bytes += e.Size
	})
	if err != nil {
		return nil, filesFailure("listing the files", err)
	}
	says := fmt.Sprintf("%s in %s, %s in all.", plural(files, "file", "files"), plural(folders, "folder", "folders"), sizeText(bytes))
	if cut {
		says = fmt.Sprintf("At least %s: incentru stopped counting after %d files and folders.", strings.TrimSuffix(says, "."), filesWalkMax)
	}
	return map[string]any{"files": files, "folders": folders, "bytes": bytes, "size_text": sizeText(bytes),
		"partial": cut, "says": []any{says}}, nil
}

// pickFiles walks the files under the input's folder and keeps those keep says, sorted by less,
// at most 200 or the input's limit.
func pickFiles(ctx context.Context, s fileStore, in map[string]any, keep func(fileEntry) bool,
	less func(a, b fileEntry) bool) ([]fileEntry, int64, bool, error) {
	dir, err := cleanRel(str(in["folder"]))
	if err != nil {
		return nil, 0, false, err
	}
	var found []fileEntry
	var bytes int64
	cut, err := walk(ctx, s, dir, filesWalkMax, func(e fileEntry) {
		if !e.Folder && keep(e) {
			found = append(found, e)
			bytes += e.Size
		}
	})
	if err != nil {
		return nil, 0, false, filesFailure("listing the files", err)
	}
	sort.Slice(found, func(i, j int) bool { return less(found[i], found[j]) })
	return found, bytes, cut, nil
}

func entryRows(es []fileEntry, limit int) ([]any, bool) {
	more := len(es) > limit
	if more {
		es = es[:limit]
	}
	rows := make([]any, len(es))
	for i, e := range es {
		rows[i] = e.row()
	}
	return rows, more
}

func (f Files) oldFiles(ctx context.Context, s fileStore, in map[string]any) (map[string]any, error) {
	days := max(num(in["days"], 365), 1)
	before := f.now().Add(-time.Duration(days) * 24 * time.Hour)
	found, bytes, cut, err := pickFiles(ctx, s, in, func(e fileEntry) bool { return e.Modified.Before(before) },
		func(a, b fileEntry) bool { return a.Modified.Before(b.Modified) })
	if err != nil {
		return nil, err
	}
	rows, more := entryRows(found, min(max(num(in["limit"], 200), 1), 5000))
	return map[string]any{"entries": rows, "count": len(found), "bytes": bytes, "size_text": sizeText(bytes),
		"more": more, "partial": cut,
		"says": []any{fmt.Sprintf("%s not changed in %d days, %s in all.", plural(len(found), "file", "files"), days, sizeText(bytes))}}, nil
}

func (f Files) largeFiles(ctx context.Context, s fileStore, in map[string]any) (map[string]any, error) {
	mb := max(num(in["megabytes"], 100), 1)
	found, bytes, cut, err := pickFiles(ctx, s, in, func(e fileEntry) bool { return e.Size >= int64(mb)*1_000_000 },
		func(a, b fileEntry) bool { return a.Size > b.Size })
	if err != nil {
		return nil, err
	}
	rows, more := entryRows(found, min(max(num(in["limit"], 200), 1), 5000))
	return map[string]any{"entries": rows, "count": len(found), "bytes": bytes, "size_text": sizeText(bytes),
		"more": more, "partial": cut,
		"says": []any{fmt.Sprintf("%s of %d MB or more, %s in all.", plural(len(found), "file", "files"), mb, sizeText(bytes))}}, nil
}

// backupCheck is what latest_backup finds.
type backupCheck struct {
	Folder  string
	Found   bool
	Newest  fileEntry
	Age     float64
	Recent  bool
	Prev    int64
	Smaller bool
	Hours   int
}

func (f Files) findBackup(ctx context.Context, s fileStore, conn, in map[string]any) (backupCheck, error) {
	folder := str(in["folder"])
	if strings.TrimSpace(folder) == "" {
		folder = str(conn["backup_folder"])
	}
	dir, err := cleanRel(folder)
	if err != nil {
		return backupCheck{}, err
	}
	pattern := strings.TrimSpace(str(in["pattern"]))
	if pattern == "" {
		pattern = strings.TrimSpace(str(conn["backup_pattern"]))
	}
	if _, err := path.Match(pattern, ""); err != nil {
		return backupCheck{}, invalidf("%q is not a file name pattern: use * for any letters, such as *.tar.gz", pattern)
	}
	hours := num(in["hours"], 0)
	if hours <= 0 {
		hours = num(conn["backup_hours"], 26)
	}
	if hours <= 0 {
		hours = 26
	}
	entries, err := s.List(ctx, dir)
	if err != nil {
		return backupCheck{}, filesFailure("listing the backup folder", err)
	}
	var files []fileEntry
	for _, e := range entries {
		if e.Folder {
			continue
		}
		if ok, _ := path.Match(pattern, e.name()); pattern == "" || ok {
			files = append(files, e)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Modified.After(files[j].Modified) })
	b := backupCheck{Folder: dir, Hours: hours}
	if dir == "" {
		b.Folder = "the main folder"
	}
	if len(files) == 0 {
		return b, nil
	}
	b.Found, b.Newest = true, files[0]
	b.Age = f.now().Sub(b.Newest.Modified).Hours()
	b.Recent = b.Age <= float64(hours)
	if len(files) > 1 {
		b.Prev = files[1].Size
		b.Smaller = b.Prev > 0 && b.Newest.Size*2 < b.Prev
	}
	return b, nil
}

func (b backupCheck) says() string { return b.saysMsg().English() + "." }

// saysMsg is says without its full stop, in a form any language can be made from.
func (b backupCheck) saysMsg() i18n.Msg {
	folder, age := i18n.V(b.Folder), ageMsg(b.Age)
	switch {
	case !b.Found:
		return i18n.F("No backup in %s", folder)
	case !b.Recent:
		return i18n.F("The newest backup in %s is %s old, more than %s", folder, age,
			i18n.P(b.Hours, "%d hour", "%d hours"))
	case b.Smaller:
		return i18n.F("The newest backup in %s is %s old but less than half the size of the one before (%s, before %s)",
			folder, age, i18n.V(sizeText(b.Newest.Size)), i18n.V(sizeText(b.Prev)))
	}
	return i18n.F("The newest backup in %s is %s old, %s", folder, age, i18n.V(sizeText(b.Newest.Size)))
}

// ageText is a number of hours as people say it: "40 minutes", "5 hours", "3 days".
func ageText(hours float64) string { return ageMsg(hours).English() }

// ageMsg is ageText in a form any language can be made from.
func ageMsg(hours float64) i18n.Msg {
	switch {
	case hours < 1:
		n := max(int(hours*60), 0)
		return i18n.P(n, "%d minute", "%d minutes")
	case hours < 48:
		return i18n.P(int(hours), "%d hour", "%d hours")
	}
	return i18n.P(int(hours/24), "%d day", "%d days")
}

func (b backupCheck) output() map[string]any {
	out := map[string]any{"found": b.Found, "recent": b.Recent, "says": []any{b.says()}}
	if b.Found {
		out["newest"] = b.Newest.row()
		out["age_hours"] = float64(int(b.Age*10)) / 10
		out["previous_size"] = b.Prev
		out["smaller_than_previous"] = b.Smaller
	}
	return out
}

func (f Files) latestBackup(ctx context.Context, s fileStore, conn, in map[string]any) (map[string]any, error) {
	b, err := f.findBackup(ctx, s, conn, in)
	if err != nil {
		return nil, err
	}
	return b.output(), nil
}

func (f Files) watchBackupOld(ctx context.Context, s fileStore, conn, in map[string]any) (map[string]any, error) {
	b, err := f.findBackup(ctx, s, conn, in)
	if err != nil {
		return nil, err
	}
	out := b.output()
	bad := !b.Found || !b.Recent || b.Smaller
	out["found"], out["count"], out["items"] = bad, 0, []any{}
	if bad {
		item := map[string]any{"folder": b.Folder, "says": b.says()}
		out["count"], out["items"] = 1, []any{item}
	}
	return out, nil
}

// uploadName checks the name of a file to upload.
func uploadName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", invalidf("give the file a name, such as report.txt")
	}
	if strings.ContainsAny(name, `/\:*?"<>|`) || strings.HasPrefix(name, ".") {
		return "", invalidf("%q can't be a file name: leave out folders and the characters / \\ : * ? \" < > |", name)
	}
	return name, nil
}

func (f Files) upload(ctx context.Context, s fileStore, in map[string]any) (map[string]any, error) {
	dir, err := cleanRel(str(in["folder"]))
	if err != nil {
		return nil, err
	}
	name, err := uploadName(str(in["name"]))
	if err != nil {
		return nil, err
	}
	p := path.Join(dir, name)
	if !yes(in["replace"]) {
		entries, err := s.List(ctx, dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, filesFailure("looking in the folder", err)
		}
		for _, e := range entries {
			if e.Path == p {
				return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_CONFLICT, NoSideEffects: true,
					Message: fmt.Sprintf("there is already a file called %s there: choose another name, or say to replace it", name)}
			}
		}
	}
	content := str(in["content"])
	if err := s.Put(ctx, p, strings.NewReader(content), int64(len(content))); err != nil {
		return nil, filesFailure("uploading the file", err)
	}
	return map[string]any{"path": p, "size": len(content), "size_text": sizeText(int64(len(content))),
		"says": []any{fmt.Sprintf("Uploaded a file of %s.", sizeText(int64(len(content))))}}, nil
}

// filesSeen is what the new-files watch remembers: every path it has seen.
type filesSeen struct {
	Seen  bool     `json:"seen"`
	Paths []string `json:"paths,omitempty"`
}

func (f Files) watchNewFiles(ctx context.Context, s fileStore, a fileAddress, conn map[string]any) (map[string]any, error) {
	var mem filesSeen
	key := str(conn["address"])
	recallJSON(f.Dir, "files", key, &mem)
	known := make(map[string]bool, len(mem.Paths))
	for _, p := range mem.Paths {
		known[p] = true
	}
	var paths []string
	var fresh []fileEntry
	if _, err := walk(ctx, s, "", filesRememberMx, func(e fileEntry) {
		if e.Folder {
			return
		}
		paths = append(paths, e.Path)
		if mem.Seen && !known[e.Path] {
			fresh = append(fresh, e)
		}
	}); err != nil {
		return nil, filesFailure("listing the files", err)
	}
	if err := rememberJSON(f.Dir, "files", key, filesSeen{Seen: true, Paths: paths}); err != nil {
		return nil, err
	}
	rows, _ := entryRows(fresh, 200)
	out := map[string]any{"found": len(fresh) > 0, "count": len(fresh), "items": rows}
	if !mem.Seen {
		out["first_check"] = true
		out["says"] = []any{fmt.Sprintf("First check: %s noted.", plural(len(paths), "file", "files"))}
	} else {
		out["says"] = []any{fmt.Sprintf("%s since the last check.", plural(len(fresh), "new file", "new files"))}
	}
	return out, nil
}

// filesFailure turns an error from a store into one that says what failed.
func filesFailure(what string, err error) error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, os.ErrNotExist) {
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, NoSideEffects: true,
			Message: fmt.Sprintf("%s: the folder isn't there", what)}
	}
	if errors.Is(err, os.ErrPermission) {
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
			Message: fmt.Sprintf("%s: not allowed", what)}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_TIMEOUT, Message: fmt.Sprintf("%s took too long", what)}
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, Message: fmt.Sprintf("%s: %v", what, err)}
	}
	return &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, Message: fmt.Sprintf("%s: %v", what, err)}
}

// Test connects, lists the connection's folder and, when a backup folder is set, looks at the
// newest backup.
func (f Files) Test(ctx context.Context, conn map[string]any) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	s, a, err := f.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	entries, err := s.List(ctx, "")
	if err != nil {
		return nil, filesFailure("listing the folder", err)
	}
	files, folders := 0, 0
	for _, e := range entries {
		if e.Folder {
			folders++
		} else {
			files++
		}
	}
	checks := []any{checkMsg("connected", i18n.F("Connected over %s", a.overMsg()),
		i18n.F("%s and %s in the folder", i18n.P(files, "%d file", "%d files"), i18n.P(folders, "%d folder", "%d folders")))}
	if strings.TrimSpace(str(conn["backup_folder"])) != "" {
		b, err := f.findBackup(ctx, s, conn, nil)
		if err != nil {
			ok := false
			checks = append(checks, probeMsg("backup", &ok, i18n.Msg{}, i18n.V(errorText(err)), i18n.Msg{},
				i18n.V("Check the backup folder's name."), "latest_backup"))
		} else {
			ok := b.Found && b.Recent && !b.Smaller
			yes := i18n.F("Newest backup %s old", ageMsg(b.Age))
			checks = append(checks, probeMsg("backup", &ok, yes, b.saysMsg(), i18n.Msg{}, i18n.Msg{}, "latest_backup"))
		}
	}
	return withChecks(map[string]any{"ok": true}, checks, map[string]any{"files": files, "folders": folders}), nil
}

// PreviewPlan shows the file an upload makes.
func (Files) PreviewPlan(action string, input map[string]any) *PreviewPlan {
	if action != "upload" {
		return nil
	}
	dir, err := cleanRel(str(input["folder"]))
	if err != nil {
		return nil
	}
	name, err := uploadName(str(input["name"]))
	if err != nil {
		return nil
	}
	size := int64(len(str(input["content"])))
	plan := &PreviewPlan{Undo: UndoYes}
	plan.SetUndo(i18n.F("Delete the new file."))
	if yes(input["replace"]) {
		plan.Undo = UndoNo
		plan.SetUndo(i18n.F("A file it replaces can't be brought back."))
	}
	p := path.Join(dir, name)
	plan.Build = func(map[string]any) (string, []PreviewRow, error) {
		return p, []PreviewRow{
			Row(i18n.F("File"), i18n.V(p)),
			Row(i18n.F("Size"), i18n.V(sizeText(size))),
		}, nil
	}
	return plan
}
