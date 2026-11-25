package assistant

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Version is the parts format this package builds requests from.
const Version = 1

// Parts is what the control plane sends: the fixed system text, the organisation's catalogue
// with each item's line and search tokens, and every tool the person has.
type Parts struct {
	V               int                 `json:"v"`
	System          string              `json:"system"`
	LastTurn        *string             `json:"last_turn"`
	Limits          Limits              `json:"limits"`
	More            string              `json:"more"`
	ConnectionsLead string              `json:"connections_lead"`
	Connections     [][]string          `json:"connections"`
	ConnectorTokens map[string][]string `json:"connector_tokens"`
	Actions         ActionKind          `json:"actions"`
	Workflows       WorkflowKind        `json:"workflows"`
	Pages           PageKind            `json:"pages"`
	Tools           []ToolEntry         `json:"tools"`
	// SealArgs names, by tool, the part of a call's arguments a sealed chat seals under the org
	// key before the call leaves the node: a JSON pointer (RFC 6901), "" for the whole arguments.
	// Those arguments are run inputs, so the control plane sees only a marker.
	SealArgs map[string]string `json:"seal_args"`
}

// Limits is how many of each kind are listed when the organisation has more.
type Limits struct {
	Actions   int `json:"actions"`
	Workflows int `json:"workflows"`
	Tools     int `json:"tools"`
	Pages     int `json:"pages"`
}

type ActionKind struct {
	Header string       `json:"header"`
	Empty  string       `json:"empty"`
	Items  []ActionItem `json:"items"`
}

type ActionItem struct {
	Key       string   `json:"key"`
	Connector string   `json:"connector"`
	Tokens    []string `json:"tokens"`
	Line      string   `json:"line"`
}

type WorkflowKind struct {
	Header string         `json:"header"`
	Empty  string         `json:"empty"`
	Items  []WorkflowItem `json:"items"`
}

type WorkflowItem struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Tokens []string `json:"tokens"`
	Line   string   `json:"line"`
	Tool   bool     `json:"tool"`
}

type PageKind struct {
	Header string     `json:"header"`
	Empty  string     `json:"empty"`
	Items  []PageItem `json:"items"`
}

type PageItem struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Tokens []string `json:"tokens"`
	Line   string   `json:"line"`
}

// ToolEntry is one tool: its spec stays as decoded JSON (numbers as json.Number).
type ToolEntry struct {
	Spec       any      `json:"spec"`
	When       string   `json:"when"`
	Workflow   *int64   `json:"workflow"`
	FilterEnum []string `json:"filter_enum"`
	// KeepStandIns marks a tool whose calls must keep the model's stand-ins: it saves a
	// definition, which the control plane reads for good.
	KeepStandIns bool `json:"keep_stand_ins"`
}

// KeepStandIns is the names of the tools whose calls keep their stand-ins.
func (p *Parts) KeepStandIns() map[string]bool {
	out := map[string]bool{}
	for _, e := range p.Tools {
		if !e.KeepStandIns {
			continue
		}
		spec, _ := e.Spec.(map[string]any)
		fn, _ := spec["function"].(map[string]any)
		if name, ok := fn["name"].(string); ok {
			out[name] = true
		}
	}
	return out
}

// ParseParts decodes parts_json and refuses a version it does not know.
func ParseParts(raw []byte) (*Parts, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var p Parts
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("assistant parts: %w", err)
	}
	if p.V != Version {
		return nil, fmt.Errorf("assistant parts: version %d is not known", p.V)
	}
	return &p, nil
}

// Slice is the part of the catalogue a request is sent.
type Slice struct {
	Actions   map[string]struct{}
	Workflows map[int64]struct{}
	Pages     map[int64]struct{}
	// Tools are the allowed workflows offered as run_workflow_<id> tools.
	Tools map[int64]struct{}
	// Cut maps a kind to (shown, total), for each kind that was cut.
	Cut map[string][2]int
}

func toSet(s []string) map[string]struct{} {
	out := make(map[string]struct{}, len(s))
	for _, v := range s {
		out[v] = struct{}{}
	}
	return out
}

// Select picks the slice of the catalogue the chat is about.
func Select(p *Parts, words map[string]struct{}, touched Used) Slice {
	named := map[string]bool{}
	for c, toks := range p.ConnectorTokens {
		for _, t := range toks {
			if _, ok := words[t]; ok {
				named[c] = true
				break
			}
		}
	}
	bonus := map[string]float64{}
	acts := make([]item[string], len(p.Actions.Items))
	for i, a := range p.Actions.Items {
		acts[i] = item[string]{a.Key, toSet(a.Tokens), a.Key}
		if named[a.Connector] {
			bonus[a.Key] = 1.0
		}
	}
	wfs := make([]item[int64], len(p.Workflows.Items))
	var allowed []item[int64]
	keep := map[int64]struct{}{}
	for id := range touched.Workflows {
		keep[id] = struct{}{}
	}
	for i, w := range p.Workflows.Items {
		wfs[i] = item[int64]{w.ID, toSet(w.Tokens), w.Name}
		if w.Tool {
			allowed = append(allowed, wfs[i])
		}
		if _, ok := touched.WorkflowNames[w.Name]; ok {
			keep[w.ID] = struct{}{}
		}
	}
	pgs := make([]item[int64], len(p.Pages.Items))
	for i, pg := range p.Pages.Items {
		pgs[i] = item[int64]{pg.ID, toSet(pg.Tokens), pg.Name}
	}

	cut := map[string][2]int{}
	var s Slice
	var was bool
	s.Actions, was = pick(acts, words, p.Limits.Actions, touched.Actions, bonus)
	if was {
		cut["actions"] = [2]int{len(s.Actions), len(acts)}
	}
	s.Workflows, was = pick(wfs, words, p.Limits.Workflows, keep, nil)
	if was {
		cut["workflows"] = [2]int{len(s.Workflows), len(wfs)}
	}
	s.Tools, was = pick(allowed, words, p.Limits.Tools, keep, nil)
	if was {
		cut["tools"] = [2]int{len(s.Tools), len(allowed)}
	}
	s.Pages, was = pick(pgs, words, p.Limits.Pages, touched.Pages, nil)
	if was {
		cut["pages"] = [2]int{len(s.Pages), len(pgs)}
	}
	s.Cut = cut
	return s
}

