// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
	"github.com/InCentru/incentru/internal/values"
)

type fileObject = map[string]any

type fileInput struct {
	file     contract.OwnTask
	targets  fileObject
	every    map[string]bool
	conns    []tasks.Conn
	settings fileObject
	def      tasks.Def
}

func (a *Agent) fileInput(ctx context.Context, f *agentv2.TaskFile) (*fileInput, error) {
	if len(f.File) > contract.MaxOwnTask {
		return nil, errors.New("A task file can be at most 64 KiB.")
	}
	file, err := contract.ParseOwnTask(f.File)
	if err != nil {
		return nil, err
	}
	in := &fileInput{file: file, targets: fileObject{}, settings: fileObject{}, every: map[string]bool{}}
	// Only an unrestricted word can use connections beyond the file's named systems.
	// Keep them out of file.Systems so explicit references still mean what the file says.
	allowExtra := false
	for _, step := range file.Steps {
		if step.Every != "" {
			in.every[step.Key] = true
			allowExtra = allowExtra || len(step.Systems) == 0
		}
	}
	systems := map[string]*agentv2.TaskSystem{}
	for short := range file.Systems {
		systems[short] = nil // DESCRIBE needs only the integration named in the file.
	}
	for _, sys := range f.Systems {
		short := sys.GetSystem()
		target, named := file.Systems[short]
		switch {
		case systems[short] != nil:
			return nil, errors.New("Give each connection a different short name.")
		case named && sys.GetConnector() != target.Integration, !named && !allowExtra:
			return nil, errors.New("Give each system in the file its own matching connection.")
		case !named && (local.ValidName(short) != nil || sys.GetConnector() == ""):
			return nil, errors.New("Give each extra connection a valid short name and integration.")
		}
		systems[short] = sys
	}
	if len(in.every) > 0 && len(systems) > tasks.MaxSystems && f.Op != agentv2.TaskFile_OP_DESCRIBE {
		return nil, fmt.Errorf("Choose at most %d systems at once.", tasks.MaxSystems)
	}
	ids := map[string]bool{}
	for _, short := range slices.Sorted(maps.Keys(systems)) {
		sys := systems[short]
		target, named := file.Systems[short]
		integration := cmp.Or(sys.GetConnector(), target.Integration)
		c, ok := a.cfg.Registry.Get(integration)
		if !ok {
			if !named && f.Op == agentv2.TaskFile_OP_DESCRIBE {
				continue // a candidate that cannot match
			}
			return nil, fmt.Errorf("The integration %s is not installed here.", integration)
		}
		id := sys.GetConnection().GetId()
		if f.Op == agentv2.TaskFile_OP_DESCRIBE {
			id = short
		} else if id == "" {
			return nil, fmt.Errorf("Choose a connection for %s.", short)
		} else if len(in.every) > 0 && ids[id] {
			return nil, errors.New("Choose each connection only once.")
		}
		ids[id] = true
		settings := fileObject{}
		if raw := sys.GetConnection().GetConfigJson(); len(raw) > 0 {
			if json.Unmarshal(raw, &settings) != nil || settings == nil {
				return nil, errors.New("A connection needs its settings as an object.")
			}
			for k, v := range settings {
				if m, ok := v.(fileObject); ok && m["secret_ref"] != nil {
					delete(settings, k)
				}
			}
		}
		in.settings[short] = []any{id, integration, settings}
		// Use a stable connection name even when its display name changes.
		in.conns = append(in.conns, tasks.Conn{C: c, Connection: local.Connection{ID: id, Connector: integration, Name: short, Config: settings}})
		if named {
			in.targets[short] = id
			file.Systems[short] = contract.OwnSystem{ID: id, Integration: integration}
		} else {
			// A saved run also binds integrations the file itself does not name.
			in.targets[short] = []string{id, integration}
		}
	}
	in.def, err = tasks.New(tasks.Config{Conns: in.connections}).OwnDef(ctx, file)
	return in, err
}

// unused is a connection beyond the file's named systems that no step runs on, or "".
func (in *fileInput) unused() string {
	used := in.def.Systems()
	for _, c := range in.conns {
		if _, named := in.file.Systems[c.Name]; !named && !slices.Contains(used, c.Name) {
			return c.Name
		}
	}
	return ""
}

func (in *fileInput) connections() ([]tasks.Conn, error) { return slices.Clone(in.conns), nil }

