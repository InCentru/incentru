// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// listCell is one cell of a spreadsheet: its text as it is shown, and the number stored in it, or "".
type listCell struct{ text, raw string }

func listCellOf(t *connector.Table, row, col int) listCell {
	var c listCell
	if col < len(t.Rows[row]) {
		c.text = t.Rows[row][col]
	}
	if row < len(t.Raw) && col < len(t.Raw[row]) {
		c.raw = t.Raw[row][col]
	}
	return c
}

// colReader turns the cells of one column into the values of one input. What a cell means is
// decided once for the whole column where the cell alone does not say: whether 1,200 is a
// thousand or one and a bit, and whether 03/04 is in March or in April.
type colReader struct {
	in   contract.TaskInput
	lang string
	// words translates a text of the task's module, and may be nil.
	words func(string) string
	// whole says the input takes whole numbers only.
	whole bool
	// decimal is the column's decimal sign, and order that of its dates ("dm" or "md"); zero when
	// the column does not say.
	decimal  byte
	order    string
	date1904 bool
	// find looks up the person or the thing a text names, for an input that picks one.
	find *finder
}

// learn takes in the column's cells before any is read.
func (r *colReader) learn(cells []listCell) {
	switch r.in.Type {
	case "number":
		r.decimal = decimalSign(cells)
	case "date", "datetime":
		r.order = dateOrder(cells)
	}
}

func bad(format string, args ...i18n.Msg) *i18n.Msg { return note(i18n.F(format, args...)) }

// read is the input's value for a cell that is not empty, or why it has none. typed names the
// person or the thing when the index does not have it and it goes on as it was written.
func (r *colReader) read(c listCell) (value any, typed string, why *i18n.Msg) {
	switch r.in.Type {
	case "number":
		n, why := r.number(c)
		if why != nil {
			return nil, "", why
		}
		return n, "", nil
	case "yes_no":
		if yes, ok := r.yesNo(c.text); ok {
			return yes, "", nil
		}
		return nil, "", bad(`"%s" is neither yes nor no.`, i18n.V(c.text))
	case "date", "datetime":
		s, why := r.day(c)
		return s, "", why
	case "choice", "period":
		options := r.in.Options
		if r.in.Type == "period" && len(options) == 0 {
			for _, p := range contract.PeriodOptions {
				options = append(options, contract.Option{Value: p, Label: strings.ReplaceAll(p, "_", " ")})
			}
		}
		v, why := r.choice(options, c.text)
		return v, "", why
	case "list":
		all := parts(c.full())
		if len(r.in.Options) > 0 {
			for i, x := range all {
				if all[i], why = r.choice(r.in.Options, x.(string)); why != nil {
					return nil, "", why
				}
			}
		}
		return all, "", nil
	}
	if !contract.IsIndexKind(r.in.Type) {
		return c.full(), "", nil
	}
	if !r.in.Many {
		return r.find.one(c.full())
	}
	var all []any
	for _, x := range parts(c.full()) {
		v, t, why := r.find.one(x.(string))
		if why != nil {
			return nil, "", why
		}
		all, typed = append(all, v), cmp.Or(typed, t)
	}
	return all, typed, nil
}

// choice is the value of the option the text names, by its value or its label.
func (r *colReader) choice(options []contract.Option, text string) (any, *i18n.Msg) {
	for _, same := range []func(a, b string) bool{func(a, b string) bool { return a == b }, sameText} {
		for _, o := range options {
			if same(o.Value, text) || o.Label != "" && (same(o.Label, text) || same(r.say(o.Label), text)) {
				return o.Value, nil
			}
		}
	}
	return nil, bad(`"%s" is not one of the choices.`, i18n.V(text))
}

func (r *colReader) say(s string) string {
	if r.words != nil {
		if t := r.words(s); t != s {
			return t
		}
	}
	return i18n.T(r.lang, s)
}

// full is the cell as text. A long number shown as 4.07E+11 is written out.
func (c listCell) full() string {
	if c.raw != "" && shortened.MatchString(c.text) {
		if n, err := strconv.ParseFloat(c.raw, 64); err == nil {
			return strconv.FormatFloat(n, 'f', -1, 64)
		}
	}
	return c.text
}

var shortened = regexp.MustCompile(`^-?\d(?:[.,]\d+)?[eE]\+?\d+$`)

// parts are the items of a cell that holds several, one on each line or between commas or
// semicolons.
func parts(text string) []any { return splitList(strings.ReplaceAll(text, ";", ",")) }

