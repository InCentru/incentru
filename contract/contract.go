// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package contract is the connector module contract: what a connector says about itself so that
// incentru can show it, run it and mask what it returns. It depends on the standard library only,
// so a connector's own tooling can use it, or mirror it in another language.
//
// A module is one directory holding connector.json and the logo it names. Every module has the
// same identity, connection form, actions with their input and output, field classes and logo,
// whatever its kind:
//
//   - builtin: a connector compiled into incentru under the module's key;
//   - declarative: incentru runs the module from connector.json alone, in the declarative
//     language whose version Language names;
//   - wasm: a WebAssembly module, run in a sandbox through the host API whose version Host names.
//
// docs/connector-contract.md describes every key.
package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Version is the version of the module contract this package reads. Keys may be added within a
// version; a change that breaks a module bumps it.
const Version = 1

// LanguageVersion is the newest version of the declarative language this package reads, and
// MinLanguage the oldest. Every version in between is read too.
const (
	LanguageVersion = 28
	MinLanguage     = 1
)

// ConnectLanguage is the declarative language version a module needs for a sign_in type other
// than oauth, a sign_in note or recognise.
const ConnectLanguage = 13

// HostVersion is the version of the WebAssembly host API this package reads.
const HostVersion = 1

// File is the name of a module's description, in its directory.
const File = "connector.json"

// WasmFile is the name of a wasm module's WebAssembly code, in its directory, and MaxWasm the
// largest it may be.
const (
	WasmFile = "connector.wasm"
	MaxWasm  = 32 << 20
)

// The kinds of module.
const (
	KindBuiltin     = "builtin"
	KindDeclarative = "declarative"
	KindWasm        = "wasm"
)

// Kinds are the values a module's kind may take.
var Kinds = []string{KindBuiltin, KindDeclarative, KindWasm}

// Categories are the values a module's category may take.
var Categories = []string{"directory", "identity", "database", "helpdesk", "issues", "chat", "code", "mail",
	"http", "alerts", "monitoring", "assets", "hr", "documents", "website", "shop", "payments", "crm",
	"accounting", "ai", "utility"}

// Presets are the keys of incentru's privacy presets, strictest first: what the AI may see.
// hide-everything sends no values; hide-people hides personal details, identifiers and free text;
// hide-personal hides personal details and sends free text with the names it holds hidden;
// show-everything sends values as they are, except credentials.
var Presets = []string{"hide-everything", "hide-people", "hide-personal", "show-everything"}

// RecommendablePresets are the presets a module may recommend: every one but show-everything.
var RecommendablePresets = Presets[:3]

// FieldTypes are the types a connection field may have.
var FieldTypes = []string{"string", "text", "url", "integer", "number", "boolean", "select", "list", "json"}

// ProblemKinds are the kinds of failed connection test a module may explain: the address is
// not known, nothing answers there, it answers too late, its certificate is not trusted, it
// cannot be reached for another reason, the sign-in was refused, the system is not found at
// the address, a setting is wrong, the system asks to slow down, a passing problem, and any
// other failure.
var ProblemKinds = []string{"address_unknown", "refused", "timeout", "certificate", "unreachable", "denied", "not_found", "invalid", "rate_limited", "transient", "failed"}

// FieldGroups are the groups a connection field may be in: simple fields show first, advanced
// ones (timeouts, TLS, tuning) behind a toggle.
var FieldGroups = []string{"simple", "advanced"}

// Capabilities are the optional operations a module may declare.
var Capabilities = []string{"test", "discover", "classify", "search", "poll"}

// The classes a field may have, from the strictest.
const (
	// ClassCredential is a secret: it is never sent to a model.
	ClassCredential = "credential"
	// ClassPersonal is about one person, such as a name, an email address or a phone number.
	ClassPersonal = "personal"
	// ClassIdentifier names a record, such as an id, a login or a DN.
	ClassIdentifier = "identifier"
	// ClassText is free text a person wrote, which can name anybody.
	ClassText = "text"
	// ClassOrganisational identifies nobody, such as a status, a count or a department.
	ClassOrganisational = "organisational"
)

