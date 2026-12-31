// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// TasksLanguage is the declarative language version a module needs for task inputs, steps,
// recipes, families or descriptions.
const TasksLanguage = 6

// FitsLanguage is the declarative language version a module needs for a task's fits.
const FitsLanguage = 8

// UndoInputLanguage is the declarative language version a module needs for an action's undo
// that says how its input is built.
const UndoInputLanguage = 9

// JoiningLanguage is the declarative language version a module needs for a task that joins the
// recipe someone_joining, a task's sign_in, a step's admin and taken, an input of type
// new_password, a group's admin and a watch about person_joining.
const JoiningLanguage = 11

// RecipeJoining is the recipe that makes a new colleague's accounts.
const RecipeJoining = "someone_joining"

// ChangingLanguage is the declarative language version a module needs for a task that joins the
// recipe changing_team.
const ChangingLanguage = 15

// SignsLanguage is the first language with signs in a column of a step's table.
const SignsLanguage = 27

// RecipeChanging is the recipe that moves someone to another team: out of the groups a colleague
// there is not in, and into the ones they lack. incentru compares the two people itself, and gives
// the steps the ids of the groups on input.person:
//
//   - old_groups and old_admin_groups: those to leave, the second giving administrator rights;
//   - new_groups and new_admin_groups: those to join, the second giving administrator rights.
//
// A system where it cannot tell them for certain is left out of the task.
const RecipeChanging = "changing_team"

// RecipeUpToDate is the recipe that makes the other systems say of one person or thing what the
// system that is right says. It has no steps of its own: incentru works them out from what differs.
const RecipeUpToDate = "up_to_date"

// NewPassword is the type of an input nobody fills in: incentru makes the password itself, a
// different one on each system, just before the step that sends it, and shows it to the person
// once. A step's expressions never see it: input.<key> is a marker, and may only be passed on
// as it is.
const NewPassword = "new_password"

// Task is something a person commonly wants done in the system. It is a request they paste
// into their AI tool, steps incentru runs without one, or both.
type Task struct {
	// Key names the task, lower-case and unique in the module.
	Key string `json:"key"`
	// Title says what the person wants, in a few words, such as "Unlock an account".
	Title string `json:"title"`
	// Description says a little more, in one plain line.
	Description string `json:"description,omitempty"`
	// Family is the kind of work: one of TaskFamilies, or a word of the module's own.
	Family string `json:"family,omitempty"`
	// Recipe is the key of a recipe (Recipes) the task joins: its steps run when a person runs
	// that recipe, with the recipe's inputs. A joining task declares no inputs of its own.
	Recipe string `json:"recipe,omitempty"`
	// Request is the text the person pastes into their AI tool. {system} stands for the
	// connection's name.
	Request string `json:"request,omitempty"`
	// Actions are the keys of the actions the request uses.
	Actions []string `json:"actions,omitempty"`
	// Inputs are what the person fills in before the steps run.
	Inputs []TaskInput `json:"inputs,omitempty"`
	// Steps are the actions incentru runs, in order, without an AI tool.
	Steps []Step `json:"steps,omitempty"`
	// Fits names the states of an account the task is for, from AccountStates, such as "off"
	// for a task that turns an account back on. The app offers the task on an account in one
	// of these states.
	Fits []string `json:"fits,omitempty"`
	// Starts is the key of the date input that says which day the task runs. Only a recipe sets
	// it.
	Starts string `json:"starts,omitempty"`
	// SignIn is a CEL text over conn: the address where the new person signs in to the system.
	// Only a task that joins the recipe someone_joining has it.
	SignIn string `json:"sign_in,omitempty"`
	// Job is the key of the job (Jobs) the task does, which other systems have a task for too.
	Job string `json:"job,omitempty"`
	// For are words (Words) that say what the task is for, known to incentru or not. A task that
	// asks for every system with a word runs it, and tasks of several systems with the same word
	// are shown as one. The task declares its own inputs; those of a word that is described have to
	// be among them, with the same key and type.
	For []string `json:"for,omitempty"`
}