func (in *fileInput) describe() (fileObject, []fileObject) {
	file := in.file
	problems := []fileObject{}
	problem := func(step, msg string) {
		problems = append(problems, fileObject{"step": step, "text": cutText(msg, 500)})
	}
	inputs, tables, steps, systems := []fileObject{}, []fileObject{}, []fileObject{}, []fileObject{}
	for _, q := range file.Inputs {
		required := q.Required
		options := []string{}
		for _, x := range in.def.Inputs {
			if x.Key == q.Key {
				required = required || x.Required
				for _, o := range x.Options {
					options = append(options, o.Value)
				}
			}
		}
		inputs = append(inputs, fileObject{"key": q.Key, "label": q.Label, "type": q.Type, "required": required, "options": options, "secret": q.Type == "password"})
	}
	acts := map[string][]string{}
	add := func(key, action string) {
		if action != "" && !slices.Contains(acts[key], action) {
			acts[key] = append(acts[key], action)
		}
	}
	for _, t := range file.Tables {
		if t.From != nil {
			if t.From.Result != nil {
				problem(t.Key, "Give this table its rows directly. A node cannot read the result of another task.")
			}
			add(t.From.System, t.From.Action)
		}
		cols := []fileObject{}
		for _, c := range t.Columns {
			cols = append(cols, fileObject{"key": c.Key, "label": c.Label, "names": c.Names(), "type": c.Kind(), "required": c.Required})
		}
		tables = append(tables, fileObject{"key": t.Key, "label": t.Label, "given": t.From == nil, "columns": cols})
	}
	stages := map[string]tasks.Stage{}
	for _, stage := range in.def.AllStages() {
		stages[stage.Key] = stage
	}
	file.Walk(func(s contract.OwnStep, depth int) {
		if s.Recipe != "" {
			problem(s.Key, "Use actions in this step. A node cannot run a ready-made recipe.")
		}
		if s.AskModel != nil {
			problem(s.Key, "A node cannot ask a model in a task. Run the task on this computer, or use fixed conditions.")
		}
		if s.Watch != nil {
			problem(s.Key, "A node cannot check local watches. Name the systems and use their actions in this step.")
		}
		if _, held := file.Held(s); held {
			problem(s.Key, "A node cannot keep a message until somebody gives an OK. Let the step send it.")
		}
		if s.Each != nil && s.Each.Only == contract.OnlyChanged {
			problem(s.Key, "A node cannot compare rows with the last run. Include every row.")
		}
		add(s.System, s.Action)
		d := stages[s.Key].Def
		for _, p := range d.Parts {
			for _, x := range p.Task.Steps {
				add(p.Conn.Name, x.Action)
				if x.WaitDays > 0 {
					problem(s.Key, fmt.Sprintf("A node cannot wait for another day between steps, as the task on %s does.", p.Conn.Name))
				}
			}
		}
		says := ""
		if a := d.ActionOf(); a != nil && len(a.Says) > 0 {
			says = a.Says[0].Text
		}
		step := fileObject{"key": s.Key, "system": s.System, "title": cutText(cmp.Or(d.Title, s.Key), 200), "says": cutText(says, 500), "depth": depth}
		if s.Every != "" {
			step["systems"] = append([]string{}, d.Systems()...)
		}
		steps = append(steps, step)
	})
	if len(problems) == 0 && in.def.Problem != nil {
		problem("", in.def.Problem.English())
	}
	kinds := []string{}
	away, can, cannot := false, false, false
	for _, c := range in.conns {
		if _, named := file.Systems[c.Name]; !named && len(acts[c.Name]) == 0 {
			continue
		}
		changes := false
		for _, name := range acts[c.Name] {
			m := c.Module()
			if m == nil || m.Actions[name] == nil {
				continue
			}
			a := m.Actions[name]
			kind, sure := a.Kind(name, nil)
			if kind == "" {
				continue
			}
			changes = true
			away = away || !sure || kind == contract.KindRemoved || kind == contract.KindTurnedOff
			if !slices.Contains(kinds, kind) {
				kinds = append(kinds, kind)
			}
			can = can || a.Undo.Action != ""
			cannot = cannot || a.Undo.Action == ""
		}
		systems = append(systems, fileObject{"system": c.Name, "integration": c.Connector, "actions": append([]string{}, acts[c.Name]...), "changes": changes})
	}
	undo := "no"
	if can {
		undo = "yes"
		if cannot {
			undo = "partly"
		}
	}
	return fileObject{"name": file.Name, "version": max(file.Version, 1), "inputs": inputs, "tables": tables, "steps": steps, "systems": systems, "kinds": kinds, "may_take_away": away, "stop_if": append([]contract.OwnStop{}, file.StopIf...), "undo": undo, "problems": problems}, problems
}