// Classes are the classes a field may have, from the strictest.
var Classes = []string{ClassCredential, ClassPersonal, ClassIdentifier, ClassText, ClassOrganisational}

// Stricter returns the stricter of classes a and b; an empty class loses.
func Stricter(a, b string) string {
	ia, ib := slices.Index(Classes, a), slices.Index(Classes, b)
	switch {
	case ia < 0:
		return b
	case ib < 0:
		return a
	case ib < ia:
		return b
	}
	return a
}

// PlaceholderKinds are the kinds Privacy.Kinds may give a field: the word a placeholder that
// hides its value starts with.
var PlaceholderKinds = []string{"email", "phone", "name", "group", "id", "value"}

// Module is a connector module's connector.json.
type Module struct {
	// Schema names a JSON Schema for editors; incentru does not read it.
	Schema string `json:"$schema,omitempty"`
	// Contract is the version of the contract the file follows.
	Contract int `json:"contract,omitempty"`
	// Kind is one of Kinds.
	Kind string `json:"kind,omitempty"`
	// Language is the declarative language version a declarative module is written in, or the
	// version of the connection-level request keys a wasm module carries.
	Language int `json:"language,omitempty"`
	// Host is the host API version a wasm module is built for.
	Host int    `json:"host,omitempty"`
	Key  string `json:"key"`
	// Name is the system's name as people know it, e.g. "Okta". Errors name the target with it.
	Name        string `json:"name"`
	Version     string `json:"version"`
	Publisher   string `json:"publisher,omitempty"`
	Category    string `json:"category,omitempty"`
	Description string `json:"description,omitempty"`
	// Docs is a link to the module's documentation.
	Docs string `json:"docs,omitempty"`
	// Logo is the path of an SVG file inside the module's directory.
	Logo string `json:"logo,omitempty"`
	// Signature is reserved for a publisher's signature of the module. incentru does not read it.
	Signature *Signature `json:"signature,omitempty"`
	// Connection is the form a connection of this connector fills in.
	Connection Connection `json:"connection"`
	// Capabilities are the optional operations the connector has, from the package's
	// Capabilities.
	Capabilities []string `json:"capabilities,omitempty"`
	// Privacy says what the connector's fields hold, on its own connections.
	Privacy Privacy `json:"privacy"`
	// Actions are what the connector does, by key.
	Actions map[string]*Action `json:"actions"`
	// Recommendations are next steps the Client suggests on a connection of this connector,
	// each when one of its settings has a given state.
	Recommendations []Recommendation `json:"recommendations,omitempty"`
	// Tasks are what a person commonly wants done in the system: requests to paste into their AI
	// tool, steps incentru runs without one, or both.
	Tasks []Task `json:"tasks,omitempty"`
	// Translations are the module's texts in other languages: by language code (such as "ro"),
	// each text a person reads (Texts) in English to its translation. The Client shows the one
	// for its language, and the English text where there is none.
	Translations map[string]map[string]string `json:"translations,omitempty"`
	// Index says how incentru lists the system's people, groups and records for the index it
	// keeps on the machine. Any kind of module may have one.
	Index *Index `json:"index,omitempty"`
	// Watches are what is worth telling a person about that incentru can look for in the
	// system. Routines run them.
	Watches     []Watch      `json:"watches,omitempty"`
	ScriptSigns []ScriptSign `json:"script_signs,omitempty"`
	// Recognise says how the system shows itself at an address. Any kind of module may have it.
	Recognise *Recognise `json:"recognise,omitempty"`

	// The keys below are the declarative language's, for a declarative module only.

	// Checks run before anything is sent, with conn bound.
	Checks []Check `json:"checks,omitempty"`
	// BaseURL is a CEL string: the URL every request path is relative to.
	BaseURL string `json:"base_url,omitempty"`
	// TimeoutS is a CEL number of seconds; empty means 30.
	TimeoutS string `json:"timeout_s,omitempty"`
	// VerifyTLS is a CEL bool; empty means true. CACert is a CEL string of PEM, or empty.
	VerifyTLS string `json:"verify_tls,omitempty"`
	CACert    string `json:"ca_cert,omitempty"`
	// ClientCert and ClientKey are CEL strings of PEM: a client certificate presented to the
	// target, with any auth rule.
	ClientCert string `json:"client_cert,omitempty"`
	ClientKey  string `json:"client_key,omitempty"`
	// Retry says when to wait and try a request again.
	Retry *Retry `json:"retry,omitempty"`
	// Auth rules: the first whose When holds applies.
	Auth []Auth `json:"auth,omitempty"`
	// ErrorMessage is a CEL string over `body`, the error response's body: the target's own
	// account of the failure.
	ErrorMessage string            `json:"error_message,omitempty"`
	Headers      map[string]string `json:"headers,omitempty"`
	Test         *Action           `json:"test,omitempty"`
	Discover     *Action           `json:"discover,omitempty"`
	// Classify lists the fields the target's schema describes, for the classify capability. Its
	// output is {"fields": [{"name", "type", "description", "class", "kind", "why"}]}: every
	// field by name, with a class (and a reason) only where the schema says what it holds.
	Classify *Action `json:"classify,omitempty"`
	Search   *Action `json:"search,omitempty"`

	// raw is connector.json as read.
	raw []byte
	// logo is the logo file's content, when the module was loaded from a directory.
	logo []byte
	// wasm is a wasm module's code, when the module was loaded from a directory.
	wasm []byte
	// official is the module without the actions the user added, when it has some.
	official *Module
}

