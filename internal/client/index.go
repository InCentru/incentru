// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// IndexOps are what the Client asks of the index of people and things kept on this machine.
type IndexOps interface {
	// Find searches every kind of thing in every system, grouped by kind.
	// in.From leaves out the best hits, for what comes after them.
	Find(ctx context.Context, q string, kinds, systems []string, limit int, in FindFor) (FindResult, error)
	// AskSystems asks the systems themselves for a name, all at once, and returns before they
	// answer; none in systems means every one. What they name goes into the lists Find reads.
	AskSystems(ctx context.Context, q string, systems []string) (FindAsk, error)
	// SystemsAsked is how far that is. Given the revision of the answer before, it waits for the
	// next change.
	SystemsAsked(ctx context.Context, id, after string) (FindAsk, error)
	// StopAsking stops it. What was found by then stays in the lists.
	StopAsking(ctx context.Context, id string) (FindAsk, error)
	// FindStart is what a search page shows before anything is typed.
	FindStart(ctx context.Context) (FindStart, error)
	// Person is one person's accounts and things across the systems, with at most limit things
	// of each kind; 0 means 5. With peek it does not count as opened.
	Person(ctx context.Context, id string, limit int, peek bool) (PersonView, error)
	// SplitPerson takes back every answer that two of the person's accounts are one person's.
	SplitPerson(ctx context.Context, id string) (PersonView, error)
	// Thing is one group or thing, with what it points at and what points at it, at most limit
	// of each; 0 means 5. With peek it does not count as opened.
	Thing(ctx context.Context, ref string, limit int, peek bool) (ThingView, error)
	// SamePerson saves whether the people id and other are the same person.
	SamePerson(ctx context.Context, id, other string, same bool) (PersonView, error)
	// IndexStatus is where each system's list stands.
	IndexStatus(ctx context.Context) (IndexView, error)
	// RefreshIndex starts a refresh of one system, or of all when system is "".
	RefreshIndex(ctx context.Context, system string) (IndexView, error)
	// SetIndex turns a system's list off or on, or changes its limit.
	SetIndex(ctx context.Context, system string, edit IndexEdit) (IndexView, error)
	// Noticed are the changes noticed in the systems from since on, of one person when person
	// is not "".
	Noticed(ctx context.Context, since time.Time, person string) ([]Noticed, error)
}

// FindResult is a search's hits by kind. Filling is set while a system is listed for the
// first time, so more may come.
type FindResult struct {
	Groups  []FindGroup `json:"groups"`
	Filling bool        `json:"filling"`
	// Behind is set while a change of a list is still being taken in: ask again soon.
	Behind bool `json:"behind,omitempty"`
	// Conditions are what was understood, in the order it was typed.
	Conditions []FindCondition `json:"conditions,omitempty"`
	// Total counts everything that fits, and Rows are the best of it, of every kind, in order.
	Total int        `json:"total"`
	Rows  []FindItem `json:"rows,omitempty"`
	// Narrow are values some of the results have, those that need attention first.
	Narrow []FindNarrow `json:"narrow,omitempty"`
	// Tasks are what the search asks to do.
	Tasks []FindTask `json:"tasks,omitempty"`
	// Closest says that nothing fits, and what is given has the closest names. Lists then say how
	// old each system's list is, as they do when nothing is found at all.
	Closest bool       `json:"closest,omitempty"`
	Lists   []FindList `json:"lists,omitempty"`
}

// The states of a system that is asked for a name.
const (
	AskAsking = "asking"
	AskFound  = "found"
	AskNone   = "none"
	AskFailed = "failed"
	// AskCannot is a system whose integration does not say how to ask for a name. It is not asked.
	AskCannot = "cannot"
)

// FindAsk is a name asked of the systems themselves.
type FindAsk struct {
	ID string `json:"id"`
	// Query is the name asked for: what was typed without the words around the name.
	Query string `json:"query"`
	// Done says that every system answered or ran out of time.
	Done     bool   `json:"done"`
	Revision string `json:"revision"`
	// Found and New count what the systems named so far, as in each system's answer.
	Found   int         `json:"found"`
	New     int         `json:"new"`
	Systems []FindAsked `json:"systems"`
}

// FindAsked is one system's part of it.
type FindAsked struct {
	System    string `json:"system"`
	Connector string `json:"connector"`
	State     string `json:"state"`
	// What is what is being asked, and Says what came of it, in the Client's language.
	What string `json:"what,omitempty"`
	Says string `json:"says,omitempty"`
	// Problem says in a sentence why the system did not answer, or not all of it.
	Problem string `json:"problem,omitempty"`
	// Found counts what the system named, and New what of it its list did not have.
	Found int `json:"found"`
	New   int `json:"new"`
	// TookMS is how long the answer took, and Read when the system's list was last read.
	TookMS *int64    `json:"took_ms,omitempty"`
	Read   time.Time `json:"read,omitzero"`
}

