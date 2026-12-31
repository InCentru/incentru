// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// besideTeams is a task that sets the text of each group in a list.
func besideTeams(t *testing.T) (*teams, *Engine, string, func() *Engine) {
	t.Helper()
	w := newTeams(row("Red", "Crimson"), row("Blue", "Navy"), row("Green", "Olive"))
	w.groups["r"], w.groups["b"], w.groups["g"] = &team{name: "Red", about: "Old red"}, &team{name: "Blue", about: "Navy"}, &team{name: "Green", about: "Old green"}
	e, dir, env := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+editTeam))
	return w, e, dir, func() *Engine { return w.engine(t, dir, env) }
}

func waitBeside(t *testing.T, e *Engine, id string) *Beside {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	b, _, err := e.WaitBeside(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func startBefore(t *testing.T, e *Engine) string {
	t.Helper()
	id, err := e.StartBefore(t.Context(), PrefixOwn+"x", BesideGiven{})
	if err != nil {
		t.Fatal(err)
	}
	if b := waitBeside(t, e, id); b.State != BesideWaiting {
		t.Fatalf("%s: %v", b.State, b.Error)
	}
	return id
}

func startAfter(t *testing.T, e *Engine, id string) *Beside {
	t.Helper()
	if err := e.StartAfter(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	return waitBeside(t, e, id)
}

func (w *teams) script(about map[string]string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for id, a := range about {
		w.groups[id].about = a
	}
}

func TestBesideKeepsItsValuesSealedAndForAWeek(t *testing.T) {
	w, e, dir, again := besideTeams(t)
	id := startBefore(t, e)
	w.script(map[string]string{"r": "Crimson", "g": "Forest"})
	e = again() // another process
	b := startAfter(t, e, id)
	if b.Verdict != BesideDifferent || b.BesideCounts != (BesideCounts{Of: 3, Same: 1, Different: 1, Idle: 1}) {
		t.Fatalf("%s %+v %v", b.Verdict, b.BesideCounts, b.Why)
	}
	for what, n := range w.calls {
		if what != "rows" && what != "search" && what != "get" {
			t.Errorf("%d calls of %s", n, what)
		}
	}
	files := 0
	_ = filepath.WalkDir(filepath.Join(dir, Dir), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		raw, err := os.ReadFile(path)
		for _, s := range []string{"Crimson", "Forest", "Old green", "Olive", "Green"} {
			if bytes.Contains(raw, []byte(s)) {
				t.Errorf("%s can be read in %s", s, path)
			}
		}
		return err
	})
	if files < 3 {
		t.Fatalf("%d files", files)
	}
	for _, bad := range []string{"", "..", "../x", id + "/head", strings.Repeat("0", 16)} {
		if _, err := e.GetBeside(t.Context(), bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", bad, err)
		}
	}

	w.now = w.now.Add(8 * 24 * time.Hour)
	l, err := e.Besides(t.Context(), PrefixOwn+"x")
	if err != nil || len(l.Kept) != 0 || len(l.Past) != 1 || l.Past[0].Different != 1 {
		t.Fatalf("%v %+v", err, l)
	}
	if _, err := os.Stat(filepath.Join(dir, Dir, besideDir, id)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the values are still there: %v", err)
	}

	id = startBefore(t, e)
	if err := e.DropBeside(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.GetBeside(t.Context(), id); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}

	id = startBefore(t, e)
	if err := e.DeleteOwn(t.Context(), "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, Dir, besideDir, id)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the task is deleted and the values are still there: %v", err)
	}
}

func TestBesideStoppedHasNoOldResult(t *testing.T) {
	h := &besideHead{}
	h.State, h.Verdict, h.BesideCounts, h.Rows = BesideChecking, BesideSame, BesideCounts{Of: 1, Same: 1}, 3
	(&Engine{}).besideStopped(h, nil)
	if h.State != BesideWaiting || h.Verdict != "" || h.Of != 0 || h.Rows != 0 {
		t.Errorf("%+v", h)
	}
}

func TestBesideWhatIsFine(t *testing.T) {
	w, e, _, _ := besideTeams(t)
	id := startBefore(t, e)
	w.script(map[string]string{"r": "Crimson", "g": "Forest"})
	b := startAfter(t, e, id)
	if len(b.Groups) != 1 {
		t.Fatalf("%+v", b.Groups)
	}
	b, err := e.ChooseBeside(t.Context(), id, 0, BesideFine)
	if err != nil || b.Verdict != BesideSame || b.Fine != 1 {
		t.Fatalf("%v %s %+v", err, b.Verdict, b.BesideCounts)
	}
	if l, err := e.Besides(t.Context(), PrefixOwn+"x"); err != nil || l.InARow != 1 {
		t.Fatalf("%v %+v", err, l)
	}
	if b, err = e.ChooseBeside(t.Context(), id, 0, ""); err != nil || b.Verdict != BesideDifferent {
		t.Fatalf("%v %s", err, b.Verdict)
	}
}

func TestBesideSaysWhenItIsNotSure(t *testing.T) {
	// A read that fails after the script ran.
	w, e, _, _ := besideTeams(t)
	id := startBefore(t, e)
	run := e.cfg.Run
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if task.GetInvoke().GetAction() == "get" {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Message: "down"}}}}, ""
		}
		return run(ctx, task)
	}
	if b := startAfter(t, e, id); b.Verdict != BesideUnsure || b.Different+b.OnlyTask+b.OnlyScript != 0 {
		t.Errorf("%s %+v", b.Verdict, b.BesideCounts)
	}

	// A value that is still changing.
	w, e, _, _ = besideTeams(t)
	id = startBefore(t, e)
	run = e.cfg.Run
	n := 0
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if task.GetInvoke().GetAction() == "get" {
			w.mu.Lock()
			n++
			w.groups["g"].about = strings.Repeat("x", n)
			w.mu.Unlock()
		}
		return run(ctx, task)
	}
	if b := startAfter(t, e, id); b.Verdict != BesideUnsure || len(b.Why) == 0 {
		t.Errorf("%s %+v", b.Verdict, b.BesideCounts)
	}

	// The task was changed after Before.
	w, e, _, _ = besideTeams(t)
	id = startBefore(t, e)
	w.script(map[string]string{"r": "Crimson", "g": "Olive"})
	saveOwn(t, e, "x", strings.Replace(teamsTask(rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+editTeam)), "Groups from a list", "Groups", 1))
	if b := startAfter(t, e, id); b.Verdict != BesideUnsure || b.Same != 2 {
		t.Errorf("%s %+v", b.Verdict, b.BesideCounts)
	}
	if l, err := e.Besides(t.Context(), PrefixOwn+"x"); err != nil || l.InARow != 0 {
		t.Errorf("%v %+v", err, l)
	}
}