func foldText(s string) string { return strings.Join(strings.Fields(index.Fold(s)), " ") }

func sameText(a, b string) bool { return foldText(a) == foldText(b) }

func (r *colReader) yesNo(s string) (yes, ok bool) {
	switch s := foldText(s); {
	case slices.Contains([]string{"yes", "y", "true", "on", "1", "x", "✓", "✔"}, s), s == foldText(i18n.T(r.lang, "yes")):
		return true, true
	case slices.Contains([]string{"no", "n", "false", "off", "0", "-"}, s), s == foldText(i18n.T(r.lang, "No")):
		return false, true
	}
	return false, false
}

// The ways a number is written. Spaces and apostrophes only ever stand between thousands.
var (
	numberChars = regexp.MustCompile(`^[+-]?[\d.,]+$`)
	spaced      = regexp.MustCompile(`^([+-]?\d{1,3})((?:[ '’\x{00a0}\x{2009}\x{202f}]\d{3})+)([.,]\d+)?$`)
	thousands   = regexp.MustCompile(`^[+-]?\d{1,3}(?:[.,]\d{3})+$`)
	eitherWay   = regexp.MustCompile(`^[+-]?[1-9]\d{0,2}[.,]\d{3}$`)
)

// plainNumber is s without the signs between its thousands, when it is written as a number is.
func plainNumber(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if m := spaced.FindStringSubmatch(s); m != nil {
		s = m[1] + strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, m[2]) + m[3]
	}
	return s, numberChars.MatchString(s) && strings.ContainsAny(s, "0123456789")
}

// signOf is the decimal sign a number is written with, as far as it alone says, or 0.
func signOf(s string) byte {
	dot, comma := strings.Count(s, "."), strings.Count(s, ",")
	other := func(b byte) byte {
		if b == '.' {
			return ','
		}
		return '.'
	}
	switch {
	case dot > 0 && comma > 0:
		return s[strings.LastIndexAny(s, ".,")]
	case dot+comma == 0 || eitherWay.MatchString(s):
		return 0
	case dot+comma == 1:
		return s[strings.IndexAny(s, ".,")]
	}
	return other(s[strings.IndexAny(s, ".,")])
}

// decimalSign is the decimal sign the column's numbers are written with, or 0 when none says or
// they disagree.
func decimalSign(cells []listCell) byte {
	var found byte
	for _, c := range cells {
		if c.raw != "" {
			continue
		}
		s, ok := plainNumber(c.text)
		if !ok {
			continue
		}
		switch b := signOf(s); {
		case b == 0:
		case found == 0:
			found = b
		case found != b:
			return 0
		}
	}
	return found
}

func (r *colReader) number(c listCell) (float64, *i18n.Msg) {
	n, why := r.anyNumber(c)
	if why == nil && r.whole && n != math.Trunc(n) {
		return 0, bad("%s is not a whole number.", i18n.V(c.text))
	}
	return n, why
}

func (r *colReader) anyNumber(c listCell) (float64, *i18n.Msg) {
	no := bad(`"%s" is not a number.`, i18n.V(c.text))
	if strings.HasSuffix(c.text, "%") {
		return 0, no // 20% is stored as 0.2: which of the two is meant is not for incentru to say
	}
	if c.raw != "" {
		n, err := strconv.ParseFloat(c.raw, 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return 0, no
		}
		// Fifteen digits, as spreadsheet programs count: 0.1+0.2 is 0.3.
		n, _ = strconv.ParseFloat(strconv.FormatFloat(n, 'g', 15, 64), 64)
		return n, nil
	}
	s, ok := plainNumber(c.text)
	if !ok {
		return 0, no
	}
	sign := signOf(s)
	if sign == 0 && strings.ContainsAny(s, ".,") {
		// One sign with three digits after it.
		switch {
		case r.decimal != 0:
			sign = r.decimal
		case r.whole:
			sign = ',' + '.' - s[strings.IndexAny(s, ".,")]
		default:
			joined := strings.NewReplacer(".", "", ",", "").Replace(s)
			// With other than three digits after it, the point can only be a decimal one.
			point := strings.Replace(s, ",", ".", 1) + "0"
			if short, ok := strings.CutSuffix(point, "00"); ok {
				point = short
			}
			return 0, bad("%s can be read in two ways. Write %s or %s.", i18n.V(c.text), i18n.V(joined), i18n.V(point))
		}
	}
	whole, fraction, _ := strings.Cut(s, string(sign))
	if sign == 0 {
		whole, fraction = s, ""
	}
	if strings.ContainsAny(whole, ".,") {
		if !thousands.MatchString(whole) || strings.Contains(whole, ".") && strings.Contains(whole, ",") {
			return 0, no
		}
		whole = strings.NewReplacer(".", "", ",", "").Replace(whole)
	}
	n, err := strconv.ParseFloat(whole+"."+fraction+"0", 64)
	if err != nil {
		return 0, no
	}
	return n, nil
}

