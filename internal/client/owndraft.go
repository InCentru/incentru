// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"

	"github.com/InCentru/incentru/contract"
)

// OwnDraftOps are what the editor asks while a person works on a task.
type OwnDraftOps interface {
	// DraftOwnTask finds everything that keeps the task from being saved, and what each step has to
	// offer the ones after it. It reads and keeps nothing.
	DraftOwnTask(ctx context.Context, t contract.OwnTask) (OwnTaskDraft, error)
	// OwnTaskExamples works out what a value comes to for the first things it is made for. It only
	// reads.
	OwnTaskExamples(ctx context.Context, t contract.OwnTask, of OwnTaskExampleOf) (OwnTaskExamples, error)
	// OwnTaskAnswers asks the model of a step about the first things it is for. It changes nothing.
	OwnTaskAnswers(ctx context.Context, t contract.OwnTask, of OwnTaskAnswersOf) (OwnTaskAnswers, error)
	// OwnTaskInWords keeps a copy of the task for the person's AI tool, without the people in it, with
	// what it should do otherwise. id is the task's, or "" for one that is not saved.
	OwnTaskInWords(ctx context.Context, id, words string, t contract.OwnTask) (OwnTaskWords, error)
	// OwnTaskWords is the copy, and the task the AI tool made of it once there is one.
	OwnTaskWords(ctx context.Context, id string) (OwnTaskWords, error)
}

// OwnTaskDraft is a task somebody is still writing.
type OwnTaskDraft struct {
	Problems []OwnTaskProblem `json:"problems"`
	// Warnings are what is probably not meant. The task can run with them.
	Warnings []OwnTaskProblem `json:"warnings,omitempty"`
	// Steps and Tables say what is known of each, by its key. One that is not finished can be missing.
	Steps  map[string]OwnTaskPlace `json:"steps"`
	Tables map[string]OwnTaskPlace `json:"tables"`
	// Hidden are the parts of the result that hold something AI tools do not get.
	Hidden []string `json:"hidden,omitempty"`
}

// OwnTaskProblem is one thing to put right. Step is the key of a step or a table, or empty for the
// task, and Part which part of it, such as "input.login" or "if.0".
type OwnTaskProblem struct {
	Step string `json:"step,omitempty"`
	Part string `json:"part,omitempty"`
	Says string `json:"says"`
	// Missing is "value" when the part is only not filled in yet, and "step" when a step is.
	Missing string `json:"missing,omitempty"`
	// Stops are the limits that would put it right.
	Stops []contract.OwnStop `json:"stops,omitempty"`
}

// OwnTaskPlace is what is known of a step or a table.
type OwnTaskPlace struct {
	// Form is the id of the form of what it runs, for GET /api/tasks/{id}.
	Form  string `json:"form,omitempty"`
	Title string `json:"title,omitempty"`
	// Watch says what a step that checks watches looks for.
	Watch []string `json:"watch,omitempty"`
	// Model says what the model a step asks gets to see.
	Model   string `json:"model,omitempty"`
	System  string `json:"system,omitempty"`
	Changes bool   `json:"changes,omitempty"`
	// Gives is what it found or made, and Item what is known of each thing it goes through.
	Gives *OwnTaskShape `json:"gives,omitempty"`
	Item  *OwnTaskShape `json:"item,omitempty"`
	// Hidden are the parts that work with something AI tools do not get.
	Hidden []string `json:"hidden,omitempty"`
}

// OwnTaskShape is what stands in a value: its fields, and its lists. Open says there can be more.
type OwnTaskShape struct {
	Fields []OwnTaskField `json:"fields"`
	Lists  []OwnTaskList  `json:"lists"`
	Open   bool           `json:"open,omitempty"`
}

// OwnTaskField is one value, by the path a task's file names it with. In says what it is part of.
type OwnTaskField struct {
	Path   string `json:"path"`
	Label  string `json:"label"`
	In     string `json:"in,omitempty"`
	Number bool   `json:"number,omitempty"`
	YesNo  bool   `json:"yes_no,omitempty"`
	// Whole says it is a whole thing looked up in another list: a condition can say it was found.
	Whole bool `json:"whole,omitempty"`
	// Hidden says AI tools do not get it as it is.
	Hidden bool `json:"hidden,omitempty"`
}

// OwnTaskList is a list, and what each thing in it has.
type OwnTaskList struct {
	Path  string       `json:"path"`
	Label string       `json:"label"`
	Item  OwnTaskShape `json:"item"`
}