// Signature is reserved for signed modules.
type Signature struct {
	KeyID string `json:"key_id"`
	Value string `json:"value"`
}

// Connection is a module's connection form.
type Connection struct {
	Fields []Field `json:"fields,omitempty"`
	// Setup are the steps to take in the target before a connection works, such as the account
	// to create and the rights it needs.
	Setup []string `json:"setup,omitempty"`
	// Problems explain, in the system's own terms, what a failed connection test means and how to
	// fix it, by problem kind: one of ProblemKinds. incentru has a plain explanation for every
	// kind; a module's text replaces it field by field.
	Problems map[string]ProblemText `json:"problems,omitempty"`
	// SignIn lets a person connect by signing in to the system in their browser instead of
	// pasting a token or password.
	SignIn *SignIn `json:"sign_in,omitempty"`
}

// ProblemText is the plain explanation of one kind of failed test. "{name}" in either text
// becomes the system's name.
type ProblemText struct {
	// Title says what went wrong, in one sentence.
	Title string `json:"title,omitempty"`
	// Fix says what to do about it.
	Fix string `json:"fix,omitempty"`
}

// The ways a sign_in can work (SignIn.Type).
const (
	// SignInOAuth is OAuth 2.0 authorization code with PKCE, and the default.
	SignInOAuth = "oauth"
	// SignInWordPress asks for an application password on the WordPress site's own page.
	SignInWordPress = "wordpress"
	// SignInNextcloud asks for an app password with Nextcloud's login flow v2.
	SignInNextcloud = "nextcloud"
)

// SignInTypes are the values of SignIn.Type.
var SignInTypes = []string{SignInOAuth, SignInWordPress, SignInNextcloud}