// TaskInput is one thing a person fills in before a task runs.
type TaskInput struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Help  string `json:"help,omitempty"`
	// Type is one of InputTypes, or a kind from IndexKinds: a person or a record the person
	// picks from the index.
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Default  any      `json:"default,omitempty"`
	Options  []Option `json:"options,omitempty"`
	// AdminApart, on a person, keeps administrator rights apart: the person's groups and roles
	// come without the ones that give them, which are in admin_groups and admin. Only a recipe
	// sets it.
	AdminApart bool `json:"admin_apart,omitempty"`
	// Like, on a person, is the key of another person's input: incentru compares the groups of the
	// two, and gives the steps what the other one leaves and joins to be in the same groups (see
	// RecipeChanging), on that input. This one comes with administrator rights apart, as with
	// AdminApart.
	Like string `json:"like,omitempty"`

	// The rest is set only on the form of one action (Action.InputSchema).

	// Kinds are the kinds to pick from when there is more than one; List is the label of the
	// index list to pick from.
	Kinds []string `json:"-"`
	List  string   `json:"-"`
	// Many says the input takes several picked things. More says it belongs under "More
	// options". Plain says a long text is sent as it was typed, even when it reads as JSON.
	Many  bool `json:"-"`
	More  bool `json:"-"`
	Plain bool `json:"-"`
	// Field is the value of the picked thing that is sent. Within is the key of the input of the
	// same form that holds what the picked thing is inside, or "".
	Field  string `json:"-"`
	Within string `json:"-"`
}

// Step is one action a task runs. The expressions are CEL; StepScope says what they see.
type Step struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	// Action is the key of the module's action the step runs.
	Action string `json:"action"`
	// Input maps each input of the action to a CEL expression.
	Input map[string]string `json:"input,omitempty"`
	// When is a CEL bool: the step runs only when it holds.
	When string `json:"when,omitempty"`
	// Each is a CEL list: the step runs once per item, with item bound, at most MaxStepItems
	// times.
	Each string `json:"each,omitempty"`
	// Optional says the person may leave the step out. Off says it is optional and left out
	// unless the person turns it on.
	Optional bool `json:"optional,omitempty"`
	Off      bool `json:"off,omitempty"`
	// Admin says the step gives administrator rights. It is off unless the person turns it on,
	// and the preview says what is left out while it is off.
	Admin bool `json:"admin,omitempty"`
	// Taken is a CEL text over out, on a step that reads: the login or the address that is
	// already in use in the system, or "" when it is free. The task does not start while one is.
	Taken string `json:"taken,omitempty"`
	// Expect is a CEL bool over out: the step is a check, and fails when it does not hold.
	Expect string `json:"expect,omitempty"`
	// AfterFailure says the step is still considered after an earlier step failed; its When
	// decides whether it runs.
	AfterFailure bool `json:"after_failure,omitempty"`
	// WaitDays is how many days after the task starts the step runs, 1 to MaxWaitDays.
	WaitDays int `json:"wait_days,omitempty"`
	// Undo says how to undo the step. Without it, the step is undone by the action its own
	// action names in "undo", with the input the step sent.
	Undo *StepUndo `json:"undo,omitempty"`
	// Show says what a step that reads shows the person.
	Show *StepShow `json:"show,omitempty"`
}

// StepUndo is the action that undoes a step, and its input: CEL over input (the input the step
// sent), out and before.
type StepUndo struct {
	Action string            `json:"action"`
	Input  map[string]string `json:"input,omitempty"`
}

// StepShow is what a step that reads shows: one value, or a table of rows.
type StepShow struct {
	Label string `json:"label"`
	// Value is a CEL expression over out, shown as one value.
	Value string `json:"value,omitempty"`
	// Rows is a CEL list over out; each column's Value is CEL over row.
	Rows    string       `json:"rows,omitempty"`
	Columns []ShowColumn `json:"columns,omitempty"`
}

// ShowColumn is one column of a table a step shows.
type ShowColumn struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// StepScope are the names a step's expressions see:
//
//   - input: the task's inputs, bound for the step's connection;
//   - steps: by step key, {ok, ran, out} of each earlier step, out a list for a step with each;
//   - conn: the connection's settings, without secrets;
//   - item: the current item of each;
//   - out: the step's own output (expect, show, undo);
//   - before: what the action's preview read before the change (undo);
//   - now: when the plan of the run was made, as RFC 3339 text.
var StepScope = []string{"input", "steps", "conn", "item", "out", "before", "now"}

