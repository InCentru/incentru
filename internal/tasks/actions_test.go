// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

const storeModule = `{"contract":1,"key":"dir","name":"Example Shop","kind":"builtin","version":"1","language":10,
"index":{"kinds":[
  {"kind":"person","label":"Customers","action":"list_customers","rows":"out.customers","fields":{"id":"row.id","title":"row.name"}},
  {"kind":"order","label":"Orders","action":"list_orders","rows":"out.orders","fields":{"id":"string(int(row.id))","title":"row.number"}},
  {"kind":"post","label":"Posts","action":"list_orders","rows":"out.posts","fields":{"id":"row.id","title":"row.id"}},
  {"kind":"other","label":"Coupons","action":"list_coupons","rows":"out.coupons","fields":{"id":"row.id","title":"row.code"}},
  {"kind":"other","label":"Gift cards","action":"list_cards","rows":"out.cards","fields":{"id":"row.id","title":"row.code"}}]},
"watches":[{"key":"late","title":"Late orders","says":"{count} late orders","read":{"action":"watch_late"}}],
"actions":{
  "list_customers":{"title":"List customers","read_only":true},
  "list_orders":{"title":"List orders","read_only":true,"output_schema":{"properties":{"orders":{"type":"array","items":{"properties":{
     "number":{},"status":{},"total":{},"id":{}}}},"count":{}}}},
  "list_coupons":{"title":"List coupons","read_only":true},
  "list_cards":{"title":"List gift cards","read_only":true},
  "get_order":{"title":"Get an order","read_only":true,
    "input_schema":{"type":"object","properties":{"order_id":{"title":"Order","type":"integer","x-kind":"order"}},"required":["order_id"]},
    "output_schema":{"properties":{"id":{},"number":{},"customer":{"properties":{"name":{}}},"total":{},"items":{"type":"array","items":{"properties":{"name":{},"quantity":{}}}}}}},
  "create_coupon":{"title":"Create a coupon"},
  "message":{"title":"Message people","input_schema":{"type":"object","properties":{
     "body":{"type":"string","x-long":true,"title":"Message","description":"the text"},
     "to":{"type":"array","items":{"type":"string"},"x-kind":"person","title":"To"},
     "limit":{"type":"integer"},"mood":{"type":"string","enum":["","ok","so_so"],"x-options":{"ok":"Fine"}},
     "tags":{"type":"array","items":{"type":"string","enum":["new","sale_now"]},"x-options":{"new":"Just in"},"x-more":true},
     "a1":{"type":"string"},"a2":{"type":"string","description":"the second"},"kept":{"type":"object","x-more":false},"a3":{"type":"string"}},"required":["to"]}},
  "reopen":{"title":"Reopen","input_schema":{"type":"object","properties":{"thing":{"type":"string","x-kind":["post","order"]}},"required":["thing"]}},
  "cancel":{"title":"Cancel an order","input_schema":{"type":"object","properties":{"order":{"title":"Order","type":"integer","x-kind":"order"}},"required":["order"]}},
  "raw":{"title":"Send a request","expert":true},
  "watch_late":{"title":"Watch: late","read_only":true},
  "ping":{"title":"Ping","read_only":true}
}}`

func store(t *testing.T, outs map[string]any) (*Engine, *fake) {
	t.Helper()
	m, err := contract.Parse([]byte(storeModule))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{outs: outs}
	conn := Conn{Connection: local.Connection{ID: "c1", Name: "shop", Connector: "dir"}, C: fakeConn{m}}
	snap := &index.Snapshot{Conn: "c1", ConnName: "shop", Connector: "dir",
		Accounts: []index.Account{{ID: "u7", Name: "Mei Chen", Email: "mei@example.org"}},
		Records: []index.Record{{Kind: "post", ID: "12", Title: "A post"}, {Kind: "order", ID: "12", Title: "#12"},
			{Kind: "order", ID: "1000000", Title: "#1000000"}},
		Labels: map[string]string{"order": "Orders", "post": "Posts"}}
	s := index.NewSearcher([]*index.Snapshot{snap}, nil)
	return New(Config{Conns: func() ([]Conn, error) { return []Conn{conn}, nil }, Run: f.run,
		Index: func(context.Context) (*index.Searcher, error) { return s, nil }}), f
}

