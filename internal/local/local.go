// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package local keeps what a node holds without a control plane: its connections, with their
// secrets sealed under a key only this node holds, and its settings.
package local

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

const (
	// DataFile holds the connections and settings.
	DataFile = "local.json"
	// KeyFile holds the key local secrets are sealed under. It is kept apart from DataFile, so a
	// copy of DataFile carries no usable secret.
	KeyFile = "local.key"
	// LockFile is held while a running incentru changes DataFile (Store.ReplaceSecret).
	LockFile    = "local.lock"
	fileVersion = 1
)

// Data is everything the store keeps.
type Data struct {
	Version     int          `json:"version"`
	Connections []Connection `json:"connections"`
	Settings    Settings     `json:"settings"`
	// Clients are who the owner looks after systems for (Connection.Client).
	Clients []Customer `json:"clients,omitempty"`
	// OwnWords are names of clients, projects or places the owner always wants replaced in what
	// is made without names (CleanOwnWords).
	OwnWords []string `json:"own_words,omitempty"`
}

// Connection is a connection configured on this node. A secret field's value is
// `{"secret_ref": ref}`, a reference sealed under the local key and bound to the connection and
// field (secrets.ConnectionSecretName).
type Connection struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Connector string         `json:"connector"`
	Config    map[string]any `json:"config"`
	Created   time.Time      `json:"created"`
	Updated   time.Time      `json:"updated"`
	// Description says what the connection's system offers (its endpoints, objects and fields),
	// in the owner's words. AI tools get it as written, so it holds no data and no secrets.
	Description string `json:"description,omitempty"`
	// Import is the owner's choice about bringing the connection into an organisation, or nil
	// when they have not chosen.
	Import *ImportChoice `json:"import,omitempty"`
	// Flows are the other connections a placeholder for a value read from this one may be
	// filled in on. Without one, a value read here is filled in only here.
	Flows []Flow `json:"flows,omitempty"`
	// Classes are what the system's own schema says fields hold, by lower-case field name, such
	// as the fields an API document marks as passwords.
	Classes map[string]FieldClass `json:"classes,omitempty"`
	// OutsideContent says whether the system holds text that people outside an AI session can
	// write (tickets, issues, comments, articles, mail). Nil means the connector's default.
	OutsideContent *bool `json:"outside_content,omitempty"`
	// Demo is the sample system this connection reaches when "incentru demo" added it ("directory",
	// "helpdesk", "devices", "chat", "files", "website", "wordpress", "shop", "helpdesk-go" or
	// "helpdesk-rust"); empty for every other connection.
	Demo string `json:"demo,omitempty"`
	// Index is how the connection's system is indexed on this machine; nil is the default.
	Index *IndexSettings `json:"index,omitempty"`
	// Client is the id of the client the system is looked after for, or "" for none. It stays on
	// this machine: neither AI tools nor a control plane are told.
	Client string `json:"client,omitempty"`
	// WatchOff are the keys of the watches the owner turned off for the system: no routine runs
	// them on it.
	WatchOff []string `json:"watch_off,omitempty"`
}

// IndexSettings are a connection's index settings.
type IndexSettings struct {
	// Off keeps the system out of the index.
	Off bool `json:"off,omitempty"`
	// Limit is the most things kept from the system; 0 is the default.
	Limit int `json:"limit,omitempty"`
	// Spec says what to list for a connector that has no index of its own, such as a web API
	// reached with the generic http connector.
	Spec *contract.Index `json:"spec,omitempty"`
}

// Flow lets values read from one connection be filled in on another: To is that connection's
// id, Kinds the kinds of placeholder it covers (email, phone, ...), none meaning every kind.
type Flow struct {
	To    string   `json:"to"`
	Kinds []string `json:"kinds,omitempty"`
}

// Covers reports whether f lets a value of kind through.
func (f Flow) Covers(kind string) bool { return len(f.Kinds) == 0 || slices.Contains(f.Kinds, kind) }

// FlowAllowed reports whether a value of kind read from the connection with id from may be filled
// in on the connection with id to.
func (d Data) FlowAllowed(from, to, kind string) bool {
	i := d.FindID(from)
	if i < 0 {
		return false
	}
	for _, f := range d.Connections[i].Flows {
		if f.To == to && f.Covers(kind) {
			return true
		}
	}
	return false
}

