// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"math"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/aiusage"
)

func TestMain(m *testing.M) {
	standIn()
	os.Exit(m.Run())
}

func TestCount(t *testing.T) {
	text := func(kind Kind, tokens int) Piece {
		return Piece{Kind: kind, Text: strings.Repeat("é", int(math.Round(float64(tokens)*charsPerToken[kind]*100))/100)}
	}
	s := Session{Start: []Piece{text(Definitions, 1000)}, Turns: []Turn{
		{Written: []Piece{text(Calls, 100), text(Calls, 100)}, Read: []Piece{text(Results, 500)}},
		{Written: []Piece{text(Notes, 100)}, Read: []Piece{text(Placeholders, 300)}},
	}}
	c := s.Count()
	if c.Requests != 3 || c.Calls != 2 {
		t.Errorf("%d requests and %d calls, want 3 and 2", c.Requests, c.Calls)
	}
	if want := 2720 + 2*192 + 1025 + 227 + 681; c.New.Chars != want {
		t.Errorf("%d characters of new text, want %d", c.New.Chars, want)
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 2 }
	if !near(c.New.Tokens, 2100) {
		t.Errorf("%.0f tokens of new text, want 2100", c.New.Tokens)
	}
	// Three requests read 1000, 1700 and 2100 tokens, and the model writes 300.
	if !near(c.AllTurns.Tokens, 5100) {
		t.Errorf("%.0f tokens over all requests, want 5100", c.AllTurns.Tokens)
	}
	if got := c.times(30); got.Requests != 90 || got.New.Chars != 30*c.New.Chars {
		t.Errorf("30 sessions: %+v", got)
	}
	for in, want := range map[float64]int{0: 0, 87.4: 87, 1449: 1400, 35304: 35000} {
		if got := roundTokens(in); got != want {
			t.Errorf("%v is rounded to %d, want %d", in, got, want)
		}
	}
}

// TestDocument does every job on the normal size, which checks that each way does the job, and
// compares the counts with the table in the documentation. Run "go run ./tools/ai-usage -write"
// when it says the table is out of date.
func TestDocument(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("%s is not installed", tool)
			}
			t.Skipf("%s is not installed", tool)
		}
	}
	root, work := "../..", t.TempDir()
	bin, err := build(root, work)
	if err != nil {
		t.Fatal(err)
	}
	results, err := measure(context.Background(), bin, work, "normal", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if least := leastJob(results); math.Abs(aiusage.TokensPerJob-least) > 0.05*least {
		t.Errorf("the app counts %d tokens for a job; the smallest here takes %.0f", aiusage.TokensPerJob, least)
	}
	b, err := os.ReadFile(root + "/" + document)
	if err != nil {
		t.Fatal(err)
	}
	_, documented, _, err := tableIn(string(b), "normal")
	if err != nil {
		t.Fatal(err)
	}
	got, want := strings.Split(table(results), "\n"), strings.Split(documented, "\n")
	if len(got) != len(want) {
		t.Fatalf("%s has %d lines in its table, want %d", document, len(want), len(got))
	}
	for i := range got {
		if !sameLine(got[i], want[i]) {
			t.Errorf("%s is out of date:\n  it says %s\n  now     %s", document, want[i], got[i])
		}
	}
}

// leastJob is the new text, in tokens, of the smallest job that also runs without AI, done once by an
// AI tool that calls the APIs.
func leastJob(results []Result) float64 {
	least := math.Inf(1)
	for _, r := range results {
		alone := slices.ContainsFunc(jobs, func(j job) bool { return j.key == r.Job && j.alone != nil })
		if alone && r.Way == Direct {
			least = min(least, r.Count.New.Tokens/float64(r.Times))
		}
	}
	return least
}

var number = regexp.MustCompile(`\d[\d,]*`)

// sameLine says whether two lines of the table are the same but for small differences in numbers: ids,
// ports and dates differ from run to run, by up to 5%. The two estimates at the end are rounded to
// two digits, which can add as much again.
func sameLine(a, b string) bool {
	x, y := strings.Split(a, "|"), strings.Split(b, "|")
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if number.ReplaceAllString(x[i], "0") != number.ReplaceAllString(y[i], "0") {
			return false
		}
		m, n := number.FindString(x[i]), number.FindString(y[i])
		got, _ := strconv.ParseFloat(strings.ReplaceAll(m, ",", ""), 64)
		want, _ := strconv.ParseFloat(strings.ReplaceAll(n, ",", ""), 64)
		allowed := 0.05
		if i >= len(x)-3 {
			allowed = 0.1
		}
		if math.Abs(got-want) > allowed*want {
			return false
		}
	}
	return true
}