// SignIn is how a connection signs in through the system's own sign-in page. Its addresses and
// ClientID may hold "{key}" placeholders that take the value of another (not secret) field, for
// systems that each customer runs at their own address.
type SignIn struct {
	// Type is one of SignInTypes; empty means oauth. wordpress and nextcloud need no
	// registered app: they take Address and Store, and none of the OAuth keys.
	Type string `json:"type,omitempty"`
	// Label is the button's text, such as "Sign in with Example". Empty means "Sign in with"
	// and the module's name.
	Label string `json:"label,omitempty"`
	// Note is one sentence shown by the button, such as what the sign-in it gives cannot do.
	Note string `json:"note,omitempty"`
	// Address is the address of the site, for wordpress and nextcloud. When it is exactly one
	// "{key}", that field takes the address the site really answers at.
	Address      string `json:"address,omitempty"`
	AuthorizeURL string `json:"authorize_url,omitempty"`
	TokenURL     string `json:"token_url,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	// ClientSecret is the secret of an app registered as a public (installed) client. It is not
	// a secret in such apps, and may be empty.
	ClientSecret string   `json:"client_secret,omitempty"`
	Scopes       []string `json:"scopes,omitempty"`
	// Params are further query parameters of the authorization request.
	Params map[string]string `json:"params,omitempty"`
	// Store maps what the sign-in gives to the connection fields that keep it: for oauth, keys
	// of the token response (refresh_token, access_token, instance_url); for wordpress and
	// nextcloud, username and password. A token or password is kept in a secret field.
	Store map[string]string `json:"store"`
}

// TheType is the sign-in's type, oauth when it names none.
func (s SignIn) TheType() string {
	if s.Type == "" {
		return SignInOAuth
	}
	return s.Type
}

// Field is one field of a connection form.
type Field struct {
	Key   string `json:"key"`
	Label string `json:"label,omitempty"`
	// Type is one of FieldTypes; empty means string.
	Type     string `json:"type,omitempty"`
	Required bool   `json:"required,omitempty"`
	// Group is one of FieldGroups; empty means simple.
	Group       string `json:"group,omitempty"`
	Help        string `json:"help,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	// Where says where in the system to find the value, as the exact path through its menus,
	// for the form's "Where do I find this?".
	Where string `json:"where,omitempty"`
	// Link points at the system's own page for the value, such as the page that creates a
	// token.
	Link *FieldLink `json:"link,omitempty"`
	// Secret fields are kept in the secret store and never shown again.
	Secret  bool `json:"secret,omitempty"`
	Default any  `json:"default,omitempty"`
	// Pattern is a regular expression a string value must match.
	Pattern string `json:"pattern,omitempty"`
	// Min and Max bound a number, or the length of a string.
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
	// Options are a select field's choices.
	Options []Option `json:"options,omitempty"`
}

// FieldLink is a link from a form field to a page of the system. The URL may hold "{key}"
// placeholders that take the value of another (not secret) field, such as
// "{site_url}/wp-admin/profile.php".
type FieldLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// Option is one choice of a select field.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
}

// Privacy is what a module says its fields hold. It applies on the module's own connections, on
// top of incentru's defaults: the fields that identify nobody, the common free-text fields and
// secret-shaped names.
type Privacy struct {
	// Classes give output fields a class, by lower-case name.
	Classes map[string]string `json:"classes,omitempty"`
	// Kinds name the placeholder a hidden field's value gets, by lower-case name: one of
	// PlaceholderKinds.
	Kinds map[string]string `json:"kinds,omitempty"`
	// OutsideContent says the target holds text that people outside an AI session can write
	// (tickets, issues, comments, articles, messages). A connection may say otherwise.
	OutsideContent bool `json:"outside_content,omitempty"`
	// Controls are choices the module offers the owner on each of its connections, beside the
	// field-by-field ones.
	Controls []PrivacyControl `json:"controls,omitempty"`
	// Preset is the privacy preset recommended for the module's connections: one of
	// RecommendablePresets. Empty means hide-people when Defaults or a control's Default are
	// given, and no recommendation otherwise.
	Preset string `json:"preset,omitempty"`
	// Defaults change the preset's rule for a class of fields, by class: identifier, text or
	// organisational. Personal details and credentials keep the preset's rule.
	Defaults map[string]ClassDefault `json:"defaults,omitempty"`
}

