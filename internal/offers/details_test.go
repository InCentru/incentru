// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package offers

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/copies"
)

var people = []copies.Word{
	{Text: "Ion Popescu", Person: 1, Kind: "name"}, {Text: "ion.popescu@firma.ro", Person: 1, Kind: "email"},
	{Text: "ipopescu", Person: 1, Kind: "name"}, {Text: "support", Person: 2, Kind: "name"},
	{Text: "Acme Tools", Person: 1, Kind: "name", Own: true},
}

func deskFinder() *Finder {
	return NewFinder(people, []string{"desk.acme.ro", "WS-ION", "127.0.0.1", "api.desk.dev"}, []byte(deskModule))
}

func TestDetailsAreFound(t *testing.T) {
	f := deskFinder()
	for text, want := range map[string]Kind{
		"Close for Ion Popescu":                       KindPerson,
		"Ask IPOPESCU first":                          KindPerson,
		"For acme  tools only":                        KindPerson,
		"Runs on WS-ION":                              KindPerson,
		"See desk.acme.ro for more":                   KindPerson,
		"Write to maria@firma.ro":                     KindMail,
		"Call +40 722 123 456":                        KindNumber,
		"Call 0722123456":                             KindNumber,
		"See https://intranet/help":                   KindAddress,
		"See http://files.firma.ro/a?b=c":             KindAddress,
		"The server is mail.firma.ro":                 KindAddress,
		"@firma.ro":                                   KindAddress,
		"Adds @firma.ro to the login":                 KindAddress,
		".firma.ro":                                   KindAddress,
		"https://{shop}.firma.ro/x":                   KindAddress,
		"_dmarc.firma.ro":                             KindAddress,
		"The server is db01.corp":                     KindAddress,
		"The server is printer.lan":                   KindAddress,
		"The server is 10.20.30.40":                   KindAddress,
		"The server is fd12:3456:789a::1":             KindAddress,
		"The card is 00:1b:44:11:3a:b7":               KindAddress,
		"It is in /home/ion/reports":                  KindFolder,
		`It is in C:\Users\Ion`:                       KindFolder,
		`It is in \\files\share`:                      KindFolder,
		"Close for [name 1]":                          KindStandIn,
		"Order postgres://db1/orders":                 KindAddress,
		"Ask ion@odata.firma.ro":                      KindMail,
		"Call (0722 123 456":                          KindNumber,
		"Close for [address]":                         KindStandIn,
		"The key is ghp_" + strings.Repeat("aB3", 12): KindSecret,
	} {
		for how, name := range map[as]string{asWords: "text", asValue: "value"} {
			got := f.find(text, how)
			if len(got) == 0 || got[0].Look || got[0].Kind != want {
				t.Errorf("%s %q: %+v, want %s", name, text, got, want)
			}
		}
		if clean := f.Clean(text); want != KindStandIn && (clean == text || strings.Contains(strings.ToLower(clean), "popescu")) {
			t.Errorf("%q is cleaned to %q", text, clean)
		}
	}
}

func TestWhatIsNobodysStays(t *testing.T) {
	f := deskFinder()
	for _, text := range []string{"Close a ticket", "ada@example.org", "https://example.com/a", "See https://api.desk.dev/v2", "192.0.2.7",
		"2026-01-15", "Version 2.4.1", "e.g. a note", "at 10:20:30", "3 of 10",
		"it starts with https://.", "KnowledgeBase::Answer", "owners@odata.bind", "@odata.id", "@odata.type"} {
		if got := f.find(text, asWords); len(got) > 0 {
			t.Errorf("%q: %+v", text, got)
		}
	}
	// What the integration itself uses, or what can also be a field, only a person can tell.
	for _, text := range []string{"Send it to support", "user.name", "notes.md", "1000 (100 a page)", "INV/2026/00012", "+40 700 000 001"} {
		if got := f.find(text, asWords); len(got) != 1 || !got[0].Look {
			t.Errorf("%q: %+v", text, got)
		}
	}
	for _, expr := range []string{"'users[0][name]'", "'criteria[' + input.n + '][value]'", "input.k + '[value]=' + input.v", "'[id]'", "r.t.body.id", "get(r.t.body, 'comment.internal', '')", "{'team.home': r.t.body.user.name}", "r.t.body.support"} {
		f.code(expr, false, func(s string, how as) {
			for _, d := range f.find(s, how) {
				if !d.Look {
					t.Errorf("%q in %q: %+v", s, expr, d)
				}
			}
		})
	}
}

func TestAnExpressionIsReadWhole(t *testing.T) {
	f := deskFinder()
	for _, expr := range []string{"'Ion' + ' ' + 'mail.firma.ro'", `'\u0069popescu'`, "input.id // for mail.firma.ro", "{'ipopescu': 1}",
		`r"""ask Ion Popescu"""`, "input.x == 'http://intranet/'", "get(input, 'ion.popescu@firma.ro', 1)", "1960229410015 == input.id"} {
		hit := false
		f.code(expr, false, func(s string, how as) {
			for _, d := range f.find(s, how) {
				hit = hit || !d.Look
			}
		})
		if !hit {
			t.Errorf("nothing found in %s", expr)
		}
	}
	if got := comments(`'a // b' + r'\' + x // one` + "\n" + `+ """ "//" """ // two`); len(got) != 2 || got[0] != "// one" || got[1] != "// two" {
		t.Errorf("comments: %q", got)
	}
}

// What incentru's own integrations say must pass, or nobody could offer an action like theirs.
func TestTheIntegrationsOwnActionsPass(t *testing.T) {
	modules, err := contract.LoadAll(connector.BundledModules(), "modules")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range modules {
		tree, err := parseTree(m.Raw())
		if err != nil {
			t.Fatal(err)
		}
		f := NewFinder(nil, nil, m.Raw())
		actions := tree.get("actions")
		if actions == nil {
			continue
		}
		for i, a := range actions.kids {
			n++
			details, _ := f.scan(a, actionPlace)
			for _, x := range details {
				if !x.Look {
					t.Errorf("%s/%s %s: %s %q", m.Key, actions.keys[i], strings.Join(x.path, "."), x.Kind, x.Text)
				}
			}
		}
	}
	if n < 300 {
		t.Fatalf("only %d actions", n)
	}
}
