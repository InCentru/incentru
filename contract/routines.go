// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Routine is something incentru does by itself: when something happens (When), and only if a
// condition holds (If), it does one thing after another (Do). A routine that would change
// something asks the person first unless they turned that off (AskFirst).
//
// Routines are kept in the state folder, or written by hand as files: one routine in each
// *.json file of a routines.d folder, the file's name its id.
type Routine struct {
	// ID is the routine's key, lower-case letters, digits, - and _.
	ID string `json:"id,omitempty"`
	// Name is what a person calls it, such as "Morning check".
	Name string `json:"name"`
	// Ready is the key of the ready-made routine it was turned on from (ReadyRoutines).
	Ready string `json:"ready,omitempty"`
	// Inputs are the values a ready-made routine asks for, such as an amount.
	Inputs map[string]any `json:"inputs,omitempty"`
	When   When           `json:"when"`
	// If is a CEL bool: the routine goes on only when it holds.
	If string `json:"if,omitempty"`
	Do []Do   `json:"do"`
	// AskFirst says a change waits for the person's OK. Without it, it does. A lock that asks
	// for an OK on every change, or an action that always asks, asks whatever this says.
	AskFirst *bool `json:"ask_first,omitempty"`
}

// When is what starts a routine: exactly one of a schedule, a change the index notices, and a
// watch that finds something.
type When struct {
	Schedule *Schedule   `json:"schedule,omitempty"`
	Change   *WhenChange `json:"change,omitempty"`
	Found    *WhenFound  `json:"found,omitempty"`
}

// Schedule runs a routine at set times, in the machine's time zone.
type Schedule struct {
	// Every is one of ScheduleEvery.
	Every string `json:"every"`
	// At is the time of day, "08:00". Not for "hours".
	At string `json:"at,omitempty"`
	// Days are the days of a "week" schedule: mon, tue, wed, thu, fri, sat, sun.
	Days []string `json:"days,omitempty"`
	// Day is the day of a "month" or a "quarter" schedule, 1 to 31; a shorter month uses its
	// last day. A quarter starts in January, April, July and October.
	Day int `json:"day,omitempty"`
	// Hours is the gap of an "hours" schedule, 1 to 24.
	Hours int `json:"hours,omitempty"`
}

// Check says what is wrong with the schedule, if anything.
func (s Schedule) Check() error {
	if !slices.Contains(ScheduleEvery, s.Every) {
		return fmt.Errorf("every is one of day, weekdays, week, month, quarter and hours, not %q", s.Every)
	}
	if s.At != "" {
		if _, err := time.Parse("15:04", s.At); err != nil {
			return fmt.Errorf("%q is not a time of day such as 08:00", s.At)
		}
	}
	switch s.Every {
	case "week":
		if len(s.Days) == 0 {
			return errors.New("a weekly schedule names its days")
		}
		for _, d := range s.Days {
			if !slices.Contains(WeekDays, d) {
				return fmt.Errorf("%q is not a day: mon, tue, wed, thu, fri, sat or sun", d)
			}
		}
	case "month", "quarter":
		if s.Day < 1 || s.Day > 31 {
			return errors.New("the day of a month is 1 to 31")
		}
	case "hours":
		if s.Hours < 1 || s.Hours > 24 {
			return errors.New("an hourly schedule's hours are 1 to 24")
		}
	}
	return nil
}

// WhenChange starts a routine for each change the index notices that matches: on the systems
// (connection ids; all when empty), of the kinds of thing, of the kinds of change
// (IndexChanges), or that a watch of the index finds (a topic, or "<connection>:<watch>").
type WhenChange struct {
	Systems []string `json:"systems,omitempty"`
	Kinds   []string `json:"kinds,omitempty"`
	Changes []string `json:"changes,omitempty"`
	Watch   string   `json:"watch,omitempty"`
}

// WhenFound runs watches every so often and starts the routine when they find something they
// had not found before.
type WhenFound struct {
	// Watches are "<connection>:<watch>" or topics (WatchTopics).
	Watches []string `json:"watches"`
	// Every is how often, such as "1h"; at least 15 minutes, an hour when empty.
	Every string `json:"every,omitempty"`
	// Back also tells the person when something the watches found is over, such as a website that
	// answers again, with how long it lasted. A thing that comes back later is told of again.
	// It says nothing about watches that find what changed since the last check.
	Back bool `json:"back,omitempty"`
}

