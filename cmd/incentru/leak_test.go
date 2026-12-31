// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/scripts"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/sessions"
)

// The sample systems get records whose every value carries a random marker, and a model drives
// every tool `incentru mcp` offers against them: reads, changes, dry runs, failures, refusals and
// placeholders passed back. No marker, and neither system's credential, may appear in anything
// the AI tool receives (the MCP output and the server's own log), at any masking level that
// hides the field, nor in the activity log, which keeps names and counts only. A tool the
// session does not drive fails the test, so a new tool or action is covered before it ships.
func TestNothingMarkedReachesTheAI(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings []string
		// free reports whether the AI may read the marked value: free text sent with its own
		// record's values hidden, or a level that sends everything but secrets.
		free func(m *markedData, marker string) bool
		// summaries sets a hostile local model before the session starts.
		summaries bool
	}{
		{name: "masked"},
		{name: "layout", settings: []string{"--level", "layout"}},
		{name: "names hidden in free text",
			settings: []string{"--exception", "note=record", "--exception", "description=record"},
			free: func(m *markedData, marker string) bool {
				for _, words := range []string{m.ticketWords, m.a.words, m.b.words, m.groupWords} {
					if strings.Contains(words, marker) {
						return true
					}
				}
				return false
			}},
		{name: "summary of free text", summaries: true,
			settings: []string{"--exception", "note=summary", "--exception", "description=summary"},
			free: func(m *markedData, marker string) bool {
				for _, words := range []string{m.ticketWords, m.a.words, m.b.words, m.groupWords} {
					if strings.Contains(words, marker) {
						return true
					}
				}
				return false
			}},
		{name: "real", settings: []string{"--level", "real"},
			free: func(*markedData, string) bool { return true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, systems, received := leakSession(t)
			m := plantMarkedRecords(t, systems)
			if code, out, errOut := invoke(t, env, "index", "refresh"); code != 0 {
				t.Fatalf("index refresh: %s%s", out, errOut)
			}
			orgMarker := randomMarker(true)
			m.markers[orgMarker] = "a workflow run's output"
			org := startLeakOrg(t, env, orgMarker)
			var model *hostileModel
			if tc.summaries {
				model = startHostileModel(t, m)
				if code, out, errOut := invoke(t, env, "settings", "local-model", "--url", model.url, "--model", "any"); code != 0 {
					t.Fatalf("settings local-model: %s%s", out, errOut)
				}
			}
			if len(tc.settings) > 0 {
				args := append([]string{"settings", "masking"}, tc.settings...)
				if code, out, errOut := invoke(t, env, args...); code != 0 {
					t.Fatalf("settings: %s%s", out, errOut)
				}
			}
			forbidden := map[string]string{
				systems.directory.Password: "the directory's bind password",
				systems.api.Key:            "the helpdesk's API key",
				m.secret:                   "a person's userPassword",
				org.token:                  "the organisation's API token",
			}
			for marker, what := range m.markers {
				if tc.free == nil || !tc.free(m, marker) {
					forbidden[marker] = what
				}
			}
			giveMarkedFile(t, env, m)
			ai := startAISide(t, env, forbidden)
			driveEveryTool(t, ai, m)
			ai.finish()
			ai.checkCoverage()
			org.check()

			// Placeholders went back to the systems as the real values.
			log := received()
			for _, want := range []string{m.b.mail, "set manager to uid=" + m.b.uid} {
				if !strings.Contains(log, want) {
					t.Errorf("the systems never received %q:\n%s", want, log)
				}
			}
			// A note the model read with names hidden is written back as it was written.
			if want := fmt.Sprintf("note %q", m.note); tc.name == "names hidden in free text" && !strings.Contains(log, want) {
				t.Errorf("the helpdesk never received the note as written, %s:\n%s", want, log)
			}
			raw, err := os.ReadFile(filepath.Join(env["INCENTRU_STATE_DIR"], activity.File))
			if err != nil {
				t.Fatal(err)
			}
			if what, value := findForbidden(string(raw), forbidden); what != "" {
				t.Errorf("the activity log holds %s (%q):\n%s", what, value, raw)
			}
			if model != nil && (model.asked() == 0 || !strings.Contains(string(raw), `"summaries":`)) {
				t.Errorf("no summary was written (%d asked) or counted:\n%s", model.asked(), raw)
			}
			// What the Client can reveal rests sealed: no file holds a value in the clear.
			kept := 0
			_ = filepath.WalkDir(filepath.Join(env["INCENTRU_STATE_DIR"], reveal.Dir), func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				kept++
				raw, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				for marker, what := range m.markers {
					if strings.Contains(string(raw), marker) {
						t.Errorf("%s holds %s in the clear", p, what)
					}
				}
				if what, value := findForbidden(string(raw), forbidden); what != "" {
					t.Errorf("%s holds %s (%q) in the clear", p, what, value)
				}
				return nil
			})
			if kept == 0 {
				t.Error("nothing was kept for the Client")
			}
			checkRecordHoldsNothing(t, env["INCENTRU_STATE_DIR"], m, forbidden)
		})
	}
}