var (
	// TaskFamilies are the kinds of work incentru has a title for.
	TaskFamilies = topicKeys(words.Work)
	// AccountStates are the states of an account a task can fit: "off" is turned off or
	// suspended, "two_step_off" signs in without a second step.
	AccountStates = []string{"off", "two_step_off"}
	// InputTypes are the types of a task input other than a kind from the index.
	InputTypes = []string{"text", "long_text", "number", "yes_no", "date", "datetime", "list", "choice", "period", "password", NewPassword}
	// PeriodOptions are the periods a period input offers. Its value is {from, to}.
	PeriodOptions = []string{"this_month", "last_month", "last_week", "last_7_days", "last_30_days"}
)

// Limits on Module.Tasks.
const (
	MaxTasks           = 24
	MaxTaskTitle       = 60
	MaxTaskDescription = 140
	MaxTaskRequest     = 400
	MaxTaskInputs      = 8
	MaxTaskSteps       = 16
	MaxStepItems       = 200
	MaxWaitDays        = 90
	TaskPlaceholder    = "{system}"
)

// RecipeAdmins is the recipe that says who is an administrator of each system. It has no steps:
// the list of people incentru keeps answers it, so no module joins it.
const RecipeAdmins = "administrators"

// RecipeReport is the recipe whose steps only read.
const RecipeReport = "report"

// IsIndexKind says an input type is picked from the index.
func IsIndexKind(t string) bool { return slices.Contains(IndexKinds, t) }

// Changes says the task has a step that changes something.
func (t Task) Changes(m *Module) bool {
	for _, s := range t.Steps {
		if a := m.Actions[s.Action]; a != nil && !a.ReadOnly {
			return true
		}
	}
	return false
}

// Exprs are the step's CEL expressions, each with where it is.
func (s Step) Exprs() map[string]string {
	out := map[string]string{}
	add := func(where, e string) {
		if e != "" {
			out[where] = e
		}
	}
	for k, e := range s.Input {
		add("input."+k, e)
	}
	add("when", s.When)
	add("each", s.Each)
	add("expect", s.Expect)
	add("taken", s.Taken)
	if s.Undo != nil {
		for k, e := range s.Undo.Input {
			add("undo.input."+k, e)
		}
	}
	if s.Show != nil {
		add("show.value", s.Show.Value)
		add("show.rows", s.Show.Rows)
		for i, c := range s.Show.Columns {
			add(fmt.Sprintf("show.columns[%d]", i), c.Value)
		}
	}
	return out
}

//go:embed recipes.json
var recipesJSON []byte

var recipes = func() []Task {
	var r []Task
	if err := json.Unmarshal(recipesJSON, &r); err != nil {
		panic("contract: recipes.json: " + err.Error())
	}
	return r
}()

// Recipes are the tasks of several systems a module's task can join: each one that joins adds its
// steps on its own connections.
func Recipes() []Task {
	var out []Task
	for _, w := range words.Tasks {
		if !isJob(w.Key) {
			out = append(out, w.recipe())
		}
	}
	return append(out, recipes...)
}

func (w Word) recipe() Task {
	return Task{Key: w.Key, Title: w.Title, Description: w.Description, Family: w.Family, Inputs: slices.Clone(w.Inputs)}
}

// Recipe is the recipe with the key, or nil.
func Recipe(key string) *Task {
	for i := range recipes {
		if recipes[i].Key == key {
			r := recipes[i]
			return &r
		}
	}
	if w := words.Task(key); w != nil && !isJob(key) {
		r := w.recipe()
		return &r
	}
	return nil
}

// categoryFamilies give a report section's family from a module's category when its task
// names no family.
var categoryFamilies = map[string]string{
	"helpdesk": "helpdesk", "shop": "shop", "website": "website", "assets": "devices",
	"hr": "people", "identity": "people", "directory": "people",
}

// BuiltIn says the ready-made task with the key is no file: it does what a task file cannot say.
func BuiltIn(key string) bool {
	return key == RecipeJoining || key == RecipeAdmins || key == RecipeUpToDate
}

// SectionFamily is the family of the report section a task makes: the task's family, else
// the one its module's category suggests, else "".
func SectionFamily(t Task, m *Module) string {
	if t.Family != "" && t.Family != "reports" {
		return t.Family
	}
	if m != nil {
		return categoryFamilies[strings.ToLower(m.Category)]
	}
	return ""
}

