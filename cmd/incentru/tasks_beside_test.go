// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-ldap/ldap/v3"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/tasks"
)

// besideRig tries tasks beside scripts on the sample systems.
type besideRig struct {
	*demoRig
	files string
	ldap  *ldap.Conn
}

func newBesideRig(t *testing.T) *besideRig {
	t.Helper()
	r := &besideRig{demoRig: exampleOrg(t), files: t.TempDir()}
	// The script changes the directory by itself, not through incentru.
	c, err := ldap.DialURL("ldap://" + r.systems.directoryAddress)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if err := c.Bind(demo.AdminDN, r.systems.directory.Password); err != nil {
		t.Fatal(err)
	}
	r.ldap = c
	return r
}

// task writes the file of the task own:try.
func (r *besideRig) task(spec string) {
	r.t.Helper()
	dir := filepath.Join(r.ops.directory, "tasks.d")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "try.json"), []byte(spec), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *besideRig) file(name, text string) string {
	r.t.Helper()
	path := filepath.Join(r.files, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
	return path
}

// beside runs incentru tasks beside and gives the comparison.
func (r *besideRig) beside(args ...string) *tasks.Beside {
	r.t.Helper()
	code, out, errOut := invoke(r.t, r.env, append(append([]string{"tasks", "beside"}, args...), "--json")...)
	var b tasks.Beside
	if err := json.Unmarshal([]byte(out), &b); err != nil || code != 0 {
		r.t.Fatalf("beside %v: %d %s%s", args, code, out, errOut)
	}
	return &b
}

func (r *besideRig) list() *tasks.BesideList {
	r.t.Helper()
	code, out, errOut := invoke(r.t, r.env, "tasks", "beside", "own:try", "--json")
	var l tasks.BesideList
	if err := json.Unmarshal([]byte(out), &l); err != nil || code != 0 {
		r.t.Fatalf("beside: %d %s%s", code, out, errOut)
	}
	return &l
}

func (r *besideRig) want(b *tasks.Beside, verdict string, counts tasks.BesideCounts) {
	r.t.Helper()
	if b.Verdict != verdict || b.BesideCounts != counts {
		raw, _ := json.MarshalIndent(b, "", " ")
		r.t.Fatalf("want %s %+v, got %s %+v\n%s", verdict, counts, b.Verdict, b.BesideCounts, raw)
	}
}

// set gives a person's entry a value, or takes it away when there is none.
func (r *besideRig) set(login, attr string, values ...string) {
	r.t.Helper()
	m := ldap.NewModifyRequest("uid="+login+","+demo.PeopleDN, nil)
	m.Replace(attr, values)
	if err := r.ldap.Modify(m); err != nil {
		r.t.Fatal(err)
	}
}

const besideExport = `{
  "version": 2,
  "name": "Export people",
  "systems": {"dir": {"integration": "ldap"}},
  "steps": [
    {"key": "people", "system": "dir", "action": "search", "input": {"filter": {"always": "(objectClass=inetOrgPerson)"}, "attributes": {"always": ["uid", "sn", "departmentNumber"]}}},
    {"key": "each", "each": {"step": "people", "list": "rows", "steps": [
      {"key": "one", "system": "dir", "action": "search", "input": {"filter": {"text": "(uid={item.uid})"}, "attributes": {"always": ["uid"]}}}
    ]}}
  ],
  "result": {"columns": [
    {"name": "Login", "value": {"item": "uid"}},
    {"name": "Family name", "value": {"formula": "NAME"}}
  ]}
}`

func TestBesideScriptFile(t *testing.T) {
	r := newBesideRig(t)
	r.task(strings.Replace(besideExport, "NAME", "item.sn", 1))
	res, err := r.ldap.Search(ldap.NewSearchRequest(demo.PeopleDN, ldap.ScopeWholeSubtree, 0, 0, 0, false, "(objectClass=inetOrgPerson)", []string{"uid", "sn"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	export := "user;name\n"
	n := len(res.Entries)
	for i := range res.Entries {
		e := res.Entries[n-1-i] // in another order
		name := []rune(e.GetAttributeValue("sn"))
		export += strings.ToUpper(e.GetAttributeValue("uid")) + ";" + string(name[:min(5, len(name))]) + "\n"
	}
	file := r.file("export.csv", export)
	args := []string{"own:try", "--file", file, "--by", "Login", "--column", "user=Login", "--column", "name=Family name"}
	b := r.beside(args...)
	if b.Verdict != tasks.BesideDifferent || b.Of != n || b.Same+b.Different != n || len(b.Groups) != 1 || b.Groups[0].Say == nil || b.Groups[0].Say.English() != "The script cuts at 5 letters." {
		raw, _ := json.MarshalIndent(b, "", " ")
		t.Fatalf("%s", raw)
	}
	r.task(strings.Replace(besideExport, "NAME", "first(item.sn, 5)", 1))
	r.want(r.beside("again", "own:try"), tasks.BesideSame, tasks.BesideCounts{Of: n, Same: n})
	if l := r.list(); l.InARow != 1 || len(l.Past) != 2 {
		t.Fatalf("%+v", l)
	}
}

const besidePeople = `{
  "version": 2,
  "name": "Set what people do",
  "systems": {"dir": {"integration": "ldap"}},
  "tables": [{"key": "people", "label": "People", "id": "login", "columns": [{"key": "login", "label": "Login", "required": true}, {"key": "team", "label": "Team"}]}],
  "steps": [
    {"key": "each", "each": {"table": "people", WHERE "steps": [
      {"key": "set", "system": "dir", "action": "modify", "input": {
        "dn": {"text": "uid={item.login},ou=people,dc=example,dc=org"},
        "changes": {"formula": "{'description': {'op': 'replace', 'values': ['Works in ' + (item.team == null ? '' : item.team)]}}"}}}
    ]}}
  ]
}`

func TestBesidePeopleFromAFile(t *testing.T) {
	r := newBesideRig(t)
	wrong := strings.Replace(besidePeople, "WHERE", "", 1)
	right := strings.Replace(besidePeople, "WHERE", `"where": [{"field": "team", "is": "not_empty"}],`, 1)
	r.task(wrong)
	file := r.file("people.csv", "login,team\nmei.chen,Research\nines.duarte,Operations\nhana.sato,\njonas.berg,Support\nfelix.novak,\n")
	script := func() {
		r.set("mei.chen", "description", "Works in Research")
		r.set("ines.duarte", "description", "Works in Operations")
		r.set("jonas.berg", "description", "Works in Support")
	}
	back := func() {
		r.set("mei.chen", "description")
		r.set("ines.duarte", "description")
		r.set("jonas.berg", "description", "Started this week")
	}
	back()
	if b := r.beside("before", "own:try", "--rows", file); b.State != tasks.BesideWaiting || len(b.Why) > 0 {
		t.Fatalf("%+v", b)
	}
	script()
	b := r.beside("after", "own:try")
	r.want(b, tasks.BesideDifferent, tasks.BesideCounts{Of: 5, Same: 3, OnlyTask: 2})
	if len(b.Groups) != 1 || b.Groups[0].Say == nil || b.Groups[0].Say.English() != "The script skips every row without Team." {
		raw, _ := json.MarshalIndent(b.Groups, "", " ")
		t.Fatalf("%s", raw)
	}
	r.task(right)
	for i := range 3 {
		back()
		r.beside("before", "own:try", "--rows", file)
		script()
		r.want(r.beside("after", "own:try"), tasks.BesideSame, tasks.BesideCounts{Of: 5, Same: 3, Idle: 2})
		if l := r.list(); l.InARow != i+1 {
			t.Fatalf("%d in a row", l.InARow)
		}
	}
	r.task(wrong)
	if l := r.list(); l.InARow != 0 {
		t.Fatalf("%d in a row after the task changed", l.InARow)
	}

	// The script did it for somebody that the task leaves out.
	r.task(right)
	back()
	r.beside("before", "own:try", "--rows", file)
	script()
	r.set("hana.sato", "description", "Works in ")
	r.want(r.beside("after", "own:try"), tasks.BesideDifferent, tasks.BesideCounts{Of: 5, Same: 3, OnlyScript: 1, Idle: 1})

	// incentru made one of the changes itself.
	back()
	r.beside("before", "own:try", "--rows", file)
	script()
	r.run("action:staff-directory:modify", "dn=uid=lena.hartmann,ou=people,dc=example,dc=org", `changes={"description":{"op":"replace","values":["Hello"]}}`)
	if b := r.beside("after", "own:try"); b.Verdict != tasks.BesideUnsure || len(b.Why) != 1 {
		t.Fatalf("%s %+v", b.Verdict, b.Why)
	}
}

const besidePhones = `{"version": 2, "name": "Set phones", "systems": {"dir": {"integration": "ldap"}},
  "inputs": [{"key": "login", "label": "Login", "type": "text", "required": true}, {"key": "phone", "label": "Phone", "type": "text", "required": true}],
  "steps": [{"key": "set", "system": "dir", "action": "modify", "input": {"dn": {"text": "uid={ask.login},ou=people,dc=example,dc=org"},
    "changes": {"formula": "{'telephoneNumber': {'op': 'replace', 'values': [ask.phone]}}"}}}]}`

// A task that has inputs and no tables is compared for a spreadsheet of them.
func TestBesideRowsOfInputs(t *testing.T) {
	r := newBesideRig(t)
	r.task(besidePhones)
	file := r.file("phones.csv", "login,phone\nmei.chen,+1 555 0201\nines.duarte,+1 555 0202\nfelix.novak,+1 555 0121\n")
	r.beside("before", "own:try", "--rows", file)
	r.set("mei.chen", "telephoneNumber", "+1 555 0201")
	r.set("ines.duarte", "telephoneNumber", "+1 555 0999")
	b := r.beside("after", "own:try")
	r.want(b, tasks.BesideDifferent, tasks.BesideCounts{Of: 3, Same: 1, Different: 1, Idle: 1})
	x := b.Groups[0].First[0]
	if x.Key != "ines.duarte" || x.Start != "+1 555 0130" || x.Script != "+1 555 0999" || x.Task != "+1 555 0202" {
		t.Fatalf("%+v", x)
	}
	if strings.Contains(r.changes(), "incentru") {
		t.Fatal(r.changes())
	}
}

// changes are the changes incentru made, from its activity log.
func (r *besideRig) changes() string {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(r.ops.directory, activity.File))
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.Contains(line, `"change":true`) && !strings.Contains(line, `"dry_run":true`) {
			out = append(out, "incentru: "+line)
		}
	}
	return strings.Join(out, "\n")
}

const besideStaff = `{
  "version": 2,
  "name": "Move sales",
  "systems": {"dir": {"integration": "ldap"}},
  "steps": [
    {"key": "people", "system": "dir", "action": "search", "input": {"filter": {"always": "(objectClass=inetOrgPerson)"}, "attributes": {"always": ["uid", "sn", "description", "telephoneNumber"]}}},
    {"key": "each", "each": {"step": "people", "list": "rows", "where": [{"field": "uid", "is": "contains", "value": "a"}], "steps": [
      {"key": "one", "system": "dir", "action": "group_add_member", "input": {"group_dn": {"always": "cn=sales,ou=groups,dc=example,dc=org"}, "member_dn": {"item": "dn"}}}
    ]}}
  ]
}`

// The list comes from the directory: what changed in it shows, and so does who came and went.
func TestBesideListFromASystem(t *testing.T) {
	r := newBesideRig(t)
	r.task(besideStaff)
	if b := r.beside("before", "own:try"); b.State != tasks.BesideWaiting || len(b.Why) > 0 {
		t.Fatalf("%+v", b)
	}
	res, err := r.ldap.Search(ldap.NewSearchRequest(demo.PeopleDN, ldap.ScopeWholeSubtree, 0, 0, 0, false, "(objectClass=inetOrgPerson)", []string{"uid"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	group := "cn=sales,ou=groups," + demo.BaseDN
	in, err := r.ldap.Search(ldap.NewSearchRequest(group, ldap.ScopeBaseObject, 0, 0, 0, false, "(objectClass=*)", []string{"member"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	has := map[string]bool{}
	for _, m := range in.Entries[0].GetAttributeValues("member") {
		has[m] = true
	}
	same, idle := 0, 0
	for _, e := range res.Entries {
		uid := e.GetAttributeValue("uid")
		if !strings.Contains(uid, "a") || has[e.DN] {
			idle++
			continue
		}
		same++
		m := ldap.NewModifyRequest(group, nil)
		m.Add("member", []string{e.DN})
		if err := r.ldap.Modify(m); err != nil {
			t.Fatal(err)
		}
	}
	r.want(r.beside("after", "own:try"), tasks.BesideSame, tasks.BesideCounts{Of: len(res.Entries), Same: same, Idle: idle})
	if r.changes() != "" {
		t.Fatal(r.changes())
	}

	r.beside("before", "own:try")
	r.set("jonas.berg", "telephoneNumber", "+1 555 0777") // left out by the condition
	add := ldap.NewAddRequest("uid=nora.lind,"+demo.PeopleDN, nil)
	add.Attribute("objectClass", []string{"inetOrgPerson"})
	add.Attribute("uid", []string{"nora.lind"})
	add.Attribute("cn", []string{"Nora Lind"})
	add.Attribute("sn", []string{"Lind"})
	if err := r.ldap.Add(add); err != nil {
		t.Fatal(err)
	}
	if err := r.ldap.Del(ldap.NewDelRequest("uid=daniel.mensah,"+demo.PeopleDN, nil)); err != nil {
		t.Fatal(err)
	}
	b := r.beside("after", "own:try")
	if b.Verdict != tasks.BesideDifferent || b.Of != len(res.Entries)+1 || b.OnlyScript != 3 {
		raw, _ := json.MarshalIndent(b, "", " ")
		t.Fatalf("%s", raw)
	}
}

// Entries that are made, moved and removed are looked for again.
func TestBesideEntriesMadeMovedAndRemoved(t *testing.T) {
	r := newBesideRig(t)
	r.task(`{"version": 2, "name": "Tidy", "systems": {"dir": {"integration": "ldap"}},
  "steps": [
    {"key": "make", "system": "dir", "action": "add", "input": {"dn": {"always": "cn=night,ou=groups,dc=example,dc=org"}, "object_class": {"always": ["groupOfNames"]},
      "attributes": {"always": {"cn": "night", "description": "Night shift", "member": ["uid=hana.sato,ou=people,dc=example,dc=org"]}}}},
    {"key": "move", "system": "dir", "action": "move", "input": {"dn": {"always": "uid=felix.novak,ou=people,dc=example,dc=org"}, "new_parent_dn": {"always": "ou=groups,dc=example,dc=org"}}},
    {"key": "drop", "system": "dir", "action": "delete", "input": {"dn": {"always": "uid=daniel.mensah,ou=people,dc=example,dc=org"}}}
  ]}`)
	if b := r.beside("before", "own:try"); len(b.Why) > 0 {
		t.Fatalf("%+v", b.Why)
	}
	b := r.beside("after", "own:try")
	if b.Verdict != tasks.BesideDifferent || b.OnlyTask != 1 {
		raw, _ := json.MarshalIndent(b, "", " ")
		t.Fatalf("nothing done: %s", raw)
	}
	r.beside("before", "own:try")
	add := ldap.NewAddRequest("cn=night,ou=groups,"+demo.BaseDN, nil)
	add.Attribute("objectClass", []string{"groupOfNames"})
	add.Attribute("cn", []string{"night"})
	add.Attribute("description", []string{"Night shift"})
	add.Attribute("member", []string{"uid=hana.sato," + demo.PeopleDN})
	if err := r.ldap.Add(add); err != nil {
		t.Fatal(err)
	}
	if err := r.ldap.ModifyDN(ldap.NewModifyDNRequest("uid=felix.novak,"+demo.PeopleDN, "uid=felix.novak", true, "ou=groups,"+demo.BaseDN)); err != nil {
		t.Fatal(err)
	}
	if err := r.ldap.Del(ldap.NewDelRequest("uid=daniel.mensah,"+demo.PeopleDN, nil)); err != nil {
		t.Fatal(err)
	}
	r.want(r.beside("after", "own:try"), tasks.BesideSame, tasks.BesideCounts{Of: 1, Same: 1})
	if r.changes() != "" {
		t.Fatal(r.changes())
	}
}

// quietly makes a change through incentru and takes it out of incentru's activity and runs again,
// as if the script had made it.
func (r *besideRig) quietly(task string, inputs ...string) {
	r.t.Helper()
	path := filepath.Join(r.ops.directory, activity.File)
	before, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		r.t.Fatal(err)
	}
	r.run(task, inputs...)
	if err := os.WriteFile(path, before, 0o600); err != nil {
		r.t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(r.ops.directory, tasks.Dir, "runs")); err != nil {
		r.t.Fatal(err)
	}
}

// A role on the website, a ticket and what incentru can't see: a password and a note on a ticket.
func TestBesideOtherSystems(t *testing.T) {
	r := newBesideRig(t)
	r.task(`{"version": 2, "name": "Several", "systems": {"site": {"integration": "wordpress"}, "desk": {"integration": "zendesk"}, "dir": {"integration": "ldap"}},
  "inputs": [{"key": "word", "label": "New password", "type": "password", "required": true}],
  "steps": [
    {"key": "role", "system": "site", "action": "change_role", "input": {"user_id": {"always": 3}, "role": {"always": "author"}}},
    {"key": "ticket", "system": "desk", "action": "update_ticket", "input": {"ticket_id": {"always": "1"}, "priority": {"always": "urgent"}, "comment": {"always": "We will oil it"}}},
    {"key": "word", "system": "dir", "action": "set_password", "input": {"dn": {"always": "uid=mei.chen,ou=people,dc=example,dc=org"}, "password": {"ask": "word"}}}
  ]}`)
	r.quietly("action:"+demoWordPressName+":change_role", "user_id=3", "role=subscriber")
	r.beside("before", "own:try")
	b := r.beside("after", "own:try")
	raw, _ := json.MarshalIndent(b, "", " ")
	if b.Verdict != tasks.BesideDifferent || b.OnlyTask == 0 || b.UnseenValues == 0 {
		t.Fatalf("nothing done: %s", raw)
	}
	r.quietly("action:"+demoWordPressName+":change_role", "user_id=3", "role=subscriber")
	r.beside("before", "own:try")
	r.quietly("action:"+demoWordPressName+":change_role", "user_id=3", "role=author")
	r.quietly("action:helpdesk:update_ticket", "ticket_id=1", "priority=urgent")
	b = r.beside("after", "own:try")
	raw, _ = json.MarshalIndent(b, "", " ")
	if b.Verdict != tasks.BesideSame || b.UnseenValues != 2 {
		t.Fatalf("not the same: %s", raw)
	}
	if strings.Contains(string(raw), "Chosen-1-by-us") {
		t.Fatal("the password shows")
	}
}

func TestBesideCommands(t *testing.T) {
	r := newBesideRig(t)
	r.task(strings.Replace(besidePeople, "WHERE", "", 1))
	long := strings.Repeat("Research and Development ", 6)
	file := r.file("people.csv", "login,team\nmei.chen,"+long+"A\nines.duarte,Operations\nhana.sato,\n")
	cmd := func(want int, args ...string) string {
		t.Helper()
		code, out, errOut := invoke(t, r.env, append([]string{"tasks", "beside"}, args...)...)
		if code != want {
			t.Fatalf("%v: %d %s%s", args, code, out, errOut)
		}
		return out + errOut
	}
	if out := cmd(1, "after", "own:try"); !strings.Contains(out, "tasks beside before own:try") {
		t.Error(out)
	}
	if out := cmd(0, "before", "own:try", "--rows", file); !strings.Contains(out, "Run the script now") {
		t.Error(out)
	}
	r.set("mei.chen", "description", "Works in "+long+"B")
	r.set("ines.duarte", "description", "Works in Operations")
	out := cmd(0, "after", "own:try")
	want(t, "after", out, "differ: of 3, 1 the same, 1 different, 1 only the task.", "The script skips every row without Team.", long+"B")
	saved := filepath.Join(r.files, "differences.csv")
	cmd(0, "own:try", "--save", saved)
	b, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the file", string(b), "Row,Name,System,What,Field,Before,Script,Task,Result", long+"A", long+"B")
	cmd(1, "own:try", "--save", saved) // it's there already
	cmd(0, "delete", "own:try")
	if left, _ := filepath.Glob(filepath.Join(r.ops.directory, tasks.Dir, "beside", "*", "*")); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
	if out := cmd(0, "own:try"); !strings.Contains(out, "different") {
		t.Error(out)
	}
	cmd(1, "own:try", "--save", saved+".csv")
	cmd(1, "action:staff-directory:search")
}

// An account that is made with the settings of another one.
func TestBesideAPersonIsMade(t *testing.T) {
	r := newBesideRig(t)
	r.task(`{"version": 2, "name": "New person", "systems": {"dir": {"integration": "ldap"}},
  "inputs": [{"key": "word", "label": "New password", "type": "password", "required": true}],
  "steps": [{"key": "make", "system": "dir", "action": "create_person", "input": {"first_name": {"always": "New"}, "last_name": {"always": "Person"}, "login": {"always": "new.person"},
    "email": {"always": "new.person@example.org"}, "password": {"ask": "word"}, "like_dn": {"always": "uid=mei.chen,ou=people,dc=example,dc=org"}}}]}`)
	r.beside("before", "own:try")
	if b := r.beside("after", "own:try"); b.Verdict != tasks.BesideDifferent || b.OnlyTask != 1 {
		raw, _ := json.MarshalIndent(b, "", " ")
		t.Fatalf("not made: %s", raw)
	}
	r.beside("before", "own:try")
	r.quietly("action:staff-directory:create_person", "first_name=New", "last_name=Person", "login=new.person", "email=new.person@example.org",
		"password=Chosen-by-the-script-2", "like_dn=uid=mei.chen,ou=people,dc=example,dc=org")
	b := r.beside("after", "own:try")
	raw, _ := json.MarshalIndent(b, "", " ")
	if b.Verdict != tasks.BesideSame || b.UnseenValues == 0 || strings.Contains(string(raw), "Chosen") {
		t.Fatalf("made: %s", raw)
	}
}

// A number, a date or a yes or no that the script changed besides what the task changes is shown.
func TestBesideTheScriptChangesMore(t *testing.T) {
	r := newBesideRig(t)
	r.task(strings.Replace(strings.Replace(besideStaff, `"telephoneNumber"`, `"employeeNumber", "employeeType"`, 1), `"value": "a"`, `"value": "mei"`, 1))
	r.set("mei.chen", "employeeNumber", "41")
	r.set("mei.chen", "employeeType", "true")
	group := "cn=sales,ou=groups," + demo.BaseDN
	member := func(add bool) {
		t.Helper()
		m := ldap.NewModifyRequest(group, nil)
		if add {
			m.Add("member", []string{"uid=mei.chen," + demo.PeopleDN})
		} else {
			m.Delete("member", []string{"uid=mei.chen," + demo.PeopleDN})
		}
		if err := r.ldap.Modify(m); err != nil {
			t.Fatal(err)
		}
	}
	for attr, value := range map[string]string{"employeeNumber": "42", "employeeType": "false"} {
		r.beside("before", "own:try")
		member(true)
		r.set("mei.chen", attr, value)
		b := r.beside("after", "own:try")
		if raw, _ := json.MarshalIndent(b, "", " "); b.Verdict != tasks.BesideDifferent || !strings.Contains(string(raw), value) {
			t.Errorf("%s: %s", attr, raw)
		}
		member(false)
	}
}

// Everyone's change is to the same list, which says nothing about those the conditions leave out.
func TestBesideAListThatSeveralShare(t *testing.T) {
	r := newBesideRig(t)
	const spec = `{"version": 2, "name": "Fill sales", "systems": {"dir": {"integration": "ldap"}},
  "tables": [{"key": "people", "label": "People", "id": "login", "columns": [{"key": "login", "label": "Login", "required": true}, {"key": "team", "label": "Team"}]}],
  "steps": [{"key": "each", "each": {"table": "people", "where": [{"field": "team", "is": "not_empty"}], "steps": [
    {"key": "set", "system": "dir", "action": "modify", "input": {"dn": {"always": "cn=night,ou=groups,dc=example,dc=org"},
      "changes": {"formula": "{'member': {'op': 'add', 'values': ['uid=' + item.login + ',ou=people,dc=example,dc=org']}}"}}}]}}]}`
	r.task(spec)
	group := "cn=night,ou=groups," + demo.BaseDN
	add := ldap.NewAddRequest(group, nil)
	add.Attribute("objectClass", []string{"groupOfNames"})
	add.Attribute("cn", []string{"night"})
	add.Attribute("member", []string{"uid=daniel.mensah," + demo.PeopleDN})
	if err := r.ldap.Add(add); err != nil {
		t.Fatal(err)
	}
	set := func(logins ...string) {
		t.Helper()
		m := ldap.NewModifyRequest(group, nil)
		var all []string
		for _, l := range append([]string{"daniel.mensah"}, logins...) {
			all = append(all, "uid="+l+","+demo.PeopleDN)
		}
		m.Replace("member", all)
		if err := r.ldap.Modify(m); err != nil {
			t.Fatal(err)
		}
	}
	for name, team := range map[string]string{"two": "Support", "one": ""} {
		file := r.file(name+".csv", "login,team\nmei.chen,Research\nines.duarte,"+team+"\nhana.sato,\n")
		done := []string{"mei.chen"}
		if team != "" {
			done = append(done, "ines.duarte")
		}
		set()
		r.beside("before", "own:try", "--rows", file)
		set(done...)
		r.want(r.beside("after", "own:try"), tasks.BesideSame, tasks.BesideCounts{Of: 3, Same: len(done), Idle: 3 - len(done)})

		set()
		r.beside("before", "own:try", "--rows", file)
		set(append(done, "hana.sato")...)
		if b := r.beside("after", "own:try"); b.Verdict != tasks.BesideDifferent || b.OnlyScript != 1 {
			raw, _ := json.MarshalIndent(b, "", " ")
			t.Errorf("%s: somebody it leaves out: %s", name, raw)
		}

		set()
		r.beside("before", "own:try", "--rows", file)
		set(append(done, "lena.hartmann")...)
		if b := r.beside("after", "own:try"); b.Verdict != tasks.BesideDifferent || b.OnlyScript != 1 {
			raw, _ := json.MarshalIndent(b, "", " ")
			t.Errorf("%s: somebody it doesn't know: %s", name, raw)
		}

		// Somebody who is in it already.
		set("mei.chen")
		r.beside("before", "own:try", "--rows", file)
		set("mei.chen", "ines.duarte")
		b := r.beside("after", "own:try")
		if ok := b.Verdict == tasks.BesideSame; ok != (team != "") {
			raw, _ := json.MarshalIndent(b, "", " ")
			t.Errorf("%s: somebody in it already: %s", name, raw)
		}
	}
}

// A password isn't needed to compare, so nobody is asked for it.
func TestBesideWithAPasswordQuestion(t *testing.T) {
	r := newBesideRig(t)
	question := `"inputs": [{"key": "word", "label": "New password", "type": "password", "required": true}],
  "steps": [`
	word := `]}},
    {"key": "word", "system": "dir", "action": "set_password", "input": {"dn": {"always": "uid=mei.chen,ou=people,dc=example,dc=org"}, "password": {"ask": "word"}}}
  ]`
	with := func(spec string) string {
		return strings.Replace(strings.Replace(spec, `"steps": [`, question, 1), "]}}\n  ]", word, 1)
	}
	r.task(with(besideStaff))
	r.beside("before", "own:try")
	if b := r.beside("after", "own:try"); len(b.Why) > 0 {
		t.Errorf("before and after: %+v", b.Why)
	}
	r.task(with(strings.Replace(besideExport, "NAME", "item.sn", 1)))
	file := r.file("export.csv", "user,name\nmei.chen,Chen\n")
	if b := r.beside("own:try", "--file", file, "--by", "Login", "--column", "user=Login", "--column", "name=Family name"); b.Verdict != tasks.BesideDifferent || b.Same != 1 {
		t.Errorf("a file: %s %+v %+v", b.Verdict, b.BesideCounts, b.Why)
	}
}

// Rows with nothing compared but their name don't show that the task does what the script did, until
// the person says that the other columns have no match.
func TestBesideAFileWithNothingToCompare(t *testing.T) {
	r := newBesideRig(t)
	r.task(strings.Replace(strings.Replace(besideExport, "NAME", "item.sn", 1), "(objectClass=inetOrgPerson)", "(uid=mei.chen)", 1))
	file := r.file("export.csv", "login,mark,note\nmei.chen,Nobody,Nothing\n")
	b := r.beside("own:try", "--file", file, "--by", "Login")
	if b.Verdict != tasks.BesideUnsure || len(b.Why) != 1 {
		t.Errorf("%s %+v %+v", b.Verdict, b.BesideCounts, b.Why)
	}
	if l := r.list(); l.InARow != 0 {
		t.Errorf("%d in a row", l.InARow)
	}
	r.want(r.beside("own:try", "--file", file, "--by", "Login", "--column", "mark=", "--column", "note="), tasks.BesideSame, tasks.BesideCounts{Of: 1, Same: 1})
	r.want(r.beside("again", "own:try"), tasks.BesideSame, tasks.BesideCounts{Of: 1, Same: 1})
	// The next file of the script is compared in the same way.
	r.want(r.beside("own:try", "--file", file), tasks.BesideSame, tasks.BesideCounts{Of: 1, Same: 1})
}