// A message can't be read back, so nobody can say whether the script sent it.
func TestBesideAMessageIsUnseen(t *testing.T) {
	w := newTeams(row("Red", "Crimson"))
	e, _, _ := w.with(t, `{"key":"tell","system":"dir","action":"say","input":{"text":{"always":"Hello"}}}`)
	b := startAfter(t, e, startBefore(t, e))
	if b.Verdict == BesideSame || b.Verdict == BesideDifferent || b.UnseenValues != 1 || len(w.said) != 0 {
		t.Fatalf("%s %+v %v", b.Verdict, b.BesideCounts, w.said)
	}
}

// besideHeap compares files with so many rows and gives the most memory in use after it.
func besideHeap(t *testing.T, rows int) uint64 {
	t.Helper()
	w := newTeams()
	task := strings.TrimSuffix(tableTask(loginAndName, eachLogin), "}") + `,"result":{"columns":[{"name":"Login","value":{"item":"login"}},{"name":"Name","value":{"item":"name"}}]}}`
	e, _ := w.tables(t, task)
	e.cfg.Run = func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(`{"found":[{"id":"a1","name":"x"}]}`)}}}, ""
	}
	var file bytes.Buffer
	file.WriteString("Login,Name\n")
	for i := range rows {
		n := time.Duration(i).String()
		file.WriteString("p" + n + ",Person with the number " + n + " of Example Org\n")
	}
	defer debug.SetGCPercent(debug.SetGCPercent(20))
	runtime.GC()
	stop, most := make(chan struct{}), make(chan uint64)
	go func() {
		var m runtime.MemStats
		var top uint64
		for {
			runtime.ReadMemStats(&m)
			top = max(top, m.HeapInuse)
			select {
			case <-stop:
				most <- top
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	}()
	b, err := e.ReadScriptFile(t.Context(), PrefixOwn+"x", "old.csv", file.Bytes(), "")
	if err != nil {
		t.Fatal(err)
	}
	open := func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(file.Bytes())), nil }
	given := BesideGiven{Tables: map[string]TableGiven{"staff": {Name: "staff.csv", Open: open}}}
	if err := e.CompareFile(t.Context(), b.ID, "Login", nil, given); err != nil {
		t.Fatal(err)
	}
	b = waitBeside(t, e, b.ID)
	close(stop)
	if b.Verdict != BesideSame || b.Same != rows {
		t.Fatalf("%s %+v %v %v", b.Verdict, b.BesideCounts, b.Error, b.Why)
	}
	return <-most
}

