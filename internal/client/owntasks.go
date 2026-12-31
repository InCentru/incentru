// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"time"

	"github.com/InCentru/incentru/contract"
)

// OwnTaskOps are what the Client asks of the tasks people make themselves.
type OwnTaskOps interface {
	MessageOps
	// ReadyTask opens a ready-made file on the person's systems without saving it.
	ReadyTask(ctx context.Context, key string) (OwnTaskLook, error)
	OwnTask(ctx context.Context, id string) (OwnTask, error)
	// SaveOwnTask keeps a task, new when id is "". A system of the task may be given by its name
	// alone. written is the id of the task an AI tool wrote that it was made of, or "". messages, when set,
	// is the Messages of the task that was changed: it is refused when they are others now.
	SaveOwnTask(ctx context.Context, id, written string, t contract.OwnTask, messages *string) (OwnTask, error)
	DeleteOwnTask(ctx context.Context, id string) error
	// OwnTaskFromRuns makes a task of what the runs did, for the editor: it is not kept yet.
	OwnTaskFromRuns(ctx context.Context, runs []string) (OwnTask, error)
	// ShareOwnTask is the task as a file for somebody else, and what the file says.
	ShareOwnTask(ctx context.Context, id string) (OwnTaskFile, error)
	// OpenOwnTask reads a task's file from anywhere and says what it does on the systems chosen,
	// by the file's names for them. It keeps and runs nothing.
	OpenOwnTask(ctx context.Context, file string, systems map[string]string) (OwnTaskLook, error)
	// SampleOwnTask works out what the texts, formulas and lists of a task make now. It only reads.
	SampleOwnTask(ctx context.Context, t contract.OwnTask) (OwnTaskSample, error)
	// WrittenTasks are the tasks AI tools wrote that the person has not saved or turned down.
	WrittenTasks(ctx context.Context) ([]WrittenTask, error)
	// WrittenTask is one of them for the editor, which keeps it as the person's own.
	WrittenTask(ctx context.Context, id string) (OwnTask, error)
	// DismissWrittenTask takes it off the list. A run of it still waiting goes on.
	DismissWrittenTask(ctx context.Context, id string) error
}

// WrittenTask is a task an AI tool wrote, in the list of those to save.
type WrittenTask struct {
	TaskSummary
	AITool string    `json:"ai_tool,omitempty"`
	Time   time.Time `json:"time"`
}

// ApprovalWritten is the task an AI tool wrote that a change waiting for approval runs.
type ApprovalWritten struct {
	ID   string      `json:"id"`
	Look OwnTaskLook `json:"look"`
	// Saved is the id of the person's own task it was saved as.
	Saved string `json:"saved,omitempty"`
}

