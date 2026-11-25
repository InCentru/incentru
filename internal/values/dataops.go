// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"crypto/rand"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Data operations: steps that reshape lists, text, numbers and dates without calling any system.
// This is a port of the control plane's engine/dataops.py; the Python behaviour is the contract.
//
// Departures from the Python, all deliberate:
//   - An error message never quotes a run value (items, text, numbers). Where Python embeds one the
//     Go message drops it; each place carries the comment "departs from Python: no data in errors".
//   - date format supports the strftime directives listed in strftime below; any other directive
//     is a DataOpError naming it (Python hands it to the C library).
//   - Dates parse the ISO 8601 forms listed in parseISO (Python 3.13's fromisoformat accepts a few
//     more, such as week dates).
//   - casefold (contains, lookup, compare, sort) is lower-casing plus the German sharp s; Python's
//     full case folding has a few more special letters.
//   - Whole numbers beyond the int64 range stay float64 (Python makes an arbitrary-size int).
//   - A non-finite number where a whole number is needed is a DataOpError (Python raises another
//     exception type).

// MaxDataItems is the most entries a list may have (Python MAX_ITEMS).
const MaxDataItems = 50000

const maxText = 1000000
const maxRandom = 1000

// DataOpError means the operation's config does not fit the data it was given.
type DataOpError struct{ Msg string }

func (e DataOpError) Error() string { return e.Msg }

func derr(format string, args ...any) error {
	return DataOpError{Msg: fmt.Sprintf(format, args...)}
}

var dataOps = map[string]func(map[string]any) (map[string]any, error){}

func init() {
	dataOps["filter"] = opFilter
	dataOps["sort"] = opSort
	dataOps["aggregate"] = opAggregate
	dataOps["merge"] = opMerge
	dataOps["pick_fields"] = opPickFields
	dataOps["pluck"] = opPluck
	dataOps["unique"] = opUnique
	dataOps["limit"] = opLimit
	dataOps["group"] = opGroup
	dataOps["find"] = opFind
	dataOps["lookup"] = opLookup
	dataOps["compare"] = opCompare
	dataOps["text"] = opText
	dataOps["math"] = opMath
	dataOps["date"] = opDate
	dataOps["stop"] = opStop
	dataOps["random"] = opRandom
}

// DataOps lists the names of the data operations, sorted.
func DataOps() []string {
	names := make([]string, 0, len(dataOps))
	for n := range dataOps {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// ApplyDataOp runs op over its resolved config. Errors are DataOpError.
func ApplyDataOp(op string, config map[string]any) (map[string]any, error) {
	fn, ok := dataOps[op]
	if !ok {
		return nil, derr("unknown data operation %q", op)
	}
	if config == nil {
		config = map[string]any{}
	}
	return fn(config)
}

// ---- Python semantics helpers ----

func pyTruthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case int64:
		return t != 0
	case int:
		return t != 0
	case float64:
		return t != 0
	case string:
		return t != ""
	case []any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	}
	return true
}

// orStr is Python's str(v or default).
func orStr(v any, def string) string {
	if !pyTruthy(v) {
		return def
	}
	return pyStr(v)
}

// pyNum reads a bool, int or float as a number, as Python's == does (True == 1).
func pyNum(v any) (f float64, i int64, isInt bool, ok bool) {
	switch t := v.(type) {
	case bool:
		if t {
			return 1, 1, true, true
		}
		return 0, 0, true, true
	case int64:
		return float64(t), t, true, true
	case int:
		return float64(t), int64(t), true, true
	case float64:
		return t, 0, false, true
	}
	return 0, 0, false, false
}

// pyEq is Python's ==.
func pyEq(a, b any) bool {
	if af, ai, aInt, ok := pyNum(a); ok {
		bf, bi, bInt, ok2 := pyNum(b)
		if !ok2 {
			return false
		}
		if aInt && bInt {
			return ai == bi
		}
		return af == bf
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !pyEq(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, xv := range x {
			yv, ok := y[k]
			if !ok || !pyEq(xv, yv) {
				return false
			}
		}
		return true
	}
	return false
}

func casefold(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "ß", "ss"))
}

// fieldAt is a dotted path into item; a missing key is nil. An empty path is the item itself.
func fieldAt(item any, path string) any {
	if path == "" {
		return item
	}
	cur := item
	for _, key := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[key]
	}
	return cur
}

func itemsOf(config map[string]any) ([]any, error) {
	items, ok := config["items"].([]any)
	if !ok {
		return nil, derr("'items' must be a list")
	}
	if len(items) > MaxDataItems {
		return nil, derr("'items' has more than %d entries", MaxDataItems)
	}
	return items, nil
}

func listOf(config map[string]any, name string) ([]any, error) {
	v, ok := config[name].([]any)
	if !ok {
		return nil, derr("'%s' must be a list", name)
	}
	if len(v) > MaxDataItems {
		return nil, derr("'%s' has more than %d entries", name, MaxDataItems)
	}
	return v, nil
}

// numberOf is Python's _number: a number, or text that reads as one; bools are not numbers.
func numberOf(v any) (float64, bool) {
	switch t := v.(type) {
	case bool:
		return 0, false
	case int64:
		return float64(t), true
	case int:
		return float64(t), true
	case float64:
		return t, true
	case string:
		s := pyStrip(t)
		if s == "" {
			return 0, false
		}
		return parsePyFloat(s)
	}
	return 0, false
}

