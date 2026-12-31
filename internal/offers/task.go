// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package offers

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
)

// TaskPath is where a task goes in the repository: a folder named after it.
func TaskPath(key string) string { return "tasks/" + key + "/task.json" }

var taskKeyRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,59}$`)

// taskKey is the folder of a task called name: its letters without their marks, its digits, and
// hyphens.
func taskKey(name string) string {
	plain := strings.Map(func(r rune) rune {
		if unicode.IsMark(r) {
			return -1
		}
		if r > unicode.MaxASCII {
			return ' '
		}
		return r
	}, norm.NFD.String(name))
	key := strings.Trim(copies.Slug(plain), "-_.")
	key = strings.Trim(strings.NewReplacer("_", "-", ".", "-").Replace(key[:min(len(key), 60)]), "-")
	if !taskKeyRE.MatchString(key) {
		return "task"
	}
	return key
}

// UsesOwn says a step of the task runs an action the person added, and gives its key.
func UsesOwn(t contract.OwnTask) (key string, uses bool) {
	see := func(action string) {
		if k, own := strings.CutPrefix(action, contract.OwnPrefix); own && !uses {
			key, uses = k, true
		}
	}
	t.Walk(func(s contract.OwnStep, _ int) { see(s.Action) })
	for _, tb := range t.Tables {
		if tb.From != nil {
			see(tb.From.Action)
		}
	}
	return key, uses
}

// Task offers the task shared, which is ready to be saved to a file for somebody else. said is the
// person's wording of the texts, by Text.Path.
func Task(f *Finder, shared contract.OwnTask, said map[string]string, modules Modules) (*Offer, error) {
	o := &Offer{}
	tree, err := treeOf(shared)
	if err != nil {
		return nil, err
	}
	o.texts(f, tree, nil, "", taskPlace, said)
	o.Title = tree.get("name").text
	o.Path = TaskPath(taskKey(o.Title))
	for _, k := range integrationsOf(shared) {
		if modules(k) == nil {
			o.problem(i18n.F("The integration %s isn't in the marketplace, so others cannot run this task.", i18n.V(k)))
		}
	}
	o.finish(f, tree, taskPlace, func(raw []byte) []Problem { return Check(o.Path, raw, modules) })
	return o, nil
}

func integrationsOf(t contract.OwnTask) []string {
	var out []string
	for _, s := range t.Systems {
		if !slices.Contains(out, s.Integration) {
			out = append(out, s.Integration)
		}
	}
	slices.Sort(out)
	return out
}

// checkTask is Check for a task's file.
func checkTask(path string, tree *node, raw []byte, modules Modules) []Problem {
	t, err := contract.ParseOwnTask(raw)
	if err != nil {
		return []Problem{{Text: "the file is not a task: " + err.Error()}}
	}
	var out []Problem
	fault := func(where, format string, args ...any) {
		out = append(out, Problem{where, fmt.Sprintf(format, args...)})
	}
	if parts := strings.Split(path, "/"); path != "" && (len(parts) != 3 || path != TaskPath(parts[1]) || !taskKeyRE.MatchString(parts[1])) {
		fault("", "a task belongs in a folder of its own, such as %s", TaskPath("close-old-tickets"))
	}
	if t.Script != nil || len(t.LeftOut) > 0 {
		fault("script", "it says which script the task was made from: leave script and left_out out")
	}
	for k, m := range t.Messages {
		if m.Passwords {
			fault("messages."+k, "it lets a password into the message: leave passwords out, so that whoever uses the task chooses that")
		}
	}
	var used []*contract.Module
	of := map[string]*contract.Module{}
	for k, s := range t.Systems {
		if s.ID != "" || s.Name != "" {
			fault("systems."+k, "it names a system of one computer: keep only its integration")
		}
		if of[k] = modules(s.Integration); of[k] == nil {
			fault("systems."+k, "there is no integration %q", s.Integration)
			continue
		}
		used = append(used, of[k])
	}
	has := func(where, system, action, task string) {
		m := of[system]
		switch {
		case m == nil:
		case action != "" && m.Official().Actions[action] == nil:
			fault(where, "%s has no action %q", m.Name, action)
		case task != "" && !slices.ContainsFunc(m.Tasks, func(x contract.Task) bool { return x.Key == task }):
			fault(where, "%s has no task %q", m.Name, task)
		}
	}
	t.Walk(func(s contract.OwnStep, _ int) {
		has("steps."+s.Key, s.System, s.Action, s.Task)
		if s.Recipe != "" && contract.Recipe(s.Recipe) == nil {
			fault("steps."+s.Key, "there is no task %q in incentru", s.Recipe)
		}
		if s.Lines != "" {
			fault("steps."+s.Key, "leave lines out: it is about the script the task was made from")
		}
	})
	for _, tb := range t.Tables {
		if tb.From == nil {
			continue
		}
		if tb.From.Result != nil {
			fault("tables."+tb.Key, "it reads the result of another task, which others do not have")
			continue
		}
		has("tables."+tb.Key, tb.From.System, tb.From.Action, "")
	}
	slices.SortStableFunc(out, func(a, b Problem) int { return strings.Compare(a.Path, b.Path) })
	return append(out, checkDetails(tree, taskPlace, used...)...)
}