// joiningKey is the first key of the task that needs JoiningLanguage, or "".
func (t Task) joiningKey() string {
	switch {
	case t.Recipe == RecipeJoining:
		return "the recipe " + RecipeJoining
	case t.SignIn != "":
		return "sign_in"
	case slices.ContainsFunc(t.Inputs, func(in TaskInput) bool { return in.Type == NewPassword }):
		return "an input of type " + NewPassword
	}
	for _, s := range t.Steps {
		switch {
		case s.Admin:
			return "a step's admin"
		case s.Taken != "":
			return "a step's taken"
		}
	}
	return ""
}

// newAdminGroups matches an expression that reads the groups that give the colleague, the input with
// the key, administrator rights.
func newAdminGroups(colleague string) *regexp.Regexp {
	return regexp.MustCompile(`\bnew_admin_groups\b|\b` + regexp.QuoteMeta(colleague) + `\b["'\]\s]*(?:\.\s*|\[\s*["'])admin_groups\b`)
}

func (t Task) needsTasksLanguage() bool {
	return len(t.Inputs) > 0 || len(t.Steps) > 0 || t.Recipe != "" || t.Family != "" || t.Description != ""
}

var stepRef = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.])steps\.([A-Za-z0-9_]+)`)

func checkTasks(m Module) error {
	if len(m.Tasks) > MaxTasks {
		return fmt.Errorf("the module has %d tasks, and at most %d are allowed", len(m.Tasks), MaxTasks)
	}
	// does is the task for each word, and only the words that a task has in its for.
	seen, does, only := map[string]bool{}, map[string]string{}, map[string]bool{}
	for i, t := range m.Tasks {
		for _, w := range WordsOf(t) {
			named := slices.Contains(t.For, w)
			if by, ok := does[w]; ok && by != t.Key && (named || only[w]) {
				return fmt.Errorf("tasks %q and %q are both for %q: a system has one task for a word", by, t.Key, w)
			}
			does[w], only[w] = t.Key, named
		}
		switch {
		case t.Key == "":
			return fmt.Errorf("task %d has no key", i+1)
		case !taskKey.MatchString(t.Key):
			return fmt.Errorf("task %q: a key is lower-case letters, digits and _", t.Key)
		case seen[t.Key]:
			return fmt.Errorf("task %q is there twice", t.Key)
		case t.Title == "":
			return fmt.Errorf("task %q has no title", t.Key)
		case utf8.RuneCountInString(t.Title) > MaxTaskTitle:
			return fmt.Errorf("task %q: the title is longer than %d characters", t.Key, MaxTaskTitle)
		case utf8.RuneCountInString(t.Description) > MaxTaskDescription:
			return fmt.Errorf("task %q: the description is longer than %d characters", t.Key, MaxTaskDescription)
		case t.Request == "" && len(t.Steps) == 0:
			return fmt.Errorf("task %q has no request and no steps", t.Key)
		case utf8.RuneCountInString(t.Request) > MaxTaskRequest:
			return fmt.Errorf("task %q: the request is longer than %d characters", t.Key, MaxTaskRequest)
		case t.Family != "" && !IsWord(t.Family):
			return fmt.Errorf("task %q: the family is a word such as %s", t.Key, strings.Join(TaskFamilies, ", "))
		}
		for _, f := range t.Fits {
			if !slices.Contains(AccountStates, f) {
				return fmt.Errorf("task %q: fits names one of %s", t.Key, strings.Join(AccountStates, ", "))
			}
		}
		seen[t.Key] = true
		if rest := strings.ReplaceAll(t.Request, TaskPlaceholder, ""); strings.ContainsAny(rest, "{}") {
			return fmt.Errorf("task %q: the only placeholder a request may use is %s", t.Key, TaskPlaceholder)
		}
		for _, a := range t.Actions {
			if _, ok := m.Actions[a]; !ok {
				return fmt.Errorf("task %q: the module has no action %q", t.Key, a)
			}
		}
		if t.Recipe != "" {
			switch {
			case Recipe(t.Recipe) == nil, t.Recipe == RecipeAdmins, t.Recipe == RecipeUpToDate:
				return fmt.Errorf("task %q: there is no recipe %q", t.Key, t.Recipe)
			case len(t.Inputs) > 0:
				return fmt.Errorf("task %q joins the recipe %q, so it takes the recipe's inputs and declares none of its own", t.Key, t.Recipe)
			case len(t.Steps) == 0:
				return fmt.Errorf("task %q joins the recipe %q and has no steps", t.Key, t.Recipe)
			}
		}
		switch {
		case t.Starts != "":
			return fmt.Errorf("task %q: only a recipe has starts", t.Key)
		case t.SignIn != "" && t.Recipe != RecipeJoining:
			return fmt.Errorf("task %q: only a task that joins the recipe %s has sign_in", t.Key, RecipeJoining)
		case slices.ContainsFunc(t.Inputs, func(in TaskInput) bool { return in.AdminApart }):
			return fmt.Errorf("task %q: only a recipe's input has admin_apart", t.Key)
		}
		if err := checkInputs(fmt.Sprintf("task %q", t.Key), t.Inputs); err != nil {
			return err
		}
		if err := checkLike(fmt.Sprintf("task %q", t.Key), t.Inputs); err != nil {
			return err
		}
		if err := checkJob(t); err != nil {
			return err
		}
		if err := checkFor(t); err != nil {
			return err
		}
		if err := checkSteps(m, t); err != nil {
			return err
		}
	}
	return nil
}

func checkInputs(where string, inputs []TaskInput) error {
	if len(inputs) > MaxTaskInputs {
		return fmt.Errorf("%s has %d inputs, and at most %d are allowed", where, len(inputs), MaxTaskInputs)
	}
	seen := map[string]bool{}
	for i, in := range inputs {
		switch {
		case in.Key == "":
			return fmt.Errorf("%s: input %d has no key", where, i+1)
		case !taskKey.MatchString(in.Key):
			return fmt.Errorf("%s: input %q: a key is lower-case letters, digits and _", where, in.Key)
		case seen[in.Key]:
			return fmt.Errorf("%s: input %q is there twice", where, in.Key)
		case in.Label == "":
			return fmt.Errorf("%s: input %q has no label", where, in.Key)
		case !slices.Contains(InputTypes, in.Type) && !IsIndexKind(in.Type):
			return fmt.Errorf("%s: input %q: unknown type %q: the types are %s, or a kind from the index (%s)",
				where, in.Key, in.Type, strings.Join(InputTypes, ", "), strings.Join(IndexKinds, ", "))
		case in.Type == "choice" && len(in.Options) == 0:
			return fmt.Errorf("%s: input %q is a choice and has no options", where, in.Key)
		}
		if in.Type == "period" {
			for _, o := range in.Options {
				if !slices.Contains(PeriodOptions, o.Value) {
					return fmt.Errorf("%s: input %q: a period offers %s", where, in.Key, strings.Join(PeriodOptions, ", "))
				}
			}
		}
		seen[in.Key] = true
	}
	return nil
}

var inputWord = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.])input\b`)

