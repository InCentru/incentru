// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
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

// jobWords are the words a task can name as its job. A task names any other word with for.
var jobWords = []string{JobSetPassword, JobUnlock, JobTurnOn, JobTurnOff, JobAddPerson, JobChangeGroups}

// Job is a word a task can name as its job. A job without inputs differs too much between systems
// to be one task.
type Job = Word

// Jobs are the jobs a module's task can say it does.
func Jobs() []Job {
	var out []Job
	for _, w := range words.Tasks {
		if isJob(w.Key) {
			out = append(out, w)
		}
	}
	return out
}

// JobByKey is the job with the key, or nil.
func JobByKey(key string) *Job {
	if !isJob(key) {
		return nil
	}
	return words.Task(key)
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
	if i := slices.IndexFunc(t.For, isJob); i >= 0 {
		return t.For[i]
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
	from, err := wordInputs(t, job, true)
	return from, err == nil
}

// wordInputs is JobInputs for any word. aliases also takes the other keys modules use.
func wordInputs(t Task, job Word, aliases bool) (map[string]string, error) {
	if len(job.Inputs) == 0 && isJob(job.Key) {
		return nil, fmt.Errorf("the job %q has no inputs of its own", job.Key)
	}
	out, taken := map[string]string{}, map[string]bool{}
	for _, in := range t.Inputs {
		key := in.Key
		if a := jobAliases[key]; aliases && a != "" {
			key = a
		}
		if slices.ContainsFunc(job.Inputs, func(x TaskInput) bool { return x.Key == key && x.Type == in.Type && x.Like == in.Like }) && !taken[key] {
			out[in.Key], taken[key] = key, true
		} else if in.Required {
			return nil, fmt.Errorf("%q does not fill in the required input %q", job.Key, in.Key)
		}
	}
	for _, in := range job.Inputs {
		if in.Required && !taken[in.Key] {
			like := ""
			if in.Like != "" {
				like = fmt.Sprintf(", with \"like\": %q", in.Like)
			}
			return nil, fmt.Errorf("%q needs an input %q of type %s%s", job.Key, in.Key, in.Type, like)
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
		return fmt.Errorf("task %q: there is no job %q: the jobs are %s", t.Key, t.Job, strings.Join(jobWords, ", "))
	case t.Recipe != "":
		return fmt.Errorf("task %q joins a recipe, so it names no job", t.Key)
	case len(t.Steps) == 0:
		return fmt.Errorf("task %q names the job %q and has no steps", t.Key, t.Job)
	case len(job.Inputs) == 0:
		return nil
	}
	if _, err := wordInputs(t, *job, false); err != nil {
		return fmt.Errorf("task %q: %w", t.Key, err)
	}
	return nil
}