// OrgText is the organisation's slice as the model reads it.
func OrgText(p *Parts, part Slice) string {
	more := func(kind string) []string {
		c, ok := part.Cut[kind]
		if !ok {
			return nil
		}
		return []string{strings.NewReplacer(
			"{shown}", strconv.Itoa(c[0]), "{total}", strconv.Itoa(c[1]),
		).Replace(p.More)}
	}
	present := map[string]bool{}
	var picked []ActionItem
	for _, a := range p.Actions.Items {
		if _, ok := part.Actions[a.Key]; ok {
			picked = append(picked, a)
			present[a.Connector] = true
		}
	}
	out := []string{p.Actions.Header}
	var several []string
	for _, c := range p.Connections {
		if len(c) >= 2 && present[c[0]] {
			several = append(several, c[1])
		}
	}
	if len(several) > 0 {
		out = append(out, p.ConnectionsLead+strings.Join(several, "; "))
	}
	for _, a := range picked {
		out = append(out, a.Line)
	}
	out = append(out, more("actions")...)
	if len(p.Actions.Items) == 0 {
		out = append(out, p.Actions.Empty)
	}
	out = append(out, p.Workflows.Header)
	for _, w := range p.Workflows.Items {
		if _, ok := part.Workflows[w.ID]; ok {
			out = append(out, w.Line)
		}
	}
	out = append(out, more("workflows")...)
	if len(p.Workflows.Items) == 0 {
		out = append(out, p.Workflows.Empty)
	}
	out = append(out, p.Pages.Header)
	for _, pg := range p.Pages.Items {
		if _, ok := part.Pages[pg.ID]; ok {
			out = append(out, pg.Line)
		}
	}
	out = append(out, more("pages")...)
	if len(p.Pages.Items) == 0 {
		out = append(out, p.Pages.Empty)
	}
	return strings.Join(out, "\n")
}

func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = deepCopy(e)
		}
		return m
	case []any:
		l := make([]any, len(x))
		for i, e := range x {
			l[i] = deepCopy(e)
		}
		return l
	}
	return v
}

// filtered copies spec and drops the action keys in drop from the list at path.
func filtered(spec any, path []string, drop map[string]struct{}) any {
	spec = deepCopy(spec)
	if len(path) == 0 {
		return spec
	}
	node := spec
	for _, step := range path[:len(path)-1] {
		m, ok := node.(map[string]any)
		if !ok {
			return spec
		}
		node = m[step]
	}
	m, ok := node.(map[string]any)
	if !ok {
		return spec
	}
	last := path[len(path)-1]
	list, ok := m[last].([]any)
	if !ok {
		return spec
	}
	kept := make([]any, 0, len(list))
	for _, v := range list {
		if s, isStr := v.(string); isStr {
			if _, gone := drop[s]; gone {
				continue
			}
		}
		kept = append(kept, v)
	}
	m[last] = kept
	return spec
}

// ToolSpecs lists the tools a request offers: every always one, find when something was cut,
// the slice's workflow tools, and build_workflow's actions cut down to the slice.
func ToolSpecs(p *Parts, part Slice) []any {
	leftOut := map[string]struct{}{}
	for _, a := range p.Actions.Items {
		if _, ok := part.Actions[a.Key]; !ok {
			leftOut[a.Key] = struct{}{}
		}
	}
	out := []any{}
	for _, e := range p.Tools {
		switch e.When {
		case "cut":
			if len(part.Cut) == 0 {
				continue
			}
		case "workflow":
			if e.Workflow == nil {
				continue
			}
			if _, ok := part.Tools[*e.Workflow]; !ok {
				continue
			}
		}
		spec := e.Spec
		if len(e.FilterEnum) > 0 {
			spec = filtered(spec, e.FilterEnum, leftOut)
		}
		out = append(out, spec)
	}
	return out
}

// Assemble builds the request the model is sent: the system text with the slice the transcript
// is about, the transcript, and the tools.
func Assemble(p *Parts, transcript []any) map[string]any {
	part := Select(p, Terms(transcript), UsedBy(transcript))
	system := p.System + "\n" + OrgText(p, part)
	messages := make([]any, 0, len(transcript)+2)
	messages = append(messages, map[string]any{"role": "system", "content": system})
	messages = append(messages, transcript...)
	req := map[string]any{}
	if p.LastTurn != nil && *p.LastTurn != "" {
		req["messages"] = append(messages, map[string]any{"role": "user", "content": *p.LastTurn})
		return req
	}
	req["messages"] = messages
	if specs := ToolSpecs(p, part); len(specs) > 0 {
		req["tools"] = specs
	}
	return req
}
