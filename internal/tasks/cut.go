// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"fmt"
	"strconv"

	"github.com/InCentru/incentru/contract"
)

var (
	// limitInputs are the inputs by which an action is told how many to list at most.
	limitInputs = []string{"max", "limit", "max_results", "per_page", "page_size", "top", "first"}
	// pageInputs are the inputs that ask for a later part of a list.
	pageInputs = []string{"page", "offset", "after", "cursor"}
)

// cutList says a read action's list of n items is only the first part of what the system has:
// the action's output says there is more, or the list is as long as its limit. A list read from
// a later page is never said to be cut, since its items are not the first.
func cutList(a *contract.Action, in map[string]any, out any, n int) bool {
	m, ok := out.(map[string]any)
	if !ok {
		return false
	}
	value := func(k string) any {
		if v := in[k]; v != nil || a == nil {
			return v
		}
		if d := a.Defaults[k]; d != nil {
			return d
		}
		props, _ := a.InputSchema["properties"].(map[string]any)
		p, _ := props[k].(map[string]any)
		return p["default"]
	}
	for _, k := range pageInputs {
		switch v := value(k); {
		case empty(v):
		case k == "page" && asNumber(v) <= 1, k == "offset" && asNumber(v) == 0:
		default:
			return false
		}
	}
	lists := 0
	matches := false
	for _, v := range m {
		if l, ok := v.([]any); ok {
			lists++
			matches = matches || len(l) == n
		}
	}
	// Rows a step picked out of the list say nothing about the list itself.
	if !matches {
		return false
	}
	for _, k := range []string{"more", "truncated"} {
		if m[k] == true {
			return true
		}
	}
	for _, k := range []string{"next_page", "next"} {
		if v := m[k]; !empty(v) && v != false {
			return true
		}
	}
	if total, ok := m["total"].(float64); ok && lists == 1 {
		return total > float64(n)
	}
	if m["more"] == false || m["truncated"] == false {
		return false
	}
	for _, k := range limitInputs {
		if asNumber(value(k)) == float64(n) {
			return true
		}
	}
	return false
}

// asNumber is a number given as one or as text, and 0 for anything else.
func asNumber(v any) float64 {
	f, _ := strconv.ParseFloat(fmt.Sprint(v), 64)
	return f
}
