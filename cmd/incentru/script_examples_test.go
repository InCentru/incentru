// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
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
	After []scriptRead `json:"after"`
	// Undo says that undoing the run must bring back what After read before it.
	Undo bool `json:"undo"`
}

// TestScriptExamples runs the task of each example in examples/scripts on the demo's systems. The scripts
// are only read, never run.
func TestScriptExamples(t *testing.T) {
	testScriptExamples(t, false)
}

func TestScriptHandoffExamples(t *testing.T) {
	testScriptExamples(t, true)
}

func testScriptExamples(t *testing.T, hand bool) {
	root := filepath.Join("..", "..", "examples", "scripts")
	readme := string(readScriptExampleFile(t, filepath.Join(root, "README.md")))
	dirs, err := filepath.Glob(filepath.Join(root, "[1-9]-*"))
	if err != nil || len(dirs) != 9 {
		t.Fatalf("want nine example folders, got %v: %v", dirs, err)
	}
	for _, dir := range dirs {
		if hand && !strings.ContainsAny(filepath.Base(dir)[:1], "237") {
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
			if len(want.After) == 0 && want.Saved == nil {
				t.Fatal("expected.json must say what the task saves or what to read after it")
			}
			tables := []scriptTable{}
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
			r := exampleOrg(t)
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
	tables := slices.Clone(plan.Results)
	for _, result := range plan.Results {
		tables = append(tables, result.Parts...)
	}
	for _, table := range tables {
		var columns []int
		for _, name := range read.Columns {
			columns = append(columns, slices.Index(table.Columns, name))
		}
		if slices.Contains(columns, -1) {
			continue
		}
		if table.More > 0 || table.Cut {
			r.t.Fatalf("%s:%s returned an incomplete table", read.System, read.Action)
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
	r.t.Fatalf("%s:%s did not show columns %v: %+v", read.System, read.Action, read.Columns, plan.Results)
	return nil
}

// scriptSavedRows is the named columns of a CSV file a task saved.
func scriptSavedRows(t *testing.T, path string, names []string) [][]string {
	t.Helper()
	records, err := csv.NewReader(bytes.NewReader(readScriptExampleFile(t, path))).ReadAll()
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
