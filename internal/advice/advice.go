// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package advice holds the Client's recommendations: short next steps it suggests when
// something on the machine is not set up. Each rule is data, a check on the machine's State with
// a message and a link to the fix, so connector modules add theirs through the same list.
package advice

import (
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// Places where the Client shows a recommendation, besides the checklist in Settings, which
// shows them all.
const (
	Sessions   = "sessions"   // the Sessions screen while it has no session
	Connection = "connection" // the page of the connection a recommendation is about
	Privacy    = "privacy"    // the Privacy screen
	Settings   = "settings"   // the Settings screen
)

// State is what the rules look at, gathered on the machine.
type State struct {
	Connections []Conn
	// AIUsed says an AI tool has made a request through incentru; AIToolConfigured that an AI
	// tool's settings on this machine name the incentru server.
	AIUsed, AIToolConfigured bool
	// The locks in force.
	ApproveChanges, ReadOnly bool
	// EgressLimited says actions may connect only to the hosts the owner listed.
	EgressLimited bool
	// LocalModelSet says a local model writes summaries; SummaryChosen that some field is sent
	// as a summary.
	LocalModelSet, SummaryChosen bool
	// UpdateLatest is a newer release of incentru, or "" when there is none or it is not known.
	UpdateLatest string
	// Withdrawn are the installed integrations whose installed version was withdrawn.
	Withdrawn []Withdrawn
	// Lang is the language the messages are written in; English when empty.
	Lang string
}

// Withdrawn is an installed integration whose installed version was withdrawn.
type Withdrawn struct{ Key, Name, Version, Reason string }

// Conn is a local connection as the rules see it.
type Conn struct {
	Name, Connector string
	// Tested says the connection was tested while the Client runs; Works how the last test went.
	Tested, Works bool
	// Discovered says the system's fields are known, from its schema or from results; a test
	// that worked asks the system to describe itself.
	Discovered bool
	// ToReview counts the fields first seen after the first inventory that nobody classed yet.
	ToReview int
	// AsWritten are the free-text fields the model gets as written, sorted.
	AsWritten []string
	// Config holds the connection's settings that are not secret, as text; Set names every
	// setting that has a value, secret or not.
	Config map[string]string
	Set    map[string]bool
}

// Finding is one thing a rule found: Subject is the connection it is about, or "".
type Finding struct {
	Subject, Message, Action, Link string
}

// Rule checks the State and finds what to recommend. Where lists the places it shows.
type Rule struct {
	ID    string
	Where []string
	// AI says the advice is about what an AI tool does or sees: it is given only when one is
	// connected.
	AI    bool
	Check func(State) []Finding
}

// Item is a recommendation as the Client shows it. ID is the rule's, followed by ":" and the
// subject for a rule about one connection; it is what a dismissal remembers.
type Item struct {
	ID        string   `json:"id"`
	Rule      string   `json:"rule"`
	Subject   string   `json:"subject,omitempty"`
	Message   string   `json:"message"`
	Action    string   `json:"action"`
	Link      string   `json:"link"`
	Where     []string `json:"where"`
	Dismissed bool     `json:"dismissed,omitempty"`
}

// Evaluate runs Rules, then extra, on s, in that order. Dismissed items are still listed, marked.
func Evaluate(s State, extra []Rule, dismissed []string) []Item {
	out := []Item{}
	for _, r := range slices.Concat(Rules, extra) {
		if r.AI && !s.AIUsed && !s.AIToolConfigured {
			continue
		}
		for _, f := range r.Check(s) {
			id := r.ID
			if f.Subject != "" {
				id += ":" + f.Subject
			}
			where := slices.Clone(r.Where)
			if f.Subject != "" && !slices.Contains(where, Connection) {
				where = append(where, Connection)
			}
			out = append(out, Item{ID: id, Rule: r.ID, Subject: f.Subject, Message: f.Message, Action: f.Action,
				Link: f.Link, Where: where, Dismissed: slices.Contains(dismissed, id)})
		}
	}
	return out
}

// ConnectionLink is the Client's page of connection name.
func ConnectionLink(name string) string { return "#connections/" + url.PathEscape(name) }

func privacyLink(name string) string { return "#privacy/" + url.PathEscape(name) }

// each runs f on every connection and keeps what it finds.
func each(f func(State, Conn) *Finding) func(State) []Finding {
	return func(s State) []Finding {
		var out []Finding
		for _, c := range s.Connections {
			if x := f(s, c); x != nil {
				x.Subject = c.Name
				out = append(out, *x)
			}
		}
		return out
	}
}

// when returns f when ok holds.
func when(ok bool, f Finding) []Finding {
	if !ok {
		return nil
	}
	return []Finding{f}
}

// Rules are the built-in recommendations, the most important first.
var Rules = []Rule{
	{ID: "no-connection", Where: []string{Sessions}, Check: func(s State) []Finding {
		return when(len(s.Connections) == 0, Finding{Message: i18n.T(s.Lang, "Add a system your AI tool can work with."),
			Action: i18n.T(s.Lang, "Add a system"), Link: "#connect"})
	}},
	{ID: "connection-failing", Check: each(func(s State, c Conn) *Finding {
		if !c.Tested || c.Works {
			return nil
		}
		return &Finding{Message: i18n.T(s.Lang, "%s failed its last test. Check its settings and test it again.", c.Name),
			Action: i18n.T(s.Lang, "Open the system"), Link: ConnectionLink(c.Name)}
	})},
	{ID: "no-ai-tool", Where: []string{Sessions}, Check: func(s State) []Finding {
		return when(!s.AIUsed && !s.AIToolConfigured, Finding{Message: i18n.T(s.Lang, "Connect an AI tool to incentru so it can use your systems."),
			Action: i18n.T(s.Lang, "Set up an AI tool"), Link: "#ai-tools"})
	}},
	{ID: "not-discovered", AI: true, Check: each(func(s State, c Conn) *Finding {
		if c.Discovered || c.Tested { // a test that worked asked the system to describe itself
			return nil
		}
		return &Finding{Message: i18n.T(s.Lang, "incentru does not know the fields of %s yet. Test it to read them, so you can choose what the AI sees.", c.Name),
			Action: i18n.T(s.Lang, "Open the system"), Link: ConnectionLink(c.Name)}
	})},
	{ID: "fields-to-review", AI: true, Where: []string{Privacy}, Check: each(func(s State, c Conn) *Finding {
		if c.ToReview == 0 {
			return nil
		}
		return &Finding{Message: i18n.N(s.Lang, c.ToReview, "%s has %d new field nobody has reviewed. It stays hidden from the AI until you choose.",
			"%s has %d new fields nobody has reviewed. They stay hidden from the AI until you choose.", c.Name, c.ToReview),
			Action: i18n.T(s.Lang, "Review fields"), Link: privacyLink(c.Name)}
	})},
	{ID: "approve-changes-off", AI: true, Where: []string{Settings}, Check: func(s State) []Finding {
		return when(!s.ApproveChanges, Finding{Message: i18n.T(s.Lang, "Changes an AI tool asks for run without a person approving them. Turn on Approve every change to check each one first."),
			Action: i18n.T(s.Lang, "Open safety rules"), Link: "#settings/locks"})
	}},
	{ID: "read-only-admin", AI: true, Where: []string{Settings}, Check: each(func(s State, c Conn) *Finding {
		if s.ReadOnly || !AdminAccount(Account(c.Config)) {
			return nil
		}
		return &Finding{Message: i18n.T(s.Lang, "%s signs in with an administrator account, and the AI can make changes. Turn on Reads only, or use an account with fewer rights.", c.Name),
			Action: i18n.T(s.Lang, "Open safety rules"), Link: "#settings/locks"}
	})},
	{ID: "free-text-as-written", AI: true, Where: []string{Privacy}, Check: each(func(s State, c Conn) *Finding {
		if len(c.AsWritten) == 0 {
			return nil
		}
		names := strings.Join(c.AsWritten, ", ")
		if len(c.AsWritten) > 3 {
			names = i18n.T(s.Lang, "%s and %d more", strings.Join(c.AsWritten[:3], ", "), len(c.AsWritten)-3)
		}
		return &Finding{Message: i18n.T(s.Lang, "The AI gets free text from %s as written (%s), names and all. Choose a summary or hide the names.", c.Name, names),
			Action: i18n.T(s.Lang, "Choose for free text"), Link: privacyLink(c.Name)}
	})},
	{ID: "egress-unlimited", AI: true, Where: []string{Settings}, Check: each(func(s State, c Conn) *Finding {
		if s.EgressLimited || !Public(Host(c.Config)) {
			return nil
		}
		return &Finding{Message: i18n.T(s.Lang, "%s reaches a system on the internet, and actions may connect anywhere. Turn on Only these places and list the addresses they may reach.", c.Name),
			Action: i18n.T(s.Lang, "Open safety rules"), Link: "#settings/locks"}
	})},
	{ID: "summary-without-model", AI: true, Where: []string{Privacy}, Check: func(s State) []Finding {
		return when(s.SummaryChosen && !s.LocalModelSet, Finding{Message: i18n.T(s.Lang, "Some free text is to be sent as a summary, and no local model is set to write it. Until one is, the AI gets a stand-in."),
			Action: i18n.T(s.Lang, "Set up summaries"), Link: "#privacy"})
	}},
	{ID: "update-available", Where: []string{Settings}, Check: func(s State) []Finding {
		return when(s.UpdateLatest != "", Finding{Message: i18n.T(s.Lang, "incentru %s is available.", s.UpdateLatest),
			Action: i18n.T(s.Lang, "See the update"), Link: "#settings/update"})
	}},
	{ID: "integration-withdrawn", Where: []string{Settings}, Check: func(s State) []Finding {
		var msgs []string
		for _, w := range s.Withdrawn {
			msgs = append(msgs, i18n.T(s.Lang, "%s %s was withdrawn: %s.", w.Name, w.Version, strings.TrimSuffix(w.Reason, ".")))
		}
		return when(len(msgs) > 0, Finding{Message: strings.Join(msgs, " "), Action: i18n.T(s.Lang, "Update or remove it"), Link: "#connect"})
	}},
}

// ModuleRule makes recommendation r of connector module mod a rule: it finds each connection of
// connector whose setting r.Field is in the state r.When names. The finding is in the module's
// translation for the state's language where it has one.
func ModuleRule(connector string, mod *contract.Module, r contract.Recommendation) Rule {
	return Rule{ID: "module:" + connector + ":" + r.Key, Check: each(func(s State, c Conn) *Finding {
		action := mod.T(s.Lang, r.Action)
		if action == "" {
			action = i18n.T(s.Lang, "Open the system")
		}
		if c.Connector != connector {
			return nil
		}
		var hit bool
		switch r.When {
		case "empty":
			hit = !c.Set[r.Field]
		case "set":
			hit = c.Set[r.Field]
		case "equals":
			v, ok := c.Config[r.Field]
			hit = ok && v == r.Value
		}
		if !hit {
			return nil
		}
		return &Finding{Message: c.Name + ": " + mod.T(s.Lang, r.Message), Action: action, Link: ConnectionLink(c.Name)}
	})}
}

// accountKeys are the connection settings that name the account a connection signs in with.
var accountKeys = []string{"user", "username", "login", "bind_dn", "binddn", "client_id", "email", "account"}

// Account is the account a connection with settings config signs in with, or "".
func Account(config map[string]string) string {
	lower := make(map[string]string, len(config))
	for k, v := range config {
		lower[strings.ToLower(k)] = v
	}
	for _, k := range accountKeys {
		if v := strings.TrimSpace(lower[k]); v != "" {
			return v
		}
	}
	return ""
}

var adminNames = []string{"admin", "administrator", "root", "sa", "postgres", "superuser", "sysadmin"}

// AdminAccount says account names an administrator: a well-known administrator name, alone or as
// the user of an e-mail address or a domain account, or a directory name whose first part is one.
func AdminAccount(account string) bool {
	a := strings.ToLower(strings.TrimSpace(account))
	if a == "" {
		return false
	}
	if strings.Contains(a, "=") { // a directory name: cn=admin,dc=example,dc=org
		first, _, _ := strings.Cut(a, ",")
		_, v, _ := strings.Cut(first, "=")
		return slices.Contains(adminNames, strings.TrimSpace(v))
	}
	if i := strings.LastIndexAny(a, `\/`); i >= 0 { // EXAMPLE\administrator
		a = a[i+1:]
	}
	a, _, _ = strings.Cut(a, "@")
	return slices.Contains(adminNames, a)
}

// hostKeys are the connection settings that say where its system is.
var hostKeys = []string{"url", "uri", "base_url", "endpoint", "host", "server", "address"}

// Host is the host name or address of the system a connection with settings config reaches, or "".
func Host(config map[string]string) string {
	for _, k := range hostKeys {
		v := strings.TrimSpace(config[k])
		if v == "" {
			continue
		}
		if strings.Contains(v, "://") {
			if u, err := url.Parse(v); err == nil {
				return u.Hostname()
			}
			continue
		}
		if h, _, err := net.SplitHostPort(v); err == nil {
			return h
		}
		return strings.Trim(v, "[]")
	}
	return ""
}

var localSuffixes = []string{".local", ".lan", ".internal", ".home.arpa", ".localhost", ".localdomain", ".corp", ".intranet"}

// Public says host is on the internet: a public address, or a name with a dot that does not end
// in a local suffix. It looks nothing up.
func Public(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return false
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.IsGlobalUnicast() && !ip.IsPrivate()
	}
	if h == "localhost" || !strings.Contains(h, ".") {
		return false
	}
	for _, s := range localSuffixes {
		if strings.HasSuffix(h, s) {
			return false
		}
	}
	return true
}