// CheckFlow returns an error when a flow from the connection with id from to the one with id to,
// for kinds, cannot be stored: a connection that does not exist, the same connection on both
// ends, or a kind that is not one.
func (d Data) CheckFlow(from, to string, kinds []string) error {
	if d.FindID(from) < 0 || d.FindID(to) < 0 {
		return errors.New("a flow must name two existing connections")
	}
	if from == to {
		return errors.New("a value is always filled in on the connection it came from; a flow names another one")
	}
	for _, k := range kinds {
		if !slices.Contains(masking.Kinds, k) {
			return fmt.Errorf("%q is not a kind of value; the kinds are %s", k, strings.Join(masking.Kinds, ", "))
		}
	}
	return nil
}

// normalKinds returns kinds sorted and once each, and nil when they are every kind.
func normalKinds(kinds []string) []string {
	out := slices.Clone(kinds)
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) == len(masking.Kinds) {
		return nil
	}
	return out
}

// AllowFlow lets values of kinds (none meaning every kind) read from the connection with id from
// be filled in on the one with id to, adding to what an existing flow between them allows.
func (d *Data) AllowFlow(from, to string, kinds []string) error {
	if err := d.CheckFlow(from, to, kinds); err != nil {
		return err
	}
	c := &d.Connections[d.FindID(from)]
	for i := range c.Flows {
		if c.Flows[i].To != to {
			continue
		}
		if len(kinds) == 0 || len(c.Flows[i].Kinds) == 0 {
			c.Flows[i].Kinds = nil
		} else {
			c.Flows[i].Kinds = normalKinds(append(c.Flows[i].Kinds, kinds...))
		}
		return nil
	}
	c.Flows = append(c.Flows, Flow{To: to, Kinds: normalKinds(kinds)})
	return nil
}

// RemoveFlow stops values of kinds read from the connection with id from being filled in on the
// one with id to; no kinds stops the whole flow. It reports whether anything changed.
func (d *Data) RemoveFlow(from, to string, kinds []string) bool {
	i := d.FindID(from)
	if i < 0 {
		return false
	}
	c := &d.Connections[i]
	j := slices.IndexFunc(c.Flows, func(f Flow) bool { return f.To == to })
	if j < 0 {
		return false
	}
	have := c.Flows[j].Kinds
	if len(have) == 0 {
		have = masking.Kinds
	}
	left := slices.DeleteFunc(slices.Clone(have), func(k string) bool { return slices.Contains(kinds, k) })
	switch {
	case len(kinds) == 0 || len(left) == 0:
		c.Flows = slices.Delete(c.Flows, j, j+1)
	case len(left) == len(have):
		return false
	default:
		c.Flows[j].Kinds = left
	}
	if len(c.Flows) == 0 {
		c.Flows = nil
	}
	return true
}

// NamedFlow is a flow by the names of the connections at its ends, with every kind it covers.
type NamedFlow struct {
	From  string   `json:"from"`
	To    string   `json:"to"`
	Kinds []string `json:"kinds"`
}

// NamedFlows returns every flow between existing connections by name, sorted by From then To.
func (d Data) NamedFlows() []NamedFlow {
	out := []NamedFlow{}
	for _, c := range d.Connections {
		for _, f := range c.Flows {
			j := d.FindID(f.To)
			if j < 0 {
				continue
			}
			kinds := f.Kinds
			if len(kinds) == 0 {
				kinds = masking.Kinds
			}
			out = append(out, NamedFlow{From: c.Name, To: d.Connections[j].Name, Kinds: slices.Clone(kinds)})
		}
	}
	slices.SortFunc(out, func(a, b NamedFlow) int {
		return cmp.Or(strings.Compare(a.From, b.From), strings.Compare(a.To, b.To))
	})
	return out
}

// DropFlowsTo removes every flow to the connection with id: what is left when it is removed.
func (d *Data) DropFlowsTo(id string) {
	for i := range d.Connections {
		c := &d.Connections[i]
		c.Flows = slices.DeleteFunc(c.Flows, func(f Flow) bool { return f.To == id })
		if len(c.Flows) == 0 {
			c.Flows = nil
		}
	}
}

// TellSystems records whether to send this organisation the names of local systems.
type TellSystems struct {
	Org string `json:"org"`
	On  bool   `json:"on"`
}