// ClassDefault is the rule a module recommends for every field of a class on its connections.
type ClassDefault struct {
	// Rule is never, standin or real; for text also summary or record.
	Rule string `json:"rule"`
	// Why says in one short sentence, for the owner, why this rule suits the system.
	Why string `json:"why"`
}

// Rules are what the model may get of a field's value, from the strictest: nothing, a
// placeholder, a placeholder with facts about the value that name nobody (hints, for personal
// details and identifiers), a summary written on the machine, the text with people's names
// hidden, the value as it is.
var Rules = []string{"never", "standin", "hints", "summary", "record", "real"}

// PrivacyControl is one choice the owner makes for a group of the module's fields at once, such
// as how the text of tickets reaches the model, or whether an entity's records reach it at all
// (a control whose rules include never). Choosing a rule sets it on each of the fields, for that
// connection alone. A credential is still never sent and the operator's floor still applies.
type PrivacyControl struct {
	// Key names the control, lower-case and unique in the module.
	Key string `json:"key"`
	// Title and Help are what the owner reads.
	Title string `json:"title"`
	Help  string `json:"help,omitempty"`
	// Fields are the lower-case names of the output fields the control sets.
	Fields []string `json:"fields"`
	// Rules are the rules offered, in the order shown: some of Rules.
	Rules []string `json:"rules"`
	// Default is the rule recommended for new connections: one of Rules. Empty recommends none.
	Default string `json:"default,omitempty"`
}

// Recommendation is a next step the Client suggests on a connection of the module when the
// connection setting Field is in the state When says.
type Recommendation struct {
	// Key names the recommendation, lower-case and unique in the module.
	Key string `json:"key"`
	// Message is what the owner reads: one short sentence saying what to do and why.
	Message string `json:"message"`
	// Action is the label of the button that opens the connection, such as "Edit connection".
	Action string `json:"action,omitempty"`
	// Field is the key of the connection setting the recommendation looks at.
	Field string `json:"field"`
	// When is one of RecommendWhen: the setting is empty, is set, or equals Value. A secret
	// setting may only be checked for empty or set.
	When string `json:"when"`
	// Value is what the setting equals, for When "equals".
	Value string `json:"value,omitempty"`
}

var taskKey = regexp.MustCompile(`^[a-z0-9_]+$`)

// RecommendWhen are the states Recommendation.When may name.
var RecommendWhen = []string{"empty", "set", "equals"}

// VersionError says a module needs a newer incentru than this one.
type VersionError struct {
	// What is versioned: "connector contract", "declarative language" or "host API".
	What     string
	Version  int
	Min, Max int
}

func (e *VersionError) Error() string {
	reads := fmt.Sprintf("%s %d", e.What, e.Max)
	if e.Min != e.Max {
		reads = fmt.Sprintf("%ss %d to %d", e.What, e.Min, e.Max)
	}
	verb := "built for"
	if e.What == "declarative language" {
		verb = "written in"
	}
	return fmt.Sprintf("the module is %s %s %d, and this incentru reads %s: update incentru to run it",
		verb, e.What, e.Version, reads)
}