func TestBesideALargeFileStaysFlat(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("it measures memory")
	}
	small, large := besideHeap(t, 5000), besideHeap(t, 50000)
	t.Logf("5,000 rows take %d MB, 50,000 take %d MB", small>>20, large>>20)
	if large > 150<<20 || large > small+80<<20 {
		t.Errorf("5,000 rows take %d MB, 50,000 take %d MB", small>>20, large>>20)
	}
}

// A list that says there is more of it can't show what only one of the two has.
func TestBesideAListCutShortIsNotSure(t *testing.T) {
	for _, action := range []string{"cut", "by_cursor", "by_offset"} {
		w := newTeams()
		w.people = []any{map[string]any{"login": "a"}, map[string]any{"login": "b"}, map[string]any{"login": "c"}}
		e, _, _ := w.with(t, `{"key":"list","system":"dir","action":"`+action+`","input":{}}`)
		b, err := e.ReadScriptFile(t.Context(), PrefixOwn+"x", "old.csv", []byte("login\na\nb\nc\n"), "")
		if err != nil {
			t.Fatal(err)
		}
		if err := e.CompareFile(t.Context(), b.ID, "login", nil, BesideGiven{}); err != nil {
			t.Fatal(err)
		}
		if b = waitBeside(t, e, b.ID); b.Verdict != BesideUnsure || len(b.Why) != 1 || b.Same != 2 {
			t.Errorf("%s: %s %+v %v %v", action, b.Verdict, b.BesideCounts, b.Why, b.Error)
		}
	}
}