// Settings are the node's own settings. The control plane's, once enrolled, take their place in
// memory; the stored ones stay as they are.
type Settings struct {
	AIAddress   AIAddress    `json:"ai_address,omitzero"`
	TellSystems *TellSystems `json:"tell_systems,omitempty"`
	Masking     *Masking     `json:"masking,omitempty"`
	History     *History     `json:"history,omitempty"`
	Reveal      *Reveal      `json:"reveal,omitempty"`
	// Workflows is how the MCP server reaches the organisation's workflows; nil when not set.
	Workflows *Workflows `json:"workflows,omitempty"`
	// LocalModel is the model on this machine or the local network that summarises free text;
	// nil when none is set. Only this machine sets it: InCentru Cloud's settings never do.
	LocalModel *LocalModel `json:"local_model,omitempty"`
	// ClientHost is an address of this machine on another network that the Client also
	// listens on; "" keeps it on 127.0.0.1 only.
	ClientHost string `json:"client_host,omitempty"`
	// NotifyOff is true once the owner turned off the desktop notification for a change that
	// waits for approval; notifications are on until then.
	NotifyOff bool `json:"notify_off,omitempty"`
	// Language is the language the Client speaks, chosen in its Settings; "" follows the
	// computer's.
	Language string `json:"language,omitempty"`
	// Reach is how the person wants to be reached; nil until they say, and Reaching then follows
	// NotifyOff and Summary, which it takes the place of.
	Reach *Reach `json:"reach,omitempty"`
	// Summary is the email summary of what the routines found and did; nil when not set.
	Summary *Summary `json:"summary,omitempty"`
	// Dismissed are the Client's recommendations the owner dismissed, by id.
	Dismissed []string `json:"dismissed,omitempty"`
	// FirstRun is FirstRunOpen while the Client's first-run setup is still to be done, and
	// "closed" once the owner finished or skipped it. A store that was set up before the Client
	// had a first-run setup has no value: that owner is past it, so empty counts as closed.
	FirstRun string `json:"first_run,omitempty"`
	// BackgroundOff is true once the owner turned the background Client off in the Client, so
	// opening InCentru from the desktop does not turn it on again.
	BackgroundOff bool `json:"background_off,omitempty"`
	// UpdateCheckOff is true once the owner turned off the automatic check for a new version, which
	// also compares the computer's clock with the release server's; it is on until then.
	UpdateCheckOff bool `json:"update_check_off,omitempty"`
	// IndexEveryMinutes is how often the index refreshes; 0 is every 15 minutes.
	IndexEveryMinutes int `json:"index_every_minutes,omitempty"`
	// Shortcuts are the keys that make what the person copied safe; nil when never set (Shortcut).
	Shortcuts *Shortcuts `json:"shortcuts,omitempty"`
}

// LocalModel is an OpenAI-compatible server and the model on it that writes the summaries of
// free text. The optional API key is a reference sealed under the local key and bound to
// secrets.LocalModelKeyName.
type LocalModel struct {
	// URL is the API's base URL, such as http://127.0.0.1:11434/v1.
	URL   string `json:"url"`
	Model string `json:"model"`
	// KeyRef is the sealed API key; "" when the server takes none.
	KeyRef string `json:"key_ref,omitempty"`
	// TimeoutS bounds one summary, in seconds; 0 is the default.
	TimeoutS int `json:"timeout_s,omitempty"`
}

// SetLocalModelKey seals key under env and stores the reference in m.
func SetLocalModelKey(env *secrets.Envelope, m *LocalModel, key string) error {
	ref, err := env.Put(secrets.LocalModelKeyName, key)
	if err != nil {
		return err
	}
	m.KeyRef = ref
	return nil
}

// Key opens the stored API key; "" when none is set.
func (m LocalModel) Key(env *secrets.Envelope) (string, error) {
	if m.KeyRef == "" {
		return "", nil
	}
	if env == nil {
		return "", errors.New("the local model's API key cannot be opened: there is no local key")
	}
	name, value, err := env.Get(m.KeyRef)
	if err != nil {
		return "", err
	}
	if name != secrets.LocalModelKeyName {
		return "", errors.New("the stored API key is bound to something else")
	}
	return value, nil
}

