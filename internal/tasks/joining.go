// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/values"
)

// NewPerson is who a task that makes accounts makes them for.
type NewPerson struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name,omitempty"`
	Login     string `json:"login"`
	Email     string `json:"email"`
	// Start is their first day, as a date, or "".
	Start string `json:"start,omitempty"`
}

// Suggestion is what a new person's login and address could be, worked out from how the others
// are named.
type Suggestion struct {
	// Login and Email are free in every system incentru knows, or "" when nothing can be
	// suggested.
	Login string `json:"login"`
	Email string `json:"email"`
	// Taken are the systems where the login or address the person typed is already in use.
	Taken []Taken `json:"taken,omitempty"`
	// Missing are the task's systems where the colleague has no account.
	Missing []string `json:"missing,omitempty"`
}

// Taken is a login or an address that is in use in a system.
type Taken struct {
	Field string `json:"field"` // login or email
	Conn  string `json:"conn"`
}

// joining says the task makes a new colleague's accounts.
func (d Def) joining() bool {
	return d.ID == PrefixRecipe+contract.RecipeJoining || d.Joins == contract.RecipeJoining
}

// Starts is the key of the input that says which day the task runs, or "".
func (d Def) Starts() string {
	key := d.Joins
	if d.Recipe {
		key = strings.TrimPrefix(d.ID, PrefixRecipe)
	}
	if r := contract.Recipe(key); r != nil {
		return r.Starts
	}
	return ""
}

// Suggests says the task can suggest a login and an address (Suggest).
func (d Def) Suggests() bool { return d.joining() }

// Suggest works out a login and an address for the new person in the inputs, says where those
// typed are taken, and where the colleague has no account. It reads the index only.
func (e *Engine) Suggest(ctx context.Context, id string, inputs map[string]any) (*Suggestion, error) {
	d, err := e.Def(ctx, id)
	if err != nil {
		return nil, err
	}
	if !d.joining() {
		return nil, fmt.Errorf("task %q: %w", id, ErrNotFound)
	}
	conns, err := e.conns(ctx)
	if err != nil {
		return nil, err
	}
	s := e.searcher(ctx)
	sg := suggest(s, conns, inputs)
	login, email := inputText(inputs, "login"), inputText(inputs, "email")
	for _, p := range d.Parts {
		snap := snapOf(s, p.Conn)
		givesLogin, givesEmail := passesOn(p.Task, p.Conn.Module())
		if givesLogin && login != "" && taken(snap, login, "") {
			sg.Taken = append(sg.Taken, Taken{"login", p.Conn.Name})
		}
		if givesEmail && email != "" && taken(snap, "", email) {
			sg.Taken = append(sg.Taken, Taken{"email", p.Conn.Name})
		}
		if read, refused := snap.PeopleRead(); read && !refused && !empty(inputs["colleague"]) {
			if b, _ := bindPerson(inputs["colleague"], p.Conn, s, snap); b["found"] != true {
				sg.Missing = append(sg.Missing, p.Conn.Name)
			}
		}
	}
	return &sg, nil
}

func (e *Engine) searcher(ctx context.Context) *index.Searcher {
	if e.cfg.Index == nil {
		return nil
	}
	s, _ := e.cfg.Index(ctx)
	return s
}

func inputText(in map[string]any, key string) string {
	s, _ := in[key].(string)
	return strings.TrimSpace(s)
}

// taken says an account of the system has the login or the address.
func taken(snap *index.Snapshot, login, email string) bool {
	if snap == nil {
		return false
	}
	login, email = strings.ToLower(login), strings.ToLower(email)
	return slices.ContainsFunc(snap.Accounts, func(a index.Account) bool {
		l := strings.ToLower(a.Login)
		return login != "" && l == login || email != "" && (l == email || slices.Contains(a.AllEmails(), email))
	})
}

// passesOn says whether a step of the task that changes something gives the system the new person's
// login, and their address. A task that does neither makes no account there: it only looks for one,
// to add it to a channel for example, so a login or address in use is not in its way.
func passesOn(t contract.Task, m *contract.Module) (login, email bool) {
	for _, st := range t.Steps {
		if m != nil && m.Actions[st.Action] != nil && m.Actions[st.Action].ReadOnly {
			continue
		}
		for _, expr := range st.Input {
			login = login || contract.ReadsInput(expr, "login")
			email = email || contract.ReadsInput(expr, "email")
		}
	}
	return login, email
}

