// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/scripts"
)

type scriptSession struct {
	owners          map[string]string
	numbers         map[string]string
	blocked, signIn map[string]bool
	read            map[string]string
}

func (s *server) scriptStore() scripts.Store {
	return scripts.Store{WrittenStore: s.cfg.Tasks.Written()}
}

func (s *server) scriptPrompt(method string, params json.RawMessage) (any, error) {
	const name = "start-from-script"
	available := s.cfg.Caller == nil && s.cfg.Tasks != nil && !s.cfg.Locks.ReadOnly
	if method == "prompts/list" {
		prompts := []any{}
		if available {
			prompts = append(prompts, map[string]any{"name": name, "title": "Start from a script", "description": "Turn a script into a task in incentru.", "arguments": []any{map[string]any{"name": "script", "description": "Script name", "required": false}}})
		}
		return map[string]any{"prompts": prompts}, nil
	}
	var q struct {
		Name      string
		Arguments map[string]string
	}
	if !available || json.Unmarshal(params, &q) != nil || q.Name != name {
		return nil, invalid("unknown prompt")
	}
	id := ""
	if key := q.Arguments["script"]; key != "" {
		list := s.scriptStore().Find(key)
		if len(list) == 1 {
			id = list[0].ID
		}
	}
	text := fmt.Sprintf("Start from a script. Call tasks with script: %q first. %s", id, scripts.Guide)
	return map[string]any{"messages": []any{map[string]any{"role": "user", "content": map[string]string{"type": "text", "text": text}}}}, nil
}

func (s *server) readScript(ctx context.Context, key string) map[string]any {
	list := s.scriptStore().Find(key)
	out := map[string]any{"guide": scripts.Guide}
	if len(list) != 1 {
		var items []contract.OwnScript
		for _, x := range list {
			items = append(items, contract.OwnScript{ID: x.ID, Name: x.Name})
		}
		if len(items) > 0 {
			out["scripts"] = items
		} else if key != "" {
			out["problem"] = "No such script. Ask the person to hand it over again."
		}
		return out
	}
	x := list[0]
	out["id"], out["name"], out["language"] = x.ID, x.Name, x.Language
	out["guide"] = x.Guide()
	if s.scripts.owners == nil {
		s.scripts = scriptSession{owners: map[string]string{}, numbers: map[string]string{}, blocked: map[string]bool{}, signIn: map[string]bool{}, read: map[string]string{}}
	}
	session := &s.scripts
	session.read[x.ID] = x.Name
	var conns []string
	var systems []string
	usable, _ := s.usable()
	for _, sys := range x.Systems {
		state := "not connected"
		if sys.State == "given" {
			state = "given by the user"
		}
		for _, c := range usable {
			if c.ID == sys.Connection {
				conns = append(conns, c.ID)
				state = c.Name
			}
		}
		systems = append(systems, fmt.Sprintf("%s: %s (lines %v)", sys.Is, state, sys.Lines))
	}
	if x.Words == "" {
		out["systems"] = systems
	}
	if x.Words == "" && (x.Ask || s.cfg.Locks.NoReveal) {
		out["guide"] = scripts.Guide + " Ask for values as inputs. This computer does not keep stand-in values."
	}
	// Reserve every original number first, so that assigning a new number
	// cannot take one used later in this same copy.
	for _, m := range x.Marks {
		if owner := session.owners[m.Token]; owner != "" && owner != x.ID {
			s.table.Retire(m.Token)
			session.blocked[m.Token] = true
		} else {
			session.owners[m.Token] = x.ID
		}
	}
	var pairs []string
	meanings := map[string]string{}
	for _, m := range x.Marks {
		token := m.Token
		if session.blocked[token] {
			k := x.ID + token
			token = session.numbers[k]
			for n := 1; token == "" || session.blocked[token]; n++ {
				candidate := fmt.Sprintf("[%s %d]", m.Kind, n)
				if session.owners[candidate] == "" {
					session.owners[candidate] = x.ID
					session.numbers[k] = candidate
					token = candidate
				}
			}
			pairs = append(pairs, m.Token, token)
		}
		desc := m.Kind
		if m.SignIn {
			session.signIn[token] = true
			desc = "sign-in, never filled in"
		} else if m.Value != "" && !s.cfg.Locks.NoReveal {
			s.table.Adopt(token, m.Value, conns)
			if m.Token == x.Reads {
				desc = "a file it reads"
				switch ext := strings.ToLower(filepath.Ext(m.Value)); ext {
				case ".csv", ".xlsx", ".txt", ".tsv":
					desc = "a " + ext + " file it reads"
				}
			}
		}
		meanings[token] = desc
	}
	if len(pairs) > 0 {
		x.Text = strings.NewReplacer(pairs...).Replace(x.Text)
		x.Words = strings.NewReplacer(pairs...).Replace(x.Words)
		out["notice"] = "Some numbers also occurred in another script. Use the new numbers in this copy only."
	}
	out["stand_ins"] = meanings
	if x.Words != "" {
		out["task"], out["change"] = json.RawMessage(x.Text), x.Words
		return out
	}
	out["script"] = x.Numbered()
	if saved := s.besideScript(ctx, x.ID); saved != nil {
		out["saved"] = saved
	}
	return out
}

// signInWords lets a text about the script name a password that is never filled in: "[password 1]"
// becomes "password 1".
func (s *server) signInWords(text string) string {
	for _, tok := range masking.Tokens(text) {
		if k := masking.KindOf(tok); k == "password" || k == "key" || s.scripts.signIn[tok] {
			text = strings.ReplaceAll(text, tok, strings.Trim(tok, "[]"))
		}
	}
	return text
}

func (s *server) scriptFields(job map[string]any) error {
	if raw, ok := job["script"].(string); ok {
		ref := contract.OwnScript{Name: raw}
		for id, name := range s.scripts.read {
			if raw == id || raw == name {
				if ref.ID != "" {
					return invalid("give the script id, since two scripts have that name")
				}
				ref = contract.OwnScript{ID: id, Name: name}
			}
		}
		job["script"] = ref
	}
	if list, ok := job["left_out"].([]any); ok {
		entries := make([]any, len(list))
		for i, x := range list {
			entries[i] = x
			switch x := x.(type) {
			case string:
				entries[i] = contract.OwnLeftOut{What: s.signInWords(x)}
			case map[string]any:
				x = maps.Clone(x)
				for _, k := range []string{"what", "why"} {
					if text, ok := x[k].(string); ok {
						x[k] = s.signInWords(text)
					}
				}
				entries[i] = x
			}
		}
		job["left_out"] = entries
	}
	return nil
}