const needID = "Give the id of the person or record as text. This node cannot look up a name."

func fileValue(b []byte, scope *values.Scope) ([]byte, error) {
	if len(b) == 0 {
		return []byte("{}"), nil
	}
	v, err := values.Decode(b)
	if err != nil {
		return nil, err
	}
	v, slots, err := values.ResolveForAgent(v, scope)
	if err != nil {
		return nil, err
	}
	if len(slots) > 0 {
		return nil, errors.New("A task input cannot be a connection secret.")
	}
	return json.Marshal(v)
}

func (in *fileInput) request(t *agentv2.Task, keys *keyring) (tasks.Request, error) {
	f := t.GetTaskFile()
	req := tasks.Request{Tables: map[string]tasks.TableGiven{}}
	sc, err := scopeOf(t, keys)
	if err != nil {
		return req, err
	}
	raw, err := fileValue(f.AnswersJson, sc)
	if err != nil {
		return req, err
	}
	if json.Unmarshal(raw, &req.Inputs) != nil || req.Inputs == nil {
		return req, errors.New("Give the answers as an object.")
	}
	for k, v := range req.Inputs {
		if v == nil {
			delete(req.Inputs, k)
		}
	}
	for _, q := range in.def.Inputs {
		if v := req.Inputs[q.Key]; v != nil && contract.IsIndexKind(q.Type) {
			s, ok := v.(string)
			if !ok || strings.ContainsAny(s, " \t\n") && !strings.Contains(s, "=") && q.Field != "title" && q.Field != "ref" {
				return req, errors.New(needID)
			}
		}
	}
	var rows map[string]json.RawMessage
	raw = f.TablesJson
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if json.Unmarshal(raw, &rows) != nil || rows == nil {
		return req, errors.New("Give the tables as an object.")
	}
	// The entire tables object may itself come from the scope. Values
	// returned by a reference are data and must not be resolved twice.
	var tag string
	_ = json.Unmarshal(rows["ref"], &tag)
	resolved := values.IsRef(fileObject{"ref": tag})
	if resolved {
		raw, err = fileValue(raw, sc)
		if err != nil {
			return req, err
		}
		rows = nil
		if json.Unmarshal(raw, &rows) != nil || rows == nil {
			return req, errors.New("Give the tables as an object.")
		}
	}
	for k, v := range rows {
		if !slices.ContainsFunc(in.file.Tables, func(tb contract.OwnTable) bool { return tb.Key == k && tb.From == nil }) {
			return req, errors.New("Give rows only for a table the task asks for.")
		}
		if !resolved {
			v, err = fileRows(v, sc)
			if err != nil {
				return req, err
			}
		}
		if string(bytes.TrimSpace(v)) == "null" {
			continue // not given, as for an answer
		}
		req.Tables[k] = tasks.TableGiven{Rows: v}
	}
	if len(f.StopIfJson) > 0 {
		dec := json.NewDecoder(bytes.NewReader(f.StopIfJson))
		dec.DisallowUnknownFields()
		if !json.Valid(f.StopIfJson) || dec.Decode(&req.StopIf) != nil || req.StopIf == nil {
			return req, errors.New("Give stop_if as a list of rules.")
		}
		err = contract.CheckOwnStops(req.StopIf, slices.ContainsFunc(in.file.Steps, func(s contract.OwnStep) bool { return s.Each != nil }))
	}
	return req, err
}

// Keep literal lists as bytes for the streaming table reader. Even when
// cells contain references, only one row needs decoding at a time.
func fileRows(raw []byte, sc *values.Scope) ([]byte, error) {
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		return fileValue(raw, sc)
	}
	if !bytes.Contains(raw, []byte(`"ref"`)) && !bytes.Contains(raw, []byte(`\u`)) {
		return raw, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if _, err := d.Token(); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteByte('[')
	for d.More() {
		var row json.RawMessage
		if err := d.Decode(&row); err != nil {
			return nil, err
		}
		v, err := fileValue(row, sc)
		if err != nil {
			return nil, err
		}
		if out.Len() > 1 {
			out.WriteByte(',')
		}
		out.Write(v)
	}
	out.WriteByte(']')
	return out.Bytes(), nil
}
