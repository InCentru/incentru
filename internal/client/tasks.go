// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"

	"github.com/InCentru/incentru/internal/approval"
)

// TaskOps are what the Client asks of the tasks that run without an AI tool: ready-made tasks,
// a system's own tasks, and any one action of a connection.
type TaskOps interface {
	// Tasks lists the tasks, of one system when system is not "".
	Tasks(ctx context.Context, system string) ([]TaskSummary, error)
	// StepWords lists the words a step can run on every system that can.
	StepWords(ctx context.Context) ([]TaskSummary, error)
	// Actions lists every action a person can run by itself, of one system when system is not "".
	Actions(ctx context.Context, system string) ([]ActionSummary, error)
	// TaskForm is what the person fills in and chooses before task id runs.
	TaskForm(ctx context.Context, id string) (TaskForm, error)
	// PreviewTask works out every change the task makes with the person's choices, and changes
	// nothing. A task that only reads returns its results.
	PreviewTask(ctx context.Context, id string, req TaskRequest) (TaskPlan, error)
	// RunTask runs a previewed plan exactly as shown: now, or at at when it is later. overBrake says
	// the person saw that it changes more than its rules allow, and wants it all the same.
	RunTask(ctx context.Context, plan string, at time.Time, overBrake bool) (TaskRun, error)
	// SuggestTask works out a login and an address for the new person in the inputs, for a form
	// that suggests them, and says where those the person typed are taken.
	SuggestTask(ctx context.Context, id string, inputs map[string]any) (TaskSuggestion, error)
	// WithinTask is what the thing picked for an input is inside: the value for the input that its
	// Within names, a picked thing or a text, or nil when that is not known.
	WithinTask(ctx context.Context, id, input string, value any) (any, error)
	// TaskPasswords gives the first passwords the run made, once: they are gone after it.
	TaskPasswords(ctx context.Context, id string) ([]TaskPassword, error)
	// TaskRuns are the recent and scheduled runs, newest first.
	TaskRuns(ctx context.Context) ([]TaskRun, error)
	TaskRun(ctx context.Context, id string) (TaskRun, error)
	// UndoTaskRun takes back the run's steps named in steps, or all that can be undone; with
	// preview set it only shows what each undo does.
	UndoTaskRun(ctx context.Context, id string, steps []string, preview bool) (TaskUndo, error)
	ThingOps
	// CancelTaskRun stops a scheduled run, or the steps a run still waits to run.
	CancelTaskRun(ctx context.Context, id string) (TaskRun, error)
}

// TaskSummary is one task in the list.
type TaskSummary struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Family      string   `json:"family,omitempty"`
	FamilyTitle string   `json:"family_title,omitempty"`
	Systems     []string `json:"systems"`
	// Joins is the ready-made task a system's task is part of.
	Joins string `json:"joins,omitempty"`
	// Changes says a step changes something; Report that every step only reads.
	Changes bool `json:"changes"`
	Report  bool `json:"report"`
	Steps   int  `json:"steps"`
	// Picks are the index kinds the task's inputs pick, in order, each once: a task with
	// "person" fits a person's page.
	Picks []string `json:"picks,omitempty"`
	// Fits are the states of an account the task is for, such as "off".
	Fits []string `json:"fits,omitempty"`
	// ForList says the task can run for every row of a spreadsheet (POST /api/lists/read).
	ForList bool `json:"for_list,omitempty"`
	// Many is the input that several people can fill in at once, or empty when the task is for
	// one person at a time.
	Many string `json:"many,omitempty"`
	// Own says a person made the task, and File that it is written in a file. Problem says why
	// it cannot run here.
	Own     bool   `json:"own,omitempty"`
	File    bool   `json:"file,omitempty"`
	Problem string `json:"problem,omitempty"`
	// Written says an AI tool wrote the task, and nobody saved it as their own yet.
	Written bool `json:"written,omitempty"`
	// Alone says the task cannot be a step of a task a person makes.
	Alone bool `json:"alone,omitempty"`
	// Every is, for a task of one system, the id of the task that does the same on several
	// systems at once, when there is one. Several says the task is one of those.
	Every string `json:"every,omitempty"`
	// Same is equal for the same task on each system of a kind, and for the tasks that do the
	// same job, which SameTitle names.
	Same      string `json:"same,omitempty"`
	SameTitle string `json:"same_title,omitempty"`
	Several   bool   `json:"several,omitempty"`
	// Job is the job the task does, such as "set_password".
	Job string `json:"job,omitempty"`
	// PartOf is the id of the ready-made task that does all this task does, and more.
	PartOf string `json:"part_of,omitempty"`
}