// Workflows is the control plane and the person's API token the MCP server runs workflows with.
// The token is a reference sealed under the local key and bound to
// secrets.WorkflowsTokenName.
type Workflows struct {
	// URL is the control plane's API; "" means the node's enrolment URL.
	URL      string `json:"url,omitempty"`
	TokenRef string `json:"token_ref"`
}

// SetWorkflowsToken seals token under env and stores the reference in w.
func SetWorkflowsToken(env *secrets.Envelope, w *Workflows, token string) error {
	ref, err := env.Put(secrets.WorkflowsTokenName, token)
	if err != nil {
		return err
	}
	w.TokenRef = ref
	return nil
}

// Token opens the stored API token.
func (w Workflows) Token(env *secrets.Envelope) (string, error) {
	name, value, err := env.Get(w.TokenRef)
	if err != nil {
		return "", err
	}
	if name != secrets.WorkflowsTokenName {
		return "", errors.New("the stored API token is bound to something else")
	}
	return value, nil
}

// Reveal sets how long the Client can show what AI sessions worked on, with the real values filled
// in. A nil KeepHours means DefaultRevealKeepHours, 0 keeps nothing and the most is
// MaxRevealKeepHours.
type Reveal struct {
	KeepHours *int `json:"keep_hours,omitempty"`
	// Chats says, for each AI tool that keeps its chats in files on this machine (by the key of
	// its reader, such as "claude-code"), whether the Client may read them to show an AI session
	// as its chat. Absent is off.
	Chats map[string]bool `json:"chats,omitempty"`
}

// RevealChats reports whether the Client may read the chat files of the AI tool called key.
func RevealChats(s Settings, key string) bool {
	return s.Reveal != nil && s.Reveal.Chats[key]
}

// SetRevealKeepHours sets the hours reveals are kept for, leaving the rest of the setting.
func (s *Settings) SetRevealKeepHours(hours int) {
	if s.Reveal == nil {
		s.Reveal = &Reveal{}
	}
	s.Reveal.KeepHours = &hours
}

// SetRevealChats sets whether the Client may read the chat files of the AI tool called key.
func (s *Settings) SetRevealChats(key string, on bool) {
	if s.Reveal == nil {
		s.Reveal = &Reveal{}
	}
	if on {
		if s.Reveal.Chats == nil {
			s.Reveal.Chats = map[string]bool{}
		}
		s.Reveal.Chats[key] = true
	} else {
		delete(s.Reveal.Chats, key)
	}
}

// DefaultRevealKeepHours is how long values are kept when the setting is absent.
const DefaultRevealKeepHours = 24

// MaxRevealKeepHours is the longest the setting allows.
const MaxRevealKeepHours = 720

// RevealKeepHours is how many hours the settings keep reveals for: the default when unset, never
// below 0 or above MaxRevealKeepHours.
func RevealKeepHours(s Settings) int {
	if s.Reveal == nil || s.Reveal.KeepHours == nil {
		return DefaultRevealKeepHours
	}
	return min(max(*s.Reveal.KeepHours, 0), MaxRevealKeepHours)
}

// RevealKeep is RevealKeepHours as a duration.
func RevealKeep(s Settings) time.Duration {
	return time.Duration(RevealKeepHours(s)) * time.Hour
}

// History sets how long and how much run history the node keeps. A nil field means the default;
// KeepDays 0 turns recording off.
type History struct {
	KeepDays *int   `json:"keep_days,omitempty"`
	MaxMB    *int64 `json:"max_mb,omitempty"`
}

// Masking is what the node may hand to a model (masking.Settings).
type Masking struct {
	Level       string      `json:"level"`
	Exceptions  []Exception `json:"exceptions,omitempty"`
	PlainFields []string    `json:"plain_fields,omitempty"`
	// Classes are the owner's choices of what fields hold.
	Classes []ClassChoice `json:"classes,omitempty"`
	// ClassRules decide for every field of a class, between the exceptions and the level.
	ClassRules []ClassRule `json:"class_rules,omitempty"`
}

// ClassRule is what happens to every field of a class (personal, identifier, text or
// organisational): never, standin or real, and for text also summary and record. ConnectionID ""
// applies it on every connection; a rule for one connection takes its place there.
type ClassRule struct {
	Class        string `json:"class"`
	ConnectionID string `json:"connection_id,omitempty"`
	Rule         string `json:"rule"`
}

