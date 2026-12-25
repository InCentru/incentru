// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/values"
)

// What a column can fill in besides one input: a whole name, for a task that asks for the first
// and the last name apart.
const (
	FullName      = "@name"       // Ana Maria Popescu
	FullNameTurns = "@name_turns" // Popescu Ana Maria
)

// FoldColumn is a column's name or an input's label as they are compared: small ASCII letters,
// with one space for every dash, underscore and point.
func FoldColumn(s string) string {
	s = strings.ToLower(values.ASCIIFold(s))
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}), " ")
}

// likeWords are names people give the same column, English and Romanian.
var likeWords = [][]string{
	{"first name", "firstname", "given name", "given names", "forename", "prenume", "prenumele"},
	{"last name", "lastname", "surname", "family name", "nume de familie", "numele de familie"},
	{"email", "e mail", "mail", "email address", "e mail address", "their address", "adresa de email", "adresa email", "adresa de e mail"},
	{"login", "username", "user name", "user", "sign in name", "account", "utilizator", "nume de utilizator", "cont"},
	{"quantity", "qty", "stock", "stock quantity", "in stock", "units", "pieces", "amount", "count", "cantitate", "cantitatea", "stoc", "bucati", "buc"},
	{"price", "regular price", "unit price", "new price", "pret", "pretul", "pret nou"},
	{"password", "new password", "parola", "parola noua"},
	{"start", "start date", "first day", "starts on", "date", "prima zi", "data", "data inceperii"},
	{"colleague", "same access as", "like", "copy from", "coleg", "la fel ca"},
	{"note", "notes", "comment", "comments", "nota", "observatii", "comentariu"},
	{"status", "state", "stare"},
	{"phone", "phone number", "mobile", "telefon", "mobil"},
	{"department", "team", "departament", "echipa"},
	{"title", "name", "titlu", "nume", "denumire"},
}

// Column names for a person or a thing the task picks.
var (
	thingWords  = []string{"name", "title", "item", "nume", "denumire", "titlu", "articol"}
	numberWords = []string{"id", "number", "no", "nr", "numar"}
	personWords = []string{"person", "who", "name", "full name", "employee", "user", "email", "e mail", "email address", "login", "username",
		"persoana", "cine", "nume", "nume complet", "angajat", "utilizator", "adresa de email"}
	fullNames  = []string{"name", "full name", "student", "pupil", "employee", "person", "elev", "elevul", "angajat", "prenume si nume", "prenume nume"}
	turnsNames = []string{"nume", "nume si prenume", "nume prenume", "numele si prenumele", "nume complet", "last name first name", "surname and name"}
	kindWord   = map[string][]string{
		"product": {"product", "produs", "product name"}, "order": {"order", "comanda", "order number"},
		"device": {"device", "laptop", "asset", "dispozitiv", "asset tag"}, "group": {"group", "grup", "team"},
		"ticket": {"ticket", "tichet"}, "licence": {"licence", "license", "licenta"}, "page": {"page", "pagina"},
		"file": {"file", "fisier"}, "domain": {"domain", "domeniu"}, "site": {"site", "website", "url"},
	}
)

// HasNames says the task asks for a first and a last name.
func (d Def) HasNames() bool {
	has := func(key string) bool {
		return slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Key == key })
	}
	return has("first_name") && has("last_name")
}

// Fillable are the task's inputs a column can fill in.
func (d Def) Fillable() []contract.TaskInput {
	return slices.DeleteFunc(slices.Clone(d.Inputs), func(in contract.TaskInput) bool { return in.Type == contract.NewPassword })
}

// likeness is how well a column's name fits an input, or 0 when it does not.
func likeness(d Def, in contract.TaskInput, s *index.Searcher, column string, say func(string) string) int {
	c := FoldColumn(column)
	if c == "" {
		return 0
	}
	own := []string{FoldColumn(in.Key), FoldColumn(in.Label), FoldColumn(say(in.Label))}
	picks := contract.IsIndexKind(in.Type)
	if picks && isCode(column) {
		if factLabel(d, in, s, column) != "" {
			return 95
		}
		return 10 // better than nothing: the check then says what is missing
	}
	if slices.Contains(own, c) {
		return 100
	}
	if picks {
		if factLabel(d, in, s, column) != "" {
			return 40
		}
		words := thingWords
		if in.Type == index.KindPerson {
			words = personWords
		}
		for _, k := range kindsOf(in) {
			if slices.Contains(kindWord[k], c) {
				return 90
			}
		}
		if i := slices.Index(words, c); i >= 0 {
			return 70 - i
		}
		if slices.Contains(numberWords, c) || slices.ContainsFunc(numberWords, func(w string) bool { return strings.HasSuffix(c, " "+w) }) {
			return 30
		}
		return 0
	}
	for _, words := range likeWords {
		if slices.Contains(words, c) && slices.ContainsFunc(own, func(o string) bool { return slices.Contains(words, o) }) {
			return 60
		}
	}
	if d.HasNames() && (slices.Contains(fullNames, c) || slices.Contains(turnsNames, c)) {
		return 0
	}
	// "New stock" is the stock; "Old stock" is not what a change should set.
	if hasWord(c, "old") || hasWord(c, "previous") || hasWord(c, "min") || hasWord(c, "minimum") || hasWord(c, "vechi") {
		return 0
	}
	for _, words := range likeWords {
		if slices.ContainsFunc(words, func(w string) bool { return hasWord(c, w) }) &&
			slices.ContainsFunc(own, func(o string) bool { return slices.Contains(words, o) }) {
			return 45
		}
	}
	return 0
}