// parsePyFloat is Python's float(str): underscores are allowed between digits.
func parsePyFloat(s string) (float64, bool) {
	if strings.Contains(s, "_") {
		for i := 0; i < len(s); i++ {
			if s[i] == '_' {
				if i == 0 || i == len(s)-1 || s[i-1] < '0' || s[i-1] > '9' || s[i+1] < '0' || s[i+1] > '9' {
					return 0, false
				}
			}
		}
		s = strings.ReplaceAll(s, "_", "")
	}
	if strings.HasPrefix(strings.TrimLeft(s, "+-"), "0x") || strings.HasPrefix(strings.TrimLeft(s, "+-"), "0X") {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		// Out-of-range literals parse to +-Inf with an error; Python gives inf too.
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f, true
		}
		return 0, false
	}
	return f, true
}

// wholeOf is Python's _whole: int(_number(config[name])), with a default for a missing value.
func wholeOf(config map[string]any, name string, def *int) (int, error) {
	n, ok := numberOf(config[name])
	if !ok {
		v := config[name]
		if def != nil && (v == nil || v == "") {
			return *def, nil
		}
		return 0, derr("'%s' must be a number", name)
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, derr("'%s' must be a finite number", name) // departs from Python: another exception type
	}
	const lim = 1 << 60
	n = math.Trunc(n)
	if n > lim {
		n = lim
	} else if n < -lim {
		n = -lim
	}
	return int(n), nil
}

func dflt(n int) *int { return &n }

// intOrFloat is Python's `int(x) if x.is_integer() else x`.
func intOrFloat(f float64) any {
	if !math.IsInf(f, 0) && f == math.Trunc(f) && math.Abs(f) < 9.2e18 {
		return int64(f)
	}
	return f
}

func listing(items []any) map[string]any {
	return map[string]any{"items": items, "count": int64(len(items))}
}

func canon(v any) string { return pyJSON(v) }

// ---- filter ----

var filterOrder = []string{"eq", "ne", "contains", "starts_with", "ends_with", "gt", "gte", "lt", "lte", "exists", "missing"}

func scalarOf(v any) string {
	if b, ok := v.(bool); ok {
		if b {
			return "true"
		}
		return "false"
	}
	return pyStr(v)
}

