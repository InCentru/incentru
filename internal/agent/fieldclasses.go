// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/localmodel"
	"github.com/InCentru/incentru/internal/masking"
)

// FieldClassesFile, in the state directory, holds each connection's field catalogue: the fields
// its system's schema describes and its results carry, with what the schema says they hold and
// counts of what their values looked like. It holds no value.
const FieldClassesFile = "field-classes.json"

// How often a connection's schema is read again, how long a read may take, how long after a
// connection's first inventory its fields count as known, how often a changed catalogue is saved
// at most, and the most fields kept per connection.
const (
	relearnAfter = time.Hour
	learnTimeout = 10 * time.Second
	baselineFor  = 24 * time.Hour
	saveEvery    = time.Minute
	maxFields    = 5000
)

// Where a catalogue field was seen.
const (
	FromSchema  = "schema"
	FromModule  = "module"
	FromResults = "results"
)

// LearnedClasses are a connection's field catalogue.
type LearnedClasses struct {
	// Connector is the connection's connector key.
	Connector string `json:"connector"`
	// Schema maps lower-case field names to what the system's schema says of them.
	Schema map[string]connector.FieldClass `json:"schema,omitempty"`
	// Learned is when the schema was read.
	Learned time.Time `json:"learned"`
	// Tried is when the system was last asked for its schema, whether it answered or not. It is
	// kept only where Config.SchemaEvery is set.
	Tried time.Time `json:"tried,omitzero"`
	// Fields are every field seen, by lower-case name.
	Fields map[string]CatalogueField `json:"fields,omitempty"`
	// Baseline is the connection's first inventory: a field first seen more than a day after it
	// is new, and hidden until the owner reviews it.
	Baseline time.Time `json:"baseline,omitzero"`
	// Model is what a local model read in fields' names and descriptions, and ModelFor the name
	// and description it read, so a field is asked about again only when they change.
	Model    map[string]connector.FieldClass `json:"model,omitempty"`
	ModelFor map[string]string               `json:"model_for,omitempty"`
}

// CatalogueField is one field of a connection's catalogue.
type CatalogueField struct {
	// From lists where the field was seen: FromSchema, FromModule, FromResults.
	From []string `json:"from,omitempty"`
	// FirstSeen is when the node first saw the field.
	FirstSeen time.Time `json:"first_seen"`
	// Profile counts what the field's values looked like.
	Profile masking.FieldProfile `json:"profile,omitzero"`
}

// New reports whether f was first seen more than a day after baseline.
func (f CatalogueField) New(baseline time.Time) bool {
	return !baseline.IsZero() && f.FirstSeen.After(baseline.Add(baselineFor))
}

