// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// JobsLanguage is the declarative language version a module needs for a task's job, and for
// a step that reads now.
const JobsLanguage = 14

// The jobs.
const (
	JobSetPassword  = "set_password"
	JobUnlock       = "unlock"
	JobTurnOn       = "turn_on"
	JobTurnOff      = "turn_off"
	JobAddPerson    = "add_person"
	JobChangeGroups = "change_groups"
)

// Job is a piece of work many systems have a task for, such as setting a password. Tasks of
// different modules that do the same job are shown as one, and run on the systems the person
// chooses.
type Job struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Family      string `json:"family"`
	// Recipe is the recipe that does the job on every system at once, as part of more.
	Recipe string `json:"recipe,omitempty"`
	// Fits are the states of an account the job is for, as a task's fits.
	Fits []string `json:"fits,omitempty"`
	// Inputs are what a person fills in once for every system. A job without inputs differs too
	// much between systems to be one task.
	Inputs []TaskInput `json:"inputs,omitempty"`
}

//go:embed jobs.json
var jobsJSON []byte

var jobs = func() []Job {
	var j []Job
	if err := json.Unmarshal(jobsJSON, &j); err != nil {
		panic("contract: jobs.json: " + err.Error())
	}
	return j
}()

// Jobs are the jobs a module's task can say it does.
func Jobs() []Job { return slices.Clone(jobs) }

// JobByKey is the job with the key, or nil.
func JobByKey(key string) *Job {
	for i := range jobs {
		if jobs[i].Key == key {
			j := jobs[i]
			return &j
		}
	}
	return nil
}

// knownJobs are the jobs of tasks whose module does not name one, by the task's key.
var knownJobs = map[string]string{
	"new_password":   JobSetPassword,
	"reset_password": JobSetPassword,
	"unlock":         JobUnlock,
	"turn_on":        JobTurnOn,
	"offboard":       JobTurnOff,
	"turn_off":       JobTurnOff,
	"suspend":        JobTurnOff,
	"remove_person":  JobTurnOff,
	"add_person":     JobAddPerson,
	"new_account":    JobAddPerson,
	"change_groups":  JobChangeGroups,
}

// JobOf is the key of the job the task does, or "". A task that names none is known by its key,
// when it has steps and is about one person.
func JobOf(t Task) string {
	if t.Job != "" {
		return t.Job
	}
	job := knownJobs[t.Key]
	if job == "" || len(t.Steps) == 0 || t.Recipe != "" {
		return ""
	}
	if job != JobAddPerson && !slices.ContainsFunc(t.Inputs, func(in TaskInput) bool { return in.Type == "person" }) {
		return ""
	}
	if job == JobUnlock && slices.Contains(t.Fits, "off") {
		return JobTurnOn
	}
	return job
}

// jobAliases are other keys modules use for a job's input, by the input's key.
var jobAliases = map[string]string{"add": "add_to", "remove": "remove_from"}

// JobInputs maps the keys of the task's inputs to those of the job that fill them in. It is
// false when the job's inputs are not enough to run the task, or the task does not take what the
// job needs.
func JobInputs(t Task, job Job) (map[string]string, bool) {
	from, err := jobInputs(t, job, true)
	return from, err == nil
}

func jobInputs(t Task, job Job, aliases bool) (map[string]string, error) {
	if len(job.Inputs) == 0 {
		return nil, fmt.Errorf("the job %q has no inputs of its own", job.Key)
	}
	out, taken := map[string]string{}, map[string]bool{}
	for _, in := range t.Inputs {
		key := in.Key
		if a := jobAliases[key]; aliases && a != "" {
			key = a
		}
		if slices.ContainsFunc(job.Inputs, func(x TaskInput) bool { return x.Key == key && x.Type == in.Type }) && !taken[key] {
			out[in.Key], taken[key] = key, true
		} else if in.Required {
			return nil, fmt.Errorf("the job %q does not fill in the required input %q", job.Key, in.Key)
		}
	}
	for _, in := range job.Inputs {
		if in.Required && !taken[in.Key] {
			return nil, fmt.Errorf("the job %q needs an input %q of type %s", job.Key, in.Key, in.Type)
		}
	}
	return out, nil
}

func checkJob(t Task) error {
	if t.Job == "" {
		return nil
	}
	job := JobByKey(t.Job)
	switch {
	case job == nil:
		var keys []string
		for _, j := range jobs {
			keys = append(keys, j.Key)
		}
		return fmt.Errorf("task %q: there is no job %q: the jobs are %s", t.Key, t.Job, strings.Join(keys, ", "))
	case t.Recipe != "":
		return fmt.Errorf("task %q joins a recipe, so it names no job", t.Key)
	case len(t.Steps) == 0:
		return fmt.Errorf("task %q names the job %q and has no steps", t.Key, t.Job)
	case len(job.Inputs) == 0:
		return nil
	}
	if _, err := jobInputs(t, *job, false); err != nil {
		return fmt.Errorf("task %q: %w", t.Key, err)
	}
	return nil
}