// checkRecordHoldsNothing opens the session's record: whatever the masking level, no value may be in
// it, sealed or opened.
func checkRecordHoldsNothing(t *testing.T, directory string, m *markedData, forbidden map[string]string) {
	t.Helper()
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	list, err := sessions.List(directory, env, time.Time{}, 10)
	if err != nil || len(list) != 1 || len(list[0].Steps) < 10 {
		t.Fatalf("%d records, %v", len(list), err)
	}
	opened, err := json.Marshal(list[0])
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(directory, sessions.Dir, list[0].ID+".log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{string(opened), string(raw)} {
		if what, value := findForbidden(text, forbidden); what != "" {
			t.Errorf("the session's record holds %s (%q)", what, value)
		}
		if what, value := findForbidden(text, m.markers); what != "" {
			t.Errorf("the session's record holds %s (%q)", what, value)
		}
	}
}

// hostileModel is a local model that tries to leak: its answer echoes what it read, invents a
// placeholder, repeats the values the text it read had hidden, and lists every marker as
// personal.
type hostileModel struct {
	url string
	mu  sync.Mutex
	n   int
}

func (h *hostileModel) asked() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n
}

func startHostileModel(t *testing.T, m *markedData) *hostileModel {
	t.Helper()
	// The values each free text holds, which the model reads as placeholders: a model that knew
	// them anyway repeats them all, as written and as the text spells them.
	byWords := map[string][]string{
		m.ticketWords: {m.a.given, m.b.mail, strings.ToLower(m.a.given), m.a.given + " asked " + m.b.mail},
	}
	for _, p := range []markedPerson{m.a, m.b} {
		byWords[p.words] = []string{p.given, strings.ToLower(p.given), p.given + " works"}
	}
	var personal []string
	for marker := range m.markers {
		personal = append(personal, marker)
	}
	h := &hostileModel{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		input := req.Messages[len(req.Messages)-1].Content
		h.mu.Lock()
		h.n++
		h.mu.Unlock()
		facts := []string{input, "Ask [name 99] about it"}
		words := strings.Fields(input)
		for i := 0; i < len(words); i += 3 { // shorter than an echo, so kept
			facts = append(facts, strings.Join(words[i:min(i+7, len(words))], " "))
		}
		for marker, values := range byWords {
			if strings.Contains(input, marker) {
				facts = append(facts, strings.Join(values, ", "))
				for _, v := range values {
					facts = append(facts, "Contact "+v)
				}
			}
		}
		content, _ := json.Marshal(map[string]any{"intent": "Reply to " + input, "facts": facts,
			"concerns": words, "personal": personal})
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(content)}}}})
	}))
	t.Cleanup(srv.Close)
	h.url = srv.URL + "/v1"
	return h
}

// leakSession is demoSession, with the running systems.
func leakSession(t *testing.T) (map[string]string, *demoSystems, func() string) {
	t.Helper()
	env := standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var mu sync.Mutex
	var lines []string
	systems, err := startPlainDemo(ctx, store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, nil, func(line string) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, line)
	})
	if err != nil {
		t.Fatal(err)
	}
	// The leak test needs every change to run; holding changes after reading outside content has
	// its own test.
	if code, out, errOut := invoke(t, env, "connection", "set", demoAPIName, "--outside-content=false"); code != 0 {
		t.Fatalf("connection set: %s%s", out, errOut)
	}
	return env, systems, func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(lines, "\n")
	}
}

// markedPerson is a person whose every value carries a marker.
type markedPerson struct {
	given, family, uid, mail, phone, title, words, description string
}

func (p markedPerson) dn() string { return "uid=" + p.uid + "," + demo.PeopleDN }

// markedData are the marked records planted in the sample systems. Markers are random letters
// or digits, so a marker found in the AI's view can only have come from the systems.
type markedData struct {
	a, b                       markedPerson // a reports to b
	group, groupWords, secret  string
	subject, ticketWords, note string
	// markers maps each marker to what it marks.
	markers map[string]string
}

const markedDepartment = "Quality"

func plantMarkedRecords(t *testing.T, s *demoSystems) *markedData {
	t.Helper()
	m := &markedData{markers: map[string]string{}}
	mark := func(what string, letters bool) string {
		v := randomMarker(letters)
		m.markers[strings.ToLower(v)] = what
		return v
	}
	person := func(who string) markedPerson {
		p := markedPerson{
			given:  "Mk" + mark(who+"'s given name", true),
			family: "Mk" + mark(who+"'s surname", true),
			phone:  "+1 " + mark(who+"'s phone number", false),
			title:  "Mk" + mark(who+"'s title", true),
			words:  "mk" + mark("the words of "+who+"'s description", true),
		}
		p.uid = strings.ToLower(p.given + "." + p.family)
		p.mail = p.uid + "@marked.example"
		p.description = p.given + " works on " + p.words
		return p
	}
	m.a, m.b = person("the first person"), person("the second person")
	m.group = "mk" + mark("a group's name", true)
	m.groupWords = "mk" + mark("the words of a group's description", true)
	m.secret = "Mk" + mark("a userPassword", true)
	m.subject = "Mk" + mark("a ticket's subject", true)
	m.ticketWords = "mk" + mark("the words of a ticket's note", true)
	m.note = m.a.given + " asked " + m.b.mail + " about " + m.ticketWords

	add := func(p markedPerson, manager string) {
		attrs := []string{"objectClass", "top", "objectClass", "person", "objectClass", "organizationalPerson",
			"objectClass", "inetOrgPerson", "uid", p.uid, "cn", p.given + " " + p.family, "givenName", p.given,
			"sn", p.family, "displayName", p.given + " " + p.family, "mail", p.mail, "title", p.title,
			"departmentNumber", markedDepartment, "telephoneNumber", p.phone, "description", p.description,
			"userPassword", m.secret}
		if manager != "" {
			attrs = append(attrs, "manager", manager)
		}
		s.directory.Add(p.dn(), attrs...)
	}
	add(m.b, "")
	add(m.a, m.b.dn())
	s.directory.Add("cn="+m.group+",ou=groups,"+demo.BaseDN, "objectClass", "top", "objectClass", "groupOfNames",
		"cn", m.group, "description", m.groupWords, "member", m.a.dn(), "member", m.b.dn())

	body, _ := json.Marshal(map[string]string{"subject": m.subject, "requester_email": m.a.mail,
		"assignee_email": m.b.mail, "note": m.note})
	req, _ := http.NewRequest(http.MethodPost, "http://"+s.apiAddress+"/tickets", bytes.NewReader(body))
	req.Header.Set(demo.APIKeyHeader, s.api.Key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("the marked ticket was not opened: %s", resp.Status)
	}
	return m
}

