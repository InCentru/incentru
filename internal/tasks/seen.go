// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// A block with "only": "changed" takes the rows that are new or not as they were when it was last done
// with them. What it is done with is kept as hashes, never as values, in a sealed file. A row is in it
// only while it is in the table and nothing is left to do for it: one that failed, was not reached or was
// left out by a person comes again.

const (
	// seenFile is the file of a block with its rows, for when the run ends.
	seenFile = "seen"
	// markSize is a row's mark: the first half is that of what names the row, the other that of all of it.
	markSize = 2 * halfMark
	halfMark = 16
	// maxSeen is how many sources of one block are remembered, each with its own answers.
	maxSeen = 10

	rowSame = 0
	rowOut  = -1
)

// seenRows are the rows of one source a block is done with, sorted.
type seenRows struct {
	// Source stands for where the rows come from and the answers given for the task.
	Source string `json:"source"`
	Marks  []byte `json:"marks"`
}

func (s seenRows) has(mark []byte) bool {
	n := len(s.Marks) / markSize
	i := sort.Search(n, func(i int) bool { return bytes.Compare(s.Marks[i*markSize:(i+1)*markSize], mark) >= 0 })
	return i < n && bytes.Equal(s.Marks[i*markSize:(i+1)*markSize], mark)
}

// blockSeen are the rows a block had before a person chose some, each with the number of its thing:
// rowSame when it was as before, and rowOut when it was not chosen.
type blockSeen struct {
	Note   string `json:"note"`
	Source string `json:"source"`
	Marks  []byte `json:"marks"`
	Things []int  `json:"things"`
	// Part says a system was turned off for this run, so that nothing is done with in full.
	Part bool `json:"part,omitempty"`
}

// rowMark stands for a row, whose name is in the field id.
func rowMark(x any, id string) []byte {
	raw, _ := json.Marshal(x)
	name, all := sha256.Sum256([]byte(markOf(x, id))), sha256.Sum256(raw)
	return append(name[:halfMark:halfMark], all[:halfMark]...)
}

// seenSource stands for where the rows of a block come from, with every answer given for the task: a row
// that is done with for one group is not for another. It is one of its own when an answer is a
// placeholder that cannot be told here.
func (p *Plan) seenSource(d Def, st Stage) string {
	i := slices.IndexFunc(d.Tables, func(t TableDef) bool { return t.Key == st.Each.Table })
	if i < 0 {
		return p.ID
	}
	conn, on := "", ""
	if src := d.Tables[i].Source; src != nil && len(src.Def.Parts) > 0 {
		conn, on = src.Def.Parts[0].Conn.Name, src.Def.Parts[0].Conn.ID
	}
	if j := slices.IndexFunc(p.Tables, func(t *PlanTable) bool { return t.Key == st.Each.Table }); j < 0 || p.Tables[j].Conn == "" {
		on = "" // a person gave the rows
	}
	given := map[string]any{}
	for k, v := range p.Inputs {
		if !slices.Contains(p.Passwords, k) && !slices.Contains(p.Made, k) && !empty(v) {
			given[k] = v
		}
	}
	if p.prepare != nil && len(given) > 0 {
		filled, err := p.prepare(conn, given)
		if err != nil {
			return p.ID
		}
		given = filled
	}
	raw, _ := json.Marshal([]any{on, d.Tables[i].From, given})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// unseen are the rows of a block that are new or not as they were, and what is kept with the block.
func (e *Engine) unseen(p *Plan, d Def, st Stage, rows rowSet) (someRows, *blockSeen, error) {
	b := &blockSeen{Note: noteName(p.Task, st.Key), Source: p.seenSource(d, st), Marks: make([]byte, 0, rows.Len()*markSize), Things: make([]int, rows.Len())}
	for _, on := range p.req.Systems {
		b.Part = b.Part || !on
	}
	var all []seenRows
	if e.cfg.Store != nil && !strings.HasPrefix(p.Task, PrefixWritten) {
		if err := e.cfg.Store.readNote(seenDir, b.Note, &all); err != nil {
			return someRows{}, nil, whyNot(i18n.F("What this task did the last time cannot be read, so the changed rows cannot be told."))
		}
	}
	var last seenRows
	if i := slices.IndexFunc(all, func(x seenRows) bool { return x.Source == b.Source }); i >= 0 {
		last = all[i]
	}
	id := e.idOf(p, st)
	at := []int{}
	if err := eachRow(rows, func(i int, x rowOf) error {
		mark := rowMark(x.real, id)
		b.Marks = append(b.Marks, mark...)
		if x.why == nil && last.has(mark) {
			return nil // rowSame
		}
		b.Things[i], at = rowOut, append(at, i)
		return nil
	}); err != nil {
		return someRows{}, nil, err
	}
	return someRows{rows, at}, b, nil
}

// doneWith says nothing is left to do for the thing until its row changes.
func (t Thing) doneWith() bool {
	switch t.State {
	case ThingMade, ThingChanged, ThingAlready, ThingRead, ThingHeld, ThingUnsure:
		return true
	case ThingLeftOut:
		return t.Unmet
	}
	return false
}

// keepSeen keeps which rows the blocks of the plan are done with. It is called whenever a run ends or
// pauses, and for a plan with nothing to change.
func (e *Engine) keepSeen(p *Plan) {
	if e.cfg.Store == nil || strings.HasPrefix(p.Task, PrefixWritten) {
		return
	}
	for _, s := range p.Systems {
		if s.Each == nil || s.Each.Only != contract.OnlyChanged || s.Off {
			continue
		}
		if err := e.keepSeenOf(s); err != nil {
			e.cfg.Log.Warn("which rows a task is done with cannot be kept, so they come again", "err", err)
		}
	}
}

func (e *Engine) keepSeenOf(s *System) error {
	b := s.seen
	var all []Thing
	if s.Things != nil {
		b = &blockSeen{}
		if err := e.cfg.Store.readBlock(s.Things.ID, seenFile, b); err != nil {
			return err
		}
		var err error
		if all, err = e.cfg.Store.loadIndex(s.Things.ID); err != nil {
			return err
		}
	}
	if b == nil {
		return nil // the step did not come to its rows
	}
	done := func(n int) bool {
		if b.Part || n < 1 || n > len(all) {
			return false
		}
		line := all[n-1]
		if line.Same > 0 && line.Same <= len(all) {
			line = all[line.Same-1] // it was done with that one
		}
		return line.doneWith()
	}
	var kept []seenRows
	return e.cfg.Store.editNote(seenDir, b.Note, &kept, func() {
		var last seenRows
		if i := slices.IndexFunc(kept, func(x seenRows) bool { return x.Source == b.Source }); i >= 0 {
			last = kept[i]
			kept = slices.Delete(kept, i, i+1)
		}
		var marks [][]byte
		for i, n := range b.Things {
			mark := b.Marks[i*markSize : (i+1)*markSize]
			// Another run may have found the row changed since.
			if n == rowSame && last.has(mark) || done(n) {
				marks = append(marks, mark)
			}
		}
		slices.SortFunc(marks, bytes.Compare)
		kept = append(kept, seenRows{Source: b.Source, Marks: bytes.Join(marks, nil)})
		kept = kept[max(0, len(kept)-maxSeen):]
	})
}

// sameMsg says how many rows were left alone.
func sameMsg(n int) i18n.Msg {
	return i18n.P(n, "%d is as it was the last time.", "%d are as they were the last time.")
}
