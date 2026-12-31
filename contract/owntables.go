// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/values"
)

// OwnTable is a table a task of version 2 works on: the rows of a file, or what a system lists.
// It is read whole before the first step. A thing of the table is an object with its columns, by
// their keys.
type OwnTable struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// ID is the key of the column that names a row, when there is one.
	ID      string      `json:"id,omitempty"`
	Columns []OwnColumn `json:"columns"`
	// From is where the table is read. Without it the person gives the table when they run the task.
	From *OwnSource `json:"from,omitempty"`
	// MayBeEmpty says a table without rows is fine. Without it the run stops, since a source that
	// gives nothing is more often broken than empty.
	MayBeEmpty bool `json:"may_be_empty,omitempty"`
}

// OwnColumn is a column of a table.
type OwnColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Name is the column's name in the source, or its path with dots; without it the key is. In a
	// table a person gives, the label is a name too.
	Name string `json:"name,omitempty"`
	// Type is one of OwnColumnTypes, and "text" when it is empty.
	Type string `json:"type,omitempty"`
	// Required says a row without a value here cannot be done.
	Required bool `json:"required,omitempty"`
}

// OwnColumnTypes are the types a column can have.
var OwnColumnTypes = []string{"text", "number", "yes_no", "date", ColumnList}

// ColumnList is the type of a column that holds several values: a text with one on each line or
// with commas or semicolons between them, or a list.
const ColumnList = "list"

// Kind is the column's type.
func (c OwnColumn) Kind() string {
	if c.Type == "" {
		return "text"
	}
	return c.Type
}

// SourceName is the column's name in the table's own source.
func (c OwnColumn) SourceName() string {
	if c.Name != "" {
		return c.Name
	}
	return c.Key
}

// Names are the names the column can have in a table a person gives, the best one first.
func (c OwnColumn) Names() []string {
	if c.Name != "" {
		return []string{c.Name, c.Label, c.Key}
	}
	return []string{c.Label, c.Key}
}

// OwnSource is where a table is read: an action of a system that only reads, or what a task did.
type OwnSource struct {
	System string `json:"system,omitempty"`
	Action string `json:"action,omitempty"`
	// Input are the action's details: always, ask, days_ago, and a text or a formula over the
	// answers and the day.
	Input map[string]OwnValue `json:"input,omitempty"`
	// List is where the rows stand in what the action gives, as in OwnEach.
	List string `json:"list,omitempty"`
	// Result takes the things a task went through the last time it ran, in place of an action.
	Result *OwnResultOf `json:"result,omitempty"`
}

// OwnResultOf are the things the last run of a task went through.
type OwnResultOf struct {
	// Task is the task's id, such as own:leavers, and Step the block; without it the first one.
	Task string `json:"task"`
	Step string `json:"step,omitempty"`
	// Ended are the ways a thing ended that count (EndedMade and the like); empty for all.
	Ended []string `json:"ended,omitempty"`
}

// Limits on the tables of a task.
const (
	MaxOwnTables  = 6
	MaxOwnColumns = 40
	// MaxOwnRows is the most rows of a table, and MaxOwnTableBytes the most it may hold.
	MaxOwnRows       = 50_000
	MaxOwnTableBytes = 50 << 20
)

var ownEnded = []string{EndedMade, EndedChanged, EndedAlready, EndedRead, EndedLeftOut, EndedFailed, EndedCheck, EndedHeld}

// Table is the task's table with the key.
func (t OwnTask) Table(key string) (OwnTable, bool) {
	i := slices.IndexFunc(t.Tables, func(x OwnTable) bool { return x.Key == key })
	if i < 0 {
		return OwnTable{}, false
	}
	return t.Tables[i], true
}

// Asks are the keys of the inputs the table's source uses.
func (t OwnTable) Asks() []string {
	if t.From == nil {
		return nil
	}
	return OwnStep{Input: t.From.Input}.Asks()
}

func (o ownSight) checkTables() error {
	if len(o.t.Tables) > MaxOwnTables {
		if err := o.wrong("", "tables", fmt.Errorf("a task has at most %d tables", MaxOwnTables)); err != nil {
			return err
		}
	}
	for i, tb := range o.t.Tables {
		if err := o.wrong(tb.Key, "", o.table(tb)); err != nil {
			return fmt.Errorf("table %d: %w", i+1, err)
		}
		o.all[tb.Key], o.tables[tb.Key] = true, tb
	}
	return nil
}