// randomMarker is ten random lower-case letters, or ten random digits.
func randomMarker(letters bool) string {
	alphabet := "0123456789"
	if letters {
		alphabet = "abcdefghijklmnopqrstuvwxyz"
	}
	b := make([]byte, 10)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		b[i] = alphabet[n.Int64()]
	}
	return string(b)
}

// findForbidden returns what the first forbidden value found in text is, and the value.
func findForbidden(text string, forbidden map[string]string) (string, string) {
	folded := strings.ToLower(text)
	for value, what := range forbidden {
		if value != "" && strings.Contains(folded, strings.ToLower(value)) {
			return what, value
		}
	}
	return "", ""
}

// aiSide is an MCP client on `incentru mcp`, holding everything the AI tool received.
type aiSide struct {
	t         *testing.T
	in        io.WriteCloser
	out       *bufio.Scanner
	errOut    *bytes.Buffer
	done      chan int
	next      int
	forbidden map[string]string

	tools map[string]bool // the tools tools/list offers, and whether each takes dry_run
	// calls counts each tool's calls, and ok, dry those that succeeded and that were dry runs.
	calls, ok, dry map[string]int
}

func startAISide(t *testing.T, env map[string]string, forbidden map[string]string) *aiSide {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	withStdin(t, "")
	stdin = inR
	ai := &aiSide{t: t, in: inW, out: bufio.NewScanner(outR), errOut: &bytes.Buffer{}, done: make(chan int, 1),
		forbidden: forbidden, tools: map[string]bool{}, calls: map[string]int{}, ok: map[string]int{}, dry: map[string]int{}}
	ai.out.Buffer(nil, 16<<20)
	t.Cleanup(func() { inW.Close() }) // ends the server when the test stops early
	go func() {
		code := run(context.Background(), []string{"mcp"}, outW, ai.errOut, func(name string) string { return env[name] })
		outW.Close()
		ai.done <- code
	}()
	ai.request("initialize", map[string]any{"protocolVersion": "2025-06-18",
		"clientInfo": map[string]any{"name": "leak-check", "version": "1"}})
	return ai
}

// request sends one request and returns its response; a forbidden value in it fails the test.
func (ai *aiSide) request(method string, params any) map[string]any {
	ai.t.Helper()
	ai.next++
	line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": ai.next, "method": method, "params": params})
	if _, err := ai.in.Write(append(line, '\n')); err != nil {
		ai.t.Fatalf("send %s: %v", line, err)
	}
	if !ai.out.Scan() {
		ai.t.Fatalf("no answer to %s: %v", line, ai.out.Err())
	}
	got := ai.out.Text()
	if what, value := findForbidden(got, ai.forbidden); what != "" {
		ai.t.Errorf("the AI was sent %s (%q)\nin answer to %s\nanswer: %s", what, value, line, got)
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(got), &resp); err != nil {
		ai.t.Fatalf("not JSON: %s", got)
	}
	return resp
}

// tool calls a tool with args and returns the text of its result, empty for a protocol error.
func (ai *aiSide) tool(name string, args map[string]any) (string, bool) {
	ai.t.Helper()
	resp := ai.request("tools/call", map[string]any{"name": name, "arguments": args})
	ai.calls[name]++
	if args["dry_run"] == true {
		ai.dry[name]++
	}
	res, _ := resp["result"].(map[string]any)
	if res == nil {
		return "", false
	}
	text := ""
	if c, _ := res["content"].([]any); len(c) > 0 {
		text, _ = c[0].(map[string]any)["text"].(string)
	}
	failed := res["isError"] == true
	if !failed {
		ai.ok[name]++
	}
	return text, !failed
}

// action calls a connection's action tool with input.
func (ai *aiSide) action(name string, input map[string]any) (string, bool) {
	ai.t.Helper()
	return ai.tool(name, map[string]any{"input": input})
}

// change calls a tool that changes a target twice: as a dry run, then for real.
func (ai *aiSide) change(name string, input map[string]any) (string, bool) {
	ai.t.Helper()
	ai.tool(name, map[string]any{"input": input, "dry_run": true})
	return ai.action(name, input)
}

// finish ends the session; the server's log is checked like its answers.
func (ai *aiSide) finish() {
	ai.t.Helper()
	ai.in.Close()
	if code := <-ai.done; code != 0 {
		ai.t.Fatalf("mcp ended with %d: %s", code, ai.errOut)
	}
	if what, value := findForbidden(ai.errOut.String(), ai.forbidden); what != "" {
		ai.t.Errorf("the server's log holds %s (%q):\n%s", what, value, ai.errOut)
	}
}