func equalVals(a, b any) bool {
	if pyEq(a, b) {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	_, aBool := a.(bool)
	_, bBool := b.(bool)
	if aBool || bBool {
		return casefold(scalarOf(a)) == casefold(scalarOf(b))
	}
	return pyStr(a) == pyStr(b)
}

func ordered(a, b any, test func(x, y float64) bool, stest func(x, y string) bool) bool {
	na, oka := numberOf(a)
	nb, okb := numberOf(b)
	if oka && okb {
		return test(na, nb)
	}
	return a != nil && b != nil && stest(pyStr(a), pyStr(b))
}

func isEmptyish(a any) bool {
	if a == nil {
		return true
	}
	if s, ok := a.(string); ok && s == "" {
		return true
	}
	if l, ok := a.([]any); ok && len(l) == 0 {
		return true
	}
	return false
}

func strOrEmpty(a any) string {
	if !pyTruthy(a) {
		return ""
	}
	return pyStr(a)
}

var filters = map[string]func(a, b any) bool{
	"eq": equalVals,
	"ne": func(a, b any) bool { return !equalVals(a, b) },
	"contains": func(a, b any) bool {
		if l, ok := a.([]any); ok {
			for _, x := range l {
				if pyEq(b, x) {
					return true
				}
			}
			return false
		}
		return strings.Contains(strOrEmpty(a), pyStr(b))
	},
	"starts_with": func(a, b any) bool { return strings.HasPrefix(strOrEmpty(a), pyStr(b)) },
	"ends_with":   func(a, b any) bool { return strings.HasSuffix(strOrEmpty(a), pyStr(b)) },
	"gt": func(a, b any) bool {
		return ordered(a, b, func(x, y float64) bool { return x > y }, func(x, y string) bool { return x > y })
	},
	"gte": func(a, b any) bool {
		return ordered(a, b, func(x, y float64) bool { return x >= y }, func(x, y string) bool { return x >= y })
	},
	"lt": func(a, b any) bool {
		return ordered(a, b, func(x, y float64) bool { return x < y }, func(x, y string) bool { return x < y })
	},
	"lte": func(a, b any) bool {
		return ordered(a, b, func(x, y float64) bool { return x <= y }, func(x, y string) bool { return x <= y })
	},
	"exists":  func(a, _ any) bool { return !isEmptyish(a) },
	"missing": func(a, _ any) bool { return isEmptyish(a) },
}

func filterItems(config map[string]any) ([]any, error) {
	op := orStr(config["op"], "eq")
	test, ok := filters[op]
	if !ok {
		return nil, derr("filter op %s is unknown; use one of: %s", pyRepr(op), strings.Join(filterOrder, ", "))
	}
	path, value := orStr(config["field"], ""), config["value"]
	items, err := itemsOf(config)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, i := range items {
		if test(fieldAt(i, path), value) {
			out = append(out, i)
		}
	}
	return out, nil
}

func opFilter(config map[string]any) (map[string]any, error) {
	out, err := filterItems(config)
	if err != nil {
		return nil, err
	}
	return listing(out), nil
}

// ---- sort ----

type sortKey struct {
	kind int
	n    float64
	s    string
}

func (a sortKey) less(b sortKey) bool {
	if a.kind != b.kind {
		return a.kind < b.kind
	}
	if a.n != b.n {
		return a.n < b.n
	}
	return a.s < b.s
}

func opSort(config map[string]any) (map[string]any, error) {
	path := orStr(config["by"], "")
	desc := false
	for _, t := range []any{true, "true", "True", int64(1)} {
		if pyEq(config["descending"], t) {
			desc = true
		}
	}
	items, err := itemsOf(config)
	if err != nil {
		return nil, err
	}
	type entry struct {
		item any
		key  sortKey
	}
	var present []entry
	var absent []any
	for _, i := range items {
		v := fieldAt(i, path)
		if v == nil {
			absent = append(absent, i)
			continue
		}
		k := sortKey{kind: 1, s: casefold(pyStr(v))}
		if n, ok := numberOf(v); ok {
			k = sortKey{kind: 0, n: n}
		}
		present = append(present, entry{i, k})
	}
	sort.SliceStable(present, func(i, j int) bool {
		if desc {
			return present[j].key.less(present[i].key)
		}
		return present[i].key.less(present[j].key)
	})
	out := make([]any, 0, len(items))
	for _, e := range present {
		out = append(out, e.item)
	}
	out = append(out, absent...)
	return listing(out), nil
}

// ---- aggregate ----

var aggregates = []string{"count", "sum", "avg", "min", "max", "first", "last", "unique"}

// pySum is Python 3.12+'s sum() over floats (Neumaier compensated summation).
func pySum(xs []float64) float64 {
	f, c := 0.0, 0.0
	for _, x := range xs {
		t := f + x
		if math.Abs(f) >= math.Abs(x) {
			c += (f - t) + x
		} else {
			c += (x - t) + f
		}
		f = t
	}
	if c != 0 && !math.IsInf(c, 0) && !math.IsNaN(c) {
		f += c
	}
	return f
}

func opAggregate(config map[string]any) (map[string]any, error) {
	op := orStr(config["op"], "count")
	known := false
	for _, a := range aggregates {
		known = known || a == op
	}
	if !known {
		return nil, derr("aggregate op %s is unknown; use one of: %s", pyRepr(op), strings.Join(aggregates, ", "))
	}
	items, err := itemsOf(config)
	if err != nil {
		return nil, err
	}
	path := orStr(config["field"], "")
	var values []any
	for _, i := range items {
		if v := fieldAt(i, path); v != nil {
			values = append(values, v)
		}
	}
	switch op {
	case "count":
		return map[string]any{"value": int64(len(values))}, nil
	case "first":
		if len(values) == 0 {
			return map[string]any{"value": nil}, nil
		}
		return map[string]any{"value": values[0]}, nil
	case "last":
		if len(values) == 0 {
			return map[string]any{"value": nil}, nil
		}
		return map[string]any{"value": values[len(values)-1]}, nil
	case "unique":
		seen := map[string]bool{}
		out := []any{}
		for _, v := range values {
			k := canon(v)
			if !seen[k] {
				seen[k] = true
				out = append(out, v)
			}
		}
		return map[string]any{"value": out}, nil
	}
	var numbers []float64
	for _, v := range values {
		if n, ok := numberOf(v); ok {
			numbers = append(numbers, n)
		}
	}
	if len(numbers) != len(values) {
		label := path
		if label == "" {
			label = "an item"
		}
		return nil, derr("aggregate %s: %s is not a number in every item", pyRepr(op), pyRepr(label))
	}
	if len(numbers) == 0 {
		if op == "sum" {
			return map[string]any{"value": int64(0)}, nil
		}
		return map[string]any{"value": nil}, nil
	}
	var result float64
	switch op {
	case "sum":
		result = pySum(numbers)
	case "avg":
		result = pySum(numbers) / float64(len(numbers))
	case "min":
		result = numbers[0]
		for _, n := range numbers[1:] {
			if n < result {
				result = n
			}
		}
	case "max":
		result = numbers[0]
		for _, n := range numbers[1:] {
			if n > result {
				result = n
			}
		}
	}
	return map[string]any{"value": intOrFloat(result)}, nil
}

// ---- merge ----

func opMerge(config map[string]any) (map[string]any, error) {
	keys := sortedKeys(config)
	parts := make([]any, len(keys))
	for i, k := range keys {
		parts[i] = config[k]
	}
	allMaps, allLists := true, true
	for _, p := range parts {
		if _, ok := p.(map[string]any); !ok {
			allMaps = false
		}
		if _, ok := p.([]any); !ok {
			allLists = false
		}
	}
	if len(parts) > 0 && allMaps {
		merged := map[string]any{}
		for _, p := range parts {
			for k, v := range p.(map[string]any) {
				merged[k] = v
			}
		}
		return map[string]any{"value": merged}, nil
	}
	if !allLists {
		return nil, derr("merge takes lists, or objects, not a mix")
	}
	joined := []any{}
	for _, p := range parts {
		joined = append(joined, p.([]any)...)
	}
	if len(joined) > MaxDataItems {
		return nil, derr("the merged list has more than %d entries", MaxDataItems)
	}
	return listing(joined), nil
}

// ---- pick_fields, pluck, unique, limit, group, find ----

func opPickFields(config map[string]any) (map[string]any, error) {
	mapping := map[string]string{}
	switch f := config["fields"].(type) {
	case string:
		for _, p := range strings.Split(f, ",") {
			if p = pyStrip(p); p != "" {
				mapping[p] = p
			}
		}
	case []any:
		for _, x := range f {
			mapping[pyStr(x)] = pyStr(x)
		}
	case map[string]any:
		for k, v := range f {
			mapping[k] = pyStr(v)
		}
	default:
		return nil, derr("'fields' is a list of names, or names separated by commas")
	}
	if len(mapping) == 0 {
		return nil, derr("'fields' names no field")
	}
	items, err := itemsOf(config)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(items))
	for _, i := range items {
		row := map[string]any{}
		for n, o := range mapping {
			row[n] = fieldAt(i, o)
		}
		out = append(out, row)
	}
	return listing(out), nil
}

