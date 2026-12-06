// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/internal/localmodel"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// compactRows is how many items of a long list a model is sent; it also gets the count and the
// field names.
const compactRows = 5

// runChat asks a model with the transcript masked here, before it leaves the node, and takes the
// placeholders back in the answer. See Chat in agent.proto.
func (a *Agent) runChat(ctx context.Context, task *agentv2.Task, c *agentv2.Chat, f *filled) (map[string]any, error) {
	table, err := masking.ParseTable(c.GetPlaceholdersJson())
	if err != nil {
		return nil, invalid("the placeholder table is not a JSON object: %v", err)
	}
	if err := loadOrigins(table, c.GetOriginsJson()); err != nil {
		return nil, invalid("the origins are not an object of lists of connection ids: %v", err)
	}
	reach, err := parseReach(c.GetReachJson())
	if err != nil {
		return nil, invalid("the reach is not valid: %v", err)
	}
	var input map[string]any
	if raw := c.GetModel().GetInputJson(); len(raw) > 0 {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&input); err != nil {
			return nil, invalid("the input is not a JSON object: %v", err)
		}
	}
	if input == nil {
		input = map[string]any{}
	}
	s := a.maskingSettings()
	s.Summarizer = localmodel.ForAnswer(s.Summarizer) // one turn is one answer
	if err := maskInput(input, table, s); err != nil {
		return nil, err
	}
	answer, err := a.ask(ctx, task, c.GetModel(), input, f)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"answer":       answer,
		"shown":        reveal(answer, table, nil, reach),
		"sent":         input,
		"placeholders": table.Map(),
		"origins":      table.Origins(),
	}, nil
}

// maskInput masks input's messages in place, as the model may see them.
func maskInput(input map[string]any, table *masking.Table, s masking.Settings) error {
	if msgs, ok := input["messages"].([]any); ok {
		out := make([]any, len(msgs))
		for i, m := range msgs {
			var err error
			if out[i], err = maskMessage(m, table, s); err != nil {
				return invalid("message %d: %v", i, err)
			}
		}
		input["messages"] = out
	}
	return nil
}

// ask runs the model action with input, already masked, as its input.
func (a *Agent) ask(ctx context.Context, task *agentv2.Task, m *agentv2.Invoke, input map[string]any, f *filled) (map[string]any, error) {
	sent, err := json.Marshal(input)
	if err != nil {
		return nil, invalid("the input cannot be encoded: %v", err)
	}
	model := proto.Clone(m).(*agentv2.Invoke)
	model.InputJson = sent
	return a.runInvoke(ctx, task.GetIdempotencyKey(), task.GetDryRun(), model, f)
}

func (a *Agent) maskingSettings() masking.Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.masking
}

// maskMessage is one chat message as the model may see it. A tool message's from records where
// the values at each place in it came from.
func maskMessage(m any, t *masking.Table, s masking.Settings) (any, error) {
	msg, ok := m.(map[string]any)
	if !ok {
		return m, nil
	}
	switch msg["role"] {
	case "user":
		if text, ok := msg["content"].(string); ok {
			out := copyMap(msg)
			out["content"] = t.HideKnown(text)
			return out, nil
		}
	case "tool":
		data, hasData := msg["data"]
		words, hasWords := msg["words"]
		if !hasData && !hasWords {
			return msg, nil // already has its content, as the control plane sent it before
		}
		from, err := parseOrigins(msg["from"])
		if err != nil {
			return nil, fmt.Errorf("from: %v", err)
		}
		conn := ""
		switch id := msg["connection_id"].(type) {
		case string:
			conn = id
		case json.Number:
			conn = id.String()
		}
		content := map[string]any{}
		if hasData {
			merge(content, "data", masking.Mask(data, t, s, conn, "", compactRows))
		}
		if hasWords {
			// The platform's own words (status, notes, errors) identify nobody: only
			// secret-shaped fields are left out, and the operator's floor still holds.
			ws := masking.Settings{Level: masking.Real, Plain: s.Plain, Floor: s.Floor, Classes: s.Classes, Schemas: masking.Unobserved(s.Schemas)}
			merge(content, "words", masking.Mask(words, t, ws, conn, "", 0))
		}
		present := map[string]any{}
		if hasData {
			present["data"] = data
		}
		if hasWords {
			present["words"] = words
		}
		t.Attribute(present, from)
		body, _ := json.Marshal(content)
		out := copyMap(msg)
		delete(out, "data")
		delete(out, "words")
		delete(out, "connection_id")
		delete(out, "from")
		out["content"] = string(body)
		return out, nil
	}
	return msg, nil
}

// merge puts v's keys into dst, or v itself under name when it is not an object.
func merge(dst map[string]any, name string, v any) {
	if obj, ok := v.(map[string]any); ok {
		for k, item := range obj {
			dst[k] = item
		}
		return
	}
	if v != nil {
		dst[name] = v
	}
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// reveal is the answer with placeholders taken back. The text is shown in full; in each tool
// call's arguments, which the model writes as a JSON string, a placeholder is filled in only where
// reach says its value may go. A call that would need a placeholder it may not have keeps its
// arguments as the model wrote them and carries refused, which says why; it must not run. A call
// to a tool named in keep stays as the model wrote it, stand-ins and all: such a tool saves a
// definition, which must hold no value from the chat.
func reveal(answer map[string]any, t *masking.Table, keep map[string]bool, reach *chatReach) map[string]any {
	shown, _ := t.Reveal(answer).(map[string]any)
	calls, _ := answer["tool_calls"].([]any)
	if len(calls) == 0 {
		return shown
	}
	out := make([]any, len(calls))
	for i, c := range calls {
		call, ok := c.(map[string]any)
		if !ok {
			out[i] = c
			continue
		}
		fn, _ := call["function"].(map[string]any)
		name, _ := fn["name"].(string)
		if keep[name] {
			out[i] = c
			continue
		}
		raw, isText := fn["arguments"]
		args, _ := raw.(string)
		parsed, isJSON := raw, !isText
		if isText {
			d := json.NewDecoder(bytes.NewReader([]byte(args)))
			d.UseNumber()
			isJSON = d.Decode(&parsed) == nil
			if !isJSON {
				parsed = args // text that is not JSON is one place: all of the arguments
			}
		}
		filled, stopped := t.RevealWhere(parsed, reach.reachFor(name, parsed), reach.allowed)
		call2 := copyMap(call)
		if len(stopped) > 0 {
			call2["refused"] = reach.refusal(name, stopped)
			out[i] = call2
			continue
		}
		fn2 := copyMap(fn)
		switch {
		case !isText:
			fn2["arguments"] = filled
		case isJSON:
			if b, err := json.Marshal(filled); err == nil {
				fn2["arguments"] = string(b)
			}
		default:
			fn2["arguments"] = fmt.Sprint(filled)
		}
		call2["function"] = fn2
		out[i] = call2
	}
	shown["tool_calls"] = out
	return shown
}
