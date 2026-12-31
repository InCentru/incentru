// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const stockModule = `{"contract":1,"key":"shop","name":"Example Shop","kind":"builtin","version":"1","language":12,
"actions":{
  "get":{"read_only":true},
  "put_back":{},
  "set_stock":{"undo":{"action":"put_back","input":{"product_id":"input.product_id","quantity":"before.stock"}},
    "input_schema":{"type":"object","required":["product_id","quantity"],"properties":{
      "product_id":{"type":"integer","title":"Product","x-kind":"product"},"quantity":{"type":"integer","title":"Quantity"}}}}
}}`

type stockConn struct{ fakeConn }

func (stockConn) PreviewPlan(action string, in map[string]any) *connector.PreviewPlan {
	return &connector.PreviewPlan{Read: "get", ReadInput: map[string]any{"product_id": in["product_id"]},
		Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
			row := connector.Row(i18n.V("Stock"), i18n.V(fmt.Sprint(in["quantity"])))
			if before != nil {
				row = row.WithBefore(i18n.V(fmt.Sprint(before["stock"])))
			}
			return "", []connector.PreviewRow{row}, nil
		}}
}

// stockroom is a shop with products 1 to n, called "Product 1" and so on, 10 of each in stock.
type stockroom struct {
	mu    sync.Mutex
	stock map[string]float64
	sent  []string
	// answer, when set, may answer a call in place of the shop.
	answer func(action, product string) *agentv2.Failed
}

func (s *stockroom) run(_ context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	inv := t.GetInvoke()
	var in map[string]any
	_ = json.Unmarshal(inv.GetInputJson(), &in)
	id := fmt.Sprint(in["product_id"])
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.answer != nil && !t.GetDryRun() {
		if f := s.answer(inv.GetAction(), id); f != nil {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: f}}, ""
		}
	}
	out := map[string]any{}
	switch have, ok := s.stock[id]; {
	case inv.GetAction() == "get":
		out = map[string]any{"found": ok, "stock": have}
	case !t.GetDryRun():
		s.sent = append(s.sent, id)
		s.stock[id] = in["quantity"].(float64)
	}
	raw, _ := json.Marshal(out)
	return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
}

func (s *stockroom) changes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sent)
}

const stockTask = "action:shop:set_stock"

func stockEngine(t *testing.T, n int, store *Store) (*Engine, *stockroom) {
	t.Helper()
	m, err := contract.Parse([]byte(stockModule))
	if err != nil {
		t.Fatal(err)
	}
	snap := &index.Snapshot{Conn: "c1", ConnName: "shop"}
	room := &stockroom{stock: map[string]float64{}}
	for i := 1; i <= n; i++ {
		id := fmt.Sprint(i)
		snap.Records = append(snap.Records, index.Record{Kind: "product", ID: id, Title: "Product " + id})
		room.stock[id] = 10
	}
	s := index.NewSearcher([]*index.Snapshot{snap}, nil)
	conn := Conn{Connection: local.Connection{ID: "c1", Name: "shop", Connector: "shop"}, C: stockConn{fakeConn{m}}}
	return New(Config{Conns: func() ([]Conn, error) { return []Conn{conn}, nil }, Run: room.run, Store: store,
		Index: func(context.Context) (*index.Searcher, error) { return s, nil }}), room
}

func stockRows(n int) string {
	var b strings.Builder
	b.WriteString("Product,Quantity,Note\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "Product %d,%d,private note\n", i, 100+i)
	}
	return b.String()
}

// checked reads and checks a list with the guessed columns.
func checked(t *testing.T, e *Engine, task, csv string, inputs map[string]any) *RowList {
	t.Helper()
	ctx := context.Background()
	dr, err := e.ReadList(ctx, task, "list.csv", []byte(csv), "")
	if err != nil {
		t.Fatal(err)
	}
	l, err := e.CheckList(ctx, ListRequest{Draft: dr.ID, Match: dr.Match, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	return waitList(t, e, l.ID)
}

func waitList(t *testing.T, e *Engine, id string) *RowList {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	l, err := e.WaitList(ctx, id)
	if err != nil || ctx.Err() != nil {
		t.Fatal(err, ctx.Err())
	}
	return l
}

func started(t *testing.T, e *Engine, id string, without ...int) *RowList {
	t.Helper()
	if _, err := e.StartList(context.Background(), id, without, By{}); err != nil {
		t.Fatal(err)
	}
	return waitList(t, e, id)
}

func english(m i18n.Msg) string { return m.English() }

func TestAListRunsItsRowsAndIsUndone(t *testing.T) {
	store, _, _ := joiningStore(t)
	e, room := stockEngine(t, 60, store)
	csv := stockRows(48) + "Vase,5,\nProduct 50,many,\nProduct 51,10,\nProduct 1,101,again\n99,3,\n"
	l := checked(t, e, stockTask, csv, nil)
	if l.State != ListChecked || l.Count(RowReady) != 48 || len(room.changes()) != 0 {
		t.Fatalf("checked: %s, %d ready, sent %v", l.State, l.Count(RowReady), room.changes())
	}
	for i, want := range map[int]string{48: "wrong: Vase is not in shop.", 49: `wrong: "many" is not a number.`,
		50: "nothing: Nothing to change: it is already so.", 51: "wrong: This is the same as row 2.", 52: "wrong: 99 is not in shop."} {
		if got := l.Rows[i].State + ": " + l.Rows[i].Why.English(); got != want {
			t.Errorf("row %d: %s, want %s", l.Rows[i].N, got, want)
		}
	}
	if p := l.Rows[0].Changes[0].Preview.Rows[0]; l.Rows[0].Name != "Product 1" || p.Before != "10" || p.After != "101" {
		t.Errorf("first row: %+v", l.Rows[0])
	}
	l = started(t, e, l.ID)
	if can, not := l.CanUndo(); l.State != ListDone || l.Count(StateDone) != 48 || can != 48 || not != 0 {
		t.Fatalf("ran: %s, %d done, %d undo", l.State, l.Count(StateDone), can)
	}
	if room.stock["48"] != 148 || room.stock["50"] != 10 {
		t.Errorf("stock: %v", room.stock)
	}
	if runs, _ := e.Runs(); len(runs) != 0 {
		t.Errorf("the rows are listed as %d runs", len(runs))
	}
	b, err := e.ListResult(l.ID, "csv", english)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n")
	if lines[0] != "Product,Quantity,Note,What happened" || lines[1] != "Product 1,101,private note,Done" || lines[49] != "Vase,5,,Left out: Vase is not in shop." {
		t.Errorf("result:\n%s\n%s\n%s", lines[0], lines[1], lines[49])
	}

	// After a restart the list can still be undone, last row first.
	e2, _ := stockEngine(t, 60, store)
	e2.cfg.Run = room.run
	if all, err := e2.Lists(); err != nil || len(all) != 1 || all[0].Count(StateDone) != 48 {
		t.Fatalf("lists: %v %v", all, err)
	}
	if _, err := e2.UndoList(context.Background(), l.ID, nil); err != nil {
		t.Fatal(err)
	}
	l = waitList(t, e2, l.ID)
	if l.State != ListUndone || l.Count(StateUndone) != 48 {
		t.Fatalf("undone: %s %d", l.State, l.Count(StateUndone))
	}
	for id, n := range room.stock {
		if n != 10 {
			t.Errorf("product %s has %v", id, n)
		}
	}
	// The first engine still has the list in memory, and shows that another one undid it.
	if l, err := e.GetList(l.ID); err != nil || l.State != ListUndone || len(l.Rows[0].Changes) == 0 {
		t.Errorf("the list where it ran: %v %v", l, err)
	}
	if _, err := e.UndoList(context.Background(), l.ID, nil); !errors.Is(err, ErrNoRows) {
		t.Errorf("undone twice: %v", err)
	}
	if sent := room.changes(); sent[48] != "48" || sent[95] != "1" {
		t.Errorf("undone in the order %v", sent[48:])
	}
}

func TestAListIsOnePieceOfWorkThatCountsItsRows(t *testing.T) {
	store, _, _ := joiningStore(t)
	e, room := stockEngine(t, 10, store)
	var mu sync.Mutex
	seen := map[string][]string{}
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		now, _ := doing.Snapshot(ctx, store.State, "")
		mu.Lock()
		defer mu.Unlock()
		if len(now) != 1 {
			t.Errorf("under way: %+v", now)
		} else if e := now[0]; !task.GetDryRun() && e.Kind != doing.Plan {
			if c := fmt.Sprintf("%d of %d", e.Count, e.Total); !slices.Contains(seen[e.Kind], c) {
				seen[e.Kind] = append(seen[e.Kind], c)
			}
		}
		return room.run(ctx, task)
	}
	l := started(t, e, checked(t, e, stockTask, stockRows(3), nil).ID)
	if _, err := e.UndoList(t.Context(), l.ID, nil); err != nil {
		t.Fatal(err)
	}
	waitList(t, e, l.ID)
	mu.Lock()
	defer mu.Unlock()
	for _, kind := range []string{doing.Task, doing.Undo} {
		if got := strings.Join(seen[kind], ", "); got != "1 of 3, 2 of 3, 3 of 3" {
			t.Errorf("%s: %s", kind, got)
		}
	}
}

func TestAFailedRowDoesNotStopTheOthersUnlessTheFirstAllFail(t *testing.T) {
	refused := func(product string) *agentv2.Failed {
		return &agentv2.Failed{Error: &agentv2.TaskError{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, Message: "no: " + product}}
	}
	e, room := stockEngine(t, 20, nil)
	l := checked(t, e, stockTask, stockRows(20), nil)
	room.answer = func(action, product string) *agentv2.Failed {
		if product == "7" {
			return refused(product)
		}
		return nil
	}
	l = started(t, e, l.ID, 3)
	if l.State != ListDone || l.Count(StateDone) != 18 || l.Rows[6].State != StateFailed || l.Rows[6].Text != "no: 7" || l.Rows[1].State != RowOut {
		t.Fatalf("%s: %+v", l.State, l.Rows[6])
	}

	room.answer = nil
	l = checked(t, e, stockTask, strings.ReplaceAll(stockRows(20), ",1", ",2"), nil)
	room.answer = func(action, product string) *agentv2.Failed { return refused(product) }
	l = started(t, e, l.ID)
	if l.State != ListStopped || l.Count(StateFailed) != 5 || l.Count(RowNotRun) != 15 || l.Problem == nil {
		t.Fatalf("%s: %d failed, %d not run", l.State, l.Count(StateFailed), l.Count(RowNotRun))
	}

	// A system that does not answer is said once.
	l = checked(t, e, stockTask, stockRows(20), nil)
	if l.Problem == nil || l.Count(RowReady) != 0 || l.Count(RowWaiting) == 0 {
		t.Fatalf("the shop is down: %v, %d ready", l.Problem, l.Count(RowReady))
	}
	if _, err := e.StartList(context.Background(), l.ID, nil, By{}); !errors.Is(err, ErrNoRows) {
		t.Errorf("start: %v", err)
	}
}

func TestStopFinishesTheRowInHand(t *testing.T) {
	e, room := stockEngine(t, 20, nil)
	l := checked(t, e, stockTask, stockRows(20), nil)
	room.answer = func(action, product string) *agentv2.Failed {
		if product == "4" {
			go func() { _, _ = e.StopList(l.ID) }()
			time.Sleep(50 * time.Millisecond)
		}
		return nil
	}
	l = started(t, e, l.ID)
	if l.State != ListStopped || l.Count(StateDone) != 4 || l.Count(RowNotRun) != 16 {
		t.Fatalf("%s: %d done, %d not run", l.State, l.Count(StateDone), l.Count(RowNotRun))
	}
}

func TestAListWaitsWhenASystemAsksForIt(t *testing.T) {
	e, room := stockEngine(t, 10, nil)
	busy := map[string]int{}
	limit := func(safe bool) func(action, product string) *agentv2.Failed {
		return func(action, product string) *agentv2.Failed {
			busy[action+product]++
			if product != "3" || busy[action+product] > 2 {
				return nil
			}
			return &agentv2.Failed{NoSideEffects: safe, Error: &agentv2.TaskError{Code: agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED,
				Message: "too many", RetryAfterMs: 20}}
		}
	}
	room.answer = limit(true)
	l := checked(t, e, stockTask, stockRows(10), nil)
	if l.Count(RowReady) != 10 || busy["get3"] < 3 {
		t.Fatalf("checked: %d ready, read %d times", l.Count(RowReady), busy["get3"])
	}
	l = started(t, e, l.ID)
	if sent := room.changes(); l.Count(StateDone) != 10 || len(sent) != 10 {
		t.Fatalf("%d done, sent %v", l.Count(StateDone), sent)
	}

	// A change that may have happened is never made again.
	room.answer = nil
	l = checked(t, e, stockTask, strings.ReplaceAll(stockRows(10), ",1", ",2"), nil)
	clear(busy)
	room.answer = limit(false)
	l = started(t, e, l.ID)
	if l.Rows[2].State != StateFailed || busy["set_stock3"] != 1 || l.Count(StateDone) != 9 {
		t.Fatalf("row: %+v, sent %d times", l.Rows[2], busy["set_stock3"])
	}
}

func TestOnlyALastChangeIsSentAgain(t *testing.T) {
	get, put := contract.Request{Method: "GET"}, contract.Request{Method: "PUT"}
	for _, c := range []struct {
		requests []contract.Request
		want     bool
	}{{[]contract.Request{get, put}, true}, {[]contract.Request{put, get}, false}, {[]contract.Request{put, put}, false},
		{[]contract.Request{{Method: "POST", ForEach: "input.x"}}, false}, {nil, false}} {
		if got := sentOnce(&contract.Action{Requests: c.requests}); got != c.want {
			t.Errorf("%+v: %v", c.requests, got)
		}
	}
}

func TestAListWhoseProcessEndedIsStopped(t *testing.T) {
	store, _, _ := joiningStore(t)
	e, room := stockEngine(t, 10, store)
	l := checked(t, e, stockTask, stockRows(10), nil)
	hang := make(chan struct{})
	t.Cleanup(func() {
		close(hang)
		waitList(t, e, l.ID)
	})
	at := make(chan struct{})
	run := e.cfg.Run
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if strings.Contains(string(task.GetInvoke().GetInputJson()), `"product_id":3,`) && !task.GetDryRun() {
			close(at)
			<-hang
		}
		return run(ctx, task)
	}
	if _, err := e.StartList(context.Background(), l.ID, nil, By{}); err != nil {
		t.Fatal(err)
	}
	<-at
	// Another process sees it, and leaves it alone while it is held.
	e2, _ := stockEngine(t, 10, store)
	e2.cfg.Run = room.run
	if err := e2.Due(context.Background()); err != nil {
		t.Fatal(err)
	}
	if l, err := e2.GetList(l.ID); err != nil || l.State != ListRunning {
		t.Fatalf("held: %v %v", l, err)
	}
	if err := os.Remove(filepath.Join(store.State, Dir, "lists", l.ID+".lock")); err != nil {
		t.Fatal(err)
	}
	if err := e2.Due(context.Background()); err != nil {
		t.Fatal(err)
	}
	gone, err := e2.GetList(l.ID)
	if err != nil {
		t.Fatal(err)
	}
	if l := gone; l.State != ListStopped || l.Rows[2].State != StateStopped || l.Count(StateDone) != 2 || l.Count(RowNotRun) != 7 {
		t.Fatalf("%s: %+v", l.State, l.Rows)
	}
}

func TestAListKeepsNoPasswordAndNothingElseOfTheFile(t *testing.T) {
	store, dir, env := joiningStore(t)
	kept := func(what string, secret ...string) {
		t.Helper()
		files := 0
		_ = filepath.WalkDir(filepath.Join(dir, Dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasSuffix(path, ".lock") {
				return err
			}
			b, _ := os.ReadFile(path)
			_, plain, err := env.Get(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(path, err)
			}
			files++
			for _, s := range secret {
				if strings.Contains(plain, s) {
					t.Errorf("%s: %s holds %q", what, path, s)
				}
			}
			return nil
		})
		if files < 3 {
			t.Fatalf("%s: only %d files kept", what, files)
		}
	}
	// A password in the file, which the system repeats when it fails.
	e, f := newEngine(t, store)
	run := e.cfg.Run
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if strings.Contains(string(task.GetInvoke().GetInputJson()), "Secret-2") && !task.GetDryRun() {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Message: "Secret-2 is too short"}}}}, ""
		}
		return run(ctx, task)
	}
	l := checked(t, e, "task:directory:reset", "Who,New password,Class\nana,Secret-1,private 7B\nmei,Secret-2,private 7C\n", nil)
	l = started(t, e, l.ID)
	if l.Count(StateDone) != 1 || l.Rows[1].Text != "(password) is too short" || !strings.Contains(f.changes()[0], "Secret-1") {
		t.Fatalf("%+v %v", l.Rows, f.changes())
	}
	kept("typed", "Secret-", "private")
	b, err := e.ListResult(l.ID, "csv", english)
	if err != nil || !strings.Contains(string(b), "ana,Secret-1,private 7B,Done") {
		t.Fatalf("result: %v\n%s", err, b)
	}

	// Passwords incentru makes, and two people with one name.
	e, f = joiningEngine(t, store, NewMadePasswords())
	l = checked(t, e, joiningID, "First name,Last name,Class\nZoë,Pop,private 1\nZoë,Pop,private 2\nMei,Chen,private 3\nMei,Chen,private 3\n", nil)
	if l.Count(RowReady) != 3 || l.Rows[3].State != RowWrong {
		t.Fatalf("checked: %+v", l.Rows)
	}
	l = started(t, e, l.ID)
	if l.Count(StateDone) != 3 || !l.Passwords {
		t.Fatalf("ran: %+v", l)
	}
	made := madeIn(f)
	kept("made", append(made, "private")...)
	if b, err = e.ListResult(l.ID, "csv", english); err != nil {
		t.Fatal(err)
	}
	for _, want := range append(made, "zoe.pop,", "zoe.pop2,", "mei.chen2,", "Login in directory,Password in directory,Login in site") {
		if !strings.Contains(string(b), want) {
			t.Errorf("the result has no %s:\n%s", want, b)
		}
	}
	if b, err = e.ListResult(l.ID, "xlsx", english); err != nil {
		t.Fatal(err)
	}
	ts, err := connector.ReadTables("a.xlsx", b)
	if err != nil || slices.Contains(ts[0].Columns, "Password in site") {
		t.Errorf("passwords given twice: %v %v", ts[0].Columns, err)
	}
	if l, _ = e.GetList(l.ID); l.Passwords {
		t.Error("the passwords are still in memory")
	}
}

// A job an AI tool wrote takes a list before anyone saves it. The list is not called what the AI tool
// called the job, which can say something other than what it does.
func TestAWrittenJobRunsForAList(t *testing.T) {
	store, dir, env := joiningStore(t)
	e, room := stockEngine(t, 3, store)
	e.cfg.Written = NewWrittenStore(dir, env)
	job, err := contract.ParseOwnTask([]byte(`{"name":"Only look","systems":{"a":{"integration":"shop","id":"c1","name":"shop"}},
	 "inputs":[{"key":"product","label":"Product","type":"product","required":true},{"key":"quantity","label":"Quantity","type":"number","required":true}],
	 "steps":[{"key":"set","system":"a","action":"set_stock","input":{"product_id":{"ask":"product"},"quantity":{"ask":"quantity"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	w, err := e.cfg.Written.Save(Written{Task: job, AITool: "Example AI", Time: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	l := checked(t, e, PrefixWritten+w.ID, stockRows(3)+"Vase,5,\n", nil)
	if l.State != ListChecked || l.Count(RowReady) != 3 || l.Count(RowWrong) != 1 || l.Title != WrittenTitle || len(room.changes()) != 0 {
		t.Fatalf("checked %q: %s, %+v, sent %v", l.Title, l.State, l.Rows, room.changes())
	}
	l = started(t, e, l.ID)
	if can, _ := l.CanUndo(); l.Count(StateDone) != 3 || can != 3 || room.stock["2"] != 102 {
		t.Errorf("ran: %+v, stock %v", l.Rows, room.stock)
	}
}

func TestAListThatCannotRunIsRefused(t *testing.T) {
	ctx := context.Background()
	e, _ := stockEngine(t, 3, nil)
	var le *ListError
	for name, csv := range map[string]string{"too many": stockRows(1001), "empty": "Product,Quantity\n"} {
		if _, err := e.ReadList(ctx, stockTask, "list.csv", []byte(csv), ""); !errors.As(err, &le) {
			t.Errorf("%s: %v", name, err)
		}
	}
	dr, err := e.ReadList(ctx, stockTask, "list.csv", []byte("SKU,Quantity\n1,5\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	// The SKU 1 is not product number 1.
	if _, err := e.CheckList(ctx, ListRequest{Draft: dr.ID, Match: map[string]string{"SKU": "product_id", "Quantity": "quantity"}}); !errors.As(err, &le) {
		t.Errorf("by SKU: %v", err)
	}
	d, _ := newEngine(t, nil)
	for id, want := range map[string]bool{"task:directory:count": false, "task:directory:leaving": false, "task:directory:reset": true, "task:directory:join": true} {
		def, err := d.Def(ctx, id)
		if err != nil || def.ListOffered() != want {
			t.Errorf("%s: offered %v %v", id, def.ListOffered(), err)
		}
	}
}

func TestAnAddressInTheFileDoesNotTakeTheRowsOwnLogin(t *testing.T) {
	store, _, _ := joiningStore(t)
	e, _ := joiningEngine(t, store, NewMadePasswords())
	l := checked(t, e, joiningID, "First name,Last name,Email\nAna,Lee,ana.lee@example.org\nAna,Lee,\nIon,Lee,ana.lee@example.org\n", nil)
	b, err := e.ListResult(l.ID, "csv", english)
	if err != nil {
		t.Fatal(err)
	}
	var logins []string
	e.lists.mu.Lock()
	for _, p := range e.lists.jobs[l.ID].plans {
		if p != nil {
			logins = append(logins, p.Person.Login+" "+p.Person.Email)
		}
	}
	e.lists.mu.Unlock()
	if want := []string{"ana.lee ana.lee@example.org", "ana.lee2 ana.lee2@example.org"}; !slices.Equal(logins, want) || l.Rows[2].State != RowWrong {
		t.Fatalf("%q\n%s", logins, b)
	}
}

func TestAnUndoWhoseProcessEndedIsSettledFromTheRuns(t *testing.T) {
	store, _, _ := joiningStore(t)
	e, _ := stockEngine(t, 3, store)
	l := started(t, e, checked(t, e, stockTask, stockRows(3), nil).ID)
	before, err := store.loadList(l.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.UndoList(context.Background(), l.ID, []int{2, 3}); err != nil {
		t.Fatal(err)
	}
	waitList(t, e, l.ID)
	// The process ended before it saved the list again.
	before.State = ListUndoing
	if err := store.saveList(before); err != nil {
		t.Fatal(err)
	}
	e2, _ := stockEngine(t, 3, store)
	if err := e2.Due(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := e2.GetList(l.ID)
	if err != nil {
		t.Fatal(err)
	}
	if can, _ := got.CanUndo(); got.State != ListDone || got.Count(StateUndone) != 2 || can != 1 || !got.Finished.Equal(before.Finished) {
		t.Fatalf("%s: %+v", got.State, got.Rows)
	}
}

func TestWritesAlreadySoAtPlanning(t *testing.T) {
	for _, mode := range []string{"changed", "scheduled"} {
		t.Run(mode, func(t *testing.T) {
			store, _, _ := joiningStore(t)
			e, room := stockEngine(t, 1, store)
			ctx := context.Background()
			now := time.Now()
			e.cfg.Now = func() time.Time { return now }
			p, err := e.Plan(ctx, stockTask, Request{Inputs: map[string]any{"product_id": "1", "quantity": 10.0}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !p.Nothing() {
				t.Fatal("expected unchanged stock")
			}
			var at time.Time
			if mode == "scheduled" {
				at = now.Add(time.Hour)
			} else {
				p.Task = PrefixWritten + "stock"
				room.stock["1"] = 9
			}
			r, err := e.Start(ctx, p.ID, By{}, at)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "scheduled" {
				now = at.Add(time.Second)
				if err := e.Due(ctx); err != nil {
					t.Fatal(err)
				}
			}
			r = wait(t, e, r.ID)
			it := r.Plan.Systems[0].Steps[0].Items[0]
			if len(room.changes()) != 0 {
				t.Errorf("sent %v", room.changes())
			}
			if mode == "scheduled" {
				if !it.Unchanged || it.UndoAction != "" {
					t.Errorf("scheduled item: %+v", it)
				}
			} else if it.State != StateFailed || it.Note == nil || !strings.Contains(strings.ToLower(it.Note.English()), "run the job again") {
				t.Errorf("expected another run: %+v", it)
			}
		})
	}
}

// A row whose search finds nobody says so: "already so" would tell the person that all is well.
func TestARowSaysWhoWasNotFound(t *testing.T) {
	find := `{"key":"find","system":"shop","action":"list","input":{"status":{"ask":"who"}}}`
	who := `{"key":"who","label":"Who","type":"text","required":true}`
	some := []any{map[string]any{"id": 9, "login": "mei"}}
	for _, c := range []struct {
		name, who, steps string
		orders           []any
		state, want      string
	}{
		{"each person", "mei@example.org", `{"key":"a","system":"shop","action":"off","each":{"step":"find","list":"orders"},"input":{"who":{"item":"login"}}}`, []any{}, RowWrong, "mei@example.org has no account in shop."},
		{"a person from the search", "mei@example.org", `{"key":"a","system":"shop","action":"off","input":{"who":{"from":{"step":"find","value":"orders.login"}}}}`, []any{}, RowWrong, "mei@example.org has no account in shop."},
		{"each thing", "mei", `{"key":"a","system":"shop","action":"note","each":{"step":"find","list":"orders"},"input":{"id":{"item":"id"}}}`, []any{}, RowWrong, "Nothing was found for mei in shop."},
		{"people of a department", "Sales", `{"key":"a","system":"shop","action":"off","each":{"step":"find","list":"orders"},"input":{"who":{"item":"login"}}}`, []any{}, RowWrong, "Nothing was found for Sales in shop."},
		{"a block", "mei@example.org", `{"key":"b","each":{"step":"find","list":"orders","steps":[{"key":"a","system":"shop","action":"off","input":{"who":{"item":"login"}}}]}}`, []any{}, RowWrong, "mei@example.org has no account in shop."},
		{"a block that changes something", "mei", `{"key":"b","each":{"step":"find","list":"orders","steps":[{"key":"a","system":"shop","action":"note","input":{"id":{"item":"id"}}}]}}`, some, RowReady, ""},
		{"a condition that does not hold", "mei", `{"key":"a","system":"shop","action":"note","each":{"step":"find","list":"orders","where":[{"field":"login","is":"is","value":"omar"}]},"input":{"id":{"item":"id"}}}`, some, RowNothing, "meets the conditions"},
	} {
		t.Run(c.name, func(t *testing.T) {
			store, _, _ := joiningStore(t)
			e, f := ownEngine(t, store, map[string]string{"x": strings.Replace(own(who, find+","+c.steps), "{", `{"version":2,`, 1)})
			f.outs["list"] = map[string]any{"orders": c.orders}
			l := checked(t, e, PrefixOwn+"x", "Who\n"+c.who+"\n", nil)
			if len(l.Rows) != 1 {
				t.Fatalf("rows: %+v", l.Rows)
			}
			r, why := l.Rows[0], ""
			if r.Why != nil {
				why = english(*r.Why)
			}
			if r.State != c.state || !strings.Contains(why, c.want) || (len(r.Changes) > 0) != (c.state == RowReady) {
				t.Errorf("%s: %q, changes %+v; want %s: %q", r.State, why, r.Changes, c.state, c.want)
			}
		})
	}
}