// maxLogin is the longest login suggested: Active Directory takes no longer one.
const maxLogin = 20

// A nameForm writes a login from a first and a last name, folded to small ASCII letters.
type nameForm struct {
	key  string
	make func(first, last string) string
}

var nameForms = []nameForm{
	{"first.last", func(f, l string) string { return f + "." + l }},
	{"flast", func(f, l string) string { return f[:1] + l }},
	{"firstl", func(f, l string) string { return f + l[:1] }},
	{"first", func(f, _ string) string { return f }},
	{"last", func(_, l string) string { return l }},
	{"firstlast", func(f, l string) string { return f + l }},
	{"first_last", func(f, l string) string { return f + "_" + l }},
	{"first-last", func(f, l string) string { return f + "-" + l }},
	{"f.last", func(f, l string) string { return f[:1] + "." + l }},
	{"last.first", func(f, l string) string { return l + "." + f }},
	{"lastfirst", func(f, l string) string { return l + f }},
	{"lastf", func(f, l string) string { return l + f[:1] }},
}

// folded is a name as it stands in a login: its small ASCII letters and digits.
func folded(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(values.ASCIIFold(s)))
}

// foldedName are the first word of the first name and the whole last name, folded.
func foldedName(first, last string) (string, string) {
	if w := strings.Fields(first); len(w) > 0 {
		first = w[0]
	}
	return folded(first), folded(last)
}

// staff are the accounts of the people of the organisation: those of its directory, identity
// and HR systems, or every system's when those say too little, without a shop's customers.
func staff(s *index.Searcher, conns []Conn) []index.Account {
	if s == nil {
		return nil
	}
	category := map[string]string{}
	for _, c := range conns {
		if m := c.Module(); m != nil {
			category[c.ID], category[c.Name] = strings.ToLower(m.Category), strings.ToLower(m.Category)
		}
	}
	var first, all []index.Account
	for _, snap := range s.Snaps {
		c := category[snap.Conn]
		if c == "" {
			c = category[snap.ConnName]
		}
		for i := range snap.Accounts {
			a := snap.Accounts[i]
			if snap.IsOutside(&a, c) || a.Email != "" && index.OwnDomain(a.Email) == "" {
				continue
			}
			all = append(all, a)
			if c == "directory" || c == "identity" || c == "hr" {
				first = append(first, a)
			}
		}
	}
	if len(first) >= 3 {
		return first
	}
	return all
}

// formOf is the form most of the accounts' names are written in, by what of gives of each, or
// the first of nameForms.
func formOf(accounts []index.Account, of func(index.Account) string) nameForm {
	counts := make([]int, len(nameForms))
	for _, a := range accounts {
		f, l := foldedName(connector.SplitName(a.Name))
		have := strings.TrimRight(strings.ToLower(of(a)), "0123456789")
		if f == "" || l == "" || have == "" {
			continue
		}
		for i, form := range nameForms {
			if form.make(f, l) == have {
				counts[i]++
				break
			}
		}
	}
	best := 0
	for i, n := range counts {
		if n > counts[best] {
			best = i
		}
	}
	return nameForms[best]
}

func localPart(email string) string {
	l, _, _ := strings.Cut(email, "@")
	return l
}

// suggest works out a login and an address nobody has yet.
func suggest(s *index.Searcher, conns []Conn, in map[string]any) Suggestion {
	return newNamer(s, conns).suggest(in)
}

// namer suggests logins and addresses, for one new person after the other.
type namer struct {
	s        *index.Searcher
	accounts []index.Account
	// logins and emails are those in use, in small letters.
	logins, emails       map[string]bool
	loginForm, emailForm nameForm
}

