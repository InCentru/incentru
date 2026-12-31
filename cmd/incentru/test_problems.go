// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// classifyFailure names the kind of failure a system reported, from its code and from the words of
// its message: a key of problemTexts.
func classifyFailure(code agentv2.ErrorCode, message string) string {
	m := strings.ToLower(message)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(m, w) {
				return true
			}
		}
		return false
	}
	if has(doing.ErrStopped.Error()) {
		return "stopped"
	}
	switch code {
	case agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED:
		if has("http 403", "forbidden", "insufficient access") {
			return "not_allowed"
		}
		return "denied"
	case agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT:
		return "invalid"
	case agentv2.ErrorCode_ERROR_CODE_NOT_FOUND:
		return "not_found"
	case agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED:
		return "rate_limited"
	case agentv2.ErrorCode_ERROR_CODE_TIMEOUT:
		return "timeout"
	}
	switch {
	case has("http 403", "forbidden", "insufficient access"):
		return "not_allowed"
	case has("http 401", "unauthorized", "invalid credentials"):
		return "denied"
	case has("http 429", "too many requests"):
		return "rate_limited"
	case has("no such host", "server misbehaving", "name resolution", "nodename nor servname"):
		return "address_unknown"
	case has("connection refused", "actively refused"):
		return "refused"
	case has("x509:", "certificate", "tls: "):
		return "certificate"
	case has("timeout", "timed out", "deadline exceeded"):
		return "timeout"
	}
	if tooLarge.MatchString(m) {
		return "too_large"
	}
	switch code {
	case agentv2.ErrorCode_ERROR_CODE_UNREACHABLE:
		return "unreachable"
	case agentv2.ErrorCode_ERROR_CODE_TRANSIENT:
		return "transient"
	}
	if serverError.MatchString(m) {
		return "transient"
	}
	return "failed"
}

var (
	tooLarge    = regexp.MustCompile(`larger than \d+ bytes`)
	serverError = regexp.MustCompile(`\bhttp 5\d\d\b`)
	// technical is what a message holds that was written by a program for a program. A sentence
	// an integration or a system wrote for people has none of it.
	technical = regexp.MustCompile(`(?i)\bHTTP \d{3}\b|\b(GET|HEAD|POST|PUT|PATCH|DELETE) (/|https?:)|\bdial (tcp|udp)\b|` +
		`\blookup \S+.*: |no such host|x509:|\btls: |connection refused|actively refused|connection reset by|no route to host|i/o timeout|` +
		`deadline exceeded|Client\.Timeout|unexpected EOF|LDAP Result Code|larger than \d+ bytes|` + regexp.QuoteMeta(doing.ErrStopped.Error()))
	// ownWords finds what the system itself said in the message of a failed request.
	ownWords = regexp.MustCompile(`^.* (?:GET|HEAD|POST|PUT|PATCH|DELETE) \S+ failed: (.+)$`)
)

// explainFailure says in plain words why a call to a system failed, with the one thing to do, and
// gives the technical message apart. A message already written for people stays as it is.
func explainFailure(ctx context.Context, message string) (text, detail string) {
	if !technical.MatchString(message) {
		return message, ""
	}
	kind := classifyFailure(0, message)
	if kind == "failed" {
		if own := ownWords.FindStringSubmatch(message); own != nil && !technical.MatchString(own[1]) {
			return i18n.Tc(ctx, "The system answered: “%s”", own[1]), message
		}
		kind = "answered"
	}
	return problemSentence(ctx, kind), message
}

// explainFailures is explainFailure for several messages, whose technical parts are one text.
func explainFailures(ctx context.Context, messages []string) (texts []string, detail string) {
	var details []string
	for _, m := range messages {
		text, d := explainFailure(ctx, m)
		if !slices.Contains(texts, text) {
			texts = append(texts, text)
		}
		if d != "" {
			details = append(details, d)
		}
	}
	return texts, strings.Join(details, "\n")
}

// causedBy is a problem that says what did not work, lead, and why: in plain words when cause is
// technical, which is then the problem's detail.
func causedBy(ctx context.Context, status int, lead string, cause error) *client.Problem {
	why, detail := explainFailure(ctx, cause.Error())
	return &client.Problem{Status: status, Message: lead + " " + why, Detail: detail}
}