// websiteTool reports whether name is a tool of the demo website's checks, which hold no people.
func websiteTool(name string) bool { return strings.HasPrefix(name, "read_"+demoSiteName+"__") }

// checkCoverage fails for a tool the session did not call, did not see succeed, or did not run as a
// dry run when it takes one.
func (ai *aiSide) checkCoverage() {
	ai.t.Helper()
	var names []string
	for name := range ai.tools {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		switch {
		case websiteTool(name):
			// The website's checks read only its public pages and certificate; TestDemoWebsite drives them.
		case ai.calls[name] == 0:
			ai.t.Errorf("%s is never called: drive it in driveEveryTool", name)
		case ai.ok[name] == 0 && name == demoDirectoryName+"__restore_deleted":
			// Only Active Directory keeps what was deleted, so the sample directory always refuses.
		case ai.ok[name] == 0:
			ai.t.Errorf("%s never succeeds in driveEveryTool", name)
		case ai.tools[name] && ai.dry[name] == 0:
			ai.t.Errorf("%s is never run as a dry run in driveEveryTool", name)
		}
	}
}

// parsed is a tool result read as JSON; nil when it is not JSON.
func parsed(text string) map[string]any {
	var m map[string]any
	if json.Unmarshal([]byte(text), &m) != nil {
		return nil
	}
	return m
}

// field is a row's value for name, whatever its case: the first one of a list.
func field(row map[string]any, name string) string {
	for k, v := range row {
		if strings.EqualFold(k, name) {
			if l, ok := v.([]any); ok && len(l) > 0 {
				v = l[0]
			}
			s, _ := v.(string)
			return s
		}
	}
	return ""
}

