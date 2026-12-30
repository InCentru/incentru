// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing/fstest"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// SavedAs says what an integration made from added actions is called.
type SavedAs struct {
	// Key is the integration's key, and Name what people read.
	Key, Name string
	// Publisher and Description may be left out: they then get a text to change.
	Publisher, Description string
}

// KeyFor is a key for an integration called name, or "" when the name has no letter a key can have.
func KeyFor(name string) string {
	key := strings.Trim(notKey.ReplaceAllString(strings.ToLower(name), "_"), "_")
	key = strings.TrimLeft(key, "0123456789_")
	key = strings.TrimRight(key[:min(len(key), 41)], "_")
	if len(key) < 2 {
		return ""
	}
	return key
}

var notKey = regexp.MustCompile(`[^a-z0-9]+`)

// SaveProblem is why the actions can't be saved as an integration.
type SaveProblem struct{ i18n.Msg }

func (p *SaveProblem) Error() string { return p.English() }

func saveProblem(m i18n.Msg) error { return &SaveProblem{m} }

// savedModule is a connector.json, with its keys in the order a person reads them.
type savedModule struct {
	Contract     int                    `json:"contract"`
	Language     int                    `json:"language"`
	Kind         string                 `json:"kind"`
	Key          string                 `json:"key"`
	Name         string                 `json:"name"`
	Version      string                 `json:"version"`
	Publisher    string                 `json:"publisher"`
	Category     string                 `json:"category"`
	Description  string                 `json:"description"`
	Logo         string                 `json:"logo"`
	Connection   savedConnection        `json:"connection"`
	Capabilities []string               `json:"capabilities"`
	Privacy      json.RawMessage        `json:"privacy"`
	BaseURL      string                 `json:"base_url"`
	VerifyTLS    string                 `json:"verify_tls"`
	Auth         []savedAuth            `json:"auth"`
	Test         savedTest              `json:"test"`
	Actions      map[string]savedFields `json:"actions"`
}

type savedConnection struct {
	Fields   []json.RawMessage `json:"fields"`
	Setup    json.RawMessage   `json:"setup"`
	Problems json.RawMessage   `json:"problems"`
}

type savedAuth struct {
	Type     string `json:"type"`
	When     string `json:"when,omitempty"`
	Header   string `json:"header,omitempty"`
	Value    string `json:"value,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Error    string `json:"error,omitempty"`
}

type savedTest struct {
	Requests []savedRequest `json:"requests"`
	Output   string         `json:"output"`
}

type savedRequest struct {
	Name     string `json:"name"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Response string `json:"response"`
	OKIf     string `json:"ok_if"`
}

// OwnModule is an integration of its own for the system behind conn, a connection of the http
// integration. It asks for the address and the sign-in as that integration does, and has the actions
// chosen, out of those added, which go by their key without contract.OwnPrefix. The files hold no
// value of the connection except the name of the header the API key goes in: the system decides
// that name, and it is no secret.
func OwnModule(conn map[string]any, as SavedAs, added map[string][]byte, chosen []string) (fs.FS, error) {
	if !moduleKeyRE.MatchString(as.Key) {
		return nil, saveProblem(i18n.F("%s can't be the key of an integration: use lower-case letters, digits and _, starting with a letter, 2 to 41 characters.", i18n.V(`"`+as.Key+`"`)))
	}
	if ms, err := bundled(); err != nil || ms[as.Key] != nil {
		return nil, saveProblem(i18n.F("An integration with the key %s comes with incentru already. Choose another name.", i18n.V(as.Key)))
	}
	if len(chosen) == 0 {
		return nil, saveProblem(i18n.F("Choose at least one action to save."))
	}
	base := builtinModule("http")
	var text struct {
		Connection savedConnection `json:"connection"`
		Privacy    json.RawMessage `json:"privacy"`
		Category   string          `json:"category"`
	}
	if err := json.Unmarshal(base.Raw(), &text); err != nil {
		return nil, err
	}
	text.Connection.Fields = slices.DeleteFunc(text.Connection.Fields, func(raw json.RawMessage) bool {
		var f struct {
			Key string `json:"key"`
		}
		return json.Unmarshal(raw, &f) == nil && f.Key == "api_key_header"
	})
	header := http.CanonicalHeaderKey(strings.TrimSpace(str(conn["api_key_header"])))
	if header == "" {
		header = "X-Api-Key"
	}
	for field, v := range ownSecrets(base, conn) {
		if field != "api_key_header" && strings.EqualFold(v, header) {
			return nil, saveProblem(i18n.F("The connection has a secret where the name of its API key header belongs. Put that right first."))
		}
	}
	if !headerRE.MatchString(header) {
		return nil, saveProblem(i18n.F("The name of the connection's API key header is not one a system can have."))
	}
	api := apiModule(header)
	out := savedModule{Contract: contract.Version, Language: contract.LanguageVersion, Kind: contract.KindDeclarative,
		Key: as.Key, Name: as.Name, Version: "0.1.0", Publisher: as.Publisher, Category: text.Category, Description: as.Description,
		Logo: "logo.svg", Connection: text.Connection, Capabilities: []string{"test"}, Privacy: text.Privacy,
		BaseURL: api.BaseURL, VerifyTLS: api.VerifyTLS,
		Test: savedTest{Requests: []savedRequest{{Name: "home", Method: http.MethodGet, Path: "''", Response: "text",
			OKIf: "!(resp.status in [401, 403, 407]) && resp.status < 500"}},
			Output: "{'ok': true, 'checks': [{'key': 'reach', 'ok': true, 'title': 'Reached the system', 'detail': host(text(conn.base_url))}]}"},
		Actions: map[string]savedFields{}}
	for _, a := range api.Auth {
		out.Auth = append(out.Auth, savedAuth{Type: a.Type, When: a.When, Header: a.Header, Value: a.Value, Username: a.Username, Password: a.Password, Error: a.Error})
	}
	if out.Name == "" {
		out.Name = as.Key
	}
	if out.Publisher == "" {
		out.Publisher = "Your organisation"
	}
	changes := false
	for _, key := range chosen {
		raw, ok := added[key]
		if !ok {
			return nil, saveProblem(i18n.F("There is no added action %s.", i18n.V(key)))
		}
		a, err := contract.ParseAction(raw)
		if err != nil {
			return nil, err
		}
		if err := heldBack(conn, a.Title, raw); err != nil {
			return nil, err
		}
		fields, err := savedAction(a, raw, added, chosen)
		if err != nil {
			return nil, err
		}
		out.Actions[key] = fields
		changes = changes || !a.ReadOnly
	}
	if out.Description == "" {
		out.Description = "Look things up in " + out.Name + "."
		if changes {
			out.Description = "Look things up and change them in " + out.Name + "."
		}
	}
	var file bytes.Buffer
	e := json.NewEncoder(&file)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(out); err != nil {
		return nil, err
	}
	files := fstest.MapFS{contract.File: {Data: file.Bytes(), Mode: 0o644}, "logo.svg": {Data: base.LogoSVG(), Mode: 0o644}}
	for _, p := range CheckModule(files) {
		if p.Severity == "error" {
			return nil, saveProblem(i18n.F("The integration would not work: %s", i18n.V(p.String())))
		}
	}
	return files, nil
}