// OwnTaskOver is a task that a newer version can take the place of.
type OwnTaskOver struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// OwnTask is a task a person made.
type OwnTask struct {
	ID   string           `json:"id"`
	Task contract.OwnTask `json:"task"`
	// Messages stands for the messages of the task as they are: saving the task sends it back, so that a
	// message somebody changed meanwhile is not lost.
	Messages string `json:"messages,omitempty"`
	// Over is the person's own task that a task an AI tool wrote is a newer version of.
	Over *OwnTaskOver `json:"over,omitempty"`
	// Forms are the ids of the forms of what each step runs, for GET /api/tasks/{id}, which
	// is not found for a step that cannot run here.
	Forms []string `json:"forms"`
	// Look is what the task does, in words, for a task the editor does not take apart: one of
	// version 2 of the file.
	Look *OwnTaskLook `json:"look,omitempty"`
	// File says it is written in a file, which is where it is changed. Problem says why it
	// cannot run here.
	File    bool   `json:"file,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// OwnTaskFile is an own task to save as a file.
type OwnTaskFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
	// Look is what the file says.
	Look OwnTaskLook `json:"look"`
	// Asked are the details that named somebody or something of the person's own and are asked
	// for instead. Reworded says a text of the task did, and has stand-ins in their place.
	Asked    []string `json:"asked"`
	Reworded bool     `json:"reworded,omitempty"`
	// Passwords are the messages that could hold a password and cannot in the file: whoever gets it chooses.
	Passwords []string `json:"passwords,omitempty"`
}

// OwnTaskLook is all a task's file says, in words.
type OwnTaskLook struct {
	Reads string `json:"reads,omitempty"`
	// Task is the file's task with the chosen systems filled in, as it would be kept.
	Task      contract.OwnTask  `json:"task"`
	Systems   []OwnTaskSystem   `json:"systems"`
	Questions []OwnTaskQuestion `json:"questions"`
	Steps     []OwnTaskStep     `json:"steps"`
	// Tables are what it reads before its first step, Stops say when it stops because it would change
	// too much, and Result are the columns of the table of what it did.
	Tables []OwnTaskTable `json:"tables,omitempty"`
	Stops  []string       `json:"stops,omitempty"`
	Result []string       `json:"result,omitempty"`
	// Messages are the messages it sends.
	Messages []OwnTaskMessage `json:"messages,omitempty"`
	// Whens are the routines it suggests.
	Whens []OwnTaskWhen `json:"whens,omitempty"`
	// Problem says why it cannot be added as it is, and Warnings what is probably not meant.
	Problem  string   `json:"problem,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// OwnTaskMessage is a message the task sends. Hold says each one waits for the person's OK, and Passwords what
// it means that it may hold a password, or "".
type OwnTaskMessage struct {
	Key       string           `json:"key"`
	Name      string           `json:"name"`
	Hold      bool             `json:"hold,omitempty"`
	Passwords string           `json:"passwords,omitempty"`
	Texts     []OwnTaskWording `json:"texts"`
}

// OwnTaskWording is a message in one language, with the names of the values in it.
type OwnTaskWording struct {
	Language string `json:"language"`
	Main     bool   `json:"main,omitempty"`
	Subject  string `json:"subject,omitempty"`
	Text     string `json:"text"`
	HTML     bool   `json:"html,omitempty"`
}

// OwnTaskWhen is a routine the task suggests. When says what starts it, and If, Systems and Details hold
// the expressions of the file as they are.
type OwnTaskWhen struct {
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	When        string       `json:"when"`
	If          string       `json:"if,omitempty"`
	Systems     []string     `json:"systems,omitempty"`
	Details     []TaskDetail `json:"details"`
	Asks        []string     `json:"asks,omitempty"`
}

// OwnTaskTable is a table the task reads. From says where, or is empty when the person gives its rows, and
// Details what the action there is given.
type OwnTaskTable struct {
	Label   string       `json:"label"`
	From    string       `json:"from,omitempty"`
	Details []TaskDetail `json:"details,omitempty"`
	Columns []string     `json:"columns"`
}

// OwnTaskSystem is a system the task needs: one of the integration.
type OwnTaskSystem struct {
	Key         string `json:"key"`
	Integration string `json:"integration"`
	// Name is the integration's name, when it is installed here.
	Name string `json:"name"`
	// Chosen is the connection it runs on, and Choices those it could.
	Chosen  string   `json:"chosen"`
	Choices []string `json:"choices"`
}

// OwnTaskQuestion is something the task asks for.
type OwnTaskQuestion struct {
	Lines    string `json:"lines,omitempty"`
	Label    string `json:"label"`
	Help     string `json:"help,omitempty"`
	Type     string `json:"type"`
	Required bool   `json:"required,omitempty"`
	// Preset is what the form is filled in with.
	Preset string `json:"preset,omitempty"`
}

// OwnTaskStep is a step of the task, by the title its integration gives it.
type OwnTaskStep struct {
	Lines string `json:"lines,omitempty"`
	Title string `json:"title"`
	// Known says the title is the integration's own. Otherwise the integration is not here, and
	// the title is the key the file gives.
	Known bool `json:"known"`
	// Every says, for a step that runs a word, that it runs on every system with a task for it.
	Every    string   `json:"every,omitempty"`
	Systems  []string `json:"systems"`
	Changes  bool     `json:"changes"`
	Optional bool     `json:"optional,omitempty"`
	Off      bool     `json:"off,omitempty"`
	// If are the conditions the step runs under, and List what a step that works on a list does.
	If   []string `json:"if,omitempty"`
	List []string `json:"list,omitempty"`
	// Watch says what a step that checks watches looks for.
	Watch []string `json:"watch,omitempty"`
	// Asks says what a step that asks a model asks, how it answers and what the model sees.
	Asks []string `json:"asks,omitempty"`
	// Each says what the step goes through, one after another, then each condition on it.
	Each []string `json:"each,omitempty"`
	// Details are what it is given, and Parts the steps of a task of several.
	Details []TaskDetail     `json:"details"`
	Parts   []TaskFormSystem `json:"parts,omitempty"`
	// Steps are those that run in order for each thing the step goes through.
	Steps []OwnTaskStep `json:"steps,omitempty"`
}

// TaskDetail is where a detail of a step comes from.
type TaskDetail struct {
	Label string `json:"label"`
	// Kind is "always", "ask", "from", "text" or "formula"; Says is the value, the question, the
	// earlier step with what it gives, the text with its values named, or the formula.
	Kind string `json:"kind"`
	Says string `json:"says"`
}

// OwnTaskSample is what the steps of a task come to now, in their order.
type OwnTaskSample struct {
	Steps []OwnTaskSampleStep `json:"steps"`
}

// OwnTaskSampleStep is what the texts and formulas of a step make, or what its list holds. Note
// says why there is nothing.
type OwnTaskSampleStep struct {
	Values []OwnTaskSampleValue `json:"values"`
	Shown  *TaskShown           `json:"shown,omitempty"`
	Note   string               `json:"note,omitempty"`
	// Steps are those that run for each thing, for the first one.
	Steps []OwnTaskSampleStep `json:"steps,omitempty"`
}

// OwnTaskSampleValue is what a detail comes to.
type OwnTaskSampleValue struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

func (s *Server) ownTaskRoutes(mux *http.ServeMux) {
	s.ownDraftRoutes(mux)
	s.messageRoutes(mux)
	mux.HandleFunc("GET /api/ready-tasks/{key}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (OwnTaskLook, error) { return s.ops.ReadyTask(r.Context(), r.PathValue("key")) }))
	})
	mux.HandleFunc("GET /api/own-tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (OwnTask, error) { return s.ops.OwnTask(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("POST /api/own-tasks", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID      string           `json:"id"`
			Written string           `json:"written"`
			Task    contract.OwnTask `json:"task"`
			// Messages is what the task had there when it was read.
			Messages *string `json:"messages"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (OwnTask, error) {
			return s.ops.SaveOwnTask(r.Context(), in.ID, in.Written, in.Task, in.Messages)
		}))
	})
	mux.HandleFunc("DELETE /api/own-tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.DeleteOwnTask(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("GET /api/written-tasks", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]WrittenTask, error) { return s.ops.WrittenTasks(r.Context()) }))
	})
	mux.HandleFunc("GET /api/written-tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (OwnTask, error) { return s.ops.WrittenTask(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("DELETE /api/written-tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (struct{}, error) { return struct{}{}, s.ops.DismissWrittenTask(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("POST /api/own-tasks/from-runs", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Runs []string `json:"runs"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (OwnTask, error) { return s.ops.OwnTaskFromRuns(r.Context(), in.Runs) }))
	})
	mux.HandleFunc("POST /api/own-tasks/{id}/share", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (OwnTaskFile, error) { return s.ops.ShareOwnTask(r.Context(), r.PathValue("id")) }))
	})
	mux.HandleFunc("POST /api/own-tasks/sample", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Task contract.OwnTask `json:"task"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (OwnTaskSample, error) { return s.ops.SampleOwnTask(r.Context(), in.Task) }))
	})
	mux.HandleFunc("POST /api/own-tasks/open", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			File    string            `json:"file"`
			Systems map[string]string `json:"systems"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (OwnTaskLook, error) { return s.ops.OpenOwnTask(r.Context(), in.File, in.Systems) }))
	})
}
