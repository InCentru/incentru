// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
)

// minScrubbed is the shortest secret scrubbed from what a module's code or an added action sees and
// says: a shorter one would match too much ordinary text.
const minScrubbed = 4

// signInHeaders are headers a sign-in may set that hold no secret, so they are not scrubbed.
var signInHeaders = []string{"Accept", "Content-Type", "Date", "User-Agent", "X-Amz-Date", "X-Amz-Content-Sha256"}

// signInHidden stands for what a sign-in added to a request, and secretHidden matches what stands for
// a secret.
const signInHidden = "[sign-in]"

var secretHidden = regexp.MustCompile(`^\{\{secret\.[A-Za-z0-9_.~-]+\}\}$`)

// hidden says connection field f of module m holds a secret: it is marked secret, or its class is
// credential.
func hidden(m *Module, classes map[string]string, f contract.Field) bool {
	return f.Secret || classes[strings.ToLower(f.Key)] == contract.ClassCredential
}

// visibleConnection is what the code of module m sees of a connection: its declared fields, without
// the secret ones and the credentials.
func visibleConnection(m *Module, conn map[string]any) map[string]any {
	classes := m.FieldClasses()
	out := map[string]any{}
	for _, f := range m.Connection.Fields {
		if hidden(m, classes, f) {
			continue
		}
		if v, ok := conn[f.Key]; ok {
			out[f.Key] = v
		}
	}
	return out
}

// secretFields are a connection's secret values by field: the fields module m marks secret and
// those of class credential.
func secretFields(m *Module, conn map[string]any) map[string]string {
	classes := m.FieldClasses()
	out := map[string]string{}
	for _, f := range m.Connection.Fields {
		if !hidden(m, classes, f) {
			continue
		}
		if v, ok := conn[f.Key]; ok && v != nil {
			out[f.Key] = scalarText(v)
		}
	}
	return out
}

// scrubber takes a call's secrets out of what code that must not see them reads and says.
type scrubber struct {
	// tag is what a module's code marks a placeholder with to have it filled in; empty when nothing
	// fills placeholders in.
	tag string
	// inputOnly says only the input's opened secrets are filled in, never the connection's.
	inputOnly bool
	// secrets are the values the call holds by placeholder name: connection fields, and input.<name>
	// for an opened input secret.
	secrets map[string]string
	// signIn holds what the sign-in adds to a request (a token, a cookie). signGen is the sign-in
	// it was read from.
	signIn  map[string]bool
	signGen int64
	scrub   *strings.Replacer
}

// buildScrubber builds the replacer of every secret's forms by its placeholder: raw, base64,
// URL-escaped and JSON-escaped, longest first. It also drops the call's tag from placeholders, so
// what the module says shows {{secret.<name>}}.
func (s *scrubber) buildScrubber() {
	type pair struct{ from, to string }
	pairs := []pair{{"@" + s.tag + "}}", "}}"}}
	seen := map[string]bool{}
	add := func(v, placeholder string) {
		if len(v) < minScrubbed {
			return
		}
		quoted, _ := json.Marshal(v)
		for _, form := range []string{v, base64.StdEncoding.EncodeToString([]byte(v)),
			base64.RawStdEncoding.EncodeToString([]byte(v)), base64.URLEncoding.EncodeToString([]byte(v)),
			base64.RawURLEncoding.EncodeToString([]byte(v)), url.QueryEscape(v), url.PathEscape(v),
			string(quoted[1 : len(quoted)-1])} {
			if !seen[form] {
				seen[form] = true
				pairs = append(pairs, pair{form, placeholder})
			}
		}
	}
	for name, v := range s.secrets {
		add(v, "{{secret."+name+"}}")
	}
	for v := range s.signIn {
		add(v, signInHidden)
	}
	slices.SortFunc(pairs, func(a, b pair) int { return len(b.from) - len(a.from) })
	args := make([]string, 0, 2*len(pairs))
	for _, p := range pairs {
		args = append(args, p.from, p.to)
	}
	s.scrub = strings.NewReplacer(args...)
}