// heldBack refuses an action that has a secret or the address of the connection written in it, also
// with the escapes of JSON, of an expression or of an address in between.
func heldBack(conn map[string]any, title string, raw []byte) error {
	m := builtinModule("http")
	secrets := ownSecrets(m, conn)
	delete(secrets, "api_key_header") // its name is in the integration anyway
	values := slices.Collect(maps.Values(secrets))
	if u, err := url.Parse(str(conn["base_url"])); err == nil {
		values = append(values, u.Hostname())
	}
	plain := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, `\`, "")) }
	var action any
	if err := json.Unmarshal(raw, &action); err != nil {
		return err
	}
	for _, text := range writtenIn(action) {
		texts := []string{plain(text)}
		if open, err := url.PathUnescape(text); err == nil {
			texts = append(texts, plain(open))
		}
		for _, v := range values {
			if len(v) >= 6 && slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(s, plain(v)) }) {
				return saveProblem(i18n.F("“%s” has a value of the connection written in it, which would be saved with it. Take it out of the action first.", i18n.V(title)))
			}
		}
	}
	return nil
}

// writtenIn are the texts in a JSON value and the names in its objects.
func writtenIn(v any) []string {
	var out []string
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			out = append(append(out, k), writtenIn(x)...)
		}
	case []any:
		for _, x := range v {
			out = append(out, writtenIn(x)...)
		}
	case string:
		out = append(out, v)
	}
	return out
}

// savedFields is a JSON object with its keys in the order they were written, which is the order the
// inputs are asked for in.
type savedFields []savedField

type savedField struct {
	key   string
	value json.RawMessage
}

func (f *savedFields) UnmarshalJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return errors.Join(errors.New("not a JSON object"), err)
	}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return err
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return err
		}
		*f = append(*f, savedField{k.(string), v})
	}
	return nil
}

func (f savedFields) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, x := range f {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(x.key)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(x.value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// savedAction is an added action as an integration's own: what undoes it and what its preview reads
// are named without contract.OwnPrefix, and have to be saved too.
func savedAction(a *contract.Action, raw []byte, added map[string][]byte, chosen []string) (savedFields, error) {
	var fields savedFields
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	own := func(name string) (string, error) {
		key, own := strings.CutPrefix(name, contract.OwnPrefix)
		if own && slices.Contains(chosen, key) {
			return key, nil
		}
		if other, err := contract.ParseAction(added[key]); own && err == nil {
			name = other.Title
		}
		return "", saveProblem(i18n.F("“%s” needs “%s”, which is not among the actions to save.", i18n.V(a.Title), i18n.V(name)))
	}
	for i, f := range fields {
		var changed any
		switch {
		case f.key == "undo" && a.Undo.Action != "":
			key, err := own(a.Undo.Action)
			if err != nil {
				return nil, err
			}
			changed = contract.Undo{Action: key, Input: a.Undo.Input}
		case f.key == "preview" && a.Preview != nil && a.Preview.Read != "":
			key, err := own(a.Preview.Read)
			if err != nil {
				return nil, err
			}
			var preview savedFields
			if err := json.Unmarshal(f.value, &preview); err != nil {
				return nil, err
			}
			for j := range preview {
				if preview[j].key == "read" {
					preview[j].value, _ = json.Marshal(key)
				}
			}
			changed = preview
		default:
			continue
		}
		v, err := json.Marshal(changed)
		if err != nil {
			return nil, err
		}
		fields[i].value = v
	}
	return fields, nil
}