// ClassChoice says what a field holds: credential, personal, identifier, organisational or text.
// ConnectionID "" applies it everywhere.
type ClassChoice struct {
	Field        string `json:"field"`
	ConnectionID string `json:"connection_id,omitempty"`
	Class        string `json:"class"`
}

// FieldClass is a field a connection's schema describes: what it says the field holds, where
// that came from and why. Class "" lists the field with no class.
type FieldClass struct {
	Class  string `json:"class,omitempty"`
	Source string `json:"source,omitempty"`
	Why    string `json:"why,omitempty"`
	// Kind is the kind of placeholder the field's value gets, such as "email", when the schema
	// says; Type and Description are what the schema says of the field.
	Kind        string `json:"kind,omitempty"`
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
}

// Exception decides for one field instead of the level; ConnectionID "" applies it everywhere.
type Exception struct {
	Field        string `json:"field"`
	ConnectionID string `json:"connection_id,omitempty"`
	Rule         string `json:"rule"`
}

// Store keeps Data in a state directory.
type Store struct {
	dir string
}

// Open returns the store in dir, creating the directory if needed. Like the identity, the
// directory must be owner-only.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if info.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Errorf("%s is accessible to other users (mode %04o): it holds the "+
				"node's keys and must be owner-only (chmod 700)", dir, info.Mode().Perm())
		}
	}
	return &Store{dir: dir}, nil
}

// Path returns the file the data is kept in.
func (s *Store) Path() string { return filepath.Join(s.dir, DataFile) }

// Changed is when the data was last saved, or the zero time with nothing saved yet.
func (s *Store) Changed() time.Time {
	info, err := os.Stat(s.Path())
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// FirstRunOpen is Settings.FirstRun while the Client's first-run setup is still to be done.
const FirstRunOpen = "open"

// Load reads the data. Nothing saved yet is empty data, not an error, with the first-run setup
// still to be done.
func (s *Store) Load() (Data, error) {
	raw, err := os.ReadFile(s.Path())
	if errors.Is(err, fs.ErrNotExist) {
		return Data{Version: fileVersion, Settings: Settings{FirstRun: FirstRunOpen, Masking: &Masking{Level: "layout"}}}, nil
	}
	if err != nil {
		return Data{}, err
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return Data{}, fmt.Errorf("%s cannot be read: %w", s.Path(), err)
	}
	if d.Version != fileVersion {
		return Data{}, fmt.Errorf("%s was written by another incentru version (format %d, this "+
			"version reads format %d)", s.Path(), d.Version, fileVersion)
	}
	return d, nil
}

// Save replaces the data in one step. Two writers at once: the last one wins.
func (s *Store) Save(d Data) error {
	d.Version = fileVersion
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir, DataFile, append(raw, '\n'), 0o600)
}

func (s *Store) keyPath() string { return filepath.Join(s.dir, KeyFile) }

// HasKey reports whether the local key exists.
func (s *Store) HasKey() bool {
	_, err := os.Stat(s.keyPath())
	return err == nil
}

// Key returns the envelope for the local key, creating the key on the first call. The key is
// written to a temporary file and then linked into place, so another process sees either no key
// or the whole key, and a crash never leaves an empty one behind.
func (s *Store) Key() (*secrets.Envelope, error) {
	raw, err := os.ReadFile(s.keyPath())
	if errors.Is(err, fs.ErrNotExist) {
		if err := s.createKey(); err != nil {
			return nil, err
		}
		raw, err = os.ReadFile(s.keyPath())
	}
	if err != nil {
		return nil, err
	}
	return secrets.NewEnvelope(strings.TrimSpace(string(raw)))
}

// createKey writes a new key unless one exists; when another process links its key first, that
// key stands.
func (s *Store) createKey() error {
	tmp, err := os.CreateTemp(s.dir, KeyFile+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	werr := tmp.Chmod(0o600)
	if runtime.GOOS == "windows" {
		werr = nil
	}
	if werr == nil {
		_, werr = tmp.WriteString(secrets.NewOrgKey() + "\n")
	}
	if werr == nil {
		werr = tmp.Sync()
	}
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	if err := os.Link(tmp.Name(), s.keyPath()); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return fileutil.SyncDir(s.dir)
}

// NewID returns a fresh connection id. The prefix keeps it apart from the control plane's ids.
func NewID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return "local-" + hex.EncodeToString(b)
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// ValidName checks a connection's name: lower-case letters, digits, '-' and '_'.
func ValidName(name string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("the name %q must be 1 to 63 lower-case letters, digits, '-' or '_', "+
			"starting with a letter or digit", name)
	}
	return nil
}