// ReadsInput says a step's expression reads the task's input with the key, as input.key,
// input["key"] or get(input, 'key').
func ReadsInput(expr, key string) bool {
	if !inputWord.MatchString(expr) {
		return false
	}
	k := regexp.QuoteMeta(key)
	return regexp.MustCompile(`(?:^|[^A-Za-z0-9_.])input\s*\.\s*` + k + `(?:[^A-Za-z0-9_]|$)|["']` + k + `(?:["'.\[])`).MatchString(expr)
}

var (
	quotedText = regexp.MustCompile(`'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"`)
	signsCall  = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.])signs\s*\(`)
	nowWord    = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.])now\b`)
)

// ReadsNow says a step's expression reads the time, now.
func ReadsNow(expr string) bool {
	return nowWord.MatchString(quotedText.ReplaceAllString(expr, "''"))
}

// ReadsSigns says a step's expression calls signs, for the signs of a spam sign-up.
func ReadsSigns(expr string) bool {
	return signsCall.MatchString(quotedText.ReplaceAllString(expr, "''"))
}

func checkSteps(m Module, t Task) error {
	if len(t.Steps) > MaxTaskSteps {
		return fmt.Errorf("task %q has %d steps, and at most %d are allowed", t.Key, len(t.Steps), MaxTaskSteps)
	}
	inputs := t.Inputs
	if r := Recipe(t.Recipe); r != nil {
		inputs = r.Inputs
	}
	_, colleague, compares := Like(inputs)
	report := t.Recipe == RecipeReport || slices.Contains(t.For, RecipeReport)
	earlier := map[string]bool{}
	for i, s := range t.Steps {
		where := fmt.Sprintf("task %q: step %q", t.Key, s.Key)
		switch {
		case s.Key == "":
			return fmt.Errorf("task %q: step %d has no key", t.Key, i+1)
		case !taskKey.MatchString(s.Key):
			return fmt.Errorf("%s: a key is lower-case letters, digits and _", where)
		case earlier[s.Key]:
			return fmt.Errorf("%s is there twice", where)
		case s.Title == "":
			return fmt.Errorf("%s has no title", where)
		case utf8.RuneCountInString(s.Title) > MaxTaskTitle:
			return fmt.Errorf("%s: the title is longer than %d characters", where, MaxTaskTitle)
		case s.WaitDays < 0 || s.WaitDays > MaxWaitDays:
			return fmt.Errorf("%s: wait_days is 1 to %d", where, MaxWaitDays)
		case s.Off && !s.Optional:
			return fmt.Errorf("%s is off by default, so make it optional too", where)
		case s.Admin && !s.Off:
			return fmt.Errorf("%s gives administrator rights, so it starts off: add \"optional\": true and \"off\": true", where)
		}
		a := m.Actions[s.Action]
		if a == nil {
			return fmt.Errorf("%s: the module has no action %q", where, s.Action)
		}
		changes := !a.ReadOnly
		switch {
		case s.Taken != "" && changes:
			return fmt.Errorf("%s changes something: only a step that reads has taken", where)
		case s.Admin && !changes:
			return fmt.Errorf("%s only reads, so it gives no administrator rights", where)
		}
		if compares && changes && !s.Admin {
			gives := newAdminGroups(colleague)
			for at, e := range s.Exprs() {
				if gives.MatchString(e) {
					return fmt.Errorf("%s: %s reads the colleague's administrator groups, so the step gives administrator rights: add \"admin\": true, \"optional\": true and \"off\": true", where, at)
				}
			}
		}
		for at, e := range s.Exprs() {
			for _, in := range inputs {
				if in.Type != NewPassword || !ReadsInput(e, in.Key) {
					continue
				}
				if !strings.HasPrefix(at, "input.") || strings.TrimSpace(e) != "input."+in.Key {
					return fmt.Errorf("%s: %s: a password incentru makes may only be passed on as it is, as input.%s", where, at, in.Key)
				}
			}
		}
		for at, e := range s.Exprs() {
			for _, ref := range stepRef.FindAllStringSubmatch(e, -1) {
				if !earlier[ref[1]] {
					return fmt.Errorf("%s: %s names steps.%s: %w", where, at, ref[1], NotEarlierError(ref[1]))
				}
			}
		}
		if s.Show != nil {
			switch {
			case changes:
				return fmt.Errorf("%s changes something, so it shows nothing: only a step that reads has show", where)
			case s.Show.Label == "":
				return fmt.Errorf("%s: show has no label", where)
			case (s.Show.Value == "") == (s.Show.Rows == ""):
				return fmt.Errorf("%s: show has a value or rows, one of them", where)
			case s.Show.Rows != "" && len(s.Show.Columns) == 0:
				return fmt.Errorf("%s: show has rows and no columns", where)
			}
			for _, c := range s.Show.Columns {
				if c.Label == "" || c.Value == "" {
					return fmt.Errorf("%s: every column of show needs a label and a value", where)
				}
			}
		}
		if report && changes {
			return fmt.Errorf("%s changes something, and a report only reads", where)
		}
		if s.Undo != nil {
			u := m.Actions[s.Undo.Action]
			switch {
			case !changes:
				return fmt.Errorf("%s only reads, so there is nothing to undo", where)
			case a.Undo.Never:
				return fmt.Errorf("%s has an undo, and its action %q says it cannot be undone", where, s.Action)
			case u == nil:
				return fmt.Errorf("%s: the module has no action %q to undo it", where, s.Undo.Action)
			case u.ReadOnly:
				return fmt.Errorf("%s: the action %q only reads, so it cannot undo the step", where, s.Undo.Action)
			}
		}
		earlier[s.Key] = true
	}
	return nil
}
