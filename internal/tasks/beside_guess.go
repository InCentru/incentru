// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// The guesses on what a group of differences comes from. A guess is only given when it holds for
// every one of them, and its sentence never quotes a value: an AI tool may read it.
const (
	guessCutScript     = "cut_script"
	guessCutTask       = "cut_task"
	guessCapitals      = "capitals"
	guessSpaces        = "spaces"
	guessAccents       = "accents"
	guessNumber        = "number"
	guessDate          = "date"
	guessDateDM        = "date_dm"
	guessDateMD        = "date_md"
	guessEmptyScript   = "empty_script"
	guessEmptyTask     = "empty_task"
	guessBeforeScript  = "before_script"
	guessBeforeTask    = "before_task"
	guessAfterScript   = "after_script"
	guessAfterTask     = "after_task"
	guessSkippedScript = "skipped_script"
	guessSkippedTask   = "skipped_task"
)

type besideGuess struct {
	kind string
	// At is where a value was cut, and gap how many spaces came right after: a system drops the
	// spaces at the end, so a value cut after one is shorter.
	at, gap int
	of      string
}

func (g besideGuess) reaches(at int) bool { return g.at <= at && at <= g.at+g.gap }

// name tells the guess apart from others in a later comparison.
func (g besideGuess) name() string {
	switch {
	case g.at > 0:
		return g.kind + "_" + strconv.Itoa(g.at)
	case g.of != "":
		return g.kind + ":" + g.of
	}
	return g.kind
}

// say is the guess in words.
func (g besideGuess) say() *i18n.Msg {
	n := i18n.V(strconv.Itoa(g.at))
	switch g.kind {
	case guessCutScript:
		return note(i18n.F("The script cuts at %s letters.", n))
	case guessCutTask:
		return note(i18n.F("The task cuts at %s letters.", n))
	case guessCapitals:
		return note(i18n.F("Only capital letters differ."))
	case guessSpaces:
		return note(i18n.F("Only spaces differ."))
	case guessAccents:
		return note(i18n.F("Only accents differ, such as ș and s."))
	case guessNumber:
		return note(i18n.F("The same number, written another way."))
	case guessDate, guessDateDM, guessDateMD:
		return note(i18n.F("The same date, written another way."))
	case guessEmptyScript:
		return note(i18n.F("The script leaves it empty."))
	case guessEmptyTask:
		return note(i18n.F("The task leaves it empty."))
	case guessBeforeScript:
		return note(i18n.F("The script always puts the same text before it."))
	case guessBeforeTask:
		return note(i18n.F("The task always puts the same text before it."))
	case guessAfterScript:
		return note(i18n.F("The script always puts the same text after it."))
	case guessAfterTask:
		return note(i18n.F("The task always puts the same text after it."))
	case guessSkippedScript:
		return note(i18n.F("The script skips every row without %s.", i18n.V(g.of)))
	case guessSkippedTask:
		return note(i18n.F("The task skips every row without %s.", i18n.V(g.of)))
	}
	return nil
}

// guessOf is the first guess that holds for one pair of values that are not the same.
func guessOf(script, task string) besideGuess {
	script, task = strings.TrimSpace(script), strings.TrimSpace(task)
	kind := ""
	switch {
	case script == "":
		kind = guessEmptyScript
	case task == "":
		kind = guessEmptyTask
	case strings.EqualFold(script, task):
		kind = guessCapitals
	case noSpaces(script) == noSpaces(task):
		kind = guessSpaces
	case index.Fold(script) == index.Fold(task):
		kind = guessAccents
	case sameNumber(script, task):
		kind = guessNumber
	default:
		kind = sameMoment(script, task)
	}
	if kind != "" {
		return besideGuess{kind: kind}
	}
	if gap, ok := cutOf(script, task); ok {
		return besideGuess{kind: guessCutScript, at: utf8.RuneCountInString(script), gap: gap}
	}
	if gap, ok := cutOf(task, script); ok {
		return besideGuess{kind: guessCutTask, at: utf8.RuneCountInString(task), gap: gap}
	}
	return besideGuess{}
}

// cutOf says short is the beginning of long, and how many spaces follow it there.
func cutOf(short, long string) (gap int, ok bool) {
	rest, ok := strings.CutPrefix(long, short)
	return len(rest) - len(strings.TrimLeft(rest, " ")), ok
}