// ActionSummary is one action of a system in the list of all it can do.
type ActionSummary struct {
	// ID is the action's task id, for TaskForm and PreviewTask.
	ID          string `json:"id"`
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	System      string `json:"system"`
	Connector   string `json:"connector"`
	// About is what the action is about, or empty when nothing says.
	About ActionAbout `json:"about"`
	// Changes says it changes something; otherwise it only reads.
	Changes bool `json:"changes"`
	// Expert says it asks for something only a specialist knows, such as a query.
	Expert bool `json:"expert,omitempty"`
	// AlwaysApprove says every change it makes waits for the person's approval.
	AlwaysApprove bool `json:"always_approve,omitempty"`
	// Blocked says it changes something and this computer may only look.
	Blocked bool `json:"blocked,omitempty"`
	// Own says the user added it; incentru has not checked it.
	Own bool `json:"own,omitempty"`
	// Picks are the inputs that take a person or a thing.
	Picks []ActionPick `json:"picks,omitempty"`
}

// ActionAbout is a kind of thing: Key tells the kinds of a system apart, and Label names one.
type ActionAbout struct {
	Key   string `json:"key"`
	Kind  string `json:"kind,omitempty"`
	Label string `json:"label"`
}

// ActionPick is an input of an action that takes a person or a thing of one of Kinds, from the
// system's list with the label List when it is set.
type ActionPick struct {
	Key   string   `json:"key"`
	Kinds []string `json:"kinds"`
	List  string   `json:"list,omitempty"`
}

// TaskForm is a task's inputs and steps.
type TaskForm struct {
	TaskSummary
	Inputs []TaskInput `json:"inputs"`
	// StepsBySystem are the steps on each system.
	StepsBySystem []TaskFormSystem `json:"steps_by_system"`
	// Routines are the starts this saved task suggests.
	Routines []ReadyRoutine `json:"routines,omitempty"`
	// CanSchedule says the task can run at a later time.
	CanSchedule bool `json:"can_schedule"`
	// Suggests says SuggestTask answers for this task: a login and an address.
	Suggests bool `json:"suggests,omitempty"`
	// Starts is the key of the date input that says which day the task runs.
	Starts string `json:"starts,omitempty"`
	// Outputs are what a single action gives, for a later step of an own task to use.
	Outputs []TaskOutput `json:"outputs,omitempty"`
	// Choose says nothing is chosen for the person: the task runs only on the systems they tick.
	Choose bool `json:"choose,omitempty"`
	// Lists are the tasks of single systems that do the same for every row of a spreadsheet.
	Lists []TaskList `json:"lists,omitempty"`
	// Look says all a task an AI tool wrote does.
	Look *OwnTaskLook `json:"look,omitempty"`
	// Tables are the tables the task reads before its first step, Through says it goes through a list,
	// and FailedLast is how many of its things did not work the last time.
	Tables     []TaskTable `json:"tables,omitempty"`
	Through    bool        `json:"through,omitempty"`
	FailedLast int         `json:"failed_last,omitempty"`
	// PickOne says one thing can be chosen by the value that names it.
	PickOne bool `json:"pick_one,omitempty"`
}

// TaskList is a task that can run for every row of a spreadsheet, and its system.
type TaskList struct {
	ID     string `json:"id"`
	System string `json:"system"`
}

// TaskOutput is a value an action gives. Many says there can be several: List is where the list
// they are in stands, and ListLabel and Field name the list and the value in it.
type TaskOutput struct {
	Path      string `json:"path"`
	Label     string `json:"label"`
	Many      bool   `json:"many,omitempty"`
	List      string `json:"list,omitempty"`
	ListLabel string `json:"list_label,omitempty"`
	Field     string `json:"field,omitempty"`
	// YesNo says the value is yes or no. Fact is the input of the action that has to ask for the
	// value by its name, the last one in Path.
	YesNo bool   `json:"yes_no,omitempty"`
	Fact  string `json:"fact,omitempty"`
}

// TaskSuggestion is a login and an address nobody has yet, "" when nothing can be suggested.
type TaskSuggestion struct {
	Login string `json:"login"`
	Email string `json:"email"`
	// Taken says where the login or the address the person typed is in use.
	Taken []TaskTaken `json:"taken,omitempty"`
	// Missing are the systems where the colleague has no account.
	Missing []string `json:"missing,omitempty"`
}