// Parse decodes connector.json. It refuses unknown keys, versions this package does not read and
// unknown class names; it does not check that the module is complete (Check does). A module
// written for a newer version is refused with a *VersionError, whatever keys it has.
func Parse(raw []byte) (*Module, error) {
	var head struct {
		Contract int `json:"contract"`
		Language int `json:"language"`
		Host     int `json:"host"`
	}
	if err := json.Unmarshal(raw, &head); err == nil {
		switch {
		case head.Contract > Version:
			return nil, &VersionError{What: "connector contract", Version: head.Contract, Min: Version, Max: Version}
		case head.Language > LanguageVersion:
			return nil, &VersionError{What: "declarative language", Version: head.Language, Min: MinLanguage, Max: LanguageVersion}
		case head.Host > HostVersion:
			return nil, &VersionError{What: "host API", Version: head.Host, Min: HostVersion, Max: HostVersion}
		}
	}
	var m Module
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("there is more after the module's JSON object")
	}
	if m.Contract != 0 && m.Contract != Version {
		return nil, fmt.Errorf("the module follows connector contract %d, and this incentru reads connector contract %d",
			m.Contract, Version)
	}
	if m.Kind != "" && !slices.Contains(Kinds, m.Kind) {
		return nil, fmt.Errorf("unknown kind %q: a module is %s", m.Kind, strings.Join(Kinds, ", "))
	}
	if m.Language != 0 && (m.Language < MinLanguage || m.Language > LanguageVersion) {
		return nil, fmt.Errorf("the module is written in declarative language %d, and this incentru reads languages %d to %d",
			m.Language, MinLanguage, LanguageVersion)
	}
	if err := checkTranslations(m); err != nil {
		return nil, err
	}
	if need, feature := m.LanguageNeeded(); need > max(m.Language, MinLanguage) {
		return nil, fmt.Errorf("%s needs \"language\": %d", feature, need)
	}
	if err := m.checkLanguage(); err != nil {
		return nil, err
	}
	if m.Host != 0 && m.Host != HostVersion {
		return nil, fmt.Errorf("the module is built for host API %d, and this incentru provides host API %d",
			m.Host, HostVersion)
	}
	if m.Key == "" {
		return nil, errors.New("the module has no key")
	}
	for field, class := range m.Privacy.Classes {
		if !slices.Contains(Classes, class) {
			return nil, fmt.Errorf("field %q: unknown class %q", field, class)
		}
	}
	if err := checkControls(m.Privacy); err != nil {
		return nil, err
	}
	if err := checkRecommended(m.Privacy); err != nil {
		return nil, err
	}
	if err := checkRecommendations(m); err != nil {
		return nil, err
	}
	if err := checkTasks(m); err != nil {
		return nil, err
	}
	if err := m.checkIndex(); err != nil {
		return nil, err
	}
	if err := checkWatches(m); err != nil {
		return nil, err
	}
	for key, a := range m.Actions {
		if a == nil {
			return nil, fmt.Errorf("action %q is empty", key)
		}
		for field, class := range a.Classes {
			if !slices.Contains(Classes, class) {
				return nil, fmt.Errorf("action %q: field %q: unknown class %q", key, field, class)
			}
		}
	}
	m.readOrders(raw)
	m.raw = slices.Clone(raw)
	return &m, nil
}

func checkRecommendations(m Module) error {
	seen := map[string]bool{}
	for i, r := range m.Recommendations {
		switch {
		case r.Key == "":
			return fmt.Errorf("recommendation %d has no key", i+1)
		case r.Key != strings.ToLower(r.Key):
			return fmt.Errorf("recommendation %q: write its key in lower case", r.Key)
		case seen[r.Key]:
			return fmt.Errorf("recommendation %q is there twice", r.Key)
		case r.Message == "":
			return fmt.Errorf("recommendation %q has no message", r.Key)
		case r.Field == "":
			return fmt.Errorf("recommendation %q names no setting", r.Key)
		case !slices.Contains(RecommendWhen, r.When):
			return fmt.Errorf("recommendation %q: when is %s", r.Key, strings.Join(RecommendWhen, ", "))
		case r.When == "equals" && r.Value == "":
			return fmt.Errorf("recommendation %q: when equals needs a value", r.Key)
		}
		seen[r.Key] = true
		i := slices.IndexFunc(m.Connection.Fields, func(f Field) bool { return f.Key == r.Field })
		if i < 0 {
			return fmt.Errorf("recommendation %q: the connection has no setting %q", r.Key, r.Field)
		}
		if m.Connection.Fields[i].Secret && r.When == "equals" {
			return fmt.Errorf("recommendation %q: %q is a secret, so check only whether it is empty or set", r.Key, r.Field)
		}
	}
	return nil
}