// FindNew says that a system named the thing when it was asked and its list does not have it yet,
// and when the thing was made, when the system says so.
type FindNew struct {
	System string    `json:"system"`
	Made   time.Time `json:"made,omitzero"`
}

// FindMeaning is what a piece of a search means.
type FindMeaning struct {
	// What is fact, group, role, status, system, state, kind, name, person (things that belong to
	// somebody) or task.
	What string `json:"what"`
	// Label says what the value is, such as "Department", in the Client's language, as Value is
	// for a state, a kind and a task.
	Label string `json:"label"`
	Value string `json:"value"`
	// Key is the state (off, on, admin, one_step, stale, in_groups, open or closed), the kind or
	// the task's id.
	Key string `json:"key,omitempty"`
}

// FindCondition is one thing a search asks for.
type FindCondition struct {
	FindMeaning
	// From is the piece of the search it was read from, and Without the search with that piece
	// taken out.
	From    string `json:"from"`
	Without string `json:"without"`
	// Others are what else the piece means: whatever fits one of the meanings is found.
	Others []FindMeaning `json:"others,omitempty"`
}

// FindNarrow is a value that would narrow the result to Count, and Query the search with it.
type FindNarrow struct {
	FindMeaning
	Count int    `json:"count"`
	Query string `json:"query"`
}

// FindTask is a task a search asks for, and what for.
type FindTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// From are the words of the search that ask for it.
	From string `json:"from"`
	// Input is the task's input that takes what is in For, the best first; More of it fits too.
	Input string     `json:"input,omitempty"`
	For   []FindItem `json:"for,omitempty"`
	More  int        `json:"more,omitempty"`
}

// FindList says when a system's list was read.
type FindList struct {
	System string    `json:"system"`
	Read   time.Time `json:"read,omitzero"`
}

// FindStart is what a search page shows before anything is typed.
type FindStart struct {
	Systems []FindSystem `json:"systems"`
	// Looks are counts worth a look, only of what a system tells and only when there is one.
	Looks []FindLook `json:"looks"`
	// Opened are the people and things the person opened lately, the last one first.
	Opened  []FindItem `json:"opened"`
	Filling bool       `json:"filling"`
	// Behind is as in FindResult.
	Behind bool `json:"behind,omitempty"`
	// Requests are searches as somebody would say them, made of what the systems hold. Each finds
	// something.
	Requests []string `json:"requests"`
}

// FindSystem is a system with what its list holds.
type FindSystem struct {
	FindList
	Connector string      `json:"connector"`
	Kinds     []KindCount `json:"kinds"`
}

// FindLook is how many people of a system are in the states Keys, and the search that finds them.
type FindLook struct {
	System string   `json:"system"`
	Keys   []string `json:"keys"`
	Label  string   `json:"label"`
	Count  int      `json:"count"`
	Query  string   `json:"query"`
}

// FindGroup is the hits of one kind.
type FindGroup struct {
	// Key tells the groups apart; several may have the kind "other".
	Key   string     `json:"key"`
	Kind  string     `json:"kind"`
	Label string     `json:"label"`
	Items []FindItem `json:"items"`
	More  int        `json:"more,omitempty"`
	// Systems are the systems the hits are in, those not among the items included.
	Systems []string `json:"systems,omitempty"`
	// Query is the search for this kind only, when words can say it.
	Query string `json:"query,omitempty"`
}

// FindFor is the task's input that a search picks a thing for, and what is filled in for the input
// that holds what the thing is inside. Only things inside that are found. From is how many of the
// best hits of each kind to leave out.
type FindFor struct {
	Task, Input string
	Within      any
	From        int
}

// FindItem is one person, group or thing.
type FindItem struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	// Ref opens the page of a group or a thing; a person's page opens by ID.
	Ref   string `json:"ref,omitempty"`
	Title string `json:"title"`
	// Detail is a short second line: an email address, a state, a key fact.
	Detail string `json:"detail,omitempty"`
	State  string `json:"state,omitempty"`
	Open   *bool  `json:"open,omitempty"`
	URL    string `json:"url,omitempty"`
	// System is the system the thing is in; Systems the systems a person has accounts in.
	System  string    `json:"system,omitempty"`
	Systems []string  `json:"systems,omitempty"`
	Updated time.Time `json:"updated,omitzero"`
	// Facts are up to two in which it differs from the others found with the same name.
	Facts []Fact `json:"facts,omitempty"`
	// About are up to four facts that say where a person belongs, such as a department and an
	// office, Off the systems where their account is turned off, and Seen when they last signed in.
	About []Fact    `json:"about,omitempty"`
	Off   []string  `json:"off,omitempty"`
	Seen  time.Time `json:"seen,omitzero"`
	// New are the systems it was just found in and whose lists don't have it yet.
	New []FindNew `json:"new,omitempty"`
}