func opPluck(config map[string]any) (map[string]any, error) {
	field := orStr(config["field"], "")
	if field == "" {
		return nil, derr("'field' names no field")
	}
	items, err := itemsOf(config)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(items))
	for _, i := range items {
		out = append(out, fieldAt(i, field))
	}
	return listing(out), nil
}

func opUnique(config map[string]any) (map[string]any, error) {
	path := orStr(config["by"], "")
	items, err := itemsOf(config)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []any{}
	for _, i := range items {
		k := canon(fieldAt(i, path))
		if !seen[k] {
			seen[k] = true
			out = append(out, i)
		}
	}
	return listing(out), nil
}

func opLimit(config map[string]any) (map[string]any, error) {
	count, err := wholeOf(config, "count", nil)
	if err != nil {
		return nil, err
	}
	offset, err := wholeOf(config, "offset", dflt(0))
	if err != nil {
		return nil, err
	}
	if count < 0 || offset < 0 {
		return nil, derr("'count' and 'offset' cannot be negative")
	}
	items, err := itemsOf(config)
	if err != nil {
		return nil, err
	}
	start := min(offset, len(items))
	end := min(offset+count, len(items))
	return listing(append([]any{}, items[start:end]...)), nil
}

func opGroup(config map[string]any) (map[string]any, error) {
	path := orStr(config["by"], "")
	items, err := itemsOf(config)
	if err != nil {
		return nil, err
	}
	index := map[string]int{}
	var keys []any
	var members [][]any
	for _, i := range items {
		key := fieldAt(i, path)
		c := canon(key)
		n, ok := index[c]
		if !ok {
			n = len(keys)
			index[c] = n
			keys = append(keys, key)
			members = append(members, []any{})
		}
		members[n] = append(members[n], i)
	}
	out := make([]any, len(keys))
	for n := range keys {
		out[n] = map[string]any{"key": keys[n], "items": members[n], "count": int64(len(members[n]))}
	}
	return map[string]any{"groups": out, "count": int64(len(out))}, nil
}

func opFind(config map[string]any) (map[string]any, error) {
	found, err := filterItems(config)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return map[string]any{"item": nil, "found": false}, nil
	}
	return map[string]any{"item": found[0], "found": true}, nil
}

// ---- lookup, compare ----

func opLookup(config map[string]any) (map[string]any, error) {
	key := orStr(config["key"], "")
	otherKey := orStr(config["in_key"], key)
	name := orStr(config["as"], "match")
	entries, err := listOf(config, "in")
	if err != nil {
		return nil, err
	}
	index := map[string]any{}
	for _, e := range entries {
		if v := fieldAt(e, otherKey); v != nil {
			k := casefold(pyStr(v))
			if _, ok := index[k]; !ok {
				index[k] = e
			}
		}
	}
	items, err := itemsOf(config)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(items))
	matched := int64(0)
	for _, i := range items {
		var match any
		if v := fieldAt(i, key); v != nil {
			match = index[casefold(pyStr(v))]
		}
		if match != nil {
			matched++
		}
		row := map[string]any{}
		if m, ok := i.(map[string]any); ok {
			for k, v := range m {
				row[k] = v
			}
		} else {
			row["value"] = i
		}
		row[name] = match
		out = append(out, row)
	}
	res := listing(out)
	res["matched"] = matched
	return res, nil
}

type orderedIndex struct {
	keys    []string
	entries map[string]any
}