// TaskTaken is an input, login or email, whose value is in use in a system.
type TaskTaken struct {
	Input  string `json:"input"`
	System string `json:"system"`
}

// TaskPassword is a first password a run made on a system, for the person to pass on.
type TaskPassword struct {
	System   string `json:"system"`
	Login    string `json:"login"`
	Password string `json:"password"`
	// Change says the system asks for another at the first sign-in.
	Change bool `json:"change"`
}

// TaskWelcome is a short text for the new person: their accounts, never a password.
type TaskWelcome struct {
	Subject string `json:"subject"`
	Text    string `json:"text"`
	// Send is the task that sends an email, with the inputs to, subject and body, or "".
	Send string `json:"send,omitempty"`
}

// TaskInput is one field of a task's form.
type TaskInput struct {
	Key      string       `json:"key"`
	Label    string       `json:"label"`
	Help     string       `json:"help,omitempty"`
	Type     string       `json:"type"`
	Required bool         `json:"required"`
	Default  any          `json:"default,omitempty"`
	Options  []TaskOption `json:"options,omitempty"`
	// Pick is the kind the field picks from the index (GET /api/find?kinds=), or "".
	Pick string `json:"pick,omitempty"`
	// Kinds are all the kinds an action's field picks from, and List the label of the system's
	// list to pick from, as Find shows it. Many says it takes several.
	Kinds []string `json:"kinds,omitempty"`
	List  string   `json:"list,omitempty"`
	Many  bool     `json:"many,omitempty"`
	// Within is the key of the input that holds what the picked thing is inside, such as the
	// repository of an issue (POST /api/tasks/{id}/within).
	Within string `json:"within,omitempty"`
	// System is the one system to pick from, or "" when any will do.
	System string `json:"system,omitempty"`
	// Stages are the steps of an own task the answer goes to, each turned on or off as
	// "@<stage>" when it is optional. With all of them left out, it is not needed.
	Stages []string `json:"stages,omitempty"`
	// More says the field belongs under "More options".
	More bool `json:"more,omitempty"`
	// Query is the grammar of a detail, when it has one of its own.
	Query string `json:"query,omitempty"`
}

// TaskOption is one choice of a task input.
type TaskOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// TaskFormSystem is a task's steps on one system.
type TaskFormSystem struct {
	System string         `json:"system"`
	Steps  []TaskFormStep `json:"steps"`
	// Stage is the step of an own task these are part of, turned on or off as "@<stage>" when
	// it is optional.
	Stage         string `json:"stage,omitempty"`
	StageTitle    string `json:"stage_title,omitempty"`
	StageOptional bool   `json:"stage_optional,omitempty"`
	StageOn       bool   `json:"stage_on,omitempty"`
}

// TaskFormStep is one step a person may turn on or off when it is optional.
type TaskFormStep struct {
	// ID is "<system>/<step>": the key of the request's steps.
	ID       string `json:"id"`
	Title    string `json:"title"`
	Optional bool   `json:"optional"`
	On       bool   `json:"on"`
	Changes  bool   `json:"changes"`
	// Own says the user added the step's action; incentru has not checked it.
	Own bool `json:"own,omitempty"`
	// Admin says it gives administrator rights, which is chosen each time the task runs.
	Admin bool `json:"admin,omitempty"`
	// Undo is "yes" when the step can be undone, "no" when it cannot, "" when not known.
	Undo     string `json:"undo,omitempty"`
	WaitDays int    `json:"wait_days,omitempty"`
	// Needs are the optional inputs that pick a person or a thing the step is about: without
	// them it does not run.
	Needs []string `json:"needs,omitempty"`
}

// TaskRequest is what the person filled in and chose. Steps and Systems turn steps and systems
// on or off by id and name; the others keep their defaults.
type TaskRequest struct {
	Inputs  map[string]any  `json:"inputs"`
	Steps   map[string]bool `json:"steps,omitempty"`
	Systems map[string]bool `json:"systems,omitempty"`
	// Each are the people the task runs for, for a task that takes several at once.
	Each []TaskFor `json:"each,omitempty"`
	// Only, when given, are the names of the only systems the task runs on: one added in the
	// meantime is out. Client is the id of the client whose systems it runs on.
	Only   []string `json:"only,omitzero"`
	Client string   `json:"client,omitempty"`
	// Tables are the rows given for the task's tables, by their keys, and Pick takes only some of the
	// things its lists have.
	Tables map[string]TaskTableGiven `json:"tables,omitempty"`
	Pick   *TaskPick                 `json:"pick,omitempty"`
}