// OwnTaskExampleOf is a value of a step to work out. Side is the list a comparison works it out over.
type OwnTaskExampleOf struct {
	Step   string            `json:"step"`
	Value  contract.OwnValue `json:"value"`
	Side   *contract.OwnSide `json:"side"`
	Inputs map[string]any    `json:"inputs"`
	// Compare requests the rows of one comparison. Tables holds pasted text for this preview only.
	Compare string            `json:"compare"`
	Tables  map[string]string `json:"tables"`
}

// OwnTaskExamples are what a value comes to for the first things.
type OwnTaskExamples struct {
	// Reads are the values it reads, by their paths, and Rows what it comes to for each thing.
	Reads []string         `json:"reads"`
	Rows  []OwnTaskExample `json:"rows"`
	// Of is how many things there are in all, and Note why there are no rows.
	Of   int    `json:"of"`
	Note string `json:"note,omitempty"`
	// Counts are how many things each step gives, by its key and the path of the list.
	Counts map[string]map[string]int `json:"counts"`
	// Unread says why there is no number for a step or table, by its key.
	Unread     map[string]string `json:"unread,omitempty"`
	Comparison *TaskShown        `json:"comparison,omitempty"`
}

// OwnTaskExample is what the value comes to for one thing, or why there is none.
type OwnTaskExample struct {
	Name  string   `json:"name,omitempty"`
	Read  []string `json:"read"`
	Value string   `json:"value"`
	Why   string   `json:"why,omitempty"`
}

// OwnTaskAnswersOf is a step whose model is asked. Inputs answer the task's questions, and Tables
// holds the rows of its tables as pasted text, for these answers only.
type OwnTaskAnswersOf struct {
	Step   string            `json:"step"`
	Inputs map[string]any    `json:"inputs"`
	Tables map[string]string `json:"tables"`
}

// OwnTaskAnswers are what a model answers about the first things.
type OwnTaskAnswers struct {
	Rows []OwnTaskAnswer `json:"rows"`
	// Of is how many things there are in all, and Note why there are no rows.
	Of   int    `json:"of"`
	Note string `json:"note,omitempty"`
	// Questions says how many questions went to which model.
	Questions string `json:"questions,omitempty"`
}

// OwnTaskAnswer is the answer about one thing. NotSure says why there is none to go by, and Why why
// the model was not asked.
type OwnTaskAnswer struct {
	Name    string     `json:"name,omitempty"`
	Shown   *TaskShown `json:"shown,omitempty"`
	NotSure string     `json:"not_sure,omitempty"`
	Why     string     `json:"why,omitempty"`
}

// OwnTaskWords is a task handed to an AI tool with what it should do otherwise.
type OwnTaskWords struct {
	ID string `json:"id"`
	// Request is the text to give to the AI tool.
	Request string `json:"request"`
	// Written is the id of the task the AI tool sent back, and Task the task itself.
	Written string            `json:"written,omitempty"`
	Task    *contract.OwnTask `json:"task,omitempty"`
}

func (s *Server) ownDraftRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/own-tasks/draft", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Task contract.OwnTask `json:"task"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (OwnTaskDraft, error) { return s.ops.DraftOwnTask(r.Context(), in.Task) }))
	})
	mux.HandleFunc("POST /api/own-tasks/examples", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Task contract.OwnTask `json:"task"`
			OwnTaskExampleOf
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (OwnTaskExamples, error) {
			return s.ops.OwnTaskExamples(r.Context(), in.Task, in.OwnTaskExampleOf)
		}))
	})
	mux.HandleFunc("POST /api/own-tasks/answers", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Task contract.OwnTask `json:"task"`
			OwnTaskAnswersOf
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (OwnTaskAnswers, error) {
			return s.ops.OwnTaskAnswers(r.Context(), in.Task, in.OwnTaskAnswersOf)
		}))
	})
	mux.HandleFunc("POST /api/own-tasks/words", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID    string           `json:"id"`
			Words string           `json:"words"`
			Task  contract.OwnTask `json:"task"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (OwnTaskWords, error) { return s.ops.OwnTaskInWords(r.Context(), in.ID, in.Words, in.Task) }))
	})
	mux.HandleFunc("GET /api/own-tasks/words/{id}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (OwnTaskWords, error) { return s.ops.OwnTaskWords(r.Context(), r.PathValue("id")) }))
	})
}