func opCompare(config map[string]any) (map[string]any, error) {
	key := orStr(config["key"], "")
	build := func(name string) (*orderedIndex, error) {
		list, err := listOf(config, name)
		if err != nil {
			return nil, err
		}
		idx := &orderedIndex{entries: map[string]any{}}
		for _, e := range list {
			v := fieldAt(e, key)
			if v == nil {
				return nil, derr("an entry of '%s' has no %s", name, pyRepr(key))
			}
			k := casefold(pyStr(v))
			if _, ok := idx.entries[k]; !ok {
				idx.keys = append(idx.keys, k)
				idx.entries[k] = e
			}
		}
		return idx, nil
	}
	before, err := build("before")
	if err != nil {
		return nil, err
	}
	after, err := build("after")
	if err != nil {
		return nil, err
	}
	added, removed, changed, unchanged := []any{}, []any{}, []any{}, []any{}
	for _, k := range after.keys {
		if _, ok := before.entries[k]; !ok {
			added = append(added, after.entries[k])
		}
	}
	for _, k := range before.keys {
		if _, ok := after.entries[k]; !ok {
			removed = append(removed, before.entries[k])
		}
	}
	for _, k := range before.keys {
		nw, ok := after.entries[k]
		if !ok {
			continue
		}
		old := before.entries[k]
		if canon(old) == canon(nw) {
			unchanged = append(unchanged, nw)
			continue
		}
		fields := []any{}
		om, ok1 := old.(map[string]any)
		nm, ok2 := nw.(map[string]any)
		if ok1 && ok2 {
			names := map[string]bool{}
			for f := range om {
				names[f] = true
			}
			for f := range nm {
				names[f] = true
			}
			var diff []string
			for f := range names {
				if canon(om[f]) != canon(nm[f]) {
					diff = append(diff, f)
				}
			}
			sort.Strings(diff)
			for _, f := range diff {
				fields = append(fields, f)
			}
		}
		changed = append(changed, map[string]any{"key": fieldAt(nw, key), "before": old, "after": nw, "fields": fields})
	}
	return map[string]any{
		"added": added, "removed": removed, "changed": changed, "unchanged": unchanged,
		"counts": map[string]any{
			"added": int64(len(added)), "removed": int64(len(removed)),
			"changed": int64(len(changed)), "unchanged": int64(len(unchanged)),
		},
	}, nil
}

// ---- text ----

// pySlice is text[start:stop] by code point, with Python's clamping of out-of-range indices.
func pySlice(rs []rune, start, stop int) []rune {
	n := len(rs)
	norm := func(i int) int {
		if i < 0 {
			i += n
			if i < 0 {
				i = 0
			}
		}
		if i > n {
			i = n
		}
		return i
	}
	a, b := norm(start), norm(stop)
	if b < a {
		return nil
	}
	return rs[a:b]
}

func opText(config map[string]any) (map[string]any, error) {
	op, value := orStr(config["op"], ""), config["value"]
	sep := config["separator"]
	var out any
	if op == "join" {
		list, ok := value.([]any)
		if !ok {
			return nil, derr("text join: 'value' must be a list")
		}
		if pyTruthy(config["field"]) {
			f := pyStr(config["field"])
			picked := make([]any, len(list))
			for i, v := range list {
				picked[i] = fieldAt(v, f)
			}
			list = picked
		}
		joiner := ", "
		if sep != nil {
			joiner = pyStr(sep)
		}
		parts := make([]string, len(list))
		for i, v := range list {
			if v != nil {
				parts[i] = pyStr(v)
			}
		}
		out = strings.Join(parts, joiner)
	} else {
		text := ""
		if value != nil {
			text = pyStr(value)
		}
		switch op {
		case "split":
			var parts []string
			if !pyEq(sep, nil) && !pyEq(sep, "") {
				parts = strings.Split(text, pyStr(sep))
			} else {
				parts = pySplit(text)
			}
			if len(parts) > MaxDataItems {
				return nil, derr("the text splits into more than %d parts", MaxDataItems)
			}
			res := make([]any, len(parts))
			for i, p := range parts {
				res[i] = pyStrip(p)
			}
			out = res
		case "replace":
			find := orStr(config["find"], "")
			if find == "" {
				return nil, derr("text replace: 'find' is empty")
			}
			out = strings.ReplaceAll(text, find, orStr(config["with"], ""))
		case "upper":
			out = pyUpper(text)
		case "lower":
			out = pyLower(text)
		case "trim":
			out = pyStrip(text)
		case "length":
			if l, ok := value.([]any); ok {
				out = int64(len(l))
			} else {
				out = int64(utf8.RuneCountInString(text))
			}
		case "slice":
			rs := []rune(text)
			start, err := wholeOf(config, "start", dflt(0))
			if err != nil {
				return nil, err
			}
			length, err := wholeOf(config, "length", dflt(len(rs)))
			if err != nil {
				return nil, err
			}
			out = string(pySlice(rs, start, start+length))
		case "contains":
			out = strings.Contains(casefold(text), casefold(orStr(config["find"], "")))
		default:
			return nil, derr("text op %s is unknown; use one of: join, split, replace, upper, lower, trim, length, slice, contains", pyRepr(op))
		}
	}
	if s, ok := out.(string); ok && utf8.RuneCountInString(s) > maxText {
		return nil, derr("the text is too long")
	}
	return map[string]any{"value": out}, nil
}

// ---- math ----

// pyRound is Python's round(x, n) for a float: correctly rounded, ties to even.
func pyRound(x float64, n int) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) || n > 323 {
		return x
	}
	if n < -308 {
		return 0 * x
	}
	if n >= 0 {
		f, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', n, 64), 64)
		return f
	}
	scale := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(-n)), nil))
	r := new(big.Rat).SetFloat64(x)
	r.Quo(r, scale)
	num, den := r.Num(), r.Denom()
	q, rem := new(big.Int).DivMod(num, den, new(big.Int)) // floor division, den > 0
	twice := new(big.Int).Lsh(rem, 1)
	switch c := twice.Cmp(den); {
	case c > 0, c == 0 && q.Bit(0) == 1:
		q.Add(q, big.NewInt(1))
	}
	res := new(big.Rat).SetInt(q)
	res.Mul(res, scale)
	f, _ := res.Float64()
	return f
}

