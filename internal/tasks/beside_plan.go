// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import "github.com/InCentru/incentru/internal/i18n"

// besideAsk is what a plan for a comparison works out besides the task's own plan.
type besideAsk struct {
	// all has it also work out what the conditions of the task leave out: the script may have done
	// it anyway.
	all bool
	// lists, when set, is given each list at the top of the task. The block isn't planned when it
	// says it took the list.
	lists func(st Stage, id string, rows rowSet) (took bool, err error)
}

func (b *besideAsk) asides() bool { return b != nil && b.all }

func (b *besideAsk) list(st Stage, id string, rows rowSet) (bool, error) {
	if b.lists == nil {
		return false, nil
	}
	return b.lists(st, id, rows)
}

const (
	// besideAsides is how many of the things that the conditions of a block leave out are looked at.
	besideAsides = 2000

	besideMeets   = 0 // the thing meets the conditions
	besideIsAside = 1 // the conditions leave it out
	besideTooMany = 2 // they do, and enough others were looked at already
)

func besideLeftOut() i18n.Msg { return i18n.F("The task's conditions leave it out.") }

// besideAside says of each row of whole whether it is among rows, which were chosen from it.
func besideAside(whole, rows rowSet) []byte {
	out := make([]byte, whole.Len())
	some, ok := rows.(someRows)
	if !ok {
		return out
	}
	for i := range out {
		out[i] = besideIsAside
	}
	for _, at := range some.at {
		out[at] = besideMeets
	}
	left := 0
	for i, a := range out {
		if a == besideIsAside {
			if left++; left > besideAsides {
				out[i] = besideTooMany
			}
		}
	}
	return out
}

func (s *System) asideAt(i int) byte {
	if i < len(s.aside) {
		return s.aside[i]
	}
	return besideMeets
}