// Do is one thing a routine does: exactly one of its fields.
type Do struct {
	Check *DoCheck `json:"check,omitempty"`
	Tell  *DoTell  `json:"tell,omitempty"`
	Task  *DoTask  `json:"task,omitempty"`
	List  *DoList  `json:"list,omitempty"`
	// Review makes an access review and tells the person it is there.
	Review *DoReview `json:"review,omitempty"`
	// CheckUp checks systems for what to fix and tells the person what changed since the last
	// time.
	CheckUp *DoCheckUp `json:"check_up,omitempty"`
	// Reports makes a report for each client, of that client's systems alone, and emails it to them.
	Reports *DoReports `json:"reports,omitempty"`
	// Result saves or emails the table of what the task before it did.
	Result *DoResult `json:"result,omitempty"`
}

// DoResult saves the result of the task before it as a table on this machine, or emails it, once the
// task is done.
type DoResult struct {
	// Save is the name of the saved table, in place of the one of that name.
	Save  string `json:"save,omitempty"`
	Email bool   `json:"email,omitempty"`
	// To are the addresses the email goes to; "input.<key>" takes them from the routine's inputs.
	// Without them it goes to the email addresses chosen in Settings.
	To []string `json:"to,omitempty"`
	// Format is "csv" or "xlsx"; csv without it.
	Format string `json:"format,omitempty"`
	// AsTheyAre leaves the values as they are. Without it everything AI tools do not get is a
	// stand-in.
	AsTheyAre bool `json:"as_they_are,omitempty"`
}

// DoReports makes a report for each client and emails it to the client's addresses.
type DoReports struct {
	// Report is the ready-made report, "recipe:<key>"; the monthly report without it.
	Report string `json:"report,omitempty"`
	// Clients are the clients it is for, by id or name; every client that has systems without them.
	Clients []string `json:"clients,omitempty"`
	// To are the addresses for a client that has none; "input.<key>" takes them from the routine's
	// inputs. Without them it goes to the person's own addresses in Settings.
	To []string `json:"to,omitempty"`
}

// DoCheckUp checks each system for what to fix.
type DoCheckUp struct {
	// Systems are the connections checked, by id or name; all without them.
	Systems []string `json:"systems,omitempty"`
}

// DoReview makes an access review: who has access, for the person to say of every account
// whether it stays.
type DoReview struct {
	// Filter is a filter of who has access, such as "admins"; everyone without it.
	Filter string `json:"filter,omitempty"`
	// Systems are the connections looked at, by id or name; all without them.
	Systems []string `json:"systems,omitempty"`
}

// DoCheck runs watches; what they find is `found` for what comes after.
type DoCheck struct {
	// Watches are "<connection>:<watch>" or topics (WatchTopics): a topic runs the watches about
	// it on every connection that has one.
	Watches []string `json:"watches"`
}

// DoTell tells the person what the routine found and did: here (the way they chose in Settings,
// which is a notification on this computer until they choose), in the next morning summary, or
// by email now.
type DoTell struct {
	Here    bool `json:"here,omitempty"`
	Summary bool `json:"summary,omitempty"`
	Email   bool `json:"email,omitempty"`
	// To are the addresses an email goes to; "input.<key>" takes them from the routine's
	// inputs. Without them it goes to the email addresses chosen in Settings.
	To []string `json:"to,omitempty"`
	// Level says, with Here, that what was found can't wait ("urgent") or can ("rest"). Without
	// it a website down and a new administrator can't, and the rest can.
	Level string `json:"level,omitempty"`
	// Via tells at once and by these ways only: "computer", "email", "phone", or the name of a
	// connection chosen in Settings to reach the person by.
	Via []string `json:"via,omitempty"`
}

// ClientPrefix starts an entry of DoTask.Systems that stands for all the systems of a client, by
// the client's id or name, as they are when the routine runs.
const ClientPrefix = "client:"