// PersonView is one person across the systems.
type PersonView struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Email    string          `json:"email,omitempty"`
	Accounts []PersonAccount `json:"accounts"`
	// Joined is set when some of the accounts are together because someone said so.
	Joined bool `json:"joined,omitempty"`
	// Things are the things that point at the person (tickets they raised, files they own,
	// orders they placed), by system and kind.
	Things []PersonThings `json:"things"`
	// Maybe are people with the same name in other systems, who may be the same person.
	Maybe []FindItem `json:"maybe"`
	// About is what says where the person belongs, as in a search. Namesakes counts everybody else
	// with the name.
	About     []Fact    `json:"about,omitempty"`
	Namesakes int       `json:"namesakes,omitempty"`
	Noticed   []Noticed `json:"noticed"`
}

// PersonAccount is one of a person's accounts.
type PersonAccount struct {
	System    string `json:"system"`
	Connector string `json:"connector"`
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Email     string `json:"email,omitempty"`
	Login     string `json:"login,omitempty"`
	// On, Admin and TwoStep are null when the system does not say.
	On         *bool     `json:"on"`
	Admin      *bool     `json:"admin"`
	Groups     []string  `json:"groups"`
	Roles      []string  `json:"roles"`
	TwoStep    *bool     `json:"two_step,omitempty"`
	LastSignIn time.Time `json:"last_sign_in,omitzero"`
	URL        string    `json:"url,omitempty"`
	Facts      []Fact    `json:"facts"`
}

// Fact is a labelled key fact.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// PersonThings are the things of one kind in one system that point at a person or a thing.
type PersonThings struct {
	System string `json:"system"`
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	// Link is how they point at it, such as "Requester".
	Link  string     `json:"link"`
	Count int        `json:"count"`
	Open  int        `json:"open"`
	Items []FindItem `json:"items"`
}