var (
	isoDay    = regexp.MustCompile(`^(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})$`)
	dottedDay = regexp.MustCompile(`^(\d{1,2})\.\s?(\d{1,2})\.\s?(\d{4})$`)
	slashDay  = regexp.MustCompile(`^(\d{1,2})[/-](\d{1,2})[/-](\d{4})$`)
	clockTime = regexp.MustCompile(`^(.+?)(?:T|,?\s+)(\d{1,2}):(\d{2})(?::\d{2})?$`)
)

// dateOrder is "dm" or "md" when a date of the column can only be read one way, and "" when none
// says or they disagree.
func dateOrder(cells []listCell) string {
	found := ""
	for _, c := range cells {
		text := c.text
		if m := clockTime.FindStringSubmatch(text); m != nil {
			text = m[1]
		}
		m := slashDay.FindStringSubmatch(text)
		if m == nil || c.stored() {
			continue
		}
		first, _ := strconv.Atoi(m[1])
		second, _ := strconv.Atoi(m[2])
		order := ""
		switch {
		case first > 12:
			order = "dm"
		case second > 12:
			order = "md"
		default:
			continue
		}
		if found != "" && found != order {
			return ""
		}
		found = order
	}
	return found
}

// stored says the cell holds a date as a spreadsheet program stores one: a number that is shown
// as something else.
func (c listCell) stored() bool { return c.raw != "" && c.raw != c.text }

// day is a date input's value, 2026-04-03, or a date and time's, 2026-04-03T09:30.
func (r *colReader) day(c listCell) (any, *i18n.Msg) {
	no := bad(`"%s" is not a date. Write it as 2026-04-03.`, i18n.V(c.text))
	out := func(t time.Time) (any, *i18n.Msg) {
		if r.in.Type == "datetime" {
			return t.Format("2006-01-02T15:04"), nil
		}
		return t.Format(time.DateOnly), nil
	}
	if c.stored() {
		n, err := strconv.ParseFloat(c.raw, 64)
		if err != nil {
			return nil, no
		}
		t, err := excelize.ExcelDateToTime(n, r.date1904)
		if err != nil {
			return nil, no
		}
		return out(t.Round(time.Minute))
	}
	text, hour, minute := c.text, 0, 0
	if m := clockTime.FindStringSubmatch(text); m != nil {
		text = strings.TrimSpace(m[1])
		hour, _ = strconv.Atoi(m[2])
		minute, _ = strconv.Atoi(m[3])
	}
	var y, m, d string
	if x := isoDay.FindStringSubmatch(text); x != nil {
		y, m, d = x[1], x[2], x[3]
	} else if x := dottedDay.FindStringSubmatch(text); x != nil {
		y, m, d = x[3], x[2], x[1]
	} else if x := slashDay.FindStringSubmatch(text); x != nil {
		first, _ := strconv.Atoi(x[1])
		second, _ := strconv.Atoi(x[2])
		order := r.order
		switch {
		case order != "" || first == second:
		case first > 12:
			order = "dm"
		case second > 12:
			order = "md"
		default:
			return nil, bad("%s can be read in two ways. Write %s or %s.", i18n.V(c.text),
				i18n.V(dayText(x[3], x[2], x[1])), i18n.V(dayText(x[3], x[1], x[2])))
		}
		y, m, d = x[3], x[2], x[1]
		if order == "md" {
			m, d = x[1], x[2]
		}
	} else {
		return nil, no
	}
	t, err := time.Parse(time.DateOnly, dayText(y, m, d))
	if err != nil || hour > 23 || minute > 59 {
		return nil, no
	}
	return out(t.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute))
}

func dayText(y, m, d string) string {
	pad := func(s string) string {
		if len(s) == 1 {
			return "0" + s
		}
		return s
	}
	return y + "-" + pad(m) + "-" + pad(d)
}