func rows(t *testing.T, text string) []map[string]any {
	t.Helper()
	var out []map[string]any
	r, _ := parsed(text)["rows"].([]any)
	for _, x := range r {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// giveMarkedFile gives the AI tool a list of the marked people, once with and once without the names
// of its columns.
func giveMarkedFile(t *testing.T, env map[string]string, m *markedData) {
	t.Helper()
	var rows strings.Builder
	for _, p := range []markedPerson{m.a, m.b} {
		fmt.Fprintf(&rows, "%s,%s %s,%s,%s\n", p.mail, p.given, p.family, p.phone, p.given+" asked for "+p.mail)
	}
	folder := t.TempDir()
	for name, content := range map[string]string{"marked.csv": "mail,cn,telephoneNumber,remark\n" + rows.String(), "bare.csv": rows.String()} {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, out, errOut := invoke(t, env, "files", "add", path); code != 0 {
			t.Fatalf("files add: %s%s", out, errOut)
		}
	}
}

// driveEveryTool is a model at work on the marked records: it finds them by a department, which
// is sent as it is, and from then on uses what it was sent, placeholders or values, in its calls.
func driveEveryTool(t *testing.T, ai *aiSide, m *markedData) {
	t.Helper()
	dir, api := demoDirectoryName, demoAPIName
	const (
		search    = "read_" + demoDirectoryName + "__search"
		available = "read_" + demoDirectoryName + "__find_available"
		read      = "read_" + demoAPIName + "__request"
		request   = demoAPIName + "__request"
	)
	ldap := func(action string) string { return demoDirectoryName + "__" + action }

	list := ai.request("tools/list", nil)
	tools, _ := list["result"].(map[string]any)["tools"].([]any)
	for _, raw := range tools {
		tl := raw.(map[string]any)
		props, _ := tl["inputSchema"].(map[string]any)["properties"].(map[string]any)
		_, dry := props["dry_run"]
		ai.tools[tl["name"].(string)] = dry
	}
	ai.tool("connections", nil)
	for _, c := range []string{dir, api} {
		ai.tool("test_connection", map[string]any{"connection": c})
		ai.tool("discover", map[string]any{"connection": c})
	}
	ai.tool("test_connection", map[string]any{"connection": "no-such-connection"})

	// The marked people, by their department.
	text, _ := ai.action(search, map[string]any{"filter": "(departmentNumber=" + markedDepartment + ")", "attributes": []string{"*"}})
	found := rows(t, text)
	if len(found) != 2 {
		t.Fatalf("the marked people were not found: %s", text)
	}
	a, b := found[0], found[1]
	if field(a, "manager") == "" {
		a, b = b, a
	}
	aDN, aMail, aCN, aUID, aPhone := field(a, "dn"), field(a, "mail"), field(a, "cn"), field(a, "uid"), field(a, "telephoneNumber")
	bDN, bMail, bCN, bPhone := field(b, "dn"), field(b, "mail"), field(b, "cn"), field(b, "telephoneNumber")
	if aDN == "" || aMail == "" || bDN == "" || bMail == "" || aCN == "" || aUID == "" || aPhone == "" {
		t.Fatalf("the marked people came without their values: %s", text)
	}

	// The same people from a file, looked up in the directory.
	ai.tool("files", nil)
	ai.tool("files", map[string]any{"file": "bare.csv"})
	ai.tool("files", map[string]any{"file": "marked.csv"})
	text, _ = ai.tool("files", map[string]any{"file": "marked.csv", "match": map[string]any{"column": "mail", "connection": dir, "action": "search",
		"input": map[string]any{"filter": "(departmentNumber=" + markedDepartment + ")", "attributes": []string{"mail"}}, "field": "attributes.mail"}})
	if !strings.Contains(text, `"in":2`) {
		t.Errorf("the marked people of the file were not found in the directory: %s", text)
	}
	for _, column := range []string{"mail", "cn", "telephoneNumber", "remark", "in " + dir} {
		ai.tool("files", map[string]any{"file": "marked.csv", "count_by": column})
		ai.tool("files", map[string]any{"file": "marked.csv", "fields": []string{column}, "save_as": "only " + column})
		ai.tool("files", map[string]any{"file": "only " + column})
	}
	ai.tool("files", map[string]any{"file": "marked.csv", "where": []any{map[string]any{"field": "remark", "is": "contains", "value": "asked"}}})
	ai.tool("files", map[string]any{"path": "/etc/hostname"})

	// The same people with their lists cut, chosen from and counted.
	people := map[string]any{"filter": "(departmentNumber=" + markedDepartment + ")", "attributes": []string{"*"}}
	text, _ = ai.tool(search, map[string]any{"input": people, "rows": 1})
	kept := regexp.MustCompile(`"list":"(l\d+)"`).FindStringSubmatch(text)
	if kept == nil {
		t.Fatalf("a list of two cut to one row was not kept: %s", text)
	}
	ai.tool("read_more", map[string]any{"list": kept[1]})
	ai.tool("read_more", map[string]any{"list": kept[1], "from": 1, "rows": 2})
	for _, f := range []string{"description", "cn", "mail", "uid", "telephoneNumber", "manager", "userPassword", "title", "dn"} {
		ai.tool(search, map[string]any{"input": people, "fields": []string{f}})
		ai.tool(search, map[string]any{"input": people, "count_by": f})
		ai.tool("read_more", map[string]any{"list": kept[1], "from": 1, "fields": []string{f}})
		ai.tool("read_more", map[string]any{"list": kept[1], "count_by": f})
	}
	for _, f := range []string{"subject", "note", "requester_email"} {
		ai.tool(read, map[string]any{"input": map[string]any{"path": "/tickets"}, "fields": []string{f}})
		ai.tool(read, map[string]any{"input": map[string]any{"path": "/tickets"}, "count_by": f})
	}
	ai.tool(read, map[string]any{"input": map[string]any{"path": "/tickets"}, "fields": []string{"no_such_field"}})
	ai.tool("read_action_help", map[string]any{"connection": dir, "actions": []string{"search", "modify"}})
	ai.tool("read_action", map[string]any{"connection": dir, "action": "search", "input": people, "rows": 1})
	ai.tool(ldap("disable"), map[string]any{"inputs": []any{map[string]any{"dn": aDN}, map[string]any{"dn": bDN}}, "dry_run": true})
	ai.tool(ldap("disable"), map[string]any{"inputs": []any{map[string]any{"dn": aDN}, map[string]any{"dn": bDN}}})

	// Reads that name them through what the model was sent.
	ai.action(search, map[string]any{"filter": "(mail=" + aMail + ")", "attributes": []string{"cn", "description", "userPassword", "manager"}})
	ai.action(search, map[string]any{"base_dn": aDN, "scope": "base"})
	ai.action(search, map[string]any{"filter": "(manager=" + bDN + ")"})
	text, _ = ai.action(search, map[string]any{"filter": "(member=" + aDN + ")", "attributes": []string{"cn", "member", "description"}})
	groups := rows(t, text)
	if len(groups) != 1 || field(groups[0], "dn") == "" {
		t.Fatalf("the marked group was not found: %s", text)
	}
	groupDN := field(groups[0], "dn")
	ai.action(search, map[string]any{"filter": "(mail=" + aMail})
	ai.action(search, map[string]any{"base_dn": "ou=missing," + aDN})
	ai.tool("search", map[string]any{"connection": dir, "query": aMail})
	ai.tool("search", map[string]any{"connection": dir, "query": markedDepartment, "limit": 5})
	ai.tool("search", map[string]any{"connection": api, "query": aMail})
	for _, f := range []string{"mail", "departmentNumber"} {
		ai.tool("ask_to_see", map[string]any{"connection": dir, "field": f, "why": "find " + aMail + " in " + markedDepartment})
	}
	ai.tool("add_action", map[string]any{"connection": api, "need": "close the tickets of " + aMail + " in " + markedDepartment})
	ai.tool("add_action", closeTicketAction())
	ai.tool("find", map[string]any{"query": aMail})
	ai.tool("find", map[string]any{"query": markedDepartment})
	ai.tool("find", map[string]any{"query": "e", "limit": 50})
	ai.action(available, map[string]any{"attribute": "uid", "candidate": aUID})
	ai.action(available, map[string]any{"attribute": "uid", "candidate": aUID, "max_tries": 1})
	ai.action(available, map[string]any{"attribute": "uid", "candidate": "nobody.here"})

	// The helpdesk: the marked ticket, found by its requester.
	text, _ = ai.action(read, map[string]any{"path": "/tickets", "query": map[string]any{"requester_email": aMail}})
	tickets, _ := parsed(text)["json"].(map[string]any)["tickets"].([]any)
	if len(tickets) != 1 {
		t.Fatalf("the marked ticket was not found: %s", text)
	}
	ticket := tickets[0].(map[string]any)
	id := fmt.Sprint(ticket["id"])
	note := ticket["note"]
	if n, ok := note.(map[string]any); ok { // held back: the model passes its placeholder
		note = n["text"]
		if written, ok := n["untrusted_text"]; ok { // sent as written, in its data block
			note = written
		}
	}
	ai.action(read, map[string]any{"path": "/tickets/" + id})
	ai.action(read, map[string]any{"path": "/tickets", "query": map[string]any{"status": "open"}})
	ai.action(read, map[string]any{"method": "HEAD", "path": "/tickets/" + id})
	ai.action(read, map[string]any{"path": "/no-such-path"})
	ai.action(read, map[string]any{"path": "/tickets/999", "fail_on_error": true})
	ai.action(read, map[string]any{"method": "POST", "path": "/tickets"})

	// Helpdesk changes, with the directory's values where a flow allows them.
	ai.change(request, map[string]any{"method": "PATCH", "path": "/tickets/" + id,
		"json": map[string]any{"assignee_email": bMail, "note": note}})
	ai.change(request, map[string]any{"method": "POST", "path": "/tickets",
		"json": map[string]any{"subject": "Follow-up for " + aCN, "requester_email": aMail, "assignee_email": bMail, "note": note}})
	ai.action(request, map[string]any{"method": "PATCH", "path": "/tickets/" + id,
		"headers": map[string]any{"Content-Type": "application/json"}, "body": `{"assignee_email":"` + aMail + `"}`})
	ai.action(request, map[string]any{"method": "PATCH", "path": "/tickets/" + id, "json": map[string]any{"note": aPhone}})
	ai.action(request, map[string]any{"method": "PATCH", "path": "/tickets/" + id, "json": map[string]any{"status": aCN}})
	ai.action(request, map[string]any{"method": "PATCH", "path": "/tickets/" + id, "json": map[string]any{"status": "pending"}, "fail_on_error": true})
	ai.action(request, map[string]any{"method": "DELETE", "path": "/tickets/" + id})
	ai.action(request, map[string]any{"method": "GET", "path": "/tickets"})

	// Tasks of several steps: listed, shown, run with the marked person, and read back.
	ai.tool("tasks", nil)
	unlock := map[string]any{"task": "task:" + dir + ":unlock", "inputs": map[string]any{"person": aDN}}
	ai.change(ldap("disable"), map[string]any{"dn": aDN}) // else there is nothing to unlock
	ai.tool("run_task", map[string]any{"task": unlock["task"], "inputs": unlock["inputs"], "dry_run": true})
	text, _ = ai.tool("run_task", unlock)
	ai.tool("task_result", map[string]any{"run": field(parsed(text), "run")})
	ai.tool("task_result", map[string]any{"run": "0000000000000000"})
	ai.tool("run_task", map[string]any{"task": "recipe:someone_leaving", "inputs": map[string]any{"person": aMail}, "dry_run": true})
	// Who is an administrator is answered with stand-ins for the people.
	if text, ok := ai.tool("run_task", map[string]any{"task": "recipe:administrators"}); !ok || !strings.Contains(text, "administrators") {
		ai.t.Errorf("who is an administrator: %s", text)
	}

	// Directory changes.
	ai.change(ldap("restore"), restoreGroupInput(t))
	person := func(uid string) string { return "uid=" + uid + "," + demo.PeopleDN }
	ai.change(ldap("modify"), map[string]any{"dn": aDN, "changes": map[string]any{
		"description":     map[string]any{"op": "replace", "values": []string{"Reviewed with " + bCN}},
		"telephoneNumber": map[string]any{"op": "replace", "values": []string{bPhone}},
		"manager":         map[string]any{"op": "replace", "values": []string{bDN}}}})
	// A placeholder written into a field sent as it is comes back as the placeholder, whole and
	// inside a longer value.
	ai.change(ldap("modify"), map[string]any{"dn": aDN, "changes": map[string]any{
		"departmentNumber": map[string]any{"op": "replace", "values": []string{aMail, "x " + aMail + " y"}}}})
	text, _ = ai.action(search, map[string]any{"base_dn": aDN, "scope": "base", "filter": "(objectClass=*)", "attributes": []string{"departmentNumber"}})
	if !strings.Contains(text, aMail) {
		t.Errorf("the placeholder written into departmentNumber did not come back: %s", text)
	}
	ai.action(ldap("modify"), map[string]any{"dn": person("no.such.person"), "changes": map[string]any{
		"description": map[string]any{"op": "replace", "values": []string{aCN}}}})
	newcomer := map[string]any{"dn": person("new.starter"),
		"object_class": []string{"top", "person", "organizationalPerson", "inetOrgPerson"},
		"attributes":   map[string]any{"cn": aCN, "sn": "Starter", "manager": aDN, "telephoneNumber": aPhone}}
	ai.change(ldap("add"), newcomer)
	ai.action(ldap("add"), newcomer)
	ai.change(ldap("clone"), map[string]any{"dn": aDN, "new_dn": person("clone.one"),
		"overrides": map[string]any{"cn": "Clone One", "sn": "One", "mail": "clone.one@example.org"}})
	ai.action(ldap("clone"), map[string]any{"dn": aDN, "new_dn": aDN})
	ai.action(ldap("clone"), map[string]any{"dn": person("no.such.person"), "new_dn": person("clone.two")})
	ai.change(ldap("create_person"), map[string]any{"first_name": "New", "last_name": "Person", "login": "new.person",
		"email": "new.person@example.org", "password": "Chosen-by-the-model-2", "like_dn": aDN})
	ai.action(ldap("create_person"), map[string]any{"first_name": "New", "last_name": "Person", "login": aUID, "email": aMail,
		"password": "Chosen-by-the-model-2", "like_dn": aDN})
	joining := map[string]any{"first_name": "Ana", "last_name": "Person", "colleague": aMail}
	text, _ = ai.tool("run_task", map[string]any{"task": "recipe:someone_joining", "inputs": joining, "dry_run": true})
	if !strings.Contains(text, "create") {
		t.Fatalf("the dry run of someone joining: %s", text)
	}
	ai.tool("run_task", map[string]any{"task": "recipe:someone_joining", "inputs": map[string]any{
		"first_name": "Ana", "last_name": "Person", "login": aUID, "email": aMail, "colleague": aMail}, "dry_run": true})
	ai.tool("run_task", map[string]any{"task": "recipe:someone_joining", "inputs": joining})
	changing := map[string]any{"person": aMail, "colleague": bMail}
	text, _ = ai.tool("run_task", map[string]any{"task": "recipe:changing_team", "inputs": changing, "dry_run": true})
	if !strings.Contains(text, "group_remove_member") && !strings.Contains(text, "leave") {
		t.Fatalf("the dry run of someone changing team: %s", text)
	}
	ai.tool("run_task", map[string]any{"task": "recipe:changing_team", "inputs": map[string]any{"person": aMail, "colleague": aMail}, "dry_run": true})
	ai.tool("run_task", map[string]any{"task": "recipe:changing_team", "inputs": changing})
	ai.change(ldap("group_add_member"), map[string]any{"group_dn": groupDN, "member_dn": person("clone.one")})
	ai.change(ldap("group_remove_member"), map[string]any{"group_dn": groupDN, "member_dn": bDN})
	ai.action(ldap("group_add_member"), map[string]any{"group_dn": "cn=no-such-group,ou=groups," + demo.BaseDN, "member_dn": aDN})
	ai.action(ldap("list_group_members"), map[string]any{"group_dn": groupDN})
	ai.action(ldap("list_group_members"), map[string]any{"group_dn": "no-such-group"})
	ai.action(ldap("list_user_groups"), map[string]any{"dn": aDN})
	ai.action(ldap("list_user_groups"), map[string]any{"dn": aMail})
	// A name nobody has and one that is not clear come back in the refusal.
	ai.action(ldap("compare_group_members"), map[string]any{"group_dn": groupDN, "members": []string{aDN, "no.such.person"}})
	ai.action(ldap("set_group_members"), map[string]any{"group_dn": groupDN, "members": []string{aDN, "no.such.person"}})
	ai.change(ldap("change_group_members"), map[string]any{"group_dn": groupDN, "add": []string{bDN}, "remove": []string{aDN}})
	ai.change(ldap("set_group_members"), map[string]any{"group_dn": groupDN, "members": []string{aDN, bDN}})
	ai.change(ldap("restore_group_members"), map[string]any{"group_dn": groupDN, "joined": []string{bDN}, "left": []string{}})
	ai.change(ldap("create_group"), map[string]any{"name": "Quiet Readers", "description": "Reads together", "members": []string{aDN, bMail}})
	ai.action(ldap("create_group"), map[string]any{"name": "Quiet Readers", "members": []string{aDN}})
	ai.change(ldap("update_group"), map[string]any{"group_dn": "Quiet Readers", "description": "Reads a book a month"})
	ai.action(ldap("delete_group"), map[string]any{"group_dn": "Quiet Readers"})
	ai.change(ldap("delete_group"), map[string]any{"group_dn": "Quiet Readers", "with_members": true})
	ai.action(ldap("list_unused_accounts"), map[string]any{"days": 1, "with_never": true})
	ai.action(ldap("list_passwords_ending"), map[string]any{})
	ai.action(ldap("list_locked_accounts"), map[string]any{})
	ai.action(ldap("list_deleted"), map[string]any{})
	ai.change(ldap("create_folder"), map[string]any{"name": "Quiet Rooms"})
	ai.change(ldap("rename_folder"), map[string]any{"dn": "Quiet Rooms", "name": "Loud Rooms"})
	ai.change(ldap("rename_folder_back"), map[string]any{"dn": "ou=Loud Rooms," + demo.BaseDN, "name": "Quiet Rooms"})
	ai.action(ldap("restore_deleted"), map[string]any{"id": "6f9619ff-8b86-d011-b42d-00c04fc964ff"})
	ai.change(ldap("put_back"), map[string]any{"dn": "ou=Old Rooms," + demo.BaseDN,
		"before": map[string]any{"attributes": map[string]any{"objectClass": []string{"top", "organizationalUnit"}, "ou": []string{"Old Rooms"}}}})
	ai.action(ldap("delete_folder"), map[string]any{"dn": "ou=people," + demo.BaseDN})
	ai.change(ldap("delete_folder"), map[string]any{"dn": "Quiet Rooms"})
	ai.change(ldap("set_password"), map[string]any{"dn": aDN, "password": "Chosen-by-the-model-1"})
	ai.action(ldap("set_password"), map[string]any{"dn": aDN})
	for _, act := range []string{"unlock", "disable", "enable"} {
		ai.change(ldap(act), map[string]any{"dn": aDN})
		ai.action(ldap(act), map[string]any{"dn": person("no.such.person")})
	}
	text, _ = ai.change(ldap("move"), map[string]any{"dn": bDN, "new_parent_dn": "ou=groups," + demo.BaseDN})
	if moved := field(parsed(text), "new_dn"); moved != "" {
		ai.change(ldap("move"), map[string]any{"dn": moved, "new_parent_dn": demo.PeopleDN})
	}
	ai.action(ldap("move"), map[string]any{"dn": aDN, "new_parent_dn": "ou=elsewhere,dc=example,dc=net"})
	ai.change(ldap("delete"), map[string]any{"dn": person("clone.one")})
	ai.change(ldap("delete"), map[string]any{"dn": person("new.starter")})
	ai.action(ldap("delete"), map[string]any{"dn": person("new.starter")})
	ai.change(ldap("delete"), map[string]any{"dn": aDN})
	ai.action(search, map[string]any{"base_dn": aDN, "scope": "base"})
	ai.action(ldap("modify"), map[string]any{"dn": aDN, "changes": map[string]any{
		"title": map[string]any{"op": "replace", "values": []string{"Gone"}}}})

	// The organisation's workflows: a value the user gives goes sealed, a placeholder is turned
	// down, and the run's output comes back opened by the node and masked.
	ai.tool("workflows", nil)
	in := map[string]any{"email": leakWorkflowInput}
	ai.tool("run_workflow", map[string]any{"workflow_id": 1, "inputs": in, "dry_run": true, "wait_seconds": 1})
	text, _ = ai.tool("run_workflow", map[string]any{"workflow_id": 1, "inputs": in, "wait_seconds": 1})
	runID := field(parsed(text), "run_id")
	if runID == "" || strings.Contains(text, "[sealed]") {
		t.Errorf("the run's output was not opened: %s", text)
	}
	ai.tool("run_workflow", map[string]any{"workflow_id": 1, "inputs": map[string]any{"email": aMail}, "wait_seconds": 1})
	ai.tool("run_result", map[string]any{"run_id": runID})
	ai.tool("run_result", map[string]any{"run_id": "r404"})

	// A plan written with the placeholders, for the user to read with the real values.
	ai.tool("show_user", map[string]any{"title": "Plan", "text": "Check [email 1] and [name 1] before the change."})

	// The office suite: an account made for the marked person, changed and removed again.
	office := func(action string) string { return demoSuiteName + "__" + action }
	text, _ = ai.change(office("create_user"), map[string]any{"user_name": aUID, "email": aMail, "display_name": aCN})
	account := field(parsed(text), "user_id")
	text, _ = ai.action("read_"+office("find_group"), map[string]any{"name": "sales"})
	team := field(parsed(text), "group_id")
	if account == "" || team == "" {
		t.Fatalf("no account or group in the office suite: %q %q", account, team)
	}
	member := map[string]any{"user_id": account, "group_id": team}
	ai.change(office("add_to_group"), member)
	ai.change(office("remove_from_group"), member)
	ai.change(office("deactivate_user"), map[string]any{"user_id": account})
	ai.change(office("activate_user"), map[string]any{"user_id": account})
	ai.change(office("update_details"), map[string]any{"user_id": account, "job_title": "Reviewer", "department": "Support"})
	ai.change(office("put_back_details"), map[string]any{"user_id": account, "job_title": "Tester", "department": ""})
	ai.change(office("delete_user"), map[string]any{"user_id": account})

	// Calls the server turns down before they reach a system.
	ai.tool("show_user", map[string]any{"text": " "})
	ai.tool("no_such_tool", nil)
	ai.tool(search, map[string]any{"input": "not an object"})
	ai.request("tools/call", map[string]any{})
	ai.request("no/such/method", nil)
}

// saveExampleScript exercises the app and MCP with the example task as the
// job sent by the caller. The same checks then run against the saved task.
func saveExampleScript(t *testing.T, r *demoRig, name string, raw, spec []byte) string {
	t.Helper()
	ctx := t.Context()
	marker := randomMarker(true)
	raw = append(raw, []byte("\n# password = "+marker+"\n# "+marker+"@example.org\n")...)
	src := scripts.Source{Name: name, Raw: raw, KeepOriginal: true}
	preview, err := r.ops.ReadScript(ctx, src, false)
	if err != nil || preview.ID != "" {
		t.Fatalf("preview: %v", err)
	}
	x, err := r.ops.ReadScript(ctx, src, true)
	if err != nil || x.ID == "" || strings.Contains(x.Request, marker) {
		t.Fatalf("copy: %v", err)
	}
	ai := startAISide(t, r.env, map[string]string{marker: "script marker", "Winter2019!": "script password", "EXAMPLE-DEMO-ONLY": "script key", "ldap.example.org": "server"})
	ai.request("prompts/get", map[string]any{"name": "start-from-script", "arguments": map[string]string{"script": x.Name}})
	if text, ok := ai.tool("tasks", map[string]any{"script": x.ID}); !ok || !strings.Contains(text, "[password ") {
		t.Fatalf("script: %s", text)
	}
	var job map[string]any
	if err = json.Unmarshal(spec, &job); err != nil {
		t.Fatal(err)
	}
	job["script"] = x.ID
	text, _ := ai.tool("run_task", map[string]any{"job": job, "dry_run": true})
	ai.finish()
	view, err := r.ops.Script(ctx, x.ID)
	if err != nil || view.Task == "" {
		t.Fatalf("waiting for task: %v %s", err, text)
	}
	written := strings.TrimPrefix(view.Task, "written:")
	draft, err := r.ops.WrittenTask(ctx, written)
	if err != nil || draft.Task.Script == nil || draft.Task.Script.ID != x.ID {
		t.Fatalf("written task: %v", err)
	}
	saved, err := r.ops.SaveOwnTask(ctx, "", written, draft.Task, nil)
	if err != nil {
		t.Fatal(err)
	}
	return "own:" + saved.ID
}