func TestAnActionsFormIsInTheAuthorsOrder(t *testing.T) {
	e, _ := store(t, nil)
	d, err := e.Def(context.Background(), "action:shop:message")
	if err != nil {
		t.Fatal(err)
	}
	var keys, more []string
	by := map[string]contract.TaskInput{}
	for _, in := range d.Inputs {
		by[in.Key] = in
		if in.More {
			more = append(more, in.Key)
		} else {
			keys = append(keys, in.Key)
		}
	}
	if want := []string{"to", "body", "mood", "a1", "kept"}; !slices.Equal(keys, want) {
		t.Errorf("shown at once: %v", keys)
	}
	if want := []string{"limit", "tags", "a2", "a3"}; !slices.Equal(more, want) {
		t.Errorf("more options: %v", more)
	}
	if in := by["a2"]; in.Label != "A2" || in.Help != "the second" {
		t.Errorf("without a title: %+v", in)
	}
	if in := by["mood"]; len(in.Options) != 2 || in.Options[0].Label != "Fine" || in.Options[1].Label != "So so" {
		t.Errorf("options: %+v", in.Options)
	}
	if in := by["tags"]; in.Type != "list" || len(in.Options) != 2 || in.Options[0].Label != "Just in" || in.Options[1].Label != "Sale now" {
		t.Errorf("a list's options: %+v", in)
	}
	if by["body"].Type != "long_text" || !by["to"].Many || by["to"].Type != "person" {
		t.Errorf("types: %+v %+v", by["body"], by["to"])
	}
}