// problemTexts are the shared explanations of problems reaching a system. "{name}" becomes the
// system's name.
var problemTexts = map[string]contract.ProblemText{
	"stopped":     {Title: i18n.T(i18n.English, "Stopped by you."), Fix: i18n.T(i18n.English, "Start it again when you are ready.")},
	"not_allowed": {Title: i18n.T(i18n.English, "This account is not allowed to do that."), Fix: i18n.T(i18n.English, "Ask the system administrator for access.")},
	"address_unknown": {Title: i18n.T(i18n.English, "This address could not be found."),
		Fix: i18n.T(i18n.English, "Check the spelling of the address, such as https://www.example.org.")},
	"refused": {Title: i18n.T(i18n.English, "Nothing answers at this address."),
		Fix: i18n.T(i18n.English, "Check the address and port, and that the system is running.")},
	"timeout": {Title: i18n.T(i18n.English, "The address did not answer in time. Is the site online?"),
		Fix: i18n.T(i18n.English, "Open the address in your browser. If it opens there, a firewall or proxy is in the way of this computer.")},
	"certificate": {Title: i18n.T(i18n.English, "The site's security certificate is not trusted."),
		Fix: i18n.T(i18n.English, "If the system uses its own certificate, add it under Advanced settings.")},
	"unreachable": {Title: i18n.T(i18n.English, "This address does not answer. Is the site online?"),
		Fix: i18n.T(i18n.English, "Open the address in your browser. If it opens there, a firewall or proxy is in the way of this computer.")},
	"denied": {Title: i18n.T(i18n.English, "The sign-in was not accepted."),
		Fix: i18n.T(i18n.English, "Check the user name and password or token, and that the account has the rights in the setup steps.")},
	"not_found": {Title: i18n.T(i18n.English, "This address answers, but {name} was not found there."),
		Fix: i18n.T(i18n.English, "Use the system's own address, with any path it needs.")},
	"invalid": {Title: i18n.T(i18n.English, "A setting is missing or not in the right form."),
		Fix: i18n.T(i18n.English, "Check the settings above against the help under each one.")},
	"rate_limited": {Title: i18n.T(i18n.English, "{name} asked to slow down."), Fix: i18n.T(i18n.English, "Try again in a minute.")},
	"transient":    {Title: i18n.T(i18n.English, "{name} had a passing problem."), Fix: i18n.T(i18n.English, "Try again.")},
	"too_large": {Title: i18n.T(i18n.English, "{name} gave more than incentru can take at once."),
		Fix: i18n.T(i18n.English, "Ask for less at once, such as fewer people or a shorter time.")},
	"answered": {Title: i18n.T(i18n.English, "{name} did not accept this."),
		Fix: i18n.T(i18n.English, "Read what it answered under Details, then try again.")},
	"failed": {Title: i18n.T(i18n.English, "The test did not work.")},
}

// problemText is the plain explanation of a failed test of kind on a connection of module mod
// (nil when the connector has none): the module's own text where it has one, incentru's
// otherwise. A module that only explains a refused sign-in explains a missing right with it too:
// many systems answer both the same way.
func problemText(lang, kind string, mod *connector.Module) (title, fix string) {
	t, ok := problemTexts[kind]
	if !ok {
		t = problemTexts["failed"]
	}
	t.Title, t.Fix = i18n.T(lang, t.Title), i18n.T(lang, t.Fix)
	name := ""
	if mod != nil {
		own, ok := mod.Connection.Problems[kind]
		if !ok && kind == "not_allowed" {
			own, ok = mod.Connection.Problems["denied"]
		}
		if ok {
			t.Title, t.Fix = cmp.Or(mod.T(lang, own.Title), t.Title), cmp.Or(mod.T(lang, own.Fix), t.Fix)
		}
		name = cmp.Or(mod.Name, mod.Key)
	}
	fill := func(s string) string {
		if name != "" {
			return strings.ReplaceAll(s, "{name}", name)
		}
		if strings.HasPrefix(s, "{name}") {
			s = strings.Replace(s, "{name}", i18n.T(lang, "The system"), 1)
		}
		return strings.ReplaceAll(s, "{name}", i18n.T(lang, "the system"))
	}
	return fill(t.Title), fill(t.Fix)
}

// describeFailure explains failed, a test of a connection of connector key, in plain words.
func describeFailure(lang, directory, locksFile string, getenv func(string) string, key string,
	failed testConnectionFailed) (kind, title, fix string) {
	var mod *connector.Module
	if _, registry, err := nodeLocks(directory, locksFile, getenv); err == nil {
		if c, ok := registry.Get(key); ok {
			mod = connector.ModuleOf(c)
		}
	}
	kind = classifyFailure(failed.code, failed.message)
	title, fix = problemText(lang, kind, mod)
	return kind, title, fix
}