func checkControls(p Privacy) error {
	seen := map[string]bool{}
	for i, c := range p.Controls {
		switch {
		case c.Key == "":
			return fmt.Errorf("privacy control %d has no key", i+1)
		case seen[c.Key]:
			return fmt.Errorf("privacy control %q is there twice", c.Key)
		case c.Title == "":
			return fmt.Errorf("privacy control %q has no title", c.Key)
		case len(c.Fields) == 0:
			return fmt.Errorf("privacy control %q names no fields", c.Key)
		case len(c.Rules) == 0:
			return fmt.Errorf("privacy control %q offers no rules", c.Key)
		}
		seen[c.Key] = true
		for _, r := range c.Rules {
			if !slices.Contains(Rules, r) {
				return fmt.Errorf("privacy control %q: unknown rule %q: a rule is %s", c.Key, r, strings.Join(Rules, ", "))
			}
		}
		if c.Default != "" && !slices.Contains(c.Rules, c.Default) {
			return fmt.Errorf("privacy control %q: default %q is not one of its rules", c.Key, c.Default)
		}
		if c.Default == "hints" {
			return fmt.Errorf("privacy control %q: a module may offer hints but not recommend it: leave out the default or choose another", c.Key)
		}
		hints := slices.Contains(c.Rules, "hints")
		for _, f := range c.Fields {
			if f == "" || f != strings.ToLower(f) {
				return fmt.Errorf("privacy control %q: field %q: write field names in lower case", c.Key, f)
			}
			if p.Classes[f] == ClassCredential {
				return fmt.Errorf("privacy control %q: field %q is a credential, which is never sent", c.Key, f)
			}
			if hints && (p.Classes[f] == ClassText || p.Classes[f] == ClassOrganisational) {
				return fmt.Errorf("privacy control %q: field %q is %s: hints is for personal details and identifiers", c.Key, f, p.Classes[f])
			}
		}
	}
	return nil
}

func checkRecommended(p Privacy) error {
	if p.Preset != "" && !slices.Contains(RecommendablePresets, p.Preset) {
		return fmt.Errorf("privacy preset %q: a module may recommend %s", p.Preset, strings.Join(RecommendablePresets, ", "))
	}
	for class, d := range p.Defaults {
		var rules []string
		switch class {
		case ClassText:
			rules = []string{"never", "standin", "summary", "record", "real"}
		case ClassIdentifier, ClassOrganisational:
			rules = []string{"never", "standin", "real"}
		default:
			return fmt.Errorf("privacy default for %q: a module may set defaults for identifier, text and organisational fields", class)
		}
		if !slices.Contains(rules, d.Rule) {
			return fmt.Errorf("privacy default for %q: rule %q: it is one of %s", class, d.Rule, strings.Join(rules, ", "))
		}
		if strings.TrimSpace(d.Why) == "" {
			return fmt.Errorf("privacy default for %q: say why in \"why\"", class)
		}
	}
	return nil
}

// Load reads the module in directory dir of fsys, with its logo.
func Load(fsys fs.FS, dir string) (*Module, error) {
	raw, err := fs.ReadFile(fsys, path.Join(dir, File))
	if err != nil {
		return nil, err
	}
	m, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path.Join(dir, File), err)
	}
	if p, ok := LocalPath(m.Logo); ok {
		if logo, err := fs.ReadFile(fsys, path.Join(dir, p)); err == nil {
			m.logo = logo
		}
	}
	if m.Kind == KindWasm {
		where := path.Join(dir, WasmFile)
		if info, err := fs.Stat(fsys, where); err == nil && info.Size() > MaxWasm {
			return nil, fmt.Errorf("%s is larger than %d MiB", where, MaxWasm>>20)
		}
		if m.wasm, err = fs.ReadFile(fsys, where); err != nil {
			return nil, fmt.Errorf("a wasm module has its code in %s: %w", WasmFile, err)
		}
	}
	return m, nil
}