func (s *scrubber) scrubText(text string) string { return s.scrub.Replace(text) }

// scrubValue scrubs every string in v, keys included.
func (s *scrubber) scrubValue(v any) any {
	switch x := v.(type) {
	case string:
		return s.scrubText(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[s.scrubText(k)] = s.scrubValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = s.scrubValue(val)
		}
		return out
	}
	return v
}

// learnSignIn reads what run's sign-in adds to a request, after the first sign-in and after
// each renewal, so that a token or cookie an API echoes is scrubbed like a secret.
func (s *scrubber) learnSignIn(run *declRun) {
	gen := run.authGen.Load()
	if len(s.signIn) > 0 && gen == s.signGen {
		return
	}
	s.signGen = gen
	probe, err := http.NewRequest(http.MethodGet, run.base.String(), nil)
	if err != nil {
		return
	}
	before := probe.URL.Query()
	if err := run.signer()(probe, nil); err != nil {
		return
	}
	learned := false
	for k, vs := range probe.Header {
		if slices.Contains(signInHeaders, k) {
			continue
		}
		for _, v := range vs {
			s.signIn[v] = true
			// "Bearer <token>" and the like: the token alone is a secret too.
			if _, rest, ok := strings.Cut(v, " "); ok {
				s.signIn[rest] = true
			}
			if k == "Cookie" {
				for _, c := range probe.Cookies() {
					s.signIn[c.Value] = true
				}
			}
			learned = true
		}
	}
	for k, vs := range probe.URL.Query() {
		for _, v := range vs {
			if !slices.Contains(before[k], v) {
				s.signIn[v] = true
				learned = true
			}
		}
	}
	if learned {
		s.buildScrubber()
	}
}

// hideOpened returns a copy of input with each opened secret replaced by its placeholder, and
// keeps the values to fill in and to scrub.
func (s *scrubber) hideOpened(input map[string]any, opened []string) (map[string]any, error) {
	if input == nil {
		input = map[string]any{}
	}
	if len(opened) == 0 {
		return input, nil
	}
	var copied any
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, invalidf("the input does not encode: %v", err)
	}
	if err := json.Unmarshal(raw, &copied); err != nil {
		return nil, invalidf("the input does not encode: %v", err)
	}
	for _, p := range opened {
		tokens := pointerTokens(p)
		if len(tokens) == 0 {
			continue
		}
		name := "input." + strings.Join(tokens, ".")
		if v, ok := atPointer(copied, tokens, "{{secret."+name+"@"+s.tag+"}}"); ok {
			s.secrets[name] = scalarText(v)
		}
	}
	s.buildScrubber()
	out, _ := copied.(map[string]any)
	return out, nil
}

// fill replaces the placeholders in s that carry the call's tag with the secrets they name.
func (s *scrubber) fill(text string) (string, error) {
	var missing string
	out := secretRef.ReplaceAllStringFunc(text, func(ref string) string {
		g := secretRef.FindStringSubmatch(ref)
		if g[3] != s.tag || (s.inputOnly && !strings.HasPrefix(g[1], "input.")) {
			return ref
		}
		v, ok := s.secrets[g[1]]
		if !ok {
			missing = g[1]
			return ""
		}
		if g[2] != "" {
			return base64.StdEncoding.EncodeToString([]byte(v))
		}
		return v
	})
	if missing != "" {
		return "", fmt.Errorf("there is no secret %q: name a secret field of the connection, or input.<name> for an opened input secret", missing)
	}
	return out, nil
}

// fillValueIn fills the placeholders in every string inside v.
func (s *scrubber) fillValueIn(v any) (any, error) {
	switch x := v.(type) {
	case string:
		return s.fill(x)
	case map[string]any:
		for k, val := range x {
			f, err := s.fillValueIn(val)
			if err != nil {
				return nil, err
			}
			x[k] = f
		}
	case []any:
		for i, val := range x {
			f, err := s.fillValueIn(val)
			if err != nil {
				return nil, err
			}
			x[i] = f
		}
	}
	return v, nil
}
