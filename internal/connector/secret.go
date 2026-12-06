// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/rand"
	"math/big"
	"strings"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// GeneratedSecretName is the name every generated password is sealed under. A secret slot
// resolves only references under this kind of name, never a connection's secret.
const GeneratedSecretName = "generated_password"

const (
	secretMinLength = 8
	secretMaxLength = 256
	// Characters a person could misread off an email.
	ambiguous = "O0oIl1|`'\"{}[]()/\\~,;:.<>"
	symbols   = "!#$%&*+-=?@^_"
)

// Secret generates passwords on the agent. It returns only a reference to the password, sealed
// under the org key; a later task resolves it where it is used.
type Secret struct{}

func (Secret) Manifest() Manifest { return ManifestOf(builtinModule("secret")) }

// Module is the secret module.
func (Secret) Module() *Module { return builtinModule("secret") }

func flag(in map[string]any, key string) bool {
	v, ok := in[key].(bool)
	return !ok || v
}

func (Secret) Invoke(_ context.Context, call Call) (map[string]any, error) {
	if call.Action != "generate" {
		return nil, invalidf("unknown action %q", call.Action)
	}
	if call.Seal == nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_AGENT, NoSideEffects: true,
			Message: "this node holds no org key, so it cannot encrypt a password"}
	}
	in := call.Input
	length := num(in["length"], 20)
	if length < secretMinLength || length > secretMaxLength {
		return nil, invalidf("length must be between %d and %d", secretMinLength, secretMaxLength)
	}
	keep := func(chars string) string {
		if !flag(in, "exclude_ambiguous") {
			return chars
		}
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune(ambiguous, r) {
				return -1
			}
			return r
		}, chars)
	}
	var classes []string
	for _, c := range []struct{ key, chars string }{
		{"lower", "abcdefghijklmnopqrstuvwxyz"}, {"upper", "ABCDEFGHIJKLMNOPQRSTUVWXYZ"},
		{"digits", "0123456789"}, {"symbols", symbols},
	} {
		if flag(in, c.key) {
			if chars := keep(c.chars); chars != "" {
				classes = append(classes, chars)
			}
		}
	}
	if len(classes) == 0 {
		return nil, invalidf("generate needs at least one character class")
	}
	password := make([]byte, 0, length)
	for _, c := range classes { // one of each class, then any, then shuffled
		password = append(password, c[pick(len(c))])
	}
	pool := strings.Join(classes, "")
	for len(password) < length {
		password = append(password, pool[pick(len(pool))])
	}
	for i := len(password) - 1; i > 0; i-- {
		j := pick(i + 1)
		password[i], password[j] = password[j], password[i]
	}
	ref, err := call.Seal(GeneratedSecretName, string(password))
	if err != nil {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "cannot encrypt the password")
	}
	return map[string]any{"secret_ref": ref, "length": length}, nil
}

// pick is a uniform random index below n.
func pick(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return int(v.Int64())
}
