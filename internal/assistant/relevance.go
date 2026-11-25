package assistant

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

type call struct {
	name string
	args map[string]any
}

// calls lists every tool call the model made: its name and its arguments.
func calls(transcript []any) []call {
	var out []call
	for _, m := range transcript {
		msg, _ := m.(map[string]any)
		if msg == nil || msg["role"] != "assistant" {
			continue
		}
		list, _ := msg["tool_calls"].([]any)
		for _, c := range list {
			cm, _ := c.(map[string]any)
			fn, _ := cm["function"].(map[string]any)
			if fn == nil {
				continue
			}
			name, _ := fn["name"].(string)
			args := map[string]any{}
			if s, ok := fn["arguments"].(string); ok && s != "" {
				dec := json.NewDecoder(strings.NewReader(s))
				dec.UseNumber()
				var v any
				if err := dec.Decode(&v); err == nil && !dec.More() {
					if obj, ok := v.(map[string]any); ok {
						args = obj
					}
				}
			}
			out = append(out, call{name, args})
		}
	}
	return out
}

func steps(args map[string]any) []map[string]any {
	var out []map[string]any
	list, _ := args["steps"].([]any)
	for _, s := range list {
		if m, ok := s.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func union(dst, src map[string]struct{}) {
	for k := range src {
		dst[k] = struct{}{}
	}
}

// Terms is what the chat is about: the person's words, and the names the model used in its calls.
func Terms(transcript []any) map[string]struct{} {
	out := map[string]struct{}{}
	for _, m := range transcript {
		msg, _ := m.(map[string]any)
		if s, ok := msg["content"].(string); ok && msg["role"] == "user" {
			union(out, Tokens(s))
		}
	}
	for _, c := range calls(transcript) {
		union(out, Tokens(c.name))
		if q, ok := c.args["query"].(string); ok {
			union(out, Tokens(q))
		}
		for _, st := range steps(c.args) {
			if do, ok := st["do"].(string); ok {
				union(out, Tokens(do))
			}
		}
	}
	return out
}

// Used is what the chat already touched; it stays in the slice whatever the latest words are.
type Used struct {
	Actions       map[string]struct{}
	Workflows     map[int64]struct{}
	WorkflowNames map[string]struct{}
	Pages         map[int64]struct{}
}

// toInt reads a JSON value as an integer, as Python's int() would for the cases that matter.
func toInt(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n, true
		}
		f, err := x.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) >= 1<<63 {
			return 0, false
		}
		return int64(f), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x) >= 1<<63 {
			return 0, false
		}
		return int64(x), true
	case int:
		return int64(x), true
	case int64:
		return x, true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n, err == nil
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func workflowToolID(name string) (int64, bool) {
	const prefix = "run_workflow_"
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok || rest == "" || !allDigits(rest) {
		return 0, false
	}
	n, err := strconv.ParseInt(rest, 10, 64)
	return n, err == nil
}

// UsedBy lists what the transcript's calls and tool results touched.
func UsedBy(transcript []any) Used {
	out := Used{
		Actions: map[string]struct{}{}, Workflows: map[int64]struct{}{},
		WorkflowNames: map[string]struct{}{}, Pages: map[int64]struct{}{},
	}
	for _, c := range calls(transcript) {
		if id, ok := workflowToolID(c.name); ok {
			out.Workflows[id] = struct{}{}
		}
		for _, st := range steps(c.args) {
			if do, ok := st["do"].(string); ok {
				out.Actions[do] = struct{}{}
			}
			if wf, ok := st["workflow"].(string); ok {
				out.WorkflowNames[wf] = struct{}{}
			}
		}
		blocks, _ := c.args["data"].([]any)
		for _, b := range blocks {
			if bm, ok := b.(map[string]any); ok {
				if wf, ok := bm["workflow"].(string); ok {
					out.WorkflowNames[wf] = struct{}{}
				}
			}
		}
		if id, ok := toInt(c.args["workflow_id"]); ok {
			out.Workflows[id] = struct{}{}
		}
		if id, ok := toInt(c.args["page_id"]); ok {
			out.Pages[id] = struct{}{}
		}
	}
	for _, m := range transcript {
		msg, _ := m.(map[string]any)
		if msg == nil || msg["role"] != "tool" {
			continue
		}
		words, _ := msg["words"].(map[string]any)
		if id, ok := toInt(words["workflow_id"]); ok {
			out.Workflows[id] = struct{}{}
		}
		if id, ok := toInt(words["page_id"]); ok {
			out.Pages[id] = struct{}{}
		}
	}
	return out
}

// item is one thing a request may list: its key, search tokens and name (the tie-break).
type item[K comparable] struct {
	key    K
	tokens map[string]struct{}
	name   string
}

// scores gives each item the IDF weights of the words it matches.
func scores[K comparable](items []item[K], words map[string]struct{}) map[K]float64 {
	total := len(items)
	seen := map[string]int{}
	matched := make([][]string, len(items))
	for i, it := range items {
		for tok := range it.tokens {
			if _, ok := words[tok]; ok {
				seen[tok]++
				matched[i] = append(matched[i], tok)
			}
		}
		sort.Strings(matched[i])
	}
	out := make(map[K]float64, total)
	for i, it := range items {
		sum := 0.0
		for _, tok := range matched[i] {
			sum += math.Log(1 + float64(total)/float64(seen[tok]))
		}
		out[it.key] = sum
	}
	return out
}

// pick returns the best limit items with a score above nothing, plus keep, and whether any
// item was left out.
func pick[K comparable](
	items []item[K], words map[string]struct{}, limit int, keep map[K]struct{}, bonus map[K]float64,
) (map[K]struct{}, bool) {
	picked := map[K]struct{}{}
	if len(items) <= limit {
		for _, it := range items {
			picked[it.key] = struct{}{}
		}
		return picked, false
	}
	sc := scores(items, words)
	for k, extra := range bonus {
		sc[k] += extra
	}
	var ranked []item[K]
	for _, it := range items {
		if sc[it.key] > 0 {
			ranked = append(ranked, it)
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := sc[ranked[i].key], sc[ranked[j].key]
		if a != b {
			return a > b
		}
		return ranked[i].name < ranked[j].name
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	for _, it := range ranked {
		picked[it.key] = struct{}{}
	}
	for _, it := range items {
		if _, ok := keep[it.key]; ok {
			picked[it.key] = struct{}{}
		}
	}
	return picked, len(picked) < len(items)
}