func newNamer(s *index.Searcher, conns []Conn) *namer {
	n := &namer{s: s, accounts: staff(s, conns), logins: map[string]bool{}, emails: map[string]bool{}}
	n.loginForm = formOf(n.accounts, func(a index.Account) string { return localPart(a.Login) })
	n.emailForm = formOf(n.accounts, func(a index.Account) string { return localPart(a.Email) })
	if s != nil {
		for _, snap := range s.Snaps {
			for i := range snap.Accounts {
				a := &snap.Accounts[i]
				n.logins[strings.ToLower(a.Login)] = true
				for _, email := range a.AllEmails() {
					n.emails[email] = true
				}
			}
		}
	}
	return n
}

// use marks a login and an address as in use.
func (n *namer) use(login, email string) {
	n.logins[strings.ToLower(login)], n.emails[strings.ToLower(email)] = true, true
}

// used says whether a login and an address are in use.
func (n *namer) used(login, email string) (bool, bool) {
	return n.logins[strings.ToLower(login)], n.emails[strings.ToLower(email)]
}

// give marks the login and the address as free again, where told to.
func (n *namer) give(login, email string, freeLogin, freeEmail bool) {
	if freeLogin {
		delete(n.logins, strings.ToLower(login))
	}
	if freeEmail {
		delete(n.emails, strings.ToLower(email))
	}
}

// suggest works out a login and an address that are not in use.
func (n *namer) suggest(in map[string]any) Suggestion {
	first, last := foldedName(inputText(in, "first_name"), inputText(in, "last_name"))
	if first == "" && last == "" {
		return Suggestion{}
	}
	write := func(form nameForm, limit, try int) string {
		base := first + last
		if first != "" && last != "" {
			base = form.make(first, last)
		}
		number := ""
		if try > 1 {
			number = strconv.Itoa(try)
		}
		if len(base) > limit-len(number) {
			base = strings.TrimRight(base[:limit-len(number)], ".-_")
		}
		return base + number
	}
	// An address is also taken by whoever signs in with it.
	free := func(login, email string) bool {
		login, email = strings.ToLower(login), strings.ToLower(email)
		return (login == "" || !n.logins[login]) && (email == "" || !n.emails[email] && !n.logins[email])
	}
	domain := newDomain(n.s, n.accounts, in["colleague"])
	loginForm, emailForm := n.loginForm, n.emailForm
	var out Suggestion
	const tries = 1000
	for try := 1; try < tries && out.Login == ""; try++ {
		login := write(loginForm, maxLogin, try)
		if !free(login, "") {
			continue
		}
		// One number for both, when they are written the same way.
		if domain != "" && loginForm.key == emailForm.key && !free("", write(emailForm, 64, try)+"@"+domain) {
			continue
		}
		out.Login = login
		if domain != "" && loginForm.key == emailForm.key {
			out.Email = write(emailForm, 64, try) + "@" + domain
		}
	}
	for try := 1; try < tries && domain != "" && out.Email == ""; try++ {
		if email := write(emailForm, 64, try) + "@" + domain; free("", email) {
			out.Email = email
		}
	}
	return out
}

// newDomain is the domain of the new address: the colleague's, else the most common one.
func newDomain(s *index.Searcher, accounts []index.Account, colleague any) string {
	if s != nil && !empty(colleague) {
		if p := personOf(colleague, s); p != nil {
			for _, r := range p.Accounts {
				for _, a := range r.Account.AllEmails() {
					if d := index.OwnDomain(a); d != "" {
						return d
					}
				}
			}
		}
	}
	counts := map[string]int{}
	for _, a := range accounts {
		if d := index.OwnDomain(a.Email); d != "" {
			counts[d]++
		}
	}
	best := ""
	for _, d := range slices.Sorted(maps.Keys(counts)) {
		if counts[d] > counts[best] {
			best = d
		}
	}
	return best
}

// newPerson fills in the login and the address the person left empty, and says who the accounts
// are for. in are the inputs as the first system may see them.
func newPerson(inputs []contract.TaskInput, s *index.Searcher, conns []Conn, in map[string]any) (*NewPerson, error) {
	return namedPerson(inputs, s, func() *namer { return newNamer(s, conns) }, in)
}