// Find returns the index of the connection called name, or -1.
func (d Data) Find(name string) int {
	for i, c := range d.Connections {
		if c.Name == name {
			return i
		}
	}
	return -1
}

// FindID returns the index of the connection with id, or -1.
func (d Data) FindID(id string) int {
	for i, c := range d.Connections {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// Names returns the connections' names.
func (d Data) Names() []string {
	names := make([]string, len(d.Connections))
	for i, c := range d.Connections {
		names[i] = c.Name
	}
	return names
}

// SetSecret seals value under env, bound to c's field, and stores the reference in c.
func SetSecret(env *secrets.Envelope, c *Connection, field, value string) error {
	ref, err := env.Put(secrets.ConnectionSecretName(c.ID, field), value)
	if err != nil {
		return err
	}
	if c.Config == nil {
		c.Config = map[string]any{}
	}
	c.Config[field] = map[string]any{"secret_ref": ref}
	return nil
}

// ReplaceSecret seals to in place of each secret field of the connection with id that opens to
// one of from, and returns the fields it changed. A field that holds another value, such as one
// the owner changed in the meantime, is left as it is. It is for a credential a target replaced
// while incentru runs; the changes of other incentru processes that do the same wait their turn.
func (s *Store) ReplaceSecret(env *secrets.Envelope, id string, from []string, to string) ([]string, error) {
	unlock, err := fileutil.Lock(filepath.Join(s.dir, LockFile))
	if err != nil {
		return nil, err
	}
	defer unlock()
	d, err := s.Load()
	if err != nil {
		return nil, err
	}
	i := d.FindID(id)
	if i < 0 {
		return nil, nil
	}
	c := &d.Connections[i]
	var changed []string
	for field, v := range c.Config {
		if !IsSecret(v) {
			continue
		}
		name, value, err := env.Get(v.(map[string]any)["secret_ref"].(string))
		if err != nil || name != secrets.ConnectionSecretName(id, field) || !slices.Contains(from, value) {
			continue
		}
		if err := SetSecret(env, c, field, to); err != nil {
			return nil, err
		}
		changed = append(changed, field)
	}
	if len(changed) == 0 {
		return nil, nil
	}
	slices.Sort(changed)
	return changed, s.Save(d)
}

// IsSecret reports whether a config value is a sealed reference.
func IsSecret(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, ok = m["secret_ref"].(string)
	return ok && len(m) == 1
}

// Proto returns the connection as a task carries it.
func (c Connection) Proto() (*agentv2.Connection, error) {
	config := c.Config
	if config == nil {
		config = map[string]any{}
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	return &agentv2.Connection{Id: c.ID, ConfigJson: raw}, nil
}

// Proto returns the settings as the control plane sends them, for masking.From; nil stays nil.
func (m *Masking) Proto() *agentv2.Masking {
	if m == nil {
		return nil
	}
	out := &agentv2.Masking{Level: m.Level, PlainFields: m.PlainFields}
	for _, e := range m.Exceptions {
		out.Exceptions = append(out.Exceptions, &agentv2.MaskingException{
			Field: e.Field, ConnectionId: e.ConnectionID, Rule: e.Rule,
		})
	}
	for _, c := range m.Classes {
		out.Classes = append(out.Classes, &agentv2.MaskingClass{
			Field: c.Field, ConnectionId: c.ConnectionID, Class: c.Class,
		})
	}
	for _, r := range m.ClassRules {
		out.ClassRules = append(out.ClassRules, &agentv2.MaskingClassRule{
			Class: r.Class, ConnectionId: r.ConnectionID, Rule: r.Rule,
		})
	}
	return out
}

// Summary is the email summary the routines send: on or off, the time of day ("08:30"), the
// email connection it goes through, by id, and the addresses it goes to.
type Summary struct {
	On         bool     `json:"on,omitempty"`
	At         string   `json:"at,omitempty"`
	Connection string   `json:"connection,omitempty"`
	To         []string `json:"to,omitempty"`
}

// AIAddress is the public MCP resource and the private listener behind its proxy.
type AIAddress struct {
	URL    string `json:"url"`
	Listen string `json:"listen,omitempty"`
}