// LoadFieldClasses reads FieldClassesFile from dir, keyed by connection id. It returns an empty
// map when there is none.
func LoadFieldClasses(dir string) (map[string]LearnedClasses, error) {
	out := map[string]LearnedClasses{}
	raw, err := os.ReadFile(filepath.Join(dir, FieldClassesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Connections map[string]LearnedClasses `json:"connections"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	for id, c := range file.Connections {
		if c.Connector == "spreadsheet" {
			c.dropValues()
		}
		out[id] = c
	}
	return out, nil
}

// dropValues leaves out the fields whose name is itself a value, such as the email address in the
// first row of a sheet that has no headings.
func (c *LearnedClasses) dropValues() {
	maps.DeleteFunc(c.Schema, func(k string, _ connector.FieldClass) bool { return masking.IsValue(k) })
	maps.DeleteFunc(c.Fields, func(k string, _ CatalogueField) bool { return masking.IsValue(k) })
	maps.DeleteFunc(c.Model, func(k string, _ connector.FieldClass) bool { return masking.IsValue(k) })
	maps.DeleteFunc(c.ModelFor, func(k, _ string) bool { return masking.IsValue(k) })
}

// fieldClasses knows, per connection, the classes its connector and its system's schema give its
// fields. It is the agent's masking.Schemas.
type fieldClasses struct {
	reg *connector.Registry
	dir string // "" keeps what is learned in memory only
	log *slog.Logger

	now         func() time.Time
	model       FieldModel // nil when there is no local model
	modelCtx    context.Context
	cancelModel context.CancelFunc
	questions   sync.WaitGroup

	// lang is the language the reasons Evidence gives are written in; "" is English.
	lang string

	// every is Config.SchemaEvery.
	every time.Duration

	mu        sync.Mutex
	asking    map[string]bool // connections with a question in progress
	conns     map[string]LearnedClasses
	declared  map[string]map[string]connector.FieldClass // fields a connection's settings list
	attempted map[string]time.Time                       // last read of the schema, whether it worked
	saved     map[string]time.Time                       // last save of a connection's catalogue
}

// FieldModel is a local model that reads what fields hold from their names and descriptions
// alone, never their values. It answers with a class from masking.ClassNames per field name, and
// leaves out the fields it cannot tell.
type FieldModel interface {
	ClassifyFields(ctx context.Context, fields map[string]string) (map[string]string, error)
}

func newFieldClasses(reg *connector.Registry, dir string, log *slog.Logger) *fieldClasses {
	f := &fieldClasses{reg: reg, dir: dir, log: log, now: time.Now, conns: map[string]LearnedClasses{},
		declared: map[string]map[string]connector.FieldClass{}, attempted: map[string]time.Time{},
		saved: map[string]time.Time{}}
	if dir != "" {
		loaded, err := LoadFieldClasses(dir)
		if err != nil {
			log.Warn("the fields' classes cannot be read", "error", err)
		}
		for id, c := range loaded {
			f.conns[id] = c
		}
	}
	return f
}

// note records that connection id uses connector key.
func (f *fieldClasses) note(id, key string) {
	if f == nil || id == "" || key == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.conns[id]
	c.Connector = key
	f.conns[id] = c
}

// declare sets the classes a connection's own settings carry, such as those an API document gave
// it, with the connector it uses.
func (f *fieldClasses) declare(id, key string, classes map[string]connector.FieldClass) {
	if f == nil {
		return
	}
	f.note(id, key)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.declared[id] = classes
}

// learn reads connection id's schema when its connector can and it was not read in the last hour,
// or, with every set, by any process on the node in that time; with every below 0 it never does. It
// adds the fields the schema lists to the catalogue. A failure is logged and keeps what was learned
// before.
func (f *fieldClasses) learn(ctx context.Context, id, key string, config map[string]any) {
	if f == nil {
		return
	}
	f.note(id, key)
	if id == "" || f.reg == nil || f.every < 0 {
		return
	}
	c, ok := f.reg.Get(key)
	if !ok || !slices.Contains(connector.Capabilities(c), "classify") {
		return
	}
	cl := c.(connector.Classifier)
	f.mu.Lock()
	if time.Since(f.attempted[id]) < relearnAfter {
		f.mu.Unlock()
		return
	}
	if f.every > 0 {
		c, now := f.conns[id], f.now().UTC()
		if now.Sub(later(c.Learned, c.Tried)) < f.every {
			f.mu.Unlock()
			return
		}
		c.Tried = now
		f.conns[id] = c
		f.save(id, true)
	}
	f.attempted[id] = time.Now()
	f.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, learnTimeout)
	defer cancel()
	classes, err := cl.FieldClasses(ctx, config)
	if err != nil {
		f.log.Debug("the schema could not be read for the fields' classes", "connection", id, "error", err)
		return
	}
	f.mu.Lock()
	learned := f.conns[id]
	learned.Connector, learned.Schema, learned.Learned = key, classes, f.now().UTC()
	f.inventory(&learned, classes, FromSchema)
	f.conns[id] = learned
	f.save(id, true)
	f.startQuestion(id)
	f.mu.Unlock()
}

// startQuestion runs at most one question per connection, independent of the task
// that supplied the schema. The caller holds f.mu.
func (f *fieldClasses) startQuestion(id string) {
	if f.model == nil || f.modelCtx.Err() != nil || f.asking[id] {
		return
	}
	f.asking[id] = true
	f.questions.Go(func() {
		defer func() {
			f.mu.Lock()
			delete(f.asking, id)
			f.mu.Unlock()
			if r := recover(); r != nil {
				f.log.Warn("reading what the fields hold failed", "connection", id, "error", r)
			}
		}()
		f.ask(f.modelCtx, id)
	})
}

// StopFieldClassification cancels outstanding questions and waits for catalogue writes
// to finish. Call it when serving local tasks without Run or RunStandalone.
func (a *Agent) StopFieldClassification() {
	f := a.classes
	if f == nil || f.model == nil {
		return
	}
	f.mu.Lock()
	f.cancelModel()
	f.mu.Unlock()
	f.questions.Wait()
}

// inventory adds fields to c's catalogue as seen at from, and starts c's baseline when this is
// its first inventory. It reports whether a field was added. The caller holds f.mu.
func (f *fieldClasses) inventory(c *LearnedClasses, fields map[string]connector.FieldClass, from string) bool {
	now := f.now().UTC()
	if c.Baseline.IsZero() {
		c.Baseline = now
	}
	if c.Fields == nil {
		c.Fields = map[string]CatalogueField{}
	}
	added := false
	for name := range fields {
		added = f.seen(c, strings.ToLower(name), from, now) || added
	}
	return added
}

// seen records that field name was seen at from. It reports whether the field is new to the
// catalogue. The caller holds f.mu.
func (f *fieldClasses) seen(c *LearnedClasses, name, from string, now time.Time) bool {
	cf, ok := c.Fields[name]
	if !ok && len(c.Fields) >= maxFields {
		return false
	}
	if !ok {
		cf.FirstSeen = now
	}
	if !slices.Contains(cf.From, from) {
		cf.From = append(slices.Clone(cf.From), from)
		slices.Sort(cf.From)
	}
	c.Fields[name] = cf
	return !ok
}

// Observe profiles a result masked on connection conn: it adds the fields it carries to the
// catalogue with counts of what their values looked like. It keeps no value.
func (f *fieldClasses) Observe(conn string, v any) {
	if f == nil || conn == "" {
		return
	}
	profiles := masking.ProfileResult(v)
	if len(profiles) == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.conns[conn]
	now := f.now().UTC()
	if c.Baseline.IsZero() {
		c.Baseline = now
	}
	if c.Fields == nil {
		c.Fields = map[string]CatalogueField{}
	}
	changed := false
	for name, p := range profiles {
		changed = f.seen(&c, name, FromResults, now) || changed
		cf, ok := c.Fields[name]
		if !ok {
			continue
		}
		before, _, beforeSuggest := cf.Profile.Signal()
		cf.Profile = cf.Profile.Add(p)
		after, _, afterSuggest := cf.Profile.Signal()
		changed = changed || before != after || beforeSuggest != afterSuggest
		c.Fields[name] = cf
	}
	f.conns[conn] = c
	f.save(conn, changed)
}

// save writes connection id's catalogue when it changed in a way that matters, or when the last
// save is a minute old, and takes in what other processes saved. The caller holds f.mu.
func (f *fieldClasses) save(id string, now bool) {
	if f.dir == "" || (!now && time.Since(f.saved[id]) < saveEvery) {
		return
	}
	f.saved[id] = time.Now()
	merged, err := saveFieldClasses(f.dir, id, f.conns[id])
	if err != nil {
		f.log.Warn("the fields' classes cannot be saved", "error", err)
		return
	}
	f.conns[id] = merged
}

// saveFieldClasses writes one connection's catalogue into FieldClassesFile, merged with what the
// file holds for it, keeping the other connections: other processes on the node write it too. It
// returns the merged catalogue.
func saveFieldClasses(dir, id string, c LearnedClasses) (LearnedClasses, error) {
	conns, err := LoadFieldClasses(dir)
	if err != nil {
		conns = map[string]LearnedClasses{}
	}
	c = mergeCatalogue(c, conns[id])
	conns[id] = c
	raw, err := json.MarshalIndent(map[string]any{"connections": conns}, "", "  ")
	if err != nil {
		return c, err
	}
	return c, fileutil.WriteAtomic(dir, FieldClassesFile, append(raw, '\n'), 0o600)
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// mergeCatalogue combines two copies of one connection's catalogue: every field of either, seen
// at the earlier time, with the larger of each count, so neither copy's findings are lost. The
// schema read last wins.
func mergeCatalogue(a, b LearnedClasses) LearnedClasses {
	if b.Learned.After(a.Learned) {
		a.Schema, a.Learned = b.Schema, b.Learned
	}
	a.Tried = later(a.Tried, b.Tried)
	if a.Connector == "" {
		a.Connector = b.Connector
	}
	if !b.Baseline.IsZero() && (a.Baseline.IsZero() || b.Baseline.Before(a.Baseline)) {
		a.Baseline = b.Baseline
	}
	if len(b.Fields) > 0 {
		fields := make(map[string]CatalogueField, len(a.Fields)+len(b.Fields))
		maps.Copy(fields, a.Fields)
		for name, bf := range b.Fields {
			af, ok := fields[name]
			if !ok {
				fields[name] = bf
				continue
			}
			if !bf.FirstSeen.IsZero() && bf.FirstSeen.Before(af.FirstSeen) {
				af.FirstSeen = bf.FirstSeen
			}
			from := slices.Concat(af.From, bf.From)
			slices.Sort(from)
			af.From = slices.Compact(from)
			af.Profile = af.Profile.Max(bf.Profile)
			fields[name] = af
		}
		a.Fields = fields
	}
	for name, mc := range b.Model {
		if _, ok := a.Model[name]; !ok {
			if a.Model == nil {
				a.Model, a.ModelFor = map[string]connector.FieldClass{}, map[string]string{}
			}
			a.Model[name] = mc
			a.ModelFor[name] = b.ModelFor[name]
		}
	}
	return a
}

// Evidence is what connection conn's values and a local model say about its fields.
func (f *fieldClasses) Evidence(conn string) map[string]masking.Found {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock() // Observe changes the catalogue's maps in place
	c := f.conns[conn]
	declared := f.declared[conn]
	known := f.moduleFields(c.Connector)
	out := make(map[string]masking.Found, len(c.Fields))
	for name, cf := range c.Fields {
		_, inModule := known[name]
		_, inSettings := declared[name]
		found := evidenceOf(f.lang, cf, c.Baseline, !inModule && !inSettings)
		if mc, ok := c.Model[name]; ok && masking.ValidClass(mc.Class) {
			found.Model = masking.Classed{Class: masking.Class(mc.Class), Source: masking.SourceModel, Why: modelWhy(f.lang, mc.Class)}
		}
		out[name] = found
	}
	return out
}

// evidenceOf is what a catalogue field's values say it holds. A field that may be new (one its
// connector's module and its connection's settings do not list) is new when it was first seen a
// day after the baseline.
// Its reasons are written in lang; "" is English.
func evidenceOf(lang string, cf CatalogueField, baseline time.Time, mayBeNew bool) masking.Found {
	if lang == "" {
		lang = i18n.English
	}
	var found masking.Found
	found.Values, found.Kind, found.Suggest = cf.Profile.SignalIn(lang)
	found.SuggestWhy = cf.Profile.SuggestWhyIn(lang)
	// An email address is never written otherwise: a field named like one whose values are not
	// is no email field. Phone numbers are often stored as bare digits, so their kind stays.
	if cf.Profile.NonEmpty >= 5 && cf.Profile.Found[masking.DetectEmail] == 0 {
		found.NotKinds = []string{"email"}
	}
	found.New = mayBeNew && cf.New(baseline)
	return found
}

// moduleFields are the fields connector key's module lists.
func (f *fieldClasses) moduleFields(key string) map[string]connector.FieldClass {
	if f.reg == nil || key == "" {
		return nil
	}
	return connector.ModuleFields(f.reg.Module(key))
}

// Classes are the classes connection conn's connector and schema give its fields.
func (f *fieldClasses) Classes(conn string) map[string]masking.Classed {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	c := f.conns[conn]
	declared := f.declared[conn]
	f.mu.Unlock()
	return ConnectionClasses(f.reg, c.Connector, c.Schema, declared)
}

// question collects unclassified fields whose names or descriptions have changed.
func (f *fieldClasses) question(id string) map[string]string {
	ask := map[string]string{}
	f.mu.Lock()
	defer f.mu.Unlock() // Observe and save change the catalogue's maps in place
	c := f.conns[id]
	classed := ConnectionClasses(f.reg, c.Connector, c.Schema)
	for name, fc := range c.Schema {
		if classed[name].Class != "" {
			continue
		}
		if !c.modelRead(name, fc.Description) {
			ask[name] = fc.Description
		}
	}
	for name := range c.Fields {
		if _, ok := c.Schema[name]; !ok && classed[name].Class == "" && !c.modelRead(name, "") {
			ask[name] = ""
		}
	}
	return ask
}

// ask has a local model read the names and descriptions of connection id's fields that no
// schema or module classes, when they changed since it last read them. Its answers only ever
// make a field stricter (masking.Settings.Class). It puts the questions one after the other, each
// about at most localmodel.MaxFieldsAsked fields. After one that fails it stops: the fields left
// are asked about once the schema is read again.
func (f *fieldClasses) ask(ctx context.Context, id string) {
	fields := f.question(id)
	for names := range slices.Chunk(slices.Sorted(maps.Keys(fields)), localmodel.MaxFieldsAsked) {
		if ctx.Err() != nil {
			return
		}
		ask := make(map[string]string, len(names))
		for _, name := range names {
			ask[name] = fields[name]
		}
		answers, err := f.model.ClassifyFields(ctx, ask)
		if err != nil {
			f.log.Debug("the local model could not read the fields", "connection", id, "error", err)
			return
		}
		f.recordAnswers(id, ask, answers)
	}
}

// recordAnswers keeps what the model answered about the fields in ask, and marks those as read.
func (f *fieldClasses) recordAnswers(id string, ask, answers map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.conns[id]
	if c.Model == nil {
		c.Model = map[string]connector.FieldClass{}
	}
	if c.ModelFor == nil {
		c.ModelFor = map[string]string{}
	}
	for name, description := range ask {
		c.ModelFor[name] = askedMark + modelKey(name, description)
		class := answers[name]
		if !masking.ValidClass(class) {
			delete(c.Model, name)
			continue
		}
		c.Model[name] = connector.FieldClass{Class: class, Why: modelWhy(i18n.English, class)}
	}
	f.conns[id] = c
	f.save(id, true)
}

// askedMark starts the ModelFor entry of a field the model was asked about. Versions 0.5.0 and
// earlier wrote entries without it, also for fields their question had no room for.
const askedMark = "asked:"

// modelRead reports whether a local model read field name with this description. An entry without
// askedMark counts only when the model gave the field a class.
func (c LearnedClasses) modelRead(name, description string) bool {
	key, asked := strings.CutPrefix(c.ModelFor[name], askedMark)
	_, answered := c.Model[name]
	return (asked || answered) && key == modelKey(name, description)
}

// modelKey is what a local model was asked about a field: a hash of its name and description.
func modelKey(name, description string) string {
	sum := sha256.Sum256([]byte(name + "\x00" + description))
	return hex.EncodeToString(sum[:8])
}

// ConnectionClasses combines what a connection's learned schema, the schema its own settings
// carry and its connector module say its fields hold; of two classes for a field the stricter
// wins, and of two alike the schema's is reported. It also carries the placeholder kinds the
// schemas and the module name; a schema's kind wins over the module's.
func ConnectionClasses(reg *connector.Registry, key string, schemas ...map[string]connector.FieldClass) map[string]masking.Classed {
	out := map[string]masking.Classed{}
	kinds := map[string]string{}
	for _, schema := range schemas {
		for field, fc := range schema {
			name := strings.ToLower(field)
			if masking.ValidClass(fc.Class) {
				out[name] = masking.Stricter(out[name], masking.Classed{
					Class: masking.Class(fc.Class), Source: masking.SourceSchema, Why: fc.Why})
			}
			if fc.Kind != "" && kinds[name] == "" {
				kinds[name] = fc.Kind
			}
		}
	}
	if reg != nil && key != "" {
		if c, ok := reg.Get(key); ok {
			m := c.Manifest()
			for field, class := range m.Classes {
				if masking.ValidClass(class) {
					name := strings.ToLower(field)
					out[name] = masking.Stricter(out[name], masking.Classed{
						Class: masking.Class(class), Source: masking.SourceConnector, Why: i18n.T(i18n.English, "the connector says so")})
				}
			}
			for field, fc := range connector.ModuleFields(connector.ModuleOf(c)) {
				if masking.ValidClass(fc.Class) {
					out[field] = masking.Stricter(out[field], masking.Classed{
						Class: masking.Class(fc.Class), Source: masking.SourceConnector, Why: fc.Why})
				}
				if fc.Kind != "" && kinds[field] == "" {
					kinds[field] = fc.Kind
				}
			}
			for field, kind := range m.Kinds {
				name := strings.ToLower(field)
				if kinds[name] == "" {
					kinds[name] = kind
				}
			}
		}
	}
	if reg != nil && key != "" {
		if c, ok := reg.Get(key); ok {
			for _, name := range c.Manifest().Structure {
				out[name] = masking.Classed{Class: masking.Organisational, Source: masking.SourceConnector,
					Why: i18n.T(i18n.English, "it says what kind of entry it is, like a field name"), Structure: true}
			}
		}
	}
	// The placeholder kinds apply whatever class wins, and to fields nothing classes.
	for name, kind := range kinds {
		c := out[name]
		c.Kind = kind
		out[name] = c
	}
	return out
}

// DeclareFieldClasses sets the classes connection id's own settings carry, such as the fields an
// API document marks as passwords, and the connector it uses.
func (a *Agent) DeclareFieldClasses(id, key string, classes map[string]connector.FieldClass) {
	a.classes.declare(id, key, classes)
}

// modelWhy says, in lang, that the local model reads a field as class; "" is English. Each class
// has its own whole sentence, so that a translation can word each one.
func modelWhy(lang, class string) string {
	if lang == "" {
		lang = i18n.English
	}
	switch masking.Class(class) {
	case masking.Credential:
		return i18n.T(lang, "the local model reads its name and description as a credential")
	case masking.Personal:
		return i18n.T(lang, "the local model reads its name and description as personal data")
	case masking.Identifier:
		return i18n.T(lang, "the local model reads its name and description as an identifier")
	case masking.FreeText:
		return i18n.T(lang, "the local model reads its name and description as free text")
	case masking.Organisational:
		return i18n.T(lang, "the local model reads its name and description as an organisational detail")
	}
	return i18n.T(lang, "the local model reads its name and description")
}