func opMath(config map[string]any) (map[string]any, error) {
	op := orStr(config["op"], "")
	a, ok := numberOf(config["a"])
	if !ok {
		return nil, derr("math: 'a' must be a number")
	}
	b, bok := numberOf(config["b"])
	var result float64
	switch {
	case op == "abs":
		result = math.Abs(a)
	case op == "round":
		nd := 0
		if bok && b != 0 {
			if math.IsNaN(b) || math.IsInf(b, 0) {
				return nil, derr("math: 'b' must be a finite number") // departs from Python: another exception type
			}
			nd = int(math.Max(-1e6, math.Min(1e6, math.Trunc(b))))
		}
		result = pyRound(a, nd)
	case !bok:
		return nil, derr("math %s: 'b' must be a number", pyRepr(op))
	case op == "add":
		result = a + b
	case op == "subtract":
		result = a - b
	case op == "multiply":
		result = a * b
	case op == "divide":
		if b == 0 {
			return nil, derr("math: cannot divide by zero")
		}
		result = a / b
	case op == "min":
		result = a
		if b < a {
			result = b
		}
	case op == "max":
		result = a
		if b > a {
			result = b
		}
	default:
		return nil, derr("math op %s is unknown; use one of: add, subtract, multiply, divide, round, min, max, abs", pyRepr(op))
	}
	return map[string]any{"value": intOrFloat(result)}, nil
}

// ---- date ----

var unitOrder = []string{"minutes", "hours", "days", "weeks"}
var unitSeconds = map[string]int64{"minutes": 60, "hours": 3600, "days": 86400, "weeks": 604800}

// stamp is a datetime: an instant plus the fixed offset it was written in.
type stamp = time.Time

func offsetName(secs int) string {
	if secs == 0 {
		return "UTC"
	}
	return "UTC" + offsetText(secs, true)
}

// offsetText is Python's utcoffset text: +HH:MM, with :SS when needed. colon=false drops colons.
func offsetText(secs int, colon bool) string {
	sign := "+"
	if secs < 0 {
		sign, secs = "-", -secs
	}
	h, m, s := secs/3600, secs%3600/60, secs%60
	sep := ""
	if colon {
		sep = ":"
	}
	out := fmt.Sprintf("%s%02d%s%02d", sign, h, sep, m)
	if s != 0 {
		out += fmt.Sprintf("%s%02d", sep, s)
	}
	return out
}