func noSpaces(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// sameNumber says two texts are one number written in two ways: 1234.50, 1 234.5 and 1,234.5.
func sameNumber(a, b string) bool {
	for _, x := range numbersOf(a) {
		for _, y := range numbersOf(b) {
			if x.Cmp(y) == 0 {
				return true
			}
		}
	}
	return false
}

var numberText = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// numbersOf are the numbers a text can be read as. Signs that can only be between thousands, or
// only before the decimals, are read that way.
func numbersOf(s string) []*big.Rat {
	s, ok := plainNumber(s)
	if !ok || len(s) > 40 {
		return nil
	}
	var out []*big.Rat
	for _, sign := range []string{".", ","} {
		other := ","
		if sign == "," {
			other = "."
		}
		whole, rest, _ := strings.Cut(s, sign)
		if groups := strings.Split(strings.TrimPrefix(whole, "-"), other); len(groups) > 1 {
			if len(groups[0]) == 0 || len(groups[0]) > 3 {
				continue
			}
			fine := true
			for _, g := range groups[1:] {
				fine = fine && len(g) == 3
			}
			if !fine {
				continue
			}
		}
		text := strings.ReplaceAll(whole, other, "")
		if rest != "" {
			text += "." + rest
		}
		if n, ok := new(big.Rat).SetString(text); ok && numberText.MatchString(text) {
			out = append(out, n)
		}
	}
	return out
}

// sameMoment says two texts are one date, or date and time, written in two ways, and whether that
// takes a day before the month or a month before the day.
func sameMoment(a, b string) string {
	for _, dm := range []bool{true, false} {
		x, turnedX, okX := momentOf(a, dm)
		y, turnedY, okY := momentOf(b, dm)
		if !okX || !okY || !x.Equal(y) {
			continue
		}
		switch {
		case !turnedX && !turnedY:
			return guessDate
		case dm:
			return guessDateDM
		}
		return guessDateMD
	}
	return ""
}

// momentOf reads a date and time. Turned says the text alone doesn't say which number is the month.
func momentOf(s string, dm bool) (t time.Time, turned, ok bool) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), false, true
	}
	hour, minute, second := 0, 0, 0
	if m := momentTime.FindStringSubmatch(s); m != nil {
		s = m[1]
		hour, _ = strconv.Atoi(m[2])
		minute, _ = strconv.Atoi(m[3])
		second, _ = strconv.Atoi(m[4])
	}
	var y, mo, d string
	if m := isoDay.FindStringSubmatch(s); m != nil {
		y, mo, d = m[1], m[2], m[3]
	} else if m := dottedDay.FindStringSubmatch(s); m != nil {
		d, mo, y = m[1], m[2], m[3]
	} else if m := slashDay.FindStringSubmatch(s); m != nil {
		turned = true
		if d, mo, y = m[1], m[2], m[3]; !dm {
			d, mo = mo, d
		}
	} else if m := compactDay.FindStringSubmatch(s); m != nil {
		y, mo, d = m[1], m[2], m[3]
	} else {
		return time.Time{}, false, false
	}
	t, err := time.Parse(time.DateOnly, dayText(y, mo, d))
	if err != nil || hour > 23 || minute > 59 || second > 59 {
		return time.Time{}, false, false
	}
	return t.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute + time.Duration(second)*time.Second), turned, true
}

var (
	momentTime = regexp.MustCompile(`^(.+?)(?:T|,?\s+)(\d{1,2}):(\d{2})(?::(\d{2})(?:\.\d+)?)?Z?$`)
	compactDay = regexp.MustCompile(`^((?:19|20)\d{2})(\d{2})(\d{2})$`)
)

// besideAround is the text one side has before or after the other's, as long as it is the same
// text for every pair.
type besideAround struct {
	beforeScript, beforeTask, afterScript, afterTask string
}

func aroundOf(script, task string) *besideAround {
	script, task = strings.TrimSpace(script), strings.TrimSpace(task)
	a := &besideAround{}
	if script == "" || task == "" {
		return a
	}
	a.beforeScript, _ = strings.CutSuffix(script, task)
	a.beforeTask, _ = strings.CutSuffix(task, script)
	a.afterScript, _ = strings.CutPrefix(script, task)
	a.afterTask, _ = strings.CutPrefix(task, script)
	if len(script) <= len(task) || !strings.HasSuffix(script, task) {
		a.beforeScript = ""
	}
	if len(task) <= len(script) || !strings.HasSuffix(task, script) {
		a.beforeTask = ""
	}
	if len(script) <= len(task) || !strings.HasPrefix(script, task) {
		a.afterScript = ""
	}
	if len(task) <= len(script) || !strings.HasPrefix(task, script) {
		a.afterTask = ""
	}
	return a
}

// with is what is still the same for all with one more pair. Nil stands for no pair yet.
func (a *besideAround) with(script, task string) *besideAround {
	return a.and(aroundOf(script, task))
}

func (a *besideAround) and(b *besideAround) *besideAround {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	both := func(x, y string) string {
		if x == y {
			return x
		}
		return ""
	}
	return &besideAround{both(a.beforeScript, b.beforeScript), both(a.beforeTask, b.beforeTask), both(a.afterScript, b.afterScript), both(a.afterTask, b.afterTask)}
}

func (a *besideAround) guess() besideGuess {
	switch {
	case a == nil:
	case a.beforeScript != "":
		return besideGuess{kind: guessBeforeScript}
	case a.beforeTask != "":
		return besideGuess{kind: guessBeforeTask}
	case a.afterScript != "":
		return besideGuess{kind: guessAfterScript}
	case a.afterTask != "":
		return besideGuess{kind: guessAfterTask}
	}
	return besideGuess{}
}