// ThingView is one group or thing in a system.
type ThingView struct {
	Ref       string `json:"ref"`
	Kind      string `json:"kind"`
	Label     string `json:"label"`
	System    string `json:"system"`
	Connector string `json:"connector"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	// Detail is a group's email address.
	Detail  string      `json:"detail,omitempty"`
	State   string      `json:"state,omitempty"`
	Open    *bool       `json:"open,omitempty"`
	Created time.Time   `json:"created,omitzero"`
	Updated time.Time   `json:"updated,omitzero"`
	URL     string      `json:"url,omitempty"`
	Facts   []Fact      `json:"facts"`
	Links   []ThingLink `json:"links"`
	// Things are the things in the same system that point at this one.
	Things  []PersonThings `json:"things"`
	Noticed []Noticed      `json:"noticed"`
}

// ThingLink is what a thing points at, such as an order's customer or a group's members.
type ThingLink struct {
	Label string     `json:"label"`
	Items []FindItem `json:"items"`
	More  int        `json:"more,omitempty"`
	// Values are email addresses that are nobody's in the list.
	Values []string `json:"values"`
}

// IndexView is where each system's list stands.
type IndexView struct {
	Systems []IndexSystem `json:"systems"`
	// EveryMinutes is how often the lists refresh.
	EveryMinutes int `json:"every_minutes"`
}

// IndexSystem is where one system's list stands, with State in words.
type IndexSystem struct {
	System    string `json:"system"`
	Connector string `json:"connector"`
	State     string `json:"state"`
	Words     string `json:"words"`
	People    int    `json:"people"`
	Groups    int    `json:"groups"`
	Things    int    `json:"things"`
	Fetched   int    `json:"fetched,omitempty"`
	Limit     int    `json:"limit"`
	Partial   bool   `json:"partial,omitempty"`
	// Short says that the system itself gave only a part of a list and has more.
	Short bool      `json:"short,omitempty"`
	Last  time.Time `json:"last,omitzero"`
	Error string    `json:"error,omitempty"`
	// Kinds count what the list holds, by kind.
	Kinds []KindCount `json:"kinds,omitempty"`
	// Notes say, in the Client's language, what the last refresh could not read, such as a kind
	// the connection has no permission for.
	Notes []string `json:"notes,omitempty"`
	// Lists are what the system is listed by, each read in its own time.
	Lists []IndexList `json:"lists,omitempty"`
}

// IndexList is when one of a system's lists was last read. Label names it in the Client's
// language.
type IndexList struct {
	Kind  string    `json:"kind"`
	Label string    `json:"label"`
	Last  time.Time `json:"last,omitzero"`
	// EveryMinutes is how often the list is read at most, when its integration says how often it is
	// worth reading.
	EveryMinutes int `json:"every_minutes,omitempty"`
}

// KindCount is how many things of one kind a system's list holds. Label names the kind in the
// Client's language; a kind listed more than once, as "other" often is, has one count per label.
type KindCount struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Count int    `json:"count"`
	// Query is the search that lists them, when words can say it.
	Query string `json:"query,omitempty"`
}

// IndexEdit changes a system's list.
type IndexEdit struct {
	Off   *bool `json:"off,omitempty"`
	Limit *int  `json:"limit,omitempty"`
}

// Noticed is a change seen in a system that was not made through incentru.
type Noticed struct {
	ID     string    `json:"id"`
	Time   time.Time `json:"time"`
	System string    `json:"system"`
	Kind   string    `json:"kind"`
	// Words say what happened in a sentence.
	Words     string `json:"words"`
	ItemKind  string `json:"item_kind"`
	ItemID    string `json:"item_id"`
	ItemTitle string `json:"item_title,omitempty"`
	Person    string `json:"person,omitempty"`
	// Ref opens the page of the group or thing that changed, when it is still there.
	Ref     string   `json:"ref,omitempty"`
	Fact    string   `json:"fact,omitempty"`
	Before  string   `json:"before,omitempty"`
	After   string   `json:"after,omitempty"`
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

// itemsWanted is how many things of each kind a page asks for, or 0.
func itemsWanted(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("items"))
	return max(n, 0)
}

func (s *Server) indexRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/find", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var kinds []string
		if k := strings.TrimSpace(q.Get("kinds")); k != "" {
			kinds = strings.Split(k, ",")
		}
		var systems []string
		if v := strings.TrimSpace(q.Get("system")); v != "" {
			systems = []string{v}
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		from, _ := strconv.Atoi(q.Get("from"))
		in := FindFor{Task: q.Get("task"), Input: q.Get("input"), From: max(from, 0)}
		if v := q.Get("within"); v != "" && json.Unmarshal([]byte(v), &in.Within) != nil {
			http.Error(w, "within is not JSON", http.StatusBadRequest)
			return
		}
		answer(w, s, call(func() (FindResult, error) { return s.ops.Find(r.Context(), q.Get("q"), kinds, systems, limit, in) }))
	})
	mux.HandleFunc("POST /api/find/ask", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Q       string   `json:"q"`
			Systems []string `json:"systems"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (FindAsk, error) { return s.ops.AskSystems(r.Context(), in.Q, in.Systems) }))
	})
	mux.HandleFunc("GET /api/find/ask/{id}", func(w http.ResponseWriter, r *http.Request) {
		// A page that waits for an answer does not keep the Client from closing.
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer context.AfterFunc(s.closing, cancel)()
		answer(w, s, call(func() (FindAsk, error) {
			return s.ops.SystemsAsked(ctx, r.PathValue("id"), r.URL.Query().Get("after"))
		}))
	})
	mux.HandleFunc("POST /api/find/ask/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (FindAsk, error) { return s.ops.StopAsking(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("GET /api/find/start", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (FindStart, error) { return s.ops.FindStart(r.Context()) }))
	})
	mux.HandleFunc("GET /api/people/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (PersonView, error) {
			return s.ops.Person(r.Context(), r.PathValue("id"), itemsWanted(r), r.URL.Query().Has("peek"))
		}))
	})
	mux.HandleFunc("POST /api/people/{id}/split", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (PersonView, error) { return s.ops.SplitPerson(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("GET /api/things/{ref}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (ThingView, error) {
			return s.ops.Thing(r.Context(), r.PathValue("ref"), itemsWanted(r), r.URL.Query().Has("peek"))
		}))
	})
	mux.HandleFunc("POST /api/people/{id}/same", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Other string `json:"other"`
			Same  bool   `json:"same"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (PersonView, error) {
			return s.ops.SamePerson(r.Context(), r.PathValue("id"), in.Other, in.Same)
		}))
	})
	mux.HandleFunc("GET /api/index", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (IndexView, error) { return s.ops.IndexStatus(r.Context()) }))
	})
	mux.HandleFunc("POST /api/index/refresh", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			System string `json:"system"`
		}
		if r.ContentLength != 0 && !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (IndexView, error) { return s.ops.RefreshIndex(r.Context(), in.System) }))
	})
	mux.HandleFunc("PUT /api/index/{system}", func(w http.ResponseWriter, r *http.Request) {
		var in IndexEdit
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (IndexView, error) { return s.ops.SetIndex(r.Context(), r.PathValue("system"), in) }))
	})
	mux.HandleFunc("GET /api/noticed", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var since time.Time
		if v := q.Get("since"); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				fail(w, http.StatusBadRequest, "since must be a time such as 2026-01-31T09:00:00Z.")
				return
			}
			since = t
		}
		answer(w, s, call(func() ([]Noticed, error) { return s.ops.Noticed(r.Context(), since, q.Get("person")) }))
	})
}
