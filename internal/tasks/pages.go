// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

const (
	// listTime is how long one call that reads a long list may take, and listBytes how much it may
	// give.
	listTime  = 10 * time.Minute
	listBytes = 64 << 20
	// idleParts is how many parts more than it has things a list may take to read.
	idleParts = 100
)

// Why a list that is read in parts cannot be read to its end.
var (
	errSamePart = errors.New("the system gave the same part of the list twice")
	errCutPart  = errors.New("the system gave only the first part of a longer list")
	errParts    = errors.New("the list takes too many parts to read")
)

// partsLeft says the part that in gave as out, which has n things, is not the last one, though out
// names no next one. Only the first part of an action that does not declare its parts can be as long
// as its limit because the rest is missing: a later one, or one that says how to go on, can be full
// and still be the last.
func partsLeft(a *contract.Action, in, out map[string]any, n int, first bool) bool {
	if out["more"] == true || out["truncated"] == true {
		return true
	}
	for k, v := range out {
		if strings.HasPrefix(k, "next_") && !empty(v) && v != false {
			return true
		}
	}
	return first && n > 0 && (a == nil || a.Parts == nil) && cutList(a, in, out, n)
}

// lengthOf is how many things the list with the key has.
func lengthOf(out map[string]any, key string) int {
	list, _ := out[key].([]any)
	return len(list)
}

// readParts reads the whole list with the key that an action gives, part after part, from the input
// in, and gives each part to take. msg is the system's own words when it could not be read.
func (e *Engine) readParts(ctx context.Context, s *System, action, key string, in map[string]any, info callInfo, take func(out any) error) (msg string, err error) {
	a := s.action(action)
	in = a.FirstPart(in)
	var taken error
	out, msg, streamed := e.callParts(ctx, s, in, action, info, func(part []byte) error {
		var out any
		if taken = json.Unmarshal(part, &out); taken == nil {
			taken = take(out)
		}
		return taken
	})
	switch {
	case taken != nil:
		return "", taken
	case msg != "" || streamed:
		return msg, nil
	}
	if err := take(out); err != nil {
		return "", err
	}
	return e.readOn(ctx, s, action, key, in, out, info, take)
}

// readOn reads the parts after out, which in gave, and gives each to take. It fails when the list
// goes on and there is no way to read the rest.
func (e *Engine) readOn(ctx context.Context, s *System, action, key string, in map[string]any, first any, info callInfo, take func(out any) error) (msg string, err error) {
	a := s.action(action)
	out, _ := first.(map[string]any)
	before, read := partSum(out, key), 0
	for parts := 1; out != nil; parts++ {
		n := lengthOf(out, key)
		read += n
		next, ok := a.NextPart(in, out, n)
		if !ok {
			if partsLeft(a, in, out, n, parts == 1) {
				return "", errCutPart
			}
			return "", nil
		}
		switch {
		case ctx.Err() != nil:
			return "", ctx.Err()
		case reflect.DeepEqual(next, in):
			return "", errSamePart
		case parts > read+idleParts:
			return "", errParts
		}
		got, msg, _ := e.callParts(ctx, s, next, action, info, nil)
		if msg != "" {
			return msg, nil
		}
		m, _ := got.(map[string]any)
		sum := partSum(m, key)
		if sum == before && lengthOf(m, key) > 0 {
			return "", errSamePart
		}
		if err := take(got); err != nil {
			return "", err
		}
		in, out, before = next, m, sum
	}
	return "", nil
}

// partSum stands for the things in a part of a list.
func partSum(out map[string]any, key string) [sha256.Size]byte {
	raw, _ := json.Marshal(out[key])
	return sha256.Sum256(raw)
}

// readWhole reads the rest of the list with the key in out, which the action gave for in, and gives
// the output with all of it. cut says there is more that could not be read.
func (e *Engine) readWhole(ctx context.Context, s *System, action, key string, in map[string]any, out any, info callInfo) (whole any, cut bool, msg string) {
	first, ok := out.(map[string]any)
	if !ok {
		return out, false, ""
	}
	all := maps.Clone(first)
	n := lengthOf(first, key)
	msg, err := e.readOn(ctx, s, action, key, in, out, info, func(part any) error {
		m, _ := part.(map[string]any)
		had := maps.Clone(all)
		for k, v := range m {
			// The same things can stand there in two forms.
			if list, ok := v.([]any); ok && (k == key || len(list) == lengthOf(m, key) && lengthOf(had, k) == lengthOf(had, key)) {
				old, _ := had[k].([]any)
				all[k] = append(old, list...)
			}
		}
		if n = lengthOf(all, key); n > contract.MaxOwnThings {
			return errCutPart
		}
		return nil
	})
	if err == nil && msg == "" {
		// What the first part says of how much there is no longer holds.
		for k, v := range all {
			switch {
			case k == "count" && v == float64(lengthOf(first, key)):
				all[k] = float64(n)
			case (k == "more" || k == "truncated") && v == true:
				all[k] = false
			case strings.HasPrefix(k, "next"):
				delete(all, k)
			}
		}
	}
	return all, err != nil, msg
}

// partsWhy says in words why a list could not be read to its end.
func partsWhy(err error, title string, n int) i18n.Msg {
	switch {
	case errors.Is(err, errSamePart):
		return i18n.F("%s gave the same part of its list twice, so the rest cannot be read. Nothing was changed.", i18n.V(title))
	case errors.Is(err, errCutPart), errors.Is(err, errParts):
		return cutMsg(title, n)
	}
	return i18n.F("%s could not be read: %s", i18n.V(title), i18n.V(err.Error()))
}

// cutMsg says a list is only the first part of a longer one.
func cutMsg(title string, n int) i18n.Msg {
	return i18n.F("%s gave only the first %s of a longer list, so nothing was changed.", i18n.V(title), i18n.V(plainText(float64(n))))
}
