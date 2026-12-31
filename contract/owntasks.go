// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/values"
)

type OwnScript struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

type OwnLeftOut struct {
	Lines string `json:"lines,omitempty"`
	What  string `json:"what"`
	Why   string `json:"why,omitempty"`
}

// OwnTask is a task a person put together from tasks and actions their systems already have. It
// is kept as a JSON file, and the same file moves it to another computer.
//
// A file may come from a stranger, so it can say little: it names existing tasks and actions,
// and gives each of their details a value, a question, a date or something an earlier step found,
// and picks from a list by the words of OwnConditions. A file of version 2 can also put a detail
// together with a text or a formula, which reads only what the task has at hand. It cannot give a
// step a title of its own.
type OwnTask struct {
	// ID is the file's name without ".json".
	ID string `json:"-"`
	// Version is 0 for a file of version 1, or 2 (see OwnTaskVersion).
	Version     int    `json:"version,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Systems are the systems the steps run on, by the short name the steps use.
	Systems map[string]OwnSystem `json:"systems,omitempty"`
	Inputs  []OwnInput           `json:"inputs,omitempty"`
	// Tables are the tables the task reads before its first step. Version 2.
	Tables []OwnTable `json:"tables,omitempty"`
	// Messages are what the steps send, by the keys the steps name them by. Version 2.
	Messages map[string]OwnMessage `json:"messages,omitempty"`
	Steps    []OwnStep             `json:"steps"`
	// StopIf says when the task would change too much, so that a person has to look at it first, and
	// Result what the table of what it did has. Version 2.
	StopIf []OwnStop  `json:"stop_if,omitempty"`
	Result *OwnResult `json:"result,omitempty"`
	// MostQuestions is how many questions one run may ask a model; 0 is DefaultQuestions. Version 2.
	MostQuestions int `json:"most_questions,omitempty"`
	// When are the starts the task suggests, each a routine a person can turn on. Version 2.
	When    []OwnWhen    `json:"when,omitempty"`
	Script  *OwnScript   `json:"script,omitempty"`
	LeftOut []OwnLeftOut `json:"left_out,omitempty"`
}

// OwnSystem says which system a step runs on: one of the integration, found by its id, else by
// its name, else as the only one of the integration when the file gives neither.
type OwnSystem struct {
	Integration string `json:"integration"`
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
}

// OwnInput is something the task asks for. Its options and what it can be picked from are those
// of the details it fills in.
type OwnInput struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Help is a line under the question. Version 2.
	Help     string `json:"help,omitempty"`
	Type     string `json:"type"`
	Required bool   `json:"required,omitempty"`
	Default  any    `json:"default,omitempty"`
	Lines    string `json:"lines,omitempty"`
}

// OwnStep runs one action, one task of a system, one of the ready-made tasks, or the tasks with a
// word on every system that has one.
type OwnStep struct {
	Key string `json:"key"`
	// System is the system an action or a task runs on. Systems are those a recipe or every runs
	// on; empty for every system that can.
	System  string   `json:"system,omitempty"`
	Systems []string `json:"systems,omitempty"`
	Action  string   `json:"action,omitempty"`
	Task    string   `json:"task,omitempty"`
	Recipe  string   `json:"recipe,omitempty"`
	// Every is a word (Words): the step runs the task that has it on every system with one. Work
	// leaves only those of the kinds of work. Version 2.
	Every string   `json:"every,omitempty"`
	Work  []string `json:"work,omitempty"`
	// Optional says the person may leave the step out when they run the task. Off says it is
	// left out unless they turn it on.
	Optional bool `json:"optional,omitempty"`
	Off      bool `json:"off,omitempty"`
	// Choices turn optional steps of the task, recipe or word on or off, by "<system>/<step>".
	Choices map[string]bool `json:"choices,omitempty"`
	// If are the conditions that have to hold for the step to run. Version 2.
	If []OwnCondition `json:"if,omitempty"`
	// Watch gives the findings of enabled watches about these topics. Version 2.
	Watch []string `json:"watch,omitempty"`
	// AskModel asks the model System is connected to for an answer. Version 2.
	AskModel *OwnModelAsk `json:"ask_model,omitempty"`
	// List makes the step work on a list, without a system. Version 2.
	List *OwnList `json:"list,omitempty"`
	// Each makes the step run once for each thing in a list an earlier step found.
	Each  *OwnEach            `json:"each,omitempty"`
	Input map[string]OwnValue `json:"input,omitempty"`
	// Message is the message the step sends: it fills in some of its details. Version 2.
	Message *OwnUse `json:"message,omitempty"`
	Lines   string  `json:"lines,omitempty"`
}

// OwnValue is where a detail of a step comes from. Exactly one of them is set.
type OwnValue struct {
	// Always is the value itself. It is sent as it is, and never worked out.
	Always any `json:"always,omitempty"`
	// Ask is the key of the input whose answer it is.
	Ask string `json:"ask,omitempty"`
	// From is what an earlier step found.
	From *OwnFrom `json:"from,omitempty"`
	// Item is a field of the thing the step runs for, in a step with Each, as names with dots
	// between them.
	Item string `json:"item,omitempty"`
	// DaysAgo is a date, counted back from the day the task runs: 0 is that day.
	DaysAgo *int `json:"days_ago,omitempty"`
	// Text is words with values in them, as values.ParseText reads it, and Formula an expression
	// that values.ParseFormula reads. Version 2.
	Text    string `json:"text,omitempty"`
	Formula string `json:"formula,omitempty"`
	// Worded is set besides Text, by WithMessages, for a part of a message: Text is then the one in its
	// usual language.
	Worded *OwnWorded `json:"worded,omitempty"`
}

// OwnFrom is a value in the output of an earlier step, which runs a single action.
type OwnFrom struct {
	Step string `json:"step"`
	// Value is where it stands in the output, as names with dots between them. A list on the way
	// is gone through item by item.
	Value string `json:"value"`
	// Take is "first", for the first value found, or "all", for a detail that takes several. In a
	// file of version 2 a value without Take is the only one: several different ones are a problem.
	Take string `json:"take,omitempty"`
}

// What OwnFrom.Take can be.
const (
	TakeFirst = "first"
	TakeAll   = "all"
)

// Limits on an own task.
const (
	// MaxOwnTask is the most a task holds without its messages, and MaxOwnFile with them.
	MaxOwnTask        = 64 << 10
	MaxOwnFile        = 256 << 10
	MaxOwnName        = 60
	MaxOwnDescription = 300
	MaxOwnLabel       = 80
	MaxOwnSteps       = 12
	MaxOwnInputs      = 12
)

var (
	ownKey  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	ownPath = regexp.MustCompile(`^[A-Za-z0-9_@$-]{1,64}(\.[A-Za-z0-9_@$-]{1,64}){0,7}$`)
	// ownTarget is the key of an integration, action, task or recipe.
	ownTarget = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

// ParseOwnTask reads an own task's file and checks it. A field it does not know is an error, so
// that nothing in a file goes unseen.
func ParseOwnTask(b []byte) (OwnTask, error) {
	t, err := ReadOwnTask(b)
	if err != nil {
		return t, err
	}
	return t, CheckOwnTask(t)
}

// ReadOwnTask is ParseOwnTask without the check of what the file says.
func ReadOwnTask(b []byte) (OwnTask, error) {
	var t OwnTask
	if len(b) > MaxOwnFile {
		return t, fmt.Errorf("the file is larger than %d KB", MaxOwnFile>>10)
	}
	if !utf8.Valid(b) {
		return t, errors.New("the file is not UTF-8 text")
	}
	var head struct {
		Version any `json:"version"`
	}
	if json.Unmarshal(b, &head) == nil && head.Version != nil && head.Version != float64(OwnTaskVersion) {
		if n, ok := head.Version.(float64); ok && n > OwnTaskVersion {
			return t, errors.New("the task was made with a newer incentru: update incentru first")
		}
		return t, fmt.Errorf("the version of a task is %d, or is left out", OwnTaskVersion)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		if m := misplaced(b); m != nil {
			err = m
		}
		return t, fmt.Errorf("the file cannot be read as a task: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return t, errors.New("the file has something after the task")
	}
	return t, nil
}

var sourceLines = regexp.MustCompile(`^[1-9][0-9]{0,3}(-[1-9][0-9]{0,3})?(, *[1-9][0-9]{0,3}(-[1-9][0-9]{0,3})?)*$`)

func checkScript(t OwnTask) error {
	if x := t.Script; x != nil {
		if err := ownText("script name", x.Name, 200, true, false); err != nil {
			return err
		}
		if x.ID != "" && !ownTarget.MatchString(x.ID) {
			return fmt.Errorf("invalid script id")
		}
	}
	if len(t.LeftOut) > 20 {
		return fmt.Errorf("give at most 20 things left out")
	}
	var err error
	check := func(s string) {
		if s != "" && (len(s) > 200 || !sourceLines.MatchString(s)) {
			err = fmt.Errorf("give line numbers or ranges like 9-12")
		}
	}
	for _, x := range t.LeftOut {
		check(x.Lines)
		if e := ownText("what was left out", x.What, 200, true, false); e != nil {
			return e
		}
		if e := ownText("why", x.Why, 200, false, false); e != nil {
			return e
		}
	}
	for _, in := range t.Inputs {
		check(in.Lines)
	}
	t.Walk(func(s OwnStep, _ int) { check(s.Lines) })
	return err
}

// CheckOwnTask says what is wrong with an own task, as far as the task alone tells: whether the
// systems have what its steps run is for the machine it is on.
func CheckOwnTask(t OwnTask) error {
	if err := checkOwnSize(t); err != nil {
		return err
	}
	if err := checkScript(t); err != nil {
		return err
	}
	if err := ownText("the name", t.Name, MaxOwnName, true, false); err != nil {
		return err
	}
	if err := ownText("the description", t.Description, MaxOwnDescription, false, true); err != nil {
		return err
	}
	for _, k := range ownKeys(t.Systems) {
		s := t.Systems[k]
		where := fmt.Sprintf("system %q", k)
		switch {
		case !ownKey.MatchString(k):
			return fmt.Errorf("%s: a key is lower-case letters, digits and _, starting with a letter", where)
		case !ownTarget.MatchString(s.Integration):
			return fmt.Errorf("%s: name its integration", where)
		}
		if err := ownText(where+": the id", s.ID, 128, false, false); err != nil {
			return err
		}
		if err := ownText(where+": the name", s.Name, 128, false, false); err != nil {
			return err
		}
	}
	inputs, err := checkOwnInputs(t.Inputs)
	if err != nil {
		return err
	}
	if len(t.Steps) == 0 {
		return errors.New("a task has at least one step")
	}
	if t.Version == OwnTaskVersion {
		err = checkOwnSteps2(t, inputs)
	} else {
		err = checkOwnSteps1(t, inputs)
	}
	if err != nil {
		return err
	}
	used := map[string]bool{}
	t.Walk(func(s OwnStep, _ int) {
		used[s.System] = true
		for _, k := range s.Systems {
			used[k] = true
		}
	})
	for _, tb := range t.Tables {
		if tb.From != nil {
			used[tb.From.System] = true
		}
	}
	asked := t.asked()
	for _, in := range t.Inputs {
		if !asked[in.Key] {
			return fmt.Errorf("no step uses the answer to %q", in.Label)
		}
	}
	for _, k := range ownKeys(t.Systems) {
		if !used[k] {
			return fmt.Errorf("no step uses the system %q", k)
		}
	}
	return nil
}

// checkOwnSize refuses a task that is too large to keep, measured as the file it is kept in.
func checkOwnSize(t OwnTask) error {
	raw, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	if len(raw) > MaxOwnFile {
		return fmt.Errorf("the task is larger than %d KB", MaxOwnFile>>10)
	}
	t.Messages = nil
	if raw, err = json.Marshal(t); err == nil && len(raw) > MaxOwnTask {
		return fmt.Errorf("the task is larger than %d KB without its messages", MaxOwnTask>>10)
	}
	return err
}

func checkOwnSteps1(t OwnTask, inputs map[string]OwnInput) error {
	if t.Version != 0 {
		return fmt.Errorf("the version of a task is %d, or is left out", OwnTaskVersion)
	}
	if len(t.Messages) > 0 {
		return fmt.Errorf("messages need \"version\": %d in the task", OwnTaskVersion)
	}
	if len(t.Tables) > 0 {
		return fmt.Errorf("tables need \"version\": %d in the task", OwnTaskVersion)
	}
	if len(t.StopIf) > 0 || t.Result != nil {
		return fmt.Errorf("stop_if and result need \"version\": %d in the task", OwnTaskVersion)
	}
	if t.MostQuestions != 0 {
		return fmt.Errorf("most_questions needs \"version\": %d in the task", OwnTaskVersion)
	}
	if len(t.When) > 0 {
		return fmt.Errorf("when needs \"version\": %d in the task", OwnTaskVersion)
	}
	for _, in := range t.Inputs {
		if in.Help != "" {
			return fmt.Errorf("the help of a question needs \"version\": %d in the task", OwnTaskVersion)
		}
	}
	if len(t.Steps) > MaxOwnSteps {
		return fmt.Errorf("a task has at most %d steps", MaxOwnSteps)
	}
	before := map[string]OwnStep{}
	for i, s := range t.Steps {
		if word := s.newWord(); word != "" {
			return fmt.Errorf("step %d: %s needs \"version\": %d in the task", i+1, word, OwnTaskVersion)
		}
		if err := checkOwnStep(t, s, inputs, before); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
		before[s.Key] = s
	}
	return nil
}

func checkOwnInputs(list []OwnInput) (map[string]OwnInput, error) {
	if len(list) > MaxOwnInputs {
		return nil, fmt.Errorf("a task asks for at most %d things", MaxOwnInputs)
	}
	out := map[string]OwnInput{}
	for i, in := range list {
		where := fmt.Sprintf("input %d", i+1)
		if !ownKey.MatchString(in.Key) {
			return nil, fmt.Errorf("%s: a key is lower-case letters, digits and _, starting with a letter", where)
		}
		if _, ok := out[in.Key]; ok {
			return nil, fmt.Errorf("input %q is there twice", in.Key)
		}
		if err := ownText(where+": the label", in.Label, MaxOwnLabel, true, false); err != nil {
			return nil, err
		}
		if err := ownText(where+": the help", in.Help, MaxOwnHelp, false, false); err != nil {
			return nil, err
		}
		switch {
		case in.Type == NewPassword || !slices.Contains(InputTypes, in.Type) && !IsIndexKind(in.Type):
			return nil, fmt.Errorf("%s: unknown type %q: the types are %s, %s. For a person or a thing, such as a channel, use text: the input then takes the type of the detail it fills in", where, in.Type,
				strings.Join(slices.DeleteFunc(slices.Clone(InputTypes), func(t string) bool { return t == NewPassword }), ", "),
				strings.Join(IndexKinds, ", "))
		case in.Type == "password" && in.Default != nil:
			return nil, fmt.Errorf("%s: a password is never kept in a task", where)
		}
		if err := ownPlainValue(where+": the default", in.Default); err != nil {
			return nil, err
		}
		out[in.Key] = in
	}
	return out, nil
}

// asked are the keys of the inputs whose answers the task uses.
func (t OwnTask) asked() map[string]bool {
	asked := map[string]bool{}
	add := func(keys []string) {
		for _, k := range keys {
			asked[k] = true
		}
	}
	t.WithMessages().Walk(func(s OwnStep, _ int) { add(s.Asks()) })
	for _, m := range t.Messages {
		for _, r := range m.Reads() { // also of a message no step sends yet
			if r.Path[0] == values.NameAsk {
				asked[r.Path[1]] = true
			}
		}
	}
	if t.Result != nil {
		for _, c := range t.Result.Columns {
			add(OwnStep{Input: map[string]OwnValue{"": c.Value}}.Asks())
		}
	}
	for _, tb := range t.Tables {
		add(tb.Asks())
	}
	return asked
}

// checkOwnTarget checks a step's key, what it runs and the systems it runs on.
func checkOwnTarget(t OwnTask, s OwnStep) error {
	if !ownKey.MatchString(s.Key) {
		return errors.New("a key is lower-case letters, digits and _, starting with a letter")
	}
	n := 0
	for _, target := range []string{s.Action, s.Task, s.Recipe, s.Every} {
		if target == "" {
			continue
		}
		n++
		if !ownTarget.MatchString(target) {
			if system, key, ok := strings.Cut(strings.TrimPrefix(target, "task:"), ":"); ok {
				return fmt.Errorf("%q is not the key of a task or an action: write them apart, \"system\":%q and the key %q", target, system, key)
			}
			return fmt.Errorf("%q is not the key of a task or an action", target)
		}
	}
	if n == 0 && t.Version == OwnTaskVersion {
		return nil // a watch, a question to a model, a list step or a block
	}
	if n != 1 {
		return errors.New("give exactly one of action, task and recipe")
	}
	if err := checkOwnEvery(t, s); err != nil {
		return err
	}
	if s.Recipe != "" || s.Every != "" {
		if s.System != "" {
			if s.Every != "" {
				return errors.New("a step with every has systems, not system")
			}
			return errors.New("a recipe has systems, not system")
		}
		for i, k := range s.Systems {
			if _, ok := t.Systems[k]; !ok {
				return fmt.Errorf("there is no system %q in the task", k)
			}
			if slices.Contains(s.Systems[:i], k) {
				return fmt.Errorf("the system %q is there twice", k)
			}
		}
	} else {
		if _, ok := t.Systems[s.System]; !ok {
			return fmt.Errorf("there is no system %q in the task", s.System)
		}
		if len(s.Systems) > 0 {
			return errors.New("only a recipe or every has systems")
		}
	}
	if len(s.Choices) > 0 && s.Action != "" {
		return errors.New("a single action has no steps to choose")
	}
	for _, k := range ownKeys(s.Choices) {
		sys, step, ok := strings.Cut(k, "/")
		on := s.System == sys || slices.Contains(s.Systems, sys)
		if !ok || !on || !taskKey.MatchString(step) {
			return fmt.Errorf("the choice %q is not <system>/<step> of one of its systems", k)
		}
	}
	return nil
}

// maxOwnWork is the most kinds of work a step names.
const maxOwnWork = 8

// checkOwnEvery checks the word a step runs on every system, and the kinds of work it is limited to.
func checkOwnEvery(t OwnTask, s OwnStep) error {
	switch {
	case s.Every == "" && len(s.Work) == 0:
		return nil
	case s.Every == "":
		return errors.New("work belongs to a step with every")
	case !IsWord(s.Every):
		return fmt.Errorf("every: %q is not a word: lower-case letters, digits and _, starting with a letter", s.Every)
	case BuiltIn(s.Every):
		return fmt.Errorf("every: %s cannot be a step: run it on its own", s.Every)
	case len(s.Work) > maxOwnWork:
		return fmt.Errorf("work names at most %d kinds of work", maxOwnWork)
	}
	for i, w := range s.Work {
		if !IsWord(w) || slices.Contains(s.Work[:i], w) {
			return fmt.Errorf("work: %q is not a kind of work, or is there twice", w)
		}
	}
	if w := words.Task(s.Every); w != nil && len(s.Systems) == 0 &&
		slices.ContainsFunc(w.Inputs, func(in TaskInput) bool { return in.Type == "password" }) {
		return errors.New("every: it takes a password, so name the systems it runs on")
	}
	return nil
}

func checkOwnStep(t OwnTask, s OwnStep, inputs map[string]OwnInput, before map[string]OwnStep) error {
	if err := checkOwnTarget(t, s); err != nil {
		return err
	}
	if _, ok := before[s.Key]; ok {
		return fmt.Errorf("the key %q is there twice", s.Key)
	}
	for _, k := range ownKeys(s.Input) {
		if err := ownText("a detail's key", k, 128, true, false); err != nil {
			return err
		}
		if err := checkOwnValue(s.Input[k], inputs, before); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return checkOwnEach(s, before)
}

func checkOwnValue(v OwnValue, inputs map[string]OwnInput, before map[string]OwnStep) error {
	n := 0
	for _, set := range []bool{v.Always != nil, v.Ask != "", v.From != nil, v.Item != "", v.DaysAgo != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return errors.New("give exactly one of always, ask, from, item and days_ago")
	}
	switch {
	case v.Always != nil:
		return ownPlainValue("the value", v.Always)
	case v.Ask != "":
		if _, ok := inputs[v.Ask]; !ok {
			return fmt.Errorf("the task does not ask for %q", v.Ask)
		}
		return nil
	case v.Item != "":
		return CheckOwnPath(v.Item)
	case v.DaysAgo != nil:
		if !ownDays(float64(*v.DaysAgo)) {
			return fmt.Errorf("days_ago is whole days from 0 to %d", MaxOwnDays)
		}
		return nil
	}
	src, ok := before[v.From.Step]
	switch {
	case !ok:
		return NotEarlierError(v.From.Step)
	case src.Action == "":
		return errors.New("only a step that runs a single action gives values to later steps")
	case v.From.Take != "" && v.From.Take != TakeFirst && v.From.Take != TakeAll:
		return errors.New("take is first or all")
	}
	return CheckOwnPath(v.From.Value)
}

// CheckOwnPath says what is wrong with a place in what a step gives (OwnFrom.Value).
func CheckOwnPath(path string) error {
	if !ownPath.MatchString(path) {
		return fmt.Errorf("%q is not a place in what a step found: write names with dots between them", path)
	}
	return nil
}

// ownText checks a text of an own task: its length, and that a person sees all there is of it.
func ownText(where, s string, most int, required, lines bool) error {
	switch {
	case required && strings.TrimSpace(s) == "":
		return fmt.Errorf("%s is empty", where)
	case utf8.RuneCountInString(s) > most:
		return fmt.Errorf("%s is longer than %d characters", where, most)
	case !lines && strings.ContainsAny(s, "\r\n\t"):
		return fmt.Errorf("%s has more than one line", where)
	}
	return visible(where, s)
}

// visible refuses a text with characters a person cannot see, or that show it in another order
// than it is read. A joiner or a variation selector is fine where writing needs it: after a
// symbol, as in many emoji, or after a letter of a script without capitals.
func visible(where, s string) error {
	var prev rune
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
		case (r == '\u200c' || r == '\u200d' || r == '\ufe0e' || r == '\ufe0f') &&
			(prev == '\ufe0f' || unicode.In(prev, unicode.So, unicode.Sk, unicode.Lo, unicode.Mn, unicode.Mc)) && prev != r:
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r) ||
			unicode.In(r, unicode.Zl, unicode.Zp, unicode.Co) || r == utf8.RuneError:
			return fmt.Errorf("%s has a character that cannot be seen (U+%04X)", where, r)
		}
		prev = r
	}
	return nil
}

// ownPlainValue checks the texts of a value the task keeps.
func ownPlainValue(where string, v any) error {
	switch x := v.(type) {
	case string:
		return visible(where, x)
	case []any:
		for _, y := range x {
			if err := ownPlainValue(where, y); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, k := range ownKeys(x) {
			if err := visible(where, k); err != nil {
				return err
			}
			if err := ownPlainValue(where, x[k]); err != nil {
				return err
			}
		}
	}
	return nil
}

func ownKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