func isoSeconds(t time.Time) string {
	_, off := t.Zone()
	return t.Format("2006-01-02T15:04:05") + offsetText(off, true)
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// parseClock reads HH, HH:MM, HH:MM:SS[.f], or the same without colons (HHMM, HHMMSS[.f]).
// It returns hours, minutes, seconds and nanoseconds.
func parseClock(s string) (h, m, sec, ns int, ok bool) {
	frac := ""
	if i := strings.IndexAny(s, ".,"); i >= 0 {
		s, frac = s[:i], s[i+1:]
		if !allDigits(frac) {
			return
		}
	}
	var parts []string
	switch {
	case strings.Contains(s, ":"):
		parts = strings.Split(s, ":")
	case len(s) == 2 || len(s) == 4 || len(s) == 6:
		for i := 0; i < len(s); i += 2 {
			parts = append(parts, s[i:i+2])
		}
	default:
		return
	}
	if len(parts) > 3 || (frac != "" && len(parts) != 3) {
		return
	}
	var nums [3]int
	for i, p := range parts {
		if len(p) != 2 || !allDigits(p) {
			return
		}
		nums[i], _ = strconv.Atoi(p)
	}
	if frac != "" {
		if len(frac) > 6 {
			frac = frac[:6]
		}
		frac += strings.Repeat("0", 6-len(frac))
		us, _ := strconv.Atoi(frac)
		ns = us * 1000
	}
	return nums[0], nums[1], nums[2], ns, true
}

// parseISO is datetime.fromisoformat for: YYYY-MM-DD or YYYYMMDD, optionally followed by one
// separator character, a clock (see parseClock) and an offset (+HH, +HH:MM, +HH:MM:SS, +HHMM).
// Week dates are not supported. A date without an offset is UTC.
func parseISO(s string) (time.Time, bool) {
	var date, rest string
	switch {
	case len(s) >= 10 && s[4] == '-' && s[7] == '-':
		date, rest = s[:4]+s[5:7]+s[8:10], s[10:]
	case len(s) >= 8 && allDigits(s[:8]):
		date, rest = s[:8], s[8:]
	default:
		return time.Time{}, false
	}
	if !allDigits(date) {
		return time.Time{}, false
	}
	y, _ := strconv.Atoi(date[:4])
	mo, _ := strconv.Atoi(date[4:6])
	d, _ := strconv.Atoi(date[6:])
	if y < 1 || mo < 1 || mo > 12 || d < 1 || d > time.Date(y, time.Month(mo)+1, 0, 0, 0, 0, 0, time.UTC).Day() {
		return time.Time{}, false
	}
	h, mi, sec, ns, off := 0, 0, 0, 0, 0
	if rest != "" {
		_, size := utf8.DecodeRuneInString(rest)
		clock := rest[size:]
		var tz string
		if i := strings.IndexAny(clock, "+-"); i >= 0 {
			clock, tz = clock[:i], clock[i:]
		}
		var ok bool
		if h, mi, sec, ns, ok = parseClock(clock); !ok || h > 23 || mi > 59 || sec > 59 {
			return time.Time{}, false
		}
		if tz != "" {
			sign := 1
			if tz[0] == '-' {
				sign = -1
			}
			th, tm, ts, _, ok := parseClock(tz[1:])
			if !ok || th > 23 || tm > 59 || ts > 59 {
				return time.Time{}, false
			}
			off = sign * (th*3600 + tm*60 + ts)
		}
	}
	loc := time.UTC
	if off != 0 {
		loc = time.FixedZone("", off)
	}
	return time.Date(y, time.Month(mo), d, h, mi, sec, ns, loc), true
}

func whenOf(value any, name string) (time.Time, error) {
	if value == nil || pyEq(value, "") || pyEq(value, "now") {
		return time.Now().UTC(), nil
	}
	s := strings.ReplaceAll(pyStrip(pyStr(value)), "Z", "+00:00")
	t, ok := parseISO(s)
	if !ok {
		return time.Time{}, derr("%s is not a date: write it as 2026-01-31 or 2026-01-31T09:00", pyRepr(name))
	}
	return t, nil
}

func opDate(config map[string]any) (map[string]any, error) {
	op := orStr(config["op"], "")
	unit := orStr(config["unit"], "days")
	if op == "add" || op == "difference" {
		if _, ok := unitSeconds[unit]; !ok {
			return nil, derr("date unit %s is unknown; use one of: %s", pyRepr(unit), strings.Join(unitOrder, ", "))
		}
	}
	if op == "now" {
		return map[string]any{"value": isoSeconds(time.Now().UTC())}, nil
	}
	start, err := whenOf(config["value"], "value")
	if err != nil {
		return nil, err
	}
	switch op {
	case "add":
		amount, ok := numberOf(config["amount"])
		if !ok {
			return nil, derr("date add: 'amount' must be a number (negative goes back)")
		}
		secs := amount * float64(unitSeconds[unit])
		if math.IsNaN(secs) || math.IsInf(secs, 0) || math.Abs(secs) > 999999999*86400 {
			return nil, derr("date add: the result is out of range")
		}
		whole := math.Trunc(secs)
		us := math.RoundToEven((secs - whole) * 1e6)
		moved := time.Unix(start.Unix()+int64(whole), int64(start.Nanosecond())+int64(us)*1000).In(start.Location())
		if y := moved.Year(); y < 1 || y > 9999 {
			return nil, derr("date add: the result is out of range")
		}
		return map[string]any{"value": isoSeconds(moved)}, nil
	case "difference":
		other, err := whenOf(config["other"], "other")
		if err != nil {
			return nil, err
		}
		us := (other.Unix()-start.Unix())*1000000 + int64(other.Nanosecond()/1000-start.Nanosecond()/1000)
		seconds, _ := new(big.Rat).SetFrac64(us, 1000000).Float64()
		result := seconds / float64(unitSeconds[unit])
		if result == math.Trunc(result) {
			return map[string]any{"value": intOrFloat(result)}, nil
		}
		return map[string]any{"value": pyRound(result, 2)}, nil
	case "format":
		layout := "%d %B %Y"
		if f := config["format"]; pyTruthy(f) {
			layout = pyStr(f)
		}
		s, err := strftime(start, layout)
		if err != nil {
			return nil, err
		}
		return map[string]any{"value": s}, nil
	}
	return nil, derr("date op %s is unknown; use one of: now, add, difference, format", pyRepr(op))
}

// strftime supports: %Y %y %m %d %e %H %I %M %S %f %p %j %a %A %b %B %h %u %w %z %Z %c %x %X
// %F %T %D %R and %%. Names are those of the C locale.
func strftime(t time.Time, layout string) (string, error) {
	_, off := t.Zone()
	var b strings.Builder
	rs := []rune(layout)
	for i := 0; i < len(rs); i++ {
		if rs[i] != '%' {
			b.WriteRune(rs[i])
			continue
		}
		i++
		if i >= len(rs) {
			return "", derr("date format: the format ends with a lone %%")
		}
		var sub string
		switch d := rs[i]; d {
		case '%':
			sub = "%"
		case 'Y':
			sub = strconv.Itoa(t.Year())
		case 'y':
			sub = fmt.Sprintf("%02d", t.Year()%100)
		case 'm':
			sub = fmt.Sprintf("%02d", int(t.Month()))
		case 'd':
			sub = fmt.Sprintf("%02d", t.Day())
		case 'e':
			sub = fmt.Sprintf("%2d", t.Day())
		case 'H':
			sub = fmt.Sprintf("%02d", t.Hour())
		case 'I':
			h := t.Hour() % 12
			if h == 0 {
				h = 12
			}
			sub = fmt.Sprintf("%02d", h)
		case 'M':
			sub = fmt.Sprintf("%02d", t.Minute())
		case 'S':
			sub = fmt.Sprintf("%02d", t.Second())
		case 'f':
			sub = fmt.Sprintf("%06d", t.Nanosecond()/1000)
		case 'p':
			sub = "AM"
			if t.Hour() >= 12 {
				sub = "PM"
			}
		case 'j':
			sub = fmt.Sprintf("%03d", t.YearDay())
		case 'a':
			sub = t.Weekday().String()[:3]
		case 'A':
			sub = t.Weekday().String()
		case 'b', 'h':
			sub = t.Month().String()[:3]
		case 'B':
			sub = t.Month().String()
		case 'u':
			w := int(t.Weekday())
			if w == 0 {
				w = 7
			}
			sub = strconv.Itoa(w)
		case 'w':
			sub = strconv.Itoa(int(t.Weekday()))
		case 'z':
			sub = offsetText(off, false)
		case 'Z':
			sub = offsetName(off)
		case 'c':
			sub, _ = strftime(t, "%a %b %e %H:%M:%S %Y")
		case 'x':
			sub, _ = strftime(t, "%m/%d/%y")
		case 'X', 'T':
			sub, _ = strftime(t, "%H:%M:%S")
		case 'F':
			sub, _ = strftime(t, "%Y-%m-%d")
		case 'D':
			sub, _ = strftime(t, "%m/%d/%y")
		case 'R':
			sub, _ = strftime(t, "%H:%M")
		default:
			return "", derr("date format: the directive %%%c is not supported", d)
		}
		b.WriteString(sub)
	}
	return b.String(), nil
}

// ---- stop ----

func opStop(config map[string]any) (map[string]any, error) {
	msg := []rune(orStr(config["message"], "the workflow was stopped here"))
	if len(msg) > 500 {
		msg = msg[:500]
	}
	// The author's own message: kept as written.
	return nil, DataOpError{Msg: string(msg)}
}

// ---- random ----

const symbols = "!#$%&*+-=?@^_~"
const ambiguous = "O0Il1|"

func flagOf(config map[string]any, name string, def bool) bool {
	v := config[name]
	if v == nil || pyEq(v, "") {
		return def
	}
	if s, ok := v.(string); ok {
		switch strings.ToLower(pyStrip(s)) {
		case "true", "1", "yes", "on":
			return true
		}
		return false
	}
	return pyTruthy(v)
}

// below is secrets.randbelow(n) for n >= 1.
func below(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err) // the operating system's random source failed
	}
	return int(v.Int64())
}

