// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"fmt"
	"strconv"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/values"
)

// pollEventFormat starts the context a Poll event is sealed under (see the Poll message in
// agent.proto). The context keeps such a blob out of every reader of plain run data: it opens only
// through Intake mode "event".
const pollEventFormat = "incentru-poll-event:v1:"

// pollEventContext is the sealing context of a Poll event under the key keyID.
func pollEventContext(keyID string) string { return pollEventFormat + keyID }

// pollClear are the members of a Poll output, besides `events`, that stay clear when it is sealed:
// the cursor, whether more remain, and a first poll's counts and field names. Any other member is
// dropped.
var pollClear = []string{"cursor", "has_more", "list_found", "found", "matched", "fields"}

// sealPoll seals a Poll output one event at a time: each event becomes {"id", "event": marker},
// where id is the event's own id when it is a string or a number.
func sealPoll(k *rundata.Key, raw []byte) ([]byte, map[string]*agentv2.SealedData, error) {
	v, err := values.Decode(raw)
	if err != nil {
		return nil, nil, err
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("the poll output is not an object")
	}
	skeleton := map[string]any{}
	for _, name := range pollClear {
		if m, ok := obj[name]; ok {
			skeleton[name] = m
		}
	}
	blobs := map[string]*agentv2.SealedData{}
	if ev, ok := obj["events"]; ok {
		list, ok := ev.([]any)
		if !ok {
			return nil, nil, fmt.Errorf("the poll output's events are not a list")
		}
		ctx := pollEventContext(k.ID())
		entries := make([]any, 0, len(list))
		for _, e := range list {
			plain, err := values.Encode(e)
			if err != nil {
				return nil, nil, err
			}
			d, err := rundata.SealAs(k, ctx, plain)
			if err != nil {
				return nil, nil, err
			}
			id := rundata.NewID()
			blobs[id] = d
			entry := map[string]any{"event": rundata.MarkerOf(id)}
			if eid, ok := pollEventID(e); ok {
				entry["id"] = eid
			}
			entries = append(entries, entry)
		}
		skeleton["events"] = entries
	}
	out, err := values.Encode(skeleton)
	return out, blobs, err
}

// pollEventID is an event's `id` member as text, when it is a string or a number (written as the
// node writes JSON numbers).
func pollEventID(e any) (string, bool) {
	m, ok := e.(map[string]any)
	if !ok {
		return "", false
	}
	switch id := m["id"].(type) {
	case string:
		return id, true
	case int64:
		return strconv.FormatInt(id, 10), true
	case float64:
		return string(values.MustEncode(id)), true
	}
	return "", false
}
