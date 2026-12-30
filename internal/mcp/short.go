// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The general tools run any connection's actions, so that a machine with many systems does not
// list a tool for each action: the model reads an action's input with read_action_help, then calls
// it with read_action or run_action. A call goes on as a call of the action's own tool, under the
// same locks, approvals and log.
const (
	toolActionHelp = "read_action_help"
	toolReadAction = "read_action"
	toolRunAction  = "run_action"
)

// The values of Config.Tools: which tools tools/list gives.
const (
	// ToolsAuto is ToolsShort when there are more than maxListed tools for actions, else ToolsAll.
	ToolsAuto = "auto"
	// ToolsAll lists a tool for each action.
	ToolsAll = "all"
	// ToolsShort lists the general tools in place of the actions' own.
	ToolsShort = "short"
)

// maxListed is how many tools for actions ToolsAuto lists one by one.
const maxListed = 30

// maxHelp is how many actions read_action_help describes in full at once.
const maxHelp = 20

// generalTools are the general tools a call may use, whether they are listed or not. The one for
// changes needs the approve_changes lock: an AI tool told to always allow it would otherwise stop
// asking about every change of every system, while with the lock each change waits for the user in
// incentru.
func (s *server) generalTools() []tool {
	connArg := map[string]any{"type": "string"}
	action := map[string]any{"type": "string", "description": "its key, from `connections`"}
	input := map[string]any{"type": "object", "description": "as read_action_help shows it"}
	required := []string{"connection", "action"}
	read := map[string]any{"connection": connArg, "action": action, "input": input}
	maps.Copy(read, viewSchema())
	out := []tool{
		{name: toolActionHelp, title: "How to call an action", readOnly: true, unlisted: true,
			description: "Shows what actions of a connection do and the input each takes. Call it before the first " +
				"use of an action. Without `actions` it gives the title of each.",
			schema: map[string]any{"type": "object", "properties": map[string]any{"connection": connArg,
				"actions": map[string]any{"type": "array", "maxItems": maxHelp, "items": map[string]any{"type": "string"}}},
				"required": []string{"connection"}}},
		{name: toolReadAction, title: "Run an action that reads", readOnly: true, unlisted: true,
			description: "Runs an action of a connection that only reads (`reads` in `connections`).",
			schema:      map[string]any{"type": "object", "properties": read, "required": required}},
	}
	if s.holds() && !s.cfg.Locks.ReadOnly {
		change := map[string]any{"connection": connArg, "action": action, "input": input}
		maps.Copy(change, changeSchema())
		out = append(out, tool{name: toolRunAction, title: "Run an action that changes a system", unlisted: true,
			description: "Runs an action of a connection that changes the system (`changes` in `connections`): " + askFirst(true, false, ""),
			schema:      map[string]any{"type": "object", "properties": change, "required": required}})
	}
	return out
}

// shorten chooses which of tools are listed, and names in each action's tool the ones the model
// then calls.
func (s *server) shorten(tools []tool) {
	n := 0
	for _, t := range tools {
		if t.conn != nil && t.blocked == "" {
			n++
		}
	}
	if s.cfg.Tools == ToolsAll || s.cfg.Tools != ToolsShort && n <= maxListed {
		return
	}
	general := slices.ContainsFunc(tools, func(t tool) bool { return t.name == toolRunAction })
	shown := map[string]string{}
	changes := false
	for i := range tools {
		t := &tools[i]
		switch {
		case t.conn == nil:
			continue
		case t.readOnly:
			t.shown, t.unlisted = toolReadAction, true
		case general:
			t.shown, t.unlisted = toolRunAction, true
			changes = changes || t.blocked == ""
		}
		shown[t.name] = t.shown
	}
	for i := range tools {
		t := &tools[i]
		switch t.name {
		case toolActionHelp, toolReadAction:
			t.unlisted = false
		case toolRunAction:
			t.unlisted = !changes
		}
		if t.peer != "" {
			t.peer = shown[t.peer]
		}
	}
}

// listed reports whether tools/list gives the tool called name.
func listed(tools []tool, name string) bool {
	return slices.ContainsFunc(tools, func(t tool) bool { return t.name == name && !t.unlisted && t.blocked == "" })
}

// resolve finds the tool of the action that args, given to the general tool, name, and the
// arguments for it.
func resolve(tools []tool, general tool, args map[string]any) (tool, map[string]any, error) {
	conn, _ := args["connection"].(string)
	action, _ := args["action"].(string)
	var other *tool
	for i := range tools {
		t := &tools[i]
		if t.conn == nil || t.conn.Name != conn || t.action.Key != action {
			continue
		}
		if t.readOnly == general.readOnly {
			rest := maps.Clone(args)
			delete(rest, "connection")
			delete(rest, "action")
			return *t, rest, nil
		}
		other = t
	}
	switch {
	case other == nil:
		return tool{}, nil, invalid("there is no action %q on a connection %q here; `connections` lists them", action, conn)
	case general.readOnly:
		return tool{}, nil, invalid("%s on %s changes the system; send it with %s", action, conn, other.shown)
	}
	return tool{}, nil, invalid("%s on %s only reads; send it with %s", action, conn, other.shown)
}

// actionHelp describes actions of a connection: what each does, the tool to call it with and its
// input. It asks the system nothing.
func (s *server) actionHelp(tools []tool, args map[string]any) (any, error) {
	conn, err := s.find(args)
	if err != nil {
		return nil, err
	}
	var want []string
	if list, ok := args["actions"].([]any); ok {
		for _, a := range list {
			if a, ok := a.(string); ok {
				want = append(want, a)
			}
		}
	}
	if len(want) > maxHelp {
		return nil, invalid("ask for at most %d actions at a time", maxHelp)
	}
	out, found := []map[string]any{}, map[string]bool{}
	for _, t := range tools {
		if t.conn == nil || t.conn.Name != conn.Name || t.blocked != "" ||
			len(want) > 0 && !slices.Contains(want, t.action.Key) {
			continue
		}
		found[t.action.Key] = true
		title, does := actionText(t)
		a := map[string]any{"action": t.action.Key, "title": title, "call_with": t.shown}
		if !t.readOnly {
			a["changes"] = true
			if t.action.AlwaysApprove {
				a["always_approve"] = true
			}
		}
		if t.action.Own {
			a["note"] = ownAction
		}
		if len(want) > 0 {
			if does != "" && t.half != halfChange { // its read half has said it
				a["description"] = does
			}
			a["input"] = t.schema["properties"].(map[string]any)["input"]
		}
		out = append(out, a)
	}
	res := map[string]any{"connection": conn.Name, "actions": out}
	if missing := slices.DeleteFunc(want, func(a string) bool { return found[a] }); len(missing) > 0 {
		res["not_found"] = fmt.Sprintf("%s: `connections` lists the actions", strings.Join(missing, ", "))
	}
	return textResult(compactJSON(res), false), nil
}