func opRandom(config map[string]any) (map[string]any, error) {
	op := orStr(config["op"], "")
	count, err := wholeOf(config, "count", dflt(1))
	if err != nil {
		return nil, err
	}
	if count < 1 || count > maxRandom {
		return nil, derr("random count must be 1 to %d", maxRandom)
	}
	var made []any
	switch op {
	case "text":
		length, err := wholeOf(config, "length", dflt(16))
		if err != nil {
			return nil, err
		}
		if length < 1 || length > 1024 {
			return nil, derr("random text length must be 1 to 1024")
		}
		var alphabet []rune
		if flagOf(config, "lower", true) {
			alphabet = append(alphabet, []rune("abcdefghijklmnopqrstuvwxyz")...)
		}
		if flagOf(config, "upper", true) {
			alphabet = append(alphabet, []rune("ABCDEFGHIJKLMNOPQRSTUVWXYZ")...)
		}
		if flagOf(config, "digits", true) {
			alphabet = append(alphabet, []rune("0123456789")...)
		}
		if flagOf(config, "symbols", false) {
			alphabet = append(alphabet, []rune(symbols)...)
		}
		if flagOf(config, "exclude_ambiguous", false) {
			kept := alphabet[:0:0]
			for _, c := range alphabet {
				if !strings.ContainsRune(ambiguous, c) {
					kept = append(kept, c)
				}
			}
			alphabet = kept
		}
		if len(alphabet) == 0 {
			return nil, derr("random text needs at least one kind of character")
		}
		for n := 0; n < count; n++ {
			s := make([]rune, length)
			for k := range s {
				s[k] = alphabet[below(len(alphabet))]
			}
			made = append(made, string(s))
		}
	case "number":
		low, err := wholeOf(config, "min", dflt(0))
		if err != nil {
			return nil, err
		}
		high, err := wholeOf(config, "max", dflt(100))
		if err != nil {
			return nil, err
		}
		if high < low {
			return nil, derr("random number: max must be at least min")
		}
		for n := 0; n < count; n++ {
			made = append(made, int64(low+below(high-low+1)))
		}
	case "uuid":
		for n := 0; n < count; n++ {
			var u [16]byte
			if _, err := rand.Read(u[:]); err != nil {
				panic(err)
			}
			u[6] = u[6]&0x0f | 0x40
			u[8] = u[8]&0x3f | 0x80
			made = append(made, fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:]))
		}
	case "pick":
		items, err := itemsOf(config)
		if err != nil {
			return nil, err
		}
		pool := append([]any{}, items...)
		if count > len(pool) {
			return nil, derr("random pick: cannot pick %d from %d items", count, len(pool))
		}
		for n := 0; n < count; n++ {
			k := below(len(pool))
			made = append(made, pool[k])
			pool = append(pool[:k], pool[k+1:]...)
		}
	default:
		return nil, derr("random op %s is unknown; use one of: text, number, uuid, pick", pyRepr(op))
	}
	return map[string]any{"value": made[0], "items": made, "count": int64(len(made))}, nil
}