// DoTask runs a task: "recipe:<key>", "every:<connector>:<key>", "job:<job>", "task:<connection>:<key>",
// "action:<connection>:<key>" or "own:<id>" for one a person made. A job needs Systems.
// Input maps each of the task's inputs to a CEL expression. Systems, when given, are the only
// connections it runs on; "input.<key>" takes the connection from the routine's inputs,
// and "client:<id or name>" stands for a client's. For a task a person made, "<connection>@<step>"
// limits that step alone to the connections named for it, "@<step>" is none of them, and a step
// that no entry names keeps all of its systems.
type DoTask struct {
	ID      string            `json:"id"`
	Input   map[string]string `json:"input,omitempty"`
	Systems []string          `json:"systems,omitempty"`
	// Steps turn the task's optional steps on or off, by the ids its form gives them.
	Steps map[string]bool `json:"steps,omitempty"`
	// StopIf says when the task would change too much for the routine, in place of what the task's
	// own file says.
	StopIf []OwnStop `json:"stop_if,omitempty"`
	// TrustAnswers says a person chose that changes made from a model's answers don't wait for an OK.
	// It needs a rule that stops the task at a number of changes: see BoundsChanges.
	TrustAnswers bool `json:"trust_answers,omitempty"`
}

// StepSystem reads an entry of DoTask.Systems that limits one step of a task a person made:
// "<connection>@<step>", or "@<step>" with an empty connection.
func StepSystem(entry string) (conn, step string, ok bool) {
	i := strings.LastIndex(entry, "@")
	if i < 0 || !ownKey.MatchString(entry[i+1:]) {
		return "", "", false
	}
	return entry[:i], entry[i+1:], true
}

// DoList saves a list, with people's details replaced by stand-ins, to a file on this machine.
// From is "found" (what the checks found) or "index" (records of the kinds, on the systems,
// that match the text).
type DoList struct {
	Name    string   `json:"name"`
	From    string   `json:"from"`
	Kinds   []string `json:"kinds,omitempty"`
	Systems []string `json:"systems,omitempty"`
	Text    string   `json:"text,omitempty"`
}

var (
	// ScheduleEvery are a schedule's kinds.
	ScheduleEvery = []string{"day", "weekdays", "week", "month", "quarter", "hours"}
	// WeekDays are the days a weekly schedule names.
	WeekDays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
	// RoutineScope are the names a routine's expressions see.
	RoutineScope = []string{"event", "item", "found", "input", "now"}
)

// RoutineInput is one thing a person fills in when they turn a ready-made routine on.
type RoutineInput struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Help  string `json:"help,omitempty"`
	// Type is number, text, emails (a list of addresses) or connection (one of the person's
	// connections of the Family).
	Type     string `json:"type"`
	Family   string `json:"family,omitempty"`
	Required bool   `json:"required,omitempty"`
	Default  any    `json:"default,omitempty"`
}

// ReadyRoutine is a routine incentru ships, turned on with one switch.
type ReadyRoutine struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Needs are the topics and recipes the routine needs at least one of: without any on the
	// person's systems it cannot be turned on. "accounts" is a system whose people are listed, and
	// "systems" any system at all.
	Needs []string `json:"needs,omitempty"`
	// Clients says it is also of use only once there is a client.
	Clients bool           `json:"clients,omitempty"`
	Inputs  []RoutineInput `json:"inputs,omitempty"`
	Routine Routine        `json:"routine"`
}

//go:embed routines.json
var routinesJSON []byte

var readyRoutines = func() []ReadyRoutine {
	var r []ReadyRoutine
	if err := json.Unmarshal(routinesJSON, &r); err != nil {
		panic("contract: routines.json: " + err.Error())
	}
	return r
}()

// ReadyRoutines are the routines incentru ships.
func ReadyRoutines() []ReadyRoutine { return slices.Clone(readyRoutines) }

// ReadyRoutineByKey is the ready-made routine with the key, or nil.
func ReadyRoutineByKey(key string) *ReadyRoutine {
	for i := range readyRoutines {
		if readyRoutines[i].Key == key {
			r := readyRoutines[i]
			return &r
		}
	}
	return nil
}