// namedPerson is newPerson with the namer that names gives, which is asked for only when the
// person left the login or the address empty.
func namedPerson(inputs []contract.TaskInput, s *index.Searcher, names func() *namer, in map[string]any) (*NewPerson, error) {
	if !empty(in["colleague"]) && s != nil && personOf(in["colleague"], s) == nil {
		return nil, &InputError{"colleague", i18n.F("Nobody in your systems matches the colleague you gave.")}
	}
	p := &NewPerson{FirstName: inputText(in, "first_name"), LastName: inputText(in, "last_name"),
		Login: inputText(in, "login"), Email: inputText(in, "email"), Start: inputText(in, "start")}
	if p.Email != "" && (!strings.Contains(p.Email, "@") || strings.ContainsAny(p.Email, " ,;<>")) {
		return nil, badInput(inputs, "email")
	}
	if strings.ContainsAny(p.Login, " \t\n") {
		return nil, badInput(inputs, "login")
	}
	if p.Login == "" || p.Email == "" {
		sg := names().suggest(in)
		if p.Login == "" {
			p.Login = sg.Login
		}
		if p.Email == "" {
			p.Email = sg.Email
		}
	}
	for _, x := range []struct{ key, value string }{{"login", p.Login}, {"email", p.Email}} {
		if x.value == "" {
			return nil, &InputError{x.key, i18n.F("Fill in %s.", i18n.M(labelOf(inputs, x.key)))}
		}
	}
	return p, nil
}

func labelOf(inputs []contract.TaskInput, key string) string {
	for _, in := range inputs {
		if in.Key == key {
			return in.Label
		}
	}
	return key
}

func badInput(inputs []contract.TaskInput, key string) error {
	return &InputError{key, i18n.F("%s is not filled in the right way.", i18n.M(labelOf(inputs, key)))}
}

// joinSystem fits the bound inputs of a joining task to the system: the login is the address
// where people sign in with theirs, and a login or address in use there blocks it when the task
// gives it to the system.
func joinSystem(s *System, p *NewPerson, snap *index.Snapshot) {
	s.Bound["login"], s.Bound["email"] = p.Login, p.Email
	if snap == nil {
		return
	}
	logins, addresses := 0, 0
	for _, a := range snap.Accounts {
		if a.Login != "" {
			logins++
			// A login such as @ada:example.org is a name, not an address.
			if strings.Index(a.Login, "@") > 0 {
				addresses++
			}
		}
	}
	if addresses*2 > logins {
		s.Bound["login"] = p.Email
	}
	login := s.Bound["login"].(string)
	givesLogin, givesEmail := passesOn(s.Spec, s.conn.Module())
	switch {
	case givesLogin && taken(snap, login, ""):
		s.Blocked = takenIn(login, s.Conn)
	case givesEmail && taken(snap, "", p.Email):
		s.Blocked = takenIn(p.Email, s.Conn)
	}
}

// takenIn says the login or address is in use in the system, never by whom.
func takenIn(what, conn string) *i18n.Msg {
	return note(i18n.F("%s is already taken in %s. Choose another one, or leave %s out.", i18n.V(what), i18n.V(conn), i18n.V(conn)))
}

// CannotSignIn says the action that made the new person's account said, with can_sign_in, that they
// may not sign in with it.
func (s *System) CannotSignIn() bool {
	return slices.ContainsFunc(s.Steps, func(st *Step) bool {
		return st.Changes && slices.ContainsFunc(st.Items, func(it *Item) bool {
			return it.State == StateDone && noSignIn(it.Out)
		})
	})
}

// noSignIn says an action's output says that the person may not sign in.
func noSignIn(out any) bool {
	m, _ := out.(map[string]any)
	can, ok := m["can_sign_in"].(bool)
	return ok && !can
}

// startHour is when a task that runs on a day starts, in the machine's time zone.
const startHour = 7

// startAt is when a task whose first day is v starts, or the zero time for now: for no day,
// today after startHour, or a day that has passed.
func startAt(v string, now time.Time) (time.Time, bool) {
	if v == "" {
		return time.Time{}, true
	}
	day, _, _ := strings.Cut(v, "T")
	d, err := time.ParseInLocation(time.DateOnly, day, now.Location())
	if err != nil {
		return time.Time{}, false
	}
	at := time.Date(d.Year(), d.Month(), d.Day(), startHour, 0, 0, 0, now.Location())
	if !at.After(now.Add(time.Minute)) {
		return time.Time{}, true
	}
	return at, true
}
