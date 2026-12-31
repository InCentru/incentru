// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/jackc/pgx/v5"
)

// scriptAction is an action on one of the demo's systems.
type scriptAction struct {
	System string         `json:"system"`
	Action string         `json:"action"`
	Input  map[string]any `json:"input"`
}

// scriptTable is what a table must hold in the columns named.
type scriptTable struct {
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

// scriptRead is what an action that only looks must show, in any order.
type scriptRead struct {
	scriptAction
	scriptTable
}

// scriptExpected is an example's expected.json.
type scriptExpected struct {
	// Needs says what the example needs besides the demo: "sql" is a database with the table of its
	// staff.sql (INCENTRU_TEST_SQL). Without it the example is checked and not run.
	Needs string `json:"needs"`
	// Missing says what incentru cannot do yet. The example then has no task.json.
	Missing []string `json:"missing"`
	// Start is changed in the demo first.
	Start []scriptAction `json:"start"`
	Run   struct {
		Rows  string         `json:"rows"`
		Input map[string]any `json:"input"`
	} `json:"run"`
	// Saved is the table the task saves to a file, in this order.
	Saved *scriptTable `json:"saved"`
	// Report is what a task that only reads shows, in any row order.
	Report []scriptTable `json:"report"`
	After  []scriptRead  `json:"after"`
	// Undo says that undoing the run must bring back what After read before it.
	Undo bool `json:"undo"`
}

// TestScriptExamples runs the task of each example in examples/scripts on the demo's systems. The scripts
// are only read, never run.
func TestScriptExamples(t *testing.T) {
	testScriptExamples(t, "")
}

func TestScriptHandoffExamples(t *testing.T) {
	testScriptExamples(t, "hand")
}

// TestEditedExamples runs the examples as the editor keeps them: in version 2 of the file, whichever they
// were written in.
func TestEditedExamples(t *testing.T) {
	testScriptExamples(t, "edit")
}

// asEdited is the task as the editor keeps it, after it found nothing wrong with it.
func asEdited(t *testing.T, r *demoRig, spec []byte) []byte {
	t.Helper()
	task, err := contract.ParseOwnTask(spec)
	if err != nil {
		t.Fatal(err)
	}
	if task.Version != contract.OwnTaskVersion {
		task.Version = contract.OwnTaskVersion
		for _, st := range task.Steps {
			for k, v := range st.Input {
				if v.From != nil && v.From.Take == "" {
					v.From.Take = contract.TakeFirst
					st.Input[k] = v
				}
			}
		}
	}
	draft, err := r.ops.DraftOwnTask(context.Background(), task)
	if err != nil || len(draft.Problems) > 0 {
		t.Fatalf("the editor finds something wrong: %v %+v", err, draft.Problems)
	}
	task.Walk(func(st contract.OwnStep, _ int) {
		if p, ok := draft.Steps[st.Key]; !ok || st.Action != "" && (p.Form == "" || p.System == "") || st.Each != nil && p.Item == nil {
			t.Errorf("the editor knows too little of step %q: %+v", st.Key, p)
		}
	})
	raw, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func testScriptExamples(t *testing.T, how string) {
	hand := how == "hand"
	root := filepath.Join("..", "..", "examples", "scripts")
	readme := string(readScriptExampleFile(t, filepath.Join(root, "README.md")))
	dirs, err := filepath.Glob(filepath.Join(root, "[1-9]*-*"))
	if err != nil || len(dirs) != 11 {
		t.Fatalf("want eleven example folders, got %v: %v", dirs, err)
	}
	for _, dir := range dirs {
		number, _, _ := strings.Cut(filepath.Base(dir), "-")
		if hand && !slices.Contains([]string{"2", "3", "7"}, number) {
			continue
		}
		t.Run(filepath.Base(dir), func(t *testing.T) {
			if !strings.Contains(readme, filepath.Base(dir)) {
				t.Fatal("example is missing from README.md")
			}
			scripts, err := filepath.Glob(filepath.Join(dir, "script.*"))
			if err != nil || len(scripts) != 1 {
				t.Fatalf("want one script, got %v: %v", scripts, err)
			}
			script := readScriptExampleFile(t, scripts[0])
			if !bytes.HasPrefix(script, []byte("# Example of an old script. Don't run it.\n")) {
				t.Fatal("script must begin with the example warning")
			}

			var want scriptExpected
			dec := json.NewDecoder(bytes.NewReader(readScriptExampleFile(t, filepath.Join(dir, "expected.json"))))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&want); err != nil {
				t.Fatal(err)
			}
			if err := dec.Decode(new(any)); err != io.EOF {
				t.Fatalf("expected.json must contain one object, got trailing data: %v", err)
			}
			if len(want.After) == 0 && want.Saved == nil && len(want.Report) == 0 {
				t.Fatal("expected.json must say what to check in the report, saved file or systems")
			}
			tables := slices.Clone(want.Report)
			for _, table := range want.Report {
				slices.SortFunc(table.Rows, slices.Compare[[]string])
			}
			if want.Saved != nil {
				tables = append(tables, *want.Saved)
			}
			for _, read := range want.After {
				slices.SortFunc(read.Rows, slices.Compare[[]string])
				tables = append(tables, read.scriptTable)
			}
			for _, table := range tables {
				if len(table.Columns) == 0 || slices.ContainsFunc(table.Rows, func(row []string) bool { return len(row) != len(table.Columns) }) {
					t.Fatalf("each row needs a value for every column: %+v", table)
				}
			}
			if want.Run.Rows != "" {
				readScriptExampleFile(t, filepath.Join(dir, want.Run.Rows))
			}
			taskPath := filepath.Join(dir, "task.json")
			if len(want.Missing) > 0 {
				if _, err := os.Stat(taskPath); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("expected no task.json for a skipped example, stat returned %v", err)
				}
				for _, reason := range want.Missing {
					if !strings.Contains(readme, reason) {
						t.Errorf("missing from README.md: %s", reason)
					}
				}
				t.Skip(strings.Join(want.Missing, " "))
			}

			spec := readScriptExampleFile(t, taskPath)
			if _, err := contract.ParseOwnTask(spec); err != nil {
				t.Fatal(err)
			}
			r := exampleOrg(t)
			if want.Needs == "sql" && !staffDatabase(t, r, dir) {
				t.Skip("INCENTRU_TEST_SQL is not set, so only the file of the task was checked")
			}
			if how == "edit" {
				spec = asEdited(t, r, spec)
			}
			taskID := "own:example"
			if hand {
				taskID = saveExampleScript(t, r, scripts[0], script, spec)
			} else {
				tasksDir := filepath.Join(r.ops.directory, "tasks.d")
				if err := os.MkdirAll(tasksDir, 0o700); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(tasksDir, "example.json")
				if err := os.WriteFile(path, spec, 0o600); err != nil {
					t.Fatal(err)
				}
				if code, out, errOut := invoke(t, r.env, "tasks", "check", path); code != 0 {
					t.Fatalf("check: %d %s%s", code, out, errOut)
				}
			}
			for _, action := range want.Start {
				r.run("action:"+action.System+":"+action.Action, scriptInputs(t, action.Input)...)
			}
			r.refresh()
			if len(want.Report) > 0 {
				plan, err := r.ops.PreviewTask(context.Background(), taskID, client.TaskRequest{Inputs: want.Run.Input})
				if err != nil || !plan.Report || plan.Changes != 0 {
					t.Fatalf("want a report without changes: %v %+v", err, plan)
				}
				for _, table := range want.Report {
					if got := scriptTableRows(t, plan.Results, table.Columns); !slices.EqualFunc(got, table.Rows, slices.Equal[[]string]) {
						t.Errorf("report (%v): got %q, want %q", table.Columns, got, table.Rows)
					}
				}
			}
			var before [][][]string
			if want.Undo {
				for _, read := range want.After {
					before = append(before, scriptResultRows(r, read))
				}
			}

			args := []string{"tasks", "run", taskID, "--yes"}
			for _, input := range scriptInputs(t, want.Run.Input) {
				args = append(args, "--input", input)
			}
			if want.Run.Rows != "" {
				args = append(args, "--rows", filepath.Join(dir, want.Run.Rows))
			}
			saved := filepath.Join(t.TempDir(), "saved.csv")
			if want.Saved != nil {
				args = append(args, "--save", saved)
			}
			if code, out, errOut := invoke(t, r.env, args...); code != 0 {
				t.Fatalf("run: %d %s%s", code, out, errOut)
			}
			if want.Saved != nil {
				got := scriptSavedRows(t, saved, want.Saved.Columns)
				if !slices.EqualFunc(got, want.Saved.Rows, slices.Equal[[]string]) {
					t.Errorf("saved (%v):\n got %q\nwant %q", want.Saved.Columns, got, want.Saved.Rows)
				}
			}
			for _, read := range want.After {
				got := scriptResultRows(r, read)
				if !slices.EqualFunc(got, read.Rows, slices.Equal[[]string]) {
					t.Errorf("%s:%s (%v):\n got %q\nwant %q", read.System, read.Action, read.Columns, got, read.Rows)
				}
			}

			if want.Undo {
				runs, err := r.ops.TaskRuns(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				i := slices.IndexFunc(runs, func(run client.TaskRun) bool { return run.Task == taskID })
				if i < 0 {
					t.Fatal("example run was not saved")
				}
				code, out, errOut := invoke(t, r.env, "tasks", "undo", runs[i].ID)
				if code != 0 || !strings.Contains(out, "The run is undone.") {
					t.Fatalf("undo: %d %s%s", code, out, errOut)
				}
				for i, read := range want.After {
					if got := scriptResultRows(r, read); !slices.EqualFunc(got, before[i], slices.Equal[[]string]) {
						t.Errorf("after undo:\n got %q\nwant %q", got, before[i])
					}
				}
			}
		})
	}
}

// staffDatabase makes the table of the example's staff.sql in a database of its own, and adds that to the
// demo as the system staff-db. It says false when there is no database server to use.
func staffDatabase(t *testing.T, r *demoRig, dir string) bool {
	t.Helper()
	conn := testDatabase(t, r)
	if conn == nil {
		return false
	}
	for _, statement := range strings.Split(string(readScriptExampleFile(t, filepath.Join(dir, "staff.sql"))), ";") {
		if strings.TrimSpace(statement) != "" {
			conn(statement)
		}
	}
	return true
}

// testDatabase makes an empty database on the PostgreSQL server of INCENTRU_TEST_SQL and adds it to the demo
// as the system staff-db. What it gives runs a statement there. It is nil without a server.
func testDatabase(t *testing.T, r *demoRig) func(statement string) {
	t.Helper()
	var servers []map[string]any
	if raw := os.Getenv("INCENTRU_TEST_SQL"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &servers); err != nil {
			t.Fatal(err)
		}
	}
	i := slices.IndexFunc(servers, func(c map[string]any) bool { return c["dialect"] == "postgresql" })
	if i < 0 {
		return nil
	}
	server := servers[i]
	// Making a database goes with no other statement, so it is done without the connector.
	cfg, err := pgx.ParseConfig("sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	port, _ := server["port"].(float64)
	cfg.Host, cfg.Port, cfg.Database = fmt.Sprint(server["host"]), uint16(port), fmt.Sprint(server["database"])
	cfg.User, cfg.Password = fmt.Sprint(server["user"]), fmt.Sprint(server["password"])
	execute := func(database, statement string) {
		t.Helper()
		ctx, c := context.Background(), cfg.Copy()
		c.Database = database
		db, err := pgx.ConnectConfig(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close(ctx)
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	name := "staff_" + approval.NewID()
	execute(cfg.Database, "CREATE DATABASE "+name)
	t.Cleanup(func() { execute(cfg.Database, "DROP DATABASE "+name+" WITH (FORCE)") })
	set := maps.Clone(server)
	set["database"] = name
	delete(set, "password")
	if _, err := r.ops.SaveConnection(context.Background(), client.ConnectionEdit{New: true, Name: "staff-db", Connector: "sql", Set: set,
		Secrets: map[string]string{"password": cfg.Password}}); err != nil {
		t.Fatal(err)
	}
	return func(statement string) { execute(name, statement) }
}

func readScriptExampleFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// scriptInputs is an action's input as the values of --input.
func scriptInputs(t *testing.T, input map[string]any) []string {
	t.Helper()
	var args []string
	for key, value := range input {
		text, ok := value.(string)
		if !ok {
			b, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			text = string(b)
		}
		args = append(args, key+"="+text)
	}
	slices.Sort(args)
	return args
}

// scriptResultRows runs an action that only looks and returns the columns named, sorted.
func scriptResultRows(r *demoRig, read scriptRead) [][]string {
	r.t.Helper()
	var plan client.TaskPlan
	if err := json.Unmarshal([]byte(r.read(read.System+":"+read.Action, read.Input)), &plan); err != nil {
		r.t.Fatal(err)
	}
	return scriptTableRows(r.t, plan.Results, read.Columns)
}

func scriptTableRows(t *testing.T, results []client.TaskShown, names []string) [][]string {
	t.Helper()
	tables := slices.Clone(results)
	for _, result := range results {
		tables = append(tables, result.Parts...)
	}
	for _, table := range tables {
		var columns []int
		for _, name := range names {
			columns = append(columns, slices.Index(table.Columns, name))
		}
		if slices.Contains(columns, -1) {
			continue
		}
		if table.More > 0 || table.Cut {
			t.Fatalf("incomplete table: %s", table.Label)
		}
		var rows [][]string
		for _, row := range table.Rows {
			var cells []string
			for _, column := range columns {
				cells = append(cells, row[column])
			}
			rows = append(rows, cells)
		}
		slices.SortFunc(rows, slices.Compare[[]string])
		return rows
	}
	t.Fatalf("did not show columns %v: %+v", names, results)
	return nil
}

// scriptSavedRows is the named columns of a CSV file a task saved.
func scriptSavedRows(t *testing.T, path string, names []string) [][]string {
	t.Helper()
	records, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(readScriptExampleFile(t, path), []byte("\ufeff")))).ReadAll()
	if err != nil || len(records) == 0 {
		t.Fatalf("saved CSV: %v, %v", records, err)
	}
	var out [][]string
	for _, row := range records[1:] {
		var cells []string
		for _, name := range names {
			column := slices.Index(records[0], name)
			if column < 0 {
				t.Fatalf("saved CSV has no %q column: %v", name, records[0])
			}
			cells = append(cells, row[column])
		}
		out = append(out, cells)
	}
	return out
}
