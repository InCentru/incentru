// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"crypto/subtle"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

// FilesUser is the account the demo connection opens the shared files with.
const FilesUser = "hana.sato"

// FilesDescription says what the shared files are, for the demo connection's description.
const FilesDescription = `Example Org's shared files (WebDAV): the daily backups in backups, monthly reports in reports, and
finished work in old-projects.`

// maxUpload is the largest file the shared files take.
const maxUpload = 10 << 20

// Files is Example Org's shared files, which answer under /files as a WebDAV server does: folders
// can be listed and made, and files uploaded. Only names, sizes and dates are kept, and what is in
// reports/staff.csv: nothing else can be read.
type Files struct {
	// Key is FilesUser's password. Without one nobody gets in.
	Key string
	// Log is told about each change, with the values received.
	Log func(format string, a ...any)

	mu      sync.Mutex
	entries map[string]sharedFile // by path, without a slash at either end; the top folder is ""
}

type sharedFile struct {
	folder   bool
	size     int64
	modified time.Time
	text     string // what is in it, when it can be read
}

// NewFiles returns the shared files as they are at now. The newest backup is three days old.
func NewFiles(now time.Time) *Files {
	f := &Files{entries: map[string]sharedFile{}}
	for _, dir := range []string{"", "backups", "reports", "old-projects"} {
		f.entries[dir] = sharedFile{folder: true, modified: now.Add(-days(3))}
	}
	add := func(name string, size int64, at time.Time) { f.entries[name] = sharedFile{size: size, modified: at} }
	night := now.Truncate(24 * time.Hour).Add(2 * time.Hour)
	for ago := 3; ago <= 16; ago++ {
		at := night.Add(-days(ago))
		add("backups/example-org-"+at.Format(time.DateOnly)+".tar.gz", 1_240_000_000-int64(ago)*3_100_000, at)
	}
	month := time.Date(now.Year(), now.Month(), 1, 8, 0, 0, 0, time.UTC)
	for i := range 6 {
		m := month.AddDate(0, -i, 0)
		add("reports/shop-"+m.AddDate(0, -1, 0).Format("2006-01")+".csv", 48_000+int64(i)*1_700, m)
	}
	// The people in the directory, and two who are not in it yet.
	staff := "User name,Full name,Department,Start\n"
	for i, p := range people {
		staff += p.uid + "," + p.given + " " + p.family + "," + p.department + "," + month.AddDate(-1, -i, 0).Format(time.DateOnly) + "\n"
	}
	for _, p := range [][2]string{{"noor.aziz", "Noor Aziz"}, {"leo.fischer", "Leo Fischer"}} {
		staff += p[0] + "," + p[1] + ",Sales," + month.AddDate(0, 1, 0).Format(time.DateOnly) + "\n"
	}
	f.entries["reports/staff.csv"] = sharedFile{size: int64(len(staff)), modified: month, text: staff}
	add("old-projects/product-video.mp4", 4_800_000_000, now.Add(-days(520)))
	add("old-projects/brochure.pdf", 18_400_000, now.Add(-days(610)))
	add("old-projects/office-move-plan.xlsx", 96_000, now.Add(-days(700)))
	return f
}

func (f *Files) log(format string, v ...any) {
	if f.Log != nil {
		f.Log(format, v...)
	}
}

func (f *Files) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, password, _ := r.BasicAuth()
	if f.Key == "" || user != FilesUser || subtle.ConstantTimeCompare([]byte(password), []byte(f.Key)) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="Example Org's shared files"`)
		http.Error(w, "sign in", http.StatusUnauthorized)
		return
	}
	name := strings.Trim(path.Clean("/"+strings.TrimPrefix(r.URL.Path, "/files")), "/")
	var size int64
	if r.Method == http.MethodPut {
		n, err := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, maxUpload))
		if err != nil {
			http.Error(w, "the file is larger than 10 MB", http.StatusRequestEntityTooLarge)
			return
		}
		size = n
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	have, found := f.entries[name]
	switch r.Method {
	case "PROPFIND":
		if !found {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		f.list(w, name, have.folder && r.Header.Get("Depth") != "0")
	case http.MethodGet:
		if have.text == "" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		f.log("files: read %s", name)
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		_, _ = io.WriteString(w, have.text)
	case "MKCOL", http.MethodPut:
		dir := strings.TrimSuffix(path.Dir("/"+name), "/")
		if parent := f.entries[strings.TrimPrefix(dir, "/")]; !parent.folder {
			http.Error(w, "there is no such folder", http.StatusConflict)
			return
		}
		if found && (have.folder || r.Method == "MKCOL") {
			http.Error(w, "it is there already", http.StatusMethodNotAllowed)
			return
		}
		f.entries[name] = sharedFile{folder: r.Method == "MKCOL", size: size, modified: time.Now().UTC()}
		f.log("files: saved %s", name)
		w.WriteHeader(map[bool]int{true: http.StatusNoContent, false: http.StatusCreated}[found])
	default:
		w.Header().Set("Allow", "PROPFIND, GET, MKCOL, PUT")
		http.Error(w, "use PROPFIND, GET, MKCOL or PUT", http.StatusMethodNotAllowed)
	}
}

// list answers with the entry called name and, for a folder, what is directly in it.
func (f *Files) list(w http.ResponseWriter, name string, inside bool) {
	names := []string{name}
	if inside {
		for n := range f.entries {
			if n != name && strings.Trim(path.Dir("/"+n), "/") == name {
				names = append(names, n)
			}
		}
		slices.Sort(names[1:])
		f.log("files: listed /%s", name)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	fmt.Fprint(w, xml.Header, `<d:multistatus xmlns:d="DAV:">`)
	for _, n := range names {
		e := f.entries[n]
		href, prop := path.Join("/files", n), fmt.Sprintf("<d:resourcetype/><d:getcontentlength>%d</d:getcontentlength>", e.size)
		if e.folder {
			href, prop = href+"/", "<d:resourcetype><d:collection/></d:resourcetype>"
		}
		fmt.Fprint(w, "<d:response><d:href>")
		xml.EscapeText(w, []byte((&url.URL{Path: href}).EscapedPath()))
		fmt.Fprintf(w, "</d:href><d:propstat><d:prop>%s<d:getlastmodified>%s</d:getlastmodified></d:prop>"+
			"<d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>", prop, e.modified.UTC().Format(http.TimeFormat))
	}
	fmt.Fprint(w, "</d:multistatus>")
}
