// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// routineLib adds what the expressions of routines, watches and task steps see to the expression language:
//
//   - event: the change that started the routine, {kind, system, item};
//   - found: what the routine's checks found, a list of {watch, system, count, says, items};
//   - items: the items a watch's read gives;
//   - now: the time the routine or watch runs or the task's step is worked out, as RFC 3339 text;
//   - fact(item, label): the value of one of a record's facts, or "";
//   - amount(text): the first number in a text such as "740.00 EUR", or 0;
//   - day(time) and day(time, days): the calendar day of a time as text such as "2026-12-17",
//     moved by a number of days: day(now, -1) is yesterday;
//   - first_name(name) and last_name(name): a person's name as "Ana Maria" and "Popescu": the
//     last word is the last name, and a name of one word is a first name.
type routineLib struct{}

func (routineLib) CompileOptions() []cel.EnvOption {
	dyn := cel.DynType
	return []cel.EnvOption{
		cel.Variable("event", dyn),
		cel.Variable("found", dyn),
		cel.Variable("items", dyn),
		cel.Variable("now", dyn),
		cel.Function("fact", cel.Overload("fact_dyn_string", []*cel.Type{dyn, cel.StringType}, cel.StringType,
			cel.BinaryBinding(func(item, label ref.Val) ref.Val {
				return types.String(Fact(native(item), string(label.(types.String))))
			}))),
		cel.Function("amount", cel.Overload("amount_dyn", []*cel.Type{dyn}, cel.DoubleType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				return types.Double(Amount(scalarText(native(v))))
			}))),
		cel.Function("first_name", cel.Overload("first_name_dyn", []*cel.Type{dyn}, cel.StringType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				first, _ := SplitName(scalarText(native(v)))
				return types.String(first)
			}))),
		cel.Function("last_name", cel.Overload("last_name_dyn", []*cel.Type{dyn}, cel.StringType,
			cel.UnaryBinding(func(v ref.Val) ref.Val {
				_, last := SplitName(scalarText(native(v)))
				return types.String(last)
			}))),
		cel.Function("day",
			cel.Overload("day_string", []*cel.Type{cel.StringType}, cel.StringType,
				cel.UnaryBinding(func(v ref.Val) ref.Val { return dayVal(v, 0) })),
			cel.Overload("day_string_int", []*cel.Type{cel.StringType, cel.IntType}, cel.StringType,
				cel.BinaryBinding(func(v, n ref.Val) ref.Val { return dayVal(v, int(n.(types.Int))) })),
			cel.Overload("day_timestamp", []*cel.Type{cel.TimestampType}, cel.StringType,
				cel.UnaryBinding(func(v ref.Val) ref.Val { return dayVal(v, 0) })),
			cel.Overload("day_timestamp_int", []*cel.Type{cel.TimestampType, cel.IntType}, cel.StringType,
				cel.BinaryBinding(func(v, n ref.Val) ref.Val { return dayVal(v, int(n.(types.Int))) }))),
	}
}

// SplitName splits a person's name into first and last name: the last word is the last name.
func SplitName(name string) (first, last string) {
	words := strings.Fields(name)
	if len(words) < 2 {
		return strings.Join(words, ""), ""
	}
	return strings.Join(words[:len(words)-1], " "), words[len(words)-1]
}

func dayVal(v ref.Val, days int) ref.Val {
	var t time.Time
	switch v := v.(type) {
	case types.String:
		var err error
		if t, err = parseDay(string(v)); err != nil {
			return types.NewErr("%v", err)
		}
	case types.Timestamp:
		t = v.Time.UTC()
	default:
		return types.NewErr("day: want a time, got %s", v.Type().TypeName())
	}
	return types.String(t.AddDate(0, 0, days).Format(time.DateOnly))
}

// parseDay reads an RFC 3339 time, keeping its own offset, or a date such as 2026-12-17.
func parseDay(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("day: %q is not a time such as 2026-12-17T08:00:00Z or a date such as 2026-12-17", s)
}

func (routineLib) ProgramOptions() []cel.ProgramOption { return nil }

// Fact is the value of a record's fact with the label, compared without case, or "". The
// record's facts are a map from label to value, or a list of {label, value}.
func Fact(item any, label string) string {
	m, _ := item.(map[string]any)
	switch facts := m["facts"].(type) {
	case map[string]any:
		for k, v := range facts {
			if strings.EqualFold(k, label) {
				return scalarText(v)
			}
		}
	case map[string]string:
		for k, v := range facts {
			if strings.EqualFold(k, label) {
				return v
			}
		}
	case []any:
		for _, f := range facts {
			fm, _ := f.(map[string]any)
			if l, _ := fm["label"].(string); strings.EqualFold(l, label) {
				return scalarText(fm["value"])
			}
		}
	}
	return ""
}

var amountRe = regexp.MustCompile(`-?[0-9][0-9.,' ]*`)

// Amount is the first number in s, such as 740 in "740.00 EUR" or 1234.5 in "€1.234,50": of a
// point and a comma, the last one written is the decimal mark. It is 0 when s has no number.
func Amount(s string) float64 {
	n := strings.TrimSpace(amountRe.FindString(s))
	n = strings.NewReplacer(" ", "", "'", "").Replace(n)
	if n == "" {
		return 0
	}
	dot, comma := strings.LastIndex(n, "."), strings.LastIndex(n, ",")
	switch {
	case dot >= 0 && comma >= 0 && comma > dot:
		n = strings.ReplaceAll(n, ".", "")
		n = strings.Replace(n, ",", ".", 1)
	case dot >= 0 && comma >= 0:
		n = strings.ReplaceAll(n, ",", "")
	case comma >= 0 && len(n)-comma-1 != 3:
		n = strings.ReplaceAll(n, ",", ".")
	case comma >= 0:
		n = strings.ReplaceAll(n, ",", "")
	}
	if strings.Count(n, ".") > 1 {
		n = strings.ReplaceAll(n, ".", "")
	}
	f, err := strconv.ParseFloat(strings.TrimRight(n, "."), 64)
	if err != nil {
		return 0
	}
	return f
}

// CompileTask says whether a task's or a routine's expression compiles.
func CompileTask(expr string) error {
	_, err := program(expr)
	return err
}