func TestAPickedOrTypedThingBecomesWhatTheActionTakes(t *testing.T) {
	ctx := context.Background()
	e, _ := store(t, nil)
	person := ""
	s, _ := e.cfg.Index(t.Context())
	person = s.People.List[0].ID
	for name, c := range map[string]struct {
		action, input string
		given         any
		want          string
	}{
		"picked, sent as a number":       {"get_order", "order_id", map[string]any{"id": "1000000", "system": "shop"}, "1e+06"},
		"typed, not in the list":         {"get_order", "order_id", "4821", "4821"},
		"a routine's number":             {"get_order", "order_id", 4821.0, "4821"},
		"picked in another system":       {"get_order", "order_id", map[string]any{"id": "12", "system": "blog", "title": "#12"}, "left out: 12 is in another system."},
		"typed, not a number":            {"get_order", "order_id", "abc", "left out: Order is not filled in the right way."},
		"picked, no longer there":        {"get_order", "order_id", map[string]any{"id": "99", "system": "shop", "title": "#99"}, "left out: 99 is not in shop."},
		"several, picked and typed":      {"message", "to", []any{map[string]any{"person": person}, "new@example.org"}, "[mei@example.org new@example.org]"},
		"several, as text":               {"message", "to", "a@example.org, b@example.org", "[a@example.org b@example.org]"},
		"a person who is gone":           {"message", "to", []any{map[string]any{"person": "gone"}}, "left out: That person is no longer in what incentru found in your systems. Pick them again."},
		"a kind among several":           {"reopen", "thing", map[string]any{"id": "12", "system": "shop", "kind": "order"}, "12"},
		"an order where a post is first": {"get_order", "order_id", map[string]any{"id": "12", "system": "shop"}, "12"},
	} {
		p, err := e.Plan(ctx, "action:shop:"+c.action, Request{Inputs: map[string]any{c.input: c.given}}, nil)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := ""
		if left := p.Systems[0].LeftOut; left != nil {
			got = "left out: " + left.English()
		} else {
			got = fmt.Sprint(p.Systems[0].Steps[0].Items[0].Input[c.input])
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

func TestAListWithChoicesTakesOnlyThose(t *testing.T) {
	e, _ := store(t, nil)
	plan := func(tags any) (any, error) {
		p, err := e.Plan(context.Background(), "action:shop:message", Request{Inputs: map[string]any{"to": "a@example.org", "tags": tags}}, nil)
		if err != nil {
			return nil, err
		}
		return p.Systems[0].Steps[0].Items[0].Input["tags"], nil
	}
	for _, given := range []any{[]any{"new", "sale_now", "new"}, "new, sale_now"} {
		if got, err := plan(given); err != nil || fmt.Sprint(got) != "[new sale_now]" {
			t.Errorf("%v: %v %v", given, got, err)
		}
	}
	if _, err := plan([]any{"new", "old"}); err == nil {
		t.Error("a value that is not a choice was taken")
	}
}

func TestAPreviewWithoutItsOwnReadsAsTheForm(t *testing.T) {
	e, _ := store(t, nil)
	for want, c := range map[string]struct {
		action string
		inputs map[string]any
	}{
		"Message: Hello | To: mei@example.org | Mood: Fine | Tags: Just in, Sale now": {"message",
			map[string]any{"to": "mei@example.org", "body": "Hello", "mood": "ok", "tags": []any{"new", "sale_now"}}},
		"Order: #1000000": {"cancel", map[string]any{"order": map[string]any{"id": "1000000", "system": "shop"}}},
		"Order: 4821":     {"cancel", map[string]any{"order": "4821"}},
		// Post 12 and order 12 are two things.
		"Thing: 12": {"reopen", map[string]any{"thing": map[string]any{"id": "12", "system": "shop", "kind": "order"}}},
	} {
		p, err := e.Plan(context.Background(), "action:shop:"+c.action, Request{Inputs: c.inputs}, nil)
		if err != nil {
			t.Fatal(err)
		}
		var rows []string
		for _, r := range p.Systems[0].Steps[0].Items[0].Preview.Rows {
			rows = append(rows, r.Field+": "+r.After)
		}
		if got := strings.Join(rows, " | "); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestATypedAccountIsLookedUpInItsOwnSystem(t *testing.T) {
	shop := &index.Snapshot{Conn: "c1", ConnName: "shop", Accounts: []index.Account{
		{ID: "9", Name: "Mei Chen", Email: "mei@example.org", Login: "mei"}, {ID: "7", Name: "Jo Park", Email: "jo@example.org", Login: "9"}}}
	office := &index.Snapshot{Conn: "c2", ConnName: "office", Accounts: []index.Account{
		{ID: "5", Name: "Mei Chen", Email: "mei@example.org", Emails: []string{"m.chen@example.org"}, Login: "jo"}}}
	s := index.NewSearcher([]*index.Snapshot{shop, office}, nil)
	c := Conn{Connection: local.Connection{ID: "c1", Name: "shop"}}
	for typed, want := range map[string]string{
		"5":                  "5", // Mei's id in the other system, and nobody's here
		"jo":                 "jo",
		"9":                  "9", // an id before a login
		"MEI":                "9",
		"jo@example.org":     "7",
		"m.chen@example.org": "9",
		"new@example.org":    "new@example.org",
	} {
		if got := typedPerson(typed, "id", c, s, shop); got != want {
			t.Errorf("%s: %s, want %s", typed, got, want)
		}
	}
}

func TestActionsListsWhatAPersonCanDo(t *testing.T) {
	e, _ := store(t, nil)
	e.cfg.ReadOnly = func() bool { return true }
	list, err := e.Actions(context.Background(), "shop")
	if err != nil {
		t.Fatal(err)
	}
	about := map[string]string{}
	for _, a := range list {
		about[a.Key] = a.About.Kind + "/" + a.About.Label
		if a.Blocked != a.Changes {
			t.Errorf("%s: changes %v, blocked %v", a.Key, a.Changes, a.Blocked)
		}
		if a.Expert != (a.Key == "raw") {
			t.Errorf("%s: expert %v", a.Key, a.Expert)
		}
	}
	for key, want := range map[string]string{"list_orders": "order/Orders", "get_order": "order/Orders", "create_coupon": "other/Coupons",
		"list_cards": "other/Gift cards", "message": "person/Customers", "reopen": "post/Posts", "ping": "/"} {
		if about[key] != want {
			t.Errorf("%s is about %q, want %q", key, about[key], want)
		}
	}
	if _, there := about["watch_late"]; there {
		t.Error("an action only a watch reads is listed")
	}
	if none, _ := e.Actions(context.Background(), "blog"); len(none) != 0 {
		t.Errorf("another system: %v", none)
	}
}

func TestResultsAreReadable(t *testing.T) {
	ctx := context.Background()
	e, _ := store(t, map[string]any{
		"list_orders": map[string]any{"count": 2.0, "orders": []any{
			map[string]any{"id": 12.0, "number": "#12", "status": "paid", "total": "9.00"},
			map[string]any{"id": 13.0, "number": "#13", "status": "new", "total": "4.00"}}},
		"get_order": map[string]any{"id": 12.0, "number": "#12", "customer": map[string]any{"name": "Mei Chen"}, "total": "9.00",
			"items": []any{map[string]any{"quantity": 1.0, "name": "Lamp"}}},
	})
	p, err := e.Plan(ctx, "action:shop:list_orders", Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sh := p.Results()[0]
	if want := []string{"Number", "Status", "Total", "Id"}; !slices.Equal(sh.Columns, want) || len(sh.Rows) != 2 || len(sh.Parts) != 0 {
		t.Errorf("a list: %+v", sh)
	}
	if len(sh.Links) != 2 || sh.Links[0] != "thing/"+index.ThingRef("c1", "order", "12") || sh.Links[1] != "" {
		t.Errorf("links: %q", sh.Links)
	}
	p, err = e.Plan(ctx, "action:shop:get_order", Request{Inputs: map[string]any{"order_id": "12"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sh = p.Results()[0]
	if got := fmt.Sprint(sh.Rows); got != "[[Number #12] [Customer name Mei Chen] [Total 9.00] [Id 12]]" {
		t.Errorf("a thing's own fields: %s", got)
	}
	if len(sh.Parts) != 1 || sh.Parts[0].Label != "Items" || strings.Join(sh.Parts[0].Columns, ",") != "Name,Quantity" || len(sh.Parts[0].Links) != 0 {
		t.Errorf("the lists it holds: %+v", sh.Parts)
	}
}

func TestAutoShow(t *testing.T) {
	for name, c := range map[string]struct {
		out  any
		want string
	}{
		"one thing under a key":  {map[string]any{"found": true, "user": map[string]any{"name": "Mei", "id": "1"}}, "[ ] [[Name Mei] [Id 1]]"},
		"not found":              {map[string]any{"found": false}, "[ ] [[Found no]]"},
		"a list and its length":  {map[string]any{"total": 40.0, "page": 1.0, "rows": []any{map[string]any{"a": "x"}}}, "[A] [[x]]"},
		"plain values":           {map[string]any{"count": 2.0, "models": []any{"m1", "m2"}}, "[Value] [[m1] [m2]]"},
		"a value on its own":     {"done", "[] []"},
		"values and plain lists": {map[string]any{"name": "Team", "tags": []any{"a", "b"}}, "[ ] [[Name Team] [Tags a, b]]"},
		"missing values":         {map[string]any{"name": "Mei", "paid": nil, "note": "", "tags": []any{}}, "[ ] [[Name Mei] [Tags nothing]]"},
		"nothing":                {nil, "[ ] []"},
	} {
		sh := autoShow("L", c.out, nil)
		if got := fmt.Sprint(sh.Columns, " ", sh.Rows); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

func TestWebsiteAnswers(t *testing.T) {
	c := connector.NewWebsite()
	for _, tc := range []struct {
		action, list, line string
	}{
		{"status", "sites", "example.org answers."},
		{"status", "sites", "example.org did not answer."},
		{"certificate", "certificates", "The certificate is valid."},
		{"domain", "domains", "The registry has no date."},
		{"broken_links", "sites", "All links work."},
	} {
		t.Run(tc.line, func(t *testing.T) {
			for _, task := range c.Module().Tasks {
				i := slices.IndexFunc(task.Steps, func(step contract.Step) bool { return step.Action == tc.action })
				if i < 0 {
					continue
				}
				lines := []any{tc.line}
				row := map[string]any{"address": "example.org", "domain": "example.org", "up": tc.line == "example.org answers.", "says": lines, "broken": []any{}, "pages_checked": 1.0}
				out := map[string]any{tc.list: []any{row}, "broken": []any{}, "says": lines}
				s := &System{conn: Conn{C: c}, Spec: task}
				sh := shown(context.Background(), task.Steps[i], s, nil, &Item{Out: out}, &Engine{})
				if sh == nil || !slices.Equal(sh.Says, []string{tc.line}) || len(sh.Rows) != 1 || sh.Rows[0][0] != "example.org" {
					t.Fatalf("answer: %+v", sh)
				}
				return
			}
			t.Fatal("no task for", tc.action)
		})
	}
}

func TestUptimeTablesWithoutSentences(t *testing.T) {
	c := connector.NewWebsite()
	out := map[string]any{"up_percent": "90%", "checks": 10.0, "average_seconds": 0.1, "outages": []any{map[string]any{"address": "example.org"}}}
	for _, task := range c.Module().Tasks {
		if task.Key != "uptime_report" {
			continue
		}
		s := &System{conn: Conn{C: c}, Spec: task}
		for _, step := range task.Steps {
			sh := shown(context.Background(), step, s, nil, &Item{Out: out}, &Engine{})
			if sh == nil || len(sh.Says) != 0 || len(sh.Rows) != 1 {
				t.Fatalf("uptime: %+v", sh)
			}
		}
		return
	}
	t.Fatal("no uptime report")
}

func TestActionSentences(t *testing.T) {
	m, err := contract.Parse([]byte(storeModule))
	if err != nil {
		t.Fatal(err)
	}
	s := &System{Action: true, conn: Conn{C: fakeConn{m}}}
	step := contract.Step{Action: "ping"}
	out := map[string]any{"says": []any{"Răspunde.", nil, " ", "Totul e bine."}, "count": 2.0}
	answer := func() *Shown {
		return shown(context.Background(), step, s, nil, &Item{Out: out}, &Engine{})
	}
	if len(answer().Says) != 0 {
		t.Fatal("undeclared field used as sentences")
	}
	lines := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	fields := map[string]any{"says": lines}
	m.Actions["ping"].OutputSchema = map[string]any{"properties": fields}
	if sh := answer(); !slices.Equal(sh.Says, []string{"Răspunde.", "Totul e bine."}) || len(sh.Rows) != 1 {
		t.Fatalf("answer: %+v", sh)
	}
	delete(out, "says")
	if sh := answer(); len(sh.Says) != 0 || len(sh.Rows) != 1 {
		t.Fatalf("plain table: %+v", sh)
	}
	fields["items"] = map[string]any{"type": "array", "items": map[string]any{"properties": map[string]any{"says": lines}}}
	out["items"] = []any{map[string]any{"says": []any{"Primul."}}, map[string]any{"says": []any{"Al doilea."}}}
	if sh := answer(); !slices.Equal(sh.Says, []string{"Primul.", "Al doilea."}) {
		t.Fatalf("row sentences: %+v", sh)
	}
}
