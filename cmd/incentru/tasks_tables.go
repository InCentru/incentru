// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/tasks"
)

// givenTables are the files of --rows for the task's tables, each a <file> or a <table>=<file>, with
// the columns of --column, each a <name in the file>=<column> or a <name>=<table>.<column>.
func givenTables(d tasks.Def, rows, columns []string) (map[string]tasks.TableGiven, error) {
	out := map[string]tasks.TableGiven{}
	var keys, open []string
	for _, t := range d.Tables {
		if keys = append(keys, t.Key); t.From == nil {
			open = append(open, t.Key)
		}
	}
	// The table meant when none is named.
	only := ""
	if len(open) == 1 {
		only = open[0]
	} else if len(keys) == 1 {
		only = keys[0]
	}
	for _, r := range rows {
		key, file, _ := strings.Cut(r, "=")
		if !slices.Contains(keys, key) {
			key, file = only, r
		}
		if key == "" {
			return nil, fmt.Errorf("say which table the file is for, as --rows %s=%s. The task has %s", keys[0], r, strings.Join(keys, ", "))
		}
		if _, twice := out[key]; twice {
			return nil, fmt.Errorf("--rows gives %s twice", key)
		}
		f, err := named.Open(file)
		if err != nil {
			return nil, err
		}
		_ = f.Close()
		out[key] = tasks.TableGiven{Name: filepath.Base(file), Columns: map[string]string{},
			Open: func() (io.ReadCloser, error) { return named.Open(file) }}
	}
	for _, c := range columns {
		i := strings.LastIndex(c, "=")
		if i < 1 || i == len(c)-1 {
			return nil, errors.New(`--column is "<name in the file>"=<column>, such as --column "User name"=login`)
		}
		key, column, named := strings.Cut(c[i+1:], ".")
		if !named {
			key, column = only, c[i+1:]
		}
		g, ok := out[key]
		if !ok {
			return nil, fmt.Errorf("--column %s is for a table without --rows", c)
		}
		g.Columns[column] = c[:i]
	}
	return out, nil
}

// showTables prints the tables a task reads before its first step.
func showTables(w io.Writer, d tasks.Def) {
	for _, t := range d.Tables {
		from := "from a file you give: --rows " + t.Key + "=<file>"
		switch {
		case t.Source != nil && len(t.Source.Def.Parts) > 0:
			from = "from " + t.Source.Def.Title + ", on " + t.Source.Def.Parts[0].Conn.Name
		case t.From != nil && t.From.Result != nil:
			from = "from the last run of " + t.From.Result.Task
		}
		fmt.Fprintf(w, "  %s\t%s, %s\n", t.Key, t.Label, from)
		for _, c := range t.Columns {
			note := c.Kind()
			if c.Key == t.OwnTable.ID {
				note += ", names the row"
			}
			if c.Required {
				note += ", required"
			}
			fmt.Fprintf(w, "      %s\t%s (%s)\n", c.Key, c.Label, note)
		}
	}
}

// saveThings writes what happened to each thing the run went through to out.
func saveThings(e *tasks.Engine, r *tasks.Run, out *os.File) error {
	blocks := r.Plan.Blocks()
	if len(blocks) == 0 {
		return errors.New("the run went through no list, so there is no result to save")
	}
	b, err := e.ThingsResult(blocks[0].Things.ID, strings.TrimPrefix(strings.ToLower(filepath.Ext(out.Name())), "."), i18n.Msg.English)
	if err != nil {
		return err
	}
	if _, err := out.Write(b); err != nil {
		return err
	}
	return out.Close()
}