// TaskTableGiven is what ReadTable read for a table, with the table's column for each of its columns, or
// "" for one that is not used.
type TaskTableGiven struct {
	Draft string            `json:"draft"`
	Match map[string]string `json:"match,omitempty"`
}

// TaskPick takes the first things only, those that did not work the last time, or those named.
type TaskPick struct {
	First      int  `json:"first,omitempty"`
	FailedLast bool `json:"failed_last,omitempty"`
	// IDs name the things, as in the column that names a row or that two lists are matched by.
	IDs []string `json:"ids,omitempty"`
}

// TaskFor is one of several people a task runs for. Systems limits it to these systems; without
// it the task runs in each system they have an account in.
type TaskFor struct {
	Person  any      `json:"person"`
	Systems []string `json:"systems,omitempty"`
}

// TaskPlan is a task worked out before it runs.
type TaskPlan struct {
	// Checking is set while a long check goes on, and the rest is then empty: GET
	// /api/checks/{key} gives the plan when it is there.
	Checking *TaskChecking `json:"checking,omitempty"`

	ID    string `json:"id"`
	Task  string `json:"task"`
	Title string `json:"title"`
	// Summary is "5 changes in 3 systems".
	Summary string           `json:"summary"`
	Changes int              `json:"changes"`
	Report  bool             `json:"report"`
	Expires time.Time        `json:"expires"`
	Systems []TaskSystemView `json:"systems"`
	// Blocked says why some steps cannot run on this computer; the plan cannot run then.
	Blocked []string `json:"blocked,omitempty"`
	// Brake says the plan changes more than the task's rules allow, and how much: it then runs only
	// with over_brake.
	Brake string `json:"brake,omitempty"`
	// Over is the rule in Brake with its numbers.
	Over *BrakeOver `json:"over,omitempty"`
	// Cut says which steps go through only the first items of a longer list.
	Cut []string `json:"cut,omitempty"`
	// NotKnown says how many things were left out because a fact about them is not known.
	NotKnown []string `json:"not_known,omitempty"`
	// Questions says how many questions the task asked which model while it was checked.
	Questions string      `json:"questions,omitempty"`
	Results   []TaskShown `json:"results,omitempty"`
	// Page is the report's page, for a report with a period: figures compared with the period
	// before.
	Page *ReportPage `json:"page,omitempty"`
	// At is when the plan runs, when an input names a day still to come.
	At time.Time `json:"at,omitzero"`
}

// TaskSystemView is a plan's or a run's steps on one system.
type TaskSystemView struct {
	// For is who the steps are for, in a task for several people.
	For    *TaskPerson `json:"for,omitempty"`
	System string      `json:"system"`
	// LeftOut says why the task does not run on this system.
	LeftOut string         `json:"left_out,omitempty"`
	Off     bool           `json:"off,omitempty"`
	Steps   []TaskStepView `json:"steps"`
	// Stage is the step of an own task these are part of. Details say what a step that is worked
	// out when it runs is given, and where that comes from.
	Stage         string   `json:"stage,omitempty"`
	StageTitle    string   `json:"stage_title,omitempty"`
	StageOptional bool     `json:"stage_optional,omitempty"`
	Details       []string `json:"details,omitempty"`
	// Things is set on a step of an own task that runs several steps for each thing in a list. It
	// has no steps here: GET /api/run-things/{id} has its things.
	Things *ThingsSum `json:"things,omitempty"`
}

// TaskStepView is one step of a plan or a run.
type TaskStepView struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	State    string `json:"state,omitempty"`
	Changes  bool   `json:"changes"`
	Optional bool   `json:"optional"`
	On       bool   `json:"on"`
	// Own says the user added the step's action; incentru has not checked it.
	Own bool `json:"own,omitempty"`
	// Later says the step's changes are worked out when it runs.
	Later bool `json:"later,omitempty"`
	// Names are what a later step goes through, such as the groups it adds someone to.
	Names []string `json:"names,omitempty"`
	// Does are the changes a later step is known to make, one sentence each.
	Does []string `json:"does,omitempty"`
	// Left names the administrator rights a step that is off leaves out.
	Left     []string       `json:"left,omitempty"`
	Skipped  bool           `json:"skipped,omitempty"`
	Blocked  string         `json:"blocked,omitempty"`
	Undo     string         `json:"undo,omitempty"`
	WaitDays int            `json:"wait_days,omitempty"`
	Items    []TaskItemView `json:"items"`
	CanUndo  bool           `json:"can_undo"`
}