func (o ownSight) table(tb OwnTable) error {
	switch {
	case !ownKey.MatchString(tb.Key):
		return errors.New("a key is lower-case letters, digits and _, starting with a letter")
	case o.all[tb.Key]:
		return fmt.Errorf("the key %q is there twice", tb.Key)
	case len(tb.Columns) == 0:
		return errors.New("name its columns")
	case len(tb.Columns) > MaxOwnColumns:
		return fmt.Errorf("at most %d columns", MaxOwnColumns)
	}
	if err := ownText("the label", tb.Label, MaxOwnLabel, true, false); err != nil {
		return err
	}
	keys := map[string]bool{}
	for i, c := range tb.Columns {
		where := fmt.Sprintf("column %d", i+1)
		switch {
		case !ownKey.MatchString(c.Key):
			return fmt.Errorf("%s: a key is lower-case letters, digits and _, starting with a letter", where)
		case keys[c.Key]:
			return fmt.Errorf("the column %q is there twice", c.Key)
		case !slices.Contains(OwnColumnTypes, c.Kind()):
			return fmt.Errorf("%s: the type is one of %s", where, strings.Join(OwnColumnTypes, ", "))
		}
		if err := ownText(where+": the label", c.Label, MaxOwnLabel, true, false); err != nil {
			return err
		}
		if err := ownText(where+": the name", c.Name, 128, false, false); err != nil {
			return err
		}
		keys[c.Key] = true
	}
	if tb.ID != "" && !keys[tb.ID] {
		return fmt.Errorf("id: the table has no column %q", tb.ID)
	}
	if tb.From == nil {
		return nil
	}
	if err := o.source(tb.Key, *tb.From); err != nil {
		return fmt.Errorf("from: %w", err)
	}
	return nil
}

func (o ownSight) source(table string, f OwnSource) error {
	if r := f.Result; r != nil {
		switch {
		case f.System != "" || f.Action != "" || len(f.Input) > 0 || f.List != "":
			return errors.New("a result has no system, action, input or list")
		case strings.TrimSpace(r.Task) == "":
			return errors.New("result: name the task")
		case r.Step != "" && !ownKey.MatchString(r.Step):
			return errors.New("result: the step is a key")
		}
		for _, e := range r.Ended {
			if !slices.Contains(ownEnded, e) {
				return fmt.Errorf("result: ended is one of %s", strings.Join(ownEnded, ", "))
			}
		}
		return ownText("result: the task", r.Task, 128, true, false)
	}
	switch {
	case o.t.Systems[f.System] == (OwnSystem{}):
		return fmt.Errorf("there is no system %q in the task", f.System)
	case !ownTarget.MatchString(f.Action):
		return errors.New("name the action that lists the rows")
	}
	if f.List != "" {
		if err := CheckOwnPath(f.List); err != nil {
			return fmt.Errorf("the list: %w", err)
		}
	}
	for _, k := range ownKeys(f.Input) {
		v := f.Input[k]
		err := ownText("a detail's key", k, 128, true, false)
		if err == nil {
			err = o.value(v)
		}
		if err == nil && (v.From != nil || slices.ContainsFunc(v.Reads(), func(r values.Named) bool { return r.Path[0] == values.NameSteps })) {
			err = errors.New("a table is read before the first step, so it can use none")
		}
		if err == nil && v.Ask != "" && o.inputs[v.Ask].Type == "password" {
			err = errors.New("a table cannot use a password the task asks for")
		}
		if err := o.wrong(table, "input."+k, err); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

// checkTablesUsed refuses a table no step works on.
func (o ownSight) checkTablesUsed() error {
	t := o.t
	used := map[string]bool{}
	t.Walk(func(s OwnStep, _ int) {
		if s.Each != nil {
			used[s.Each.Table] = true
		}
		if s.List != nil {
			for _, x := range s.List.Lists() {
				used[x.Table] = true
			}
		}
	})
	for _, tb := range t.Tables {
		if !used[tb.Key] {
			if err := o.lacks(tb.Key, "used", DraftNotUsed, fmt.Errorf("no step uses the table %q", tb.Label)); err != nil {
				return err
			}
		}
	}
	return nil
}
