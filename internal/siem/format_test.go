// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package siem

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/chain"
)

const (
	readLine   = `{"seq":1,"time":"2026-12-01T10:00:00Z","tool":"tool-a","connection":"hr","action":"find","ok":true,"hidden":3,"hosts":["hr.example.org"]}`
	changeLine = `{"seq":2,"prev":"aa","time":"2026-12-01T10:01:00Z","tool":"tool-a","connection":"crm","action":"update","change":true,"ok":true,"carried":[{"from":["hr","billing"],"kind":"email","n":2},{"from":["hr"],"kind":"name","n":1}]}`
)

func TestJSONLinesAreTheLogLines(t *testing.T) {
	for _, l := range []string{readLine, changeLine, `not json`} {
		if got := JSONL.Entry([]byte(l), "host-1").Data; string(got) != l {
			t.Fatalf("got %s, want %s", got, l)
		}
	}
}

func TestCEF(t *testing.T) {
	hash := func(l string) string { return chain.Hash([]byte(l)) }
	cases := []struct {
		line, want string
		sev        int
	}{
		{readLine, "CEF:0|InCentru|incentru|0.0.0-dev|call|Call|2|rt=1796119200000 dvchost=host-1 cs1Label=tool cs1=tool-a " +
			"cs2Label=connection cs2=hr act=find outcome=success cn1Label=seq cn1=1 cs4Label=hash cs4=" + hash(readLine) +
			" cn2Label=hidden cn2=3 cs5Label=hosts cs5=hr.example.org", 2},
		{changeLine, "CEF:0|InCentru|incentru|0.0.0-dev|change|Change|5|rt=1796119260000 dvchost=host-1 cs1Label=tool cs1=tool-a " +
			"cs2Label=connection cs2=crm act=update outcome=success cn1Label=seq cn1=2 cs3Label=prev cs3=aa cs4Label=hash cs4=" + hash(changeLine) +
			" flexString1Label=carried_from flexString1=billing,hr", 5},
	}
	for _, c := range cases {
		ev := CEF.Entry([]byte(c.line), "host-1")
		if string(ev.Data) != c.want || ev.Severity != c.sev || ev.MsgID != "activity" {
			t.Fatalf("got  %s (%d)\nwant %s", ev.Data, ev.Severity, c.want)
		}
	}
}

func TestCEFKinds(t *testing.T) {
	for line, prefix := range map[string]string{
		`{"seq":3,"tool":"incentru Client","restart":{"file":"old.log"}}`:     "|log-start|New activity log|4|",
		`{"seq":3,"tool":"t","ok":false,"refused":true}`:                      "|refused|Call refused|7|",
		`{"seq":3,"tool":"t","ok":true,"reveal":"session","revealed":2}`:      "|reveal|Values shown to a person|6|",
		`{"seq":3,"tool":"t","ok":true,"change":true,"approval":"requested"}`: "|approval-requested|Change approval requested|4|",
		`{"seq":3,"tool":"t","ok":true,"change":true,"dry_run":true}`:         "|call|Call|2|",
		`{"seq":3,"tool":"t","ok":false}`:                                     "|call|Call|2|",
		`{"seq":3,"tool":`:                                                    "|unreadable|Line cannot be read|5|",
	} {
		got := string(CEF.Entry([]byte(line), "h").Data)
		if !strings.Contains(got, prefix) {
			t.Errorf("%s: got %s", line, got)
		}
	}
	got := string(CEF.Entry([]byte(`{"seq":3,"tool":"t","ok":false}`), "h").Data)
	if !strings.Contains(got, "outcome=failure") {
		t.Errorf("a failed call: %s", got)
	}
	got = string(CEF.Entry([]byte(`{"seq":3,"tool":"t","ok":true,"change":true,"dry_run":true}`), "h").Data)
	if !strings.Contains(got, "cat=dry-run") {
		t.Errorf("a dry run: %s", got)
	}
}

func TestCEFEscaping(t *testing.T) {
	line := `{"seq":4,"tool":"a|b\\c","connection":"x=y","action":"line1\nline2","ok":true,"approval":"Approved|x"}`
	got := string(CEF.Entry([]byte(line), "h").Data)
	for _, want := range []string{`cs1=a|b\\c `, `cs2=x\=y `, `act=line1\nline2 `, `|approval-approvedx|Change approval approvedx|`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	if got := string(cef(Kind{`a|b\c`, "n\nm", 1}, &extension{})); got != `CEF:0|InCentru|incentru|0.0.0-dev|a\|b\\c|n m|1|` {
		t.Errorf("header: %s", got)
	}
}

func TestAlert(t *testing.T) {
	a := Alert{Seq: 5, After: 4, Problem: "does not follow entry 4: one of the two was changed"}
	ev := CEF.Alert(a, "h")
	if !strings.HasPrefix(string(ev.Data), "CEF:0|InCentru|incentru|0.0.0-dev|chain-broken|Activity log does not follow on|9|") ||
		!strings.Contains(string(ev.Data), `msg=entry 5 does not follow entry 4: one of the two was changed cn1Label=seq cn1=5 cn2Label=after cn2=4`) ||
		ev.Severity != 9 || ev.MsgID != "chain" {
		t.Fatalf("cef: %s", ev.Data)
	}
	var j struct {
		Alert   string
		Seq     uint64
		Problem string
	}
	if err := json.Unmarshal(JSONL.Alert(a, "h").Data, &j); err != nil || j.Alert != "chain" || j.Seq != 5 || j.Problem != a.String() {
		t.Fatalf("jsonl: %+v %v", j, err)
	}
}

func TestCEFNamesThePairedApp(t *testing.T) {
	line := `{"seq":3,"time":"2026-12-01T10:00:00Z","tool":"incentru Client","ok":true,"change":true,` +
		`"approval":"approved","approval_id":"c1","app":"Front desk","app_key":"ab12","session":"abcdefgh"}`
	got := string(CEF.Entry([]byte(line), "host-1").Data)
	if !strings.Contains(got, " suser=Front desk suid=ab12 requestContext=abcdefgh") {
		t.Fatalf("got %s", got)
	}
}
