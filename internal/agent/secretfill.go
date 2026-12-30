// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// errSecretUnavailable is a secret this agent cannot resolve; the task is released with
// RELEASE_REASON_SECRET_UNAVAILABLE so that another agent may take it.
var errSecretUnavailable = errors.New("a secret the task needs is not available on this node")

// filled tracks the secret values a task resolved, so that they never leave the agent.
type filled struct {
	values []string
	local  bool // a RunLocal task: secrets open with the local key only
	// rotated, for a stream task, records the connection secrets it opened, so that one the
	// target replaces can be reported with the result.
	rotated *rotatedSecrets
	// parts is that of the task, and streamed is set once the connector gave something in parts.
	parts    func(part []byte) error
	streamed bool
}

func (f *filled) add(v string) {
	// Short values would scrub unrelated text; they are not worth hiding by substitution.
	if len(v) >= 4 {
		f.values = append(f.values, v)
	}
}

// scrub replaces every resolved secret value in s.
func (f *filled) scrub(s string) string {
	for _, v := range f.values {
		s = strings.ReplaceAll(s, v, "***")
	}
	return s
}

// scrubValue returns v with every resolved secret value replaced in its strings.
func (f *filled) scrubValue(v any) any {
	if len(f.values) == 0 {
		return v
	}
	switch x := v.(type) {
	case string:
		return f.scrub(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[f.scrub(k)] = f.scrubValue(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = f.scrubValue(e)
		}
		return out
	}
	return v
}

// slotValue joins a slot's parts.
func (a *Agent) slotValue(parts []*agentv2.SecretPart, f *filled) (string, error) {
	var b strings.Builder
	for _, p := range parts {
		switch k := p.GetKind().(type) {
		case *agentv2.SecretPart_Text:
			b.WriteString(k.Text)
		case *agentv2.SecretPart_SecretName:
			if a.cfg.Secrets == nil {
				return "", errSecretUnavailable
			}
			v, ok := a.cfg.Secrets(k.SecretName)
			if !ok {
				return "", errSecretUnavailable
			}
			f.add(v)
			b.WriteString(v)
		case *agentv2.SecretPart_Sealed:
			env := a.keyFor(f.local)
			if env == nil {
				return "", errSecretUnavailable
			}
			name, v, err := env.Get(k.Sealed)
			if err != nil {
				return "", errSecretUnavailable
			}
			if strings.HasPrefix(name, "connection/") {
				// A connection's secret is resolved only into that connection's config.
				a.log.Warn("refused a connection secret in a task's secret slot")
				return "", errSecretUnavailable
			}
			f.add(v)
			b.WriteString(v)
		default:
			return "", errSecretUnavailable
		}
	}
	return b.String(), nil
}

// fillSlots puts each slot's value into root at its pointer and returns the new root.
func (a *Agent) fillSlots(root any, slots []*agentv2.SecretSlot, f *filled) (any, error) {
	for _, s := range slots {
		v, err := a.slotValue(s.GetParts(), f)
		if err != nil {
			return nil, err
		}
		if root, err = setPointer(root, s.GetPointer(), v); err != nil {
			return nil, err
		}
	}
	return root, nil
}

// resolveConnection replaces each top-level `{"secret_ref": ref}` field of a connection's config
// with its value. A reference must be bound to this connection and field.
func (a *Agent) resolveConnection(id string, config map[string]any, f *filled) error {
	for field, v := range config {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		ref, ok := m["secret_ref"].(string)
		if !ok {
			if _, sealed := m["sealed"]; sealed {
				return errSecretUnavailable // not sealed under the org key yet
			}
			continue
		}
		env := a.keyFor(f.local)
		if env == nil {
			return errSecretUnavailable
		}
		name, value, err := env.Get(ref)
		if err != nil {
			return errSecretUnavailable
		}
		if name != ConnectionSecretName(id, field) {
			a.log.Warn("refused a connection secret bound to another connection or field",
				"connection_id", id, "field", field)
			return errSecretUnavailable
		}
		if f.rotated != nil {
			f.rotated.saw(id, field, ref, value)
		}
		f.add(value)
		config[field] = value
	}
	return nil
}

// ConnectionSecretName is the name a connection secret is bound to (secrets.ConnectionSecretName).
func ConnectionSecretName(connectionID, field string) string {
	return secrets.ConnectionSecretName(connectionID, field)
}

// setPointer sets the RFC 6901 pointer p in root to v. The empty pointer replaces root.
func setPointer(root any, p string, v any) (any, error) {
	if p == "" {
		return v, nil
	}
	if !strings.HasPrefix(p, "/") {
		return nil, errors.New("a secret slot's pointer must start with /")
	}
	tokens := strings.Split(p[1:], "/")
	for i, t := range tokens {
		tokens[i] = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
	}
	cur := root
	for i, t := range tokens {
		last := i == len(tokens)-1
		switch c := cur.(type) {
		case map[string]any:
			if last {
				c[t] = v
				return root, nil
			}
			cur = c[t]
		case []any:
			n, err := strconv.Atoi(t)
			if err != nil || n < 0 || n >= len(c) {
				return nil, errors.New("a secret slot points outside its value")
			}
			if last {
				c[n] = v
				return root, nil
			}
			cur = c[n]
		default:
			return nil, errors.New("a secret slot points outside its value")
		}
	}
	return root, nil
}

var envName = regexp.MustCompile(`[^A-Za-z0-9]+`)

// LocalSecrets resolves a named secret from the environment (`INCENTRU_SECRET_<NAME>`, the name
// upper-cased with other characters as `_`) or, when dir is set, from the file of that name in
// dir. A name with a path separator is never read from dir. An empty value counts as unset.
func LocalSecrets(getenv func(string) string, dir string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		if name == "" {
			return "", false
		}
		if v := getenv("INCENTRU_SECRET_" + strings.ToUpper(envName.ReplaceAllString(name, "_"))); v != "" {
			return v, true
		}
		if dir == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			return "", false
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", false
		}
		return strings.TrimRight(string(raw), "\r\n"), true
	}
}