// hasWord says the folded name has the word, or the words, in it.
func hasWord(name, word string) bool { return strings.Contains(" "+name+" ", " "+word+" ") }

// guess matches the columns to the task's inputs by their names, remembered choices first. Every
// column is in the answer, with "" for one that fills in nothing.
func guess(d Def, s *index.Searcher, columns []string, remembered map[string]string, say func(string) string) map[string]string {
	out := map[string]string{}
	taken := map[string]bool{}
	fits := d.Fillable()
	valid := func(to string) bool {
		return to == "" || (to == FullName || to == FullNameTurns) && d.HasNames() ||
			slices.ContainsFunc(fits, func(in contract.TaskInput) bool { return in.Key == to })
	}
	give := func(column, to string) {
		out[column] = to
		if to != "" {
			taken[to] = true
		}
		if to == FullName || to == FullNameTurns {
			taken["first_name"], taken["last_name"] = true, true
		}
	}
	for _, c := range columns {
		if to, ok := remembered[FoldColumn(c)]; ok && valid(to) && !taken[to] {
			give(c, to)
		}
	}
	type fit struct {
		column, to string
		score      int
	}
	var all []fit
	for _, c := range columns {
		for _, in := range fits {
			if n := likeness(d, in, s, c, say); n > 0 {
				all = append(all, fit{c, in.Key, n})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b fit) int { return b.score - a.score })
	for _, x := range all {
		if _, done := out[x.column]; !done && !taken[x.to] {
			give(x.column, x.to)
		}
	}
	if d.HasNames() {
		// "Name" is the last name next to a column with the first name, and else the whole one.
		for _, c := range columns {
			if _, done := out[c]; done {
				continue
			}
			f := FoldColumn(c)
			full, turns := slices.Contains(fullNames, f), slices.Contains(turnsNames, f)
			switch {
			case !full && !turns || taken["last_name"]:
			case taken["first_name"]:
				give(c, "last_name")
			case turns:
				give(c, FullNameTurns)
			default:
				give(c, FullName)
			}
		}
	}
	for _, c := range columns {
		if _, done := out[c]; !done {
			out[c] = ""
		}
	}
	return out
}

// splitFull is a whole name's first and last name. With turns, or with a comma after it, the last
// name comes first.
func splitFull(name string, turns bool) (first, last string) {
	if l, f, ok := strings.Cut(name, ","); ok {
		return strings.TrimSpace(f), strings.TrimSpace(l)
	}
	words := strings.Fields(name)
	if turns && len(words) > 1 {
		return strings.Join(words[1:], " "), words[0]
	}
	return connector.SplitName(name)
}

// columnsFile keeps, for each task, which input the person matched each column to. It holds names
// of columns only, never anything from a row.
const columnsFile = "list-columns"

// maxRemembered is how many tasks' columns are kept.
const maxRemembered = 200

// columns are the remembered choices: by task, by folded column name.
func (s *Store) columns() map[string]map[string]string {
	out := map[string]map[string]string{}
	b, err := os.ReadFile(filepath.Join(s.State, Dir, columnsFile))
	if err != nil {
		return out
	}
	name, plain, err := s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil || name != "incentru-list-columns" || json.Unmarshal([]byte(plain), &out) != nil {
		return map[string]map[string]string{}
	}
	return out
}

// rememberColumns keeps what the columns of a list were matched to for the task.
func (s *Store) rememberColumns(task string, match map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.columns()
	if all[task] == nil {
		for k := range all {
			if len(all) < maxRemembered {
				break
			}
			delete(all, k)
		}
		all[task] = map[string]string{}
	}
	for c, to := range match {
		if k := FoldColumn(c); k != "" {
			all[task][k] = to
		}
	}
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	ref, err := s.Env.Put("incentru-list-columns", string(raw))
	if err != nil {
		return err
	}
	dir := filepath.Join(s.State, Dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(dir, columnsFile, []byte(ref), 0o600)
}

// Errors of the lists.
var (
	ErrListBusy  = errors.New("another list is being worked on")
	ErrNoList    = errors.New("the task cannot run for a list")
	ErrListState = errors.New("the list is not at that point")
	ErrNoRows    = errors.New("no row can run")
)

// ListError is why a spreadsheet cannot be used, for the person.
type ListError struct{ Msg i18n.Msg }

func (e *ListError) Error() string { return e.Msg.English() }