// TaskItemView is one run of a step: the step, or one item of a step that runs for each.
type TaskItemView struct {
	ID       string            `json:"id"`
	State    string            `json:"state,omitempty"`
	Preview  *approval.Preview `json:"preview,omitempty"`
	Problems []string          `json:"problems,omitempty"`
	Message  string            `json:"message,omitempty"`
	// Detail is the technical text behind Problems and Message, or "".
	Detail  string     `json:"detail,omitempty"`
	Shown   *TaskShown `json:"shown,omitempty"`
	Due     time.Time  `json:"due,omitzero"`
	CanUndo bool       `json:"can_undo"`
	// Same says it already is so: the change is not counted and not made.
	Same bool `json:"same,omitempty"`
	// Unchanged is set when it was already so, and nothing changed.
	Unchanged bool `json:"unchanged,omitempty"`
}

// TaskShown is what a step that reads shows: one value, or a table.
type TaskShown struct {
	Says    []string   `json:"says,omitempty"`
	Label   string     `json:"label"`
	Value   string     `json:"value,omitempty"`
	Columns []string   `json:"columns,omitempty"`
	Rows    [][]string `json:"rows,omitempty"`
	More    int        `json:"more,omitempty"`
	// Cut says Rows are the first of a longer list that nobody counted.
	Cut bool `json:"cut,omitempty"`
	// Links are the rows' people and things, one per row: "person/<id>", "thing/<ref>" or "".
	Links []string `json:"links,omitempty"`
	// Parts are the lists a thing holds, each a table of its own.
	Parts []TaskShown `json:"parts,omitempty"`
}

// TaskRun is a run of a task.
type TaskRun struct {
	ID    string `json:"id"`
	Task  string `json:"task"`
	Title string `json:"title"`
	State string `json:"state"`
	// Failed says a step failed, also while the state is still "waiting" for other steps.
	Failed  bool   `json:"failed,omitempty"`
	Summary string `json:"summary"`
	// Held says how many messages the run left for the person's OK.
	Held string `json:"held,omitempty"`
	// WaitsFor names who has to give their OK before the run starts, while its state is "asked".
	WaitsFor string `json:"waits_for,omitempty"`
	// Why says why the run is paused, and CanStop that it can stop between two things of a list.
	Why     string `json:"why,omitempty"`
	CanStop bool   `json:"can_stop,omitempty"`
	// By is who started it: the Client, or an AI tool's name.
	By string `json:"by"`
	// ByKind is who started it in one word: "you", "ai" (an AI tool) or "routine".
	ByKind string `json:"by_kind"`
	// Session is the AI session that started it, when one did.
	Session  string           `json:"session,omitempty"`
	At       time.Time        `json:"at,omitzero"`
	Started  time.Time        `json:"started,omitzero"`
	Finished time.Time        `json:"finished,omitzero"`
	Late     bool             `json:"late,omitempty"`
	Systems  []TaskSystemView `json:"systems"`
	// Cut says which steps go through only the first items of a longer list.
	Cut []string `json:"cut,omitempty"`
	// NotKnown says how many things were left out because a fact about them is not known.
	NotKnown []string `json:"not_known,omitempty"`
	// Questions says how many questions the task asked which model while it was checked.
	Questions string      `json:"questions,omitempty"`
	Results   []TaskShown `json:"results,omitempty"`
	CanUndo   bool        `json:"can_undo"`
	// About are the people and things the run was given.
	About []TaskAbout `json:"about,omitempty"`
	// Passwords says what became of the first passwords the run made: "ready" to be shown once
	// (POST /api/runs/{id}/passwords), "shown", or "gone"; "" when it made none.
	Passwords string `json:"passwords,omitempty"`
	// List is set, with the numbers of its rows, on a task that ran for a list. It has no systems
	// and steps here: GET /api/lists/{id} has its rows.
	List *ListCounts `json:"list,omitempty"`
	// Welcome is a text for the person the run made accounts for.
	Welcome *TaskWelcome `json:"welcome,omitempty"`
}

