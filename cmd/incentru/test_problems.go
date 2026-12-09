// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// classifyFailure names the kind of failure a test reported, from its code and, for the
// failures to reach the system, from the words of its message: one of contract.ProblemKinds.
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
	switch code {
	case agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED:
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
	case has("no such host", "server misbehaving", "name resolution", "nodename nor servname"):
		return "address_unknown"
	case has("connection refused", "actively refused"):
		return "refused"
	case has("x509:", "certificate", "tls: "):
		return "certificate"
	case has("timeout", "timed out", "deadline exceeded"):
		return "timeout"
	}
	switch code {
	case agentv2.ErrorCode_ERROR_CODE_UNREACHABLE:
		return "unreachable"
	case agentv2.ErrorCode_ERROR_CODE_TRANSIENT:
		return "transient"
	}
	return "failed"
}

// problemTexts are the plain explanations of each kind of failed test. "{name}" becomes the
// system's name.
var problemTexts = map[string]contract.ProblemText{
	"address_unknown": {Title: "This address could not be found.",
		Fix: "Check the spelling of the address, such as https://www.example.org."},
	"refused": {Title: "Nothing answers at this address.",
		Fix: "Check the address and port, and that the system is running."},
	"timeout": {Title: "The address did not answer in time. Is the site online?",
		Fix: "Open the address in your browser. If it opens there, a firewall or proxy is in the way of this computer."},
	"certificate": {Title: "The site's security certificate is not trusted.",
		Fix: "If the system uses its own certificate, add it under Advanced settings."},
	"unreachable": {Title: "This address does not answer. Is the site online?",
		Fix: "Open the address in your browser. If it opens there, a firewall or proxy is in the way of this computer."},
	"denied": {Title: "The sign-in was not accepted.",
		Fix: "Check the user name and password or token, and that the account has the rights in the setup steps."},
	"not_found": {Title: "This address answers, but {name} was not found there.",
		Fix: "Use the system's own address, with any path it needs."},
	"invalid": {Title: "A setting is missing or not in the right form.",
		Fix: "Check the settings above against the help under each one."},
	"rate_limited": {Title: "{name} asked to slow down.", Fix: "Try again in a minute."},
	"transient":    {Title: "{name} had a passing problem.", Fix: "Try again."},
	"failed":       {Title: "The test did not work."},
}

// problemText is the plain explanation of a failed test of kind on a connection of module mod
// (nil when the connector has none): the module's own text where it has one, incentru's
// otherwise.
func problemText(kind string, mod *connector.Module) (title, fix string) {
	t, ok := problemTexts[kind]
	if !ok {
		t = problemTexts["failed"]
	}
	name := ""
	if mod != nil {
		if own, ok := mod.Connection.Problems[kind]; ok {
			t.Title, t.Fix = cmp.Or(own.Title, t.Title), cmp.Or(own.Fix, t.Fix)
		}
		name = cmp.Or(mod.Name, mod.Key)
	}
	fill := func(s string) string {
		if name != "" {
			return strings.ReplaceAll(s, "{name}", name)
		}
		s = strings.ReplaceAll(s, "{name}", "the system")
		if strings.HasPrefix(s, "the system") {
			s = "The" + strings.TrimPrefix(s, "the")
		}
		return s
	}
	return fill(t.Title), fill(t.Fix)
}

// describeFailure explains failed, a test of a connection of connector key, in plain words.
func describeFailure(directory, locksFile string, getenv func(string) string, key string,
	failed testConnectionFailed) (kind, title, fix string) {
	var mod *connector.Module
	if _, registry, err := nodeLocks(directory, locksFile, getenv); err == nil {
		if c, ok := registry.Get(key); ok {
			mod = connector.ModuleOf(c)
		}
	}
	kind = classifyFailure(failed.code, failed.message)
	title, fix = problemText(kind, mod)
	return kind, title, fix
}