// A comparison that is stopped halfway can be started again from what was read before the script.
func TestBesideStoppedHalfway(t *testing.T) {
	w, e, _, _ := besideTeams(t)
	id := startBefore(t, e)
	w.script(map[string]string{"r": "Crimson", "g": "Olive"})
	run, reached := e.cfg.Run, make(chan struct{}, 100)
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if task.GetInvoke().GetAction() == "get" {
			reached <- struct{}{}
			<-ctx.Done()
		}
		return run(ctx, task)
	}
	if err := e.StartAfter(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	<-reached
	if err := e.StopBeside(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if b, err := e.GetBeside(t.Context(), id); err != nil || b.State != BesideWaiting || b.Verdict != "" {
		t.Fatalf("%v %+v", err, b)
	}
	e.cfg.Run = run
	if b := startAfter(t, e, id); b.Verdict != BesideSame || b.Same != 2 {
		t.Errorf("%s %+v %v", b.Verdict, b.BesideCounts, b.Why)
	}
}

func TestNightComparisonsCountOnlyWhenSure(t *testing.T) {
	w, e, _, again := besideTeams(t)
	ctx := t.Context()
	const task = PrefixOwn + "x"
	manual := startBefore(t, e)
	for i := range 4 {
		w.script(map[string]string{"r": "Old red", "g": "Old green"})
		at := w.now.Add(5 * time.Minute)
		id, err := e.NightBefore(ctx, task, at)
		if err != nil {
			t.Fatal(err)
		}
		if b := waitBeside(t, e, id); b.State != BesideWaiting {
			t.Fatalf("%+v", b)
		}
		if e.StartAfter(ctx, id) == nil || e.NightAfter(ctx, manual, at) == nil || e.NightAfter(ctx, id, at.AddDate(0, 0, 1)) == nil {
			t.Fatal("paired the wrong reads")
		}
		if i != 2 {
			w.script(map[string]string{"r": "Crimson", "g": "Olive"})
		}
		w.now = at.Add(15 * time.Minute)
		e = again()
		if err := e.NightAfter(ctx, id, at); err != nil {
			t.Fatal(err)
		}
		b := waitBeside(t, e, id)
		if i == 2 {
			if b.Verdict != BesideUnsure || len(b.Why) == 0 {
				t.Fatalf("unfinished script: %+v", b)
			}
		} else if b.Verdict != BesideSame {
			t.Fatalf("%+v", b)
		}
		w.now = w.now.Add(24 * time.Hour)
	}
	if list, err := e.Besides(ctx, task); err != nil || list.InARow != 3 {
		t.Fatalf("%+v %v", list, err)
	}
	if b, err := e.GetBeside(ctx, manual); err != nil || b.State != BesideWaiting {
		t.Fatalf("manual: %+v %v", b, err)
	}
}

func TestNightBeforeMustFinishBeforeTheScript(t *testing.T) {
	w, e, _, _ := besideTeams(t)
	at := w.now.Add(time.Minute)
	run := e.cfg.Run
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		w.mu.Lock()
		w.now = at
		w.mu.Unlock()
		return run(ctx, task)
	}
	id, err := e.NightBefore(t.Context(), PrefixOwn+"x", at)
	if err != nil {
		t.Fatal(err)
	}
	if b := waitBeside(t, e, id); b.State != BesideFailed || b.Error == nil || e.NightAfter(t.Context(), id, at) == nil {
		t.Fatalf("%+v", b)
	}
	l, err := e.Besides(t.Context(), PrefixOwn+"x")
	if err != nil || len(l.Past) != 1 || l.Past[0].Missed == nil || l.Past[0].Verdict != BesideUnsure || !l.Past[0].ScriptAt.Equal(at) {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestNightCountsWhatThePersonSaidOfTheScriptsGaps(t *testing.T) {
	w, e, _, _ := besideTeams(t)
	ctx := t.Context()
	at := w.now.Add(5 * time.Minute)
	id, err := e.NightBefore(ctx, PrefixOwn+"x", at)
	if err != nil {
		t.Fatal(err)
	}
	waitBeside(t, e, id)
	w.script(map[string]string{"r": "Crimson"})
	w.now = at.Add(15 * time.Minute)
	if err := e.NightAfter(ctx, id, at); err != nil {
		t.Fatal(err)
	}
	b := waitBeside(t, e, id)
	if b.Verdict != BesideUnsure || len(b.Why) != 1 || len(b.Groups) != 1 || b.Groups[0].State != BesideOnlyTask {
		t.Fatalf("%+v", b)
	}
	for _, x := range []struct{ choice, verdict string }{{BesideFine, BesideSame}, {BesideFix, BesideDifferent}, {"", BesideUnsure}} {
		if b, err = e.ChooseBeside(ctx, id, 0, x.choice); err != nil || b.Verdict != x.verdict || (len(b.Why) > 0) != (x.choice == "") {
			t.Fatalf("%q: %+v %v", x.choice, b, err)
		}
	}
}

func TestANightWhoseAfterFailsIsRememberedAsMissed(t *testing.T) {
	w, e, _, again := besideTeams(t)
	ctx := t.Context()
	at := w.now.Add(5 * time.Minute)
	id, err := e.NightBefore(ctx, PrefixOwn+"x", at)
	if err != nil {
		t.Fatal(err)
	}
	waitBeside(t, e, id)
	// The process ended while it compared.
	h, err := e.cfg.Store.loadBeside(id)
	if err != nil {
		t.Fatal(err)
	}
	h.State = BesideChecking
	if err := e.cfg.Store.saveBeside(h); err != nil {
		t.Fatal(err)
	}
	e = again()
	for range 2 {
		l, err := e.Besides(ctx, PrefixOwn+"x")
		if err != nil || len(l.Past) != 1 || l.Past[0].Missed == nil || len(l.Kept) != 1 || l.Kept[0].State != BesideFailed {
			t.Fatalf("%+v %v", l, err)
		}
	}
}