// TaskPerson is one of the people a task runs for. N is their place in the task, from 1.
type TaskPerson struct {
	N    int    `json:"n"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

// TaskAbout is a person or a thing a run was given. A person is known by ID; a thing by ID and
// System.
type TaskAbout struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	System string `json:"system,omitempty"`
	Title  string `json:"title,omitempty"`
}

// TaskUndo is what an undo did, or would do.
type TaskUndo struct {
	Steps []TaskUndoStep `json:"steps"`
	// Stays are the changes the undo leaves in place, because nothing undoes them.
	Stays []TaskUndoStep `json:"stays,omitempty"`
	Run   TaskRun        `json:"run"`
}

// TaskUndoStep is one step an undo takes back.
type TaskUndoStep struct {
	For     *TaskPerson       `json:"for,omitempty"`
	ID      string            `json:"id"`
	System  string            `json:"system"`
	Title   string            `json:"title"`
	Preview *approval.Preview `json:"preview,omitempty"`
	OK      bool              `json:"ok"`
	Message string            `json:"message,omitempty"`
	// Detail is the technical text behind Message, or "".
	Detail string `json:"detail,omitempty"`
}

func (s *Server) taskRoutes(mux *http.ServeMux) {
	s.tableRoutes(mux)
	mux.HandleFunc("GET /api/tasks", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]TaskSummary, error) {
			q := r.URL.Query()
			list, err := s.ops.Tasks(r.Context(), q.Get("system"))
			if err == nil && q.Get("system") == "" && q.Get("steps") == "1" {
				words, err := s.ops.StepWords(r.Context())
				return append(words, list...), err
			}
			return list, err
		}))
	})
	mux.HandleFunc("GET /api/actions", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]ActionSummary, error) { return s.ops.Actions(r.Context(), r.URL.Query().Get("system")) }))
	})
	mux.HandleFunc("GET /api/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (TaskForm, error) { return s.ops.TaskForm(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("GET /api/connections/{name}/actions/{action}", func(w http.ResponseWriter, r *http.Request) {
		id := "action:" + r.PathValue("name") + ":" + r.PathValue("action")
		answer(w, s, call(func() (TaskForm, error) { return s.ops.TaskForm(r.Context(), id) }))
	})
	mux.HandleFunc("POST /api/tasks/{id}/preview", func(w http.ResponseWriter, r *http.Request) {
		var in TaskRequest
		if !decode(w, r, &in) {
			return
		}
		if len(in.Each) > 0 {
			// Working out the changes for many people takes longer than any other answer.
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
		}
		answer(w, s, call(func() (TaskPlan, error) { return s.ops.PreviewTask(r.Context(), r.PathValue("id"), in) }))
	})
	mux.HandleFunc("POST /api/tasks/{id}/suggest", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Inputs map[string]any `json:"inputs"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (TaskSuggestion, error) { return s.ops.SuggestTask(r.Context(), r.PathValue("id"), in.Inputs) }))
	})
	mux.HandleFunc("POST /api/tasks/{id}/within", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Input string `json:"input"`
			Value any    `json:"value"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (map[string]any, error) {
			v, err := s.ops.WithinTask(r.Context(), r.PathValue("id"), in.Input, in.Value)
			return map[string]any{"value": v}, err
		}))
	})
	mux.HandleFunc("POST /api/runs/{id}/passwords", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]TaskPassword, error) { return s.ops.TaskPasswords(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("POST /api/tasks/run", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Plan      string    `json:"plan"`
			At        time.Time `json:"at"`
			OverBrake bool      `json:"over_brake"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (TaskRun, error) { return s.ops.RunTask(r.Context(), in.Plan, in.At, in.OverBrake) }))
	})
	mux.HandleFunc("GET /api/runs", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]TaskRun, error) { return s.ops.TaskRuns(r.Context()) }))
	})
	mux.HandleFunc("GET /api/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (TaskRun, error) { return s.ops.TaskRun(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("POST /api/runs/{id}/undo", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Steps   []string `json:"steps"`
			Preview bool     `json:"preview"`
			UndoThings
		}
		if r.ContentLength != 0 && !decode(w, r, &in) {
			return
		}
		if in.Of != "" {
			answer(w, s, call(func() (TaskUndo, error) {
				run, err := s.ops.UndoThings(r.Context(), r.PathValue("id"), in.UndoThings)
				return TaskUndo{Steps: []TaskUndoStep{}, Run: run}, err
			}))
			return
		}
		answer(w, s, call(func() (TaskUndo, error) {
			return s.ops.UndoTaskRun(r.Context(), r.PathValue("id"), in.Steps, in.Preview)
		}))
	})
	s.thingRoutes(mux)
	mux.HandleFunc("DELETE /api/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (TaskRun, error) { return s.ops.CancelTaskRun(r.Context(), r.PathValue("id")) }))
	})
}