// LoadAll reads every module directory under dir of fsys, sorted by directory name.
func LoadAll(fsys fs.FS, dir string) ([]*Module, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	var out []*Module
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		m, err := Load(fsys, path.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// LocalPath cleans p, a path inside a module's directory, and reports whether it is one.
func LocalPath(p string) (string, bool) {
	if p == "" || strings.Contains(p, `\`) || path.IsAbs(p) {
		return "", false
	}
	p = path.Clean(p)
	return p, fs.ValidPath(p) && p != "."
}

// Raw is connector.json as it was read.
func (m *Module) Raw() []byte { return m.raw }

// Wasm is a wasm module's WebAssembly code, or nil when it was not loaded from a directory.
func (m *Module) Wasm() []byte { return m.wasm }

// LogoSVG is the module's logo, or nil when it has none or was not loaded from a directory.
func (m *Module) LogoSVG() []byte { return m.logo }

// TheKind is the module's kind: Kind, or for a file that leaves it out, declarative when it has a
// base_url and builtin otherwise.
func (m *Module) TheKind() string {
	switch {
	case m.Kind != "":
		return m.Kind
	case m.BaseURL != "":
		return KindDeclarative
	}
	return KindBuiltin
}

// Field returns the connection field named key.
func (m *Module) Field(key string) (Field, bool) {
	for _, f := range m.Connection.Fields {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

// ActionKeys are the module's action keys, sorted.
func (m *Module) ActionKeys() []string {
	keys := make([]string, 0, len(m.Actions))
	for k := range m.Actions {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// HasCapability reports whether the module declares capability name.
func (m *Module) HasCapability(name string) bool { return slices.Contains(m.Capabilities, name) }

// MailFrom is the connection field that says which address a system sends mail from, on a system
// that sends mail only once its owner fills it in.
const MailFrom = "mail_from"

// SendsMail says whether a connection of the module with the settings set can send an email: the
// module has a send action that takes to, subject and body, and a MailFrom field, when it has
// one, is filled in.
func (m *Module) SendsMail(set map[string]any) bool {
	send := m.Actions["send"]
	if send == nil {
		return false
	}
	props, _ := send.InputSchema["properties"].(map[string]any)
	if props["to"] == nil || props["subject"] == nil || props["body"] == nil {
		return false
	}
	if _, asks := m.Field(MailFrom); asks {
		from, _ := set[MailFrom].(string)
		return strings.TrimSpace(from) != ""
	}
	return true
}

// FieldClasses are the classes the module gives output fields, its own and every action's, by
// lower-case name. Where two give one field different classes, the stricter wins.
func (m *Module) FieldClasses() map[string]string {
	out := map[string]string{}
	add := func(classes map[string]string) {
		for f, c := range classes {
			name := strings.ToLower(f)
			out[name] = Stricter(out[name], c)
		}
	}
	add(m.Privacy.Classes)
	for _, k := range m.ActionKeys() {
		add(m.Actions[k].Classes)
	}
	return out
}

// ConnectionDefaults are the values a connection has for the fields it leaves out: each field's
// default, or nil.
func (m *Module) ConnectionDefaults() map[string]any {
	out := make(map[string]any, len(m.Connection.Fields))
	for _, f := range m.Connection.Fields {
		out[f.Key] = f.Default
	}
	return out
}

// InputSchema is the input_schema of action, or nil.
func (m *Module) InputSchema(action string) map[string]any {
	if m == nil {
		return nil
	}
	if a := m.Actions[action]; a != nil {
		return a.InputSchema
	}
	return nil
}
