// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package marketplace

import (
	"crypto/ed25519"
	"encoding/json"
	"fmt"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/update"
)

// IndexSchema names the index's format and is part of what its signature covers.
const IndexSchema = "incentru-integrations-index/1"

// IndexURL is where the integrations repository publishes its index; index.json.sig is next to
// it.
const IndexURL = "https://github.com/InCentru/integrations/releases/download/index/index.json"

// Index lists every integration release. Serial grows by one with every index published, so a
// client that remembers the last serial it saw can refuse an older index served again.
type Index struct {
	Schema       string       `json:"schema"`
	Serial       int          `json:"serial"`
	Generated    string       `json:"generated"`
	Integrations []IndexEntry `json:"integrations"`
}

// IndexEntry is one integration and its releases, newest first.
type IndexEntry struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Publisher   string `json:"publisher"`
	// Descriptions are the description in other languages, by language code, from the
	// translations of the newest release.
	Descriptions map[string]string `json:"descriptions,omitempty"`
	// Logo is the SVG logo of the newest release, as text, when it has one. A client shows it
	// only as an image.
	Logo        string            `json:"logo,omitempty"`
	ScriptSigns []IndexScriptSign `json:"script_signs,omitempty"`
	// Recognise is how the newest release says its system shows itself at an address, so a client
	// recognises a system whose integration is not installed yet.
	Recognise *IndexRecognise `json:"recognise,omitempty"`
	// SignIn is the type of the newest release's sign-in button (contract.SignInTypes), or ""
	// when it has none.
	SignIn string `json:"sign_in,omitempty"`
	// SignInNote is the note by that button, and SignInNotes the note in other languages, by
	// language code.
	SignInNote  string            `json:"sign_in_note,omitempty"`
	SignInNotes map[string]string `json:"sign_in_notes,omitempty"`
	// SendsMail says that a connection of the newest release can send an email.
	SendsMail bool `json:"sends_mail,omitempty"`
	// Latest is the newest release that is not withdrawn, or empty when every one is.
	Latest   string         `json:"latest"`
	Releases []IndexRelease `json:"releases"`
}

type IndexScriptSign struct {
	contract.ScriptSign
	Names        map[string]string `json:"names,omitempty"`
	SecretFields []string          `json:"secret_fields,omitempty"`
}

// IndexRecognise is a module's recognise with its words in other languages.
type IndexRecognise struct {
	contract.Recognise
	// Words are the translations of is and with, by language code, then by the English text.
	Words map[string]map[string]string `json:"words,omitempty"`
}

// T is a word of the rule in lang, or as it is when there is no translation.
func (r IndexRecognise) T(lang, text string) string {
	if s := r.Words[lang][text]; s != "" {
		return s
	}
	return text
}

// Describe fills in what the entry takes from the module of its newest release, its logo and
// descriptions aside.
func (e *IndexEntry) Describe(m *contract.Module) {
	e.SignIn, e.SignInNote, e.SignInNotes, e.Recognise = "", "", nil, nil
	// The address to send from is the owner's to fill in, once connected.
	e.SendsMail = m.SendsMail(map[string]any{contract.MailFrom: "set"})
	if s := m.Connection.SignIn; s != nil {
		e.SignIn, e.SignInNote = s.TheType(), s.Note
		for lang, catalog := range m.Translations {
			if note := catalog[s.Note]; note != "" && s.Note != "" {
				if e.SignInNotes == nil {
					e.SignInNotes = map[string]string{}
				}
				e.SignInNotes[lang] = note
			}
		}
	}
	e.ScriptSigns = nil
	for _, sign := range m.ScriptSigns {
		entry := IndexScriptSign{ScriptSign: sign, Names: map[string]string{}}
		for lang, catalog := range m.Translations {
			if v := catalog[sign.Is]; v != "" {
				entry.Names[lang] = v
			}
		}
		for _, f := range m.Connection.Fields {
			if f.Secret {
				entry.SecretFields = append(entry.SecretFields, f.Key)
			}
		}
		e.ScriptSigns = append(e.ScriptSigns, entry)
	}
	if m.Recognise == nil {
		return
	}
	r := &IndexRecognise{Recognise: *m.Recognise}
	for lang, catalog := range m.Translations {
		for _, text := range []string{r.Is, r.With} {
			if s := catalog[text]; s != "" && text != "" {
				if r.Words == nil {
					r.Words = map[string]map[string]string{}
				}
				if r.Words[lang] == nil {
					r.Words[lang] = map[string]string{}
				}
				r.Words[lang][text] = s
			}
		}
	}
	e.Recognise = r
}

// IndexRelease is one release: its signed document, and where its bundle is.
type IndexRelease struct {
	Version   string          `json:"version"`
	URL       string          `json:"url"`
	Release   json.RawMessage `json:"release"`
	Signature Signature       `json:"signature"`
	Withdrawn *Withdrawn      `json:"withdrawn,omitempty"`
}

// Withdrawn says a release should no longer be installed, and why.
type Withdrawn struct {
	Reason string `json:"reason"`
	Date   string `json:"date"`
}

// VerifyIndex checks the signature over an index with keys, and the signature of every release
// it lists, and returns the index.
func VerifyIndex(doc, sig []byte, keys map[string]ed25519.PublicKey) (*Index, error) {
	s, err := parseSig(sig)
	if err != nil {
		return nil, err
	}
	if err := verify(IndexSchema, doc, s, keys); err != nil {
		return nil, fmt.Errorf("index: %w", err)
	}
	var ix Index
	if err := json.Unmarshal(doc, &ix); err != nil {
		return nil, fmt.Errorf("index: %w", err)
	}
	if ix.Serial < 1 {
		return nil, fmt.Errorf("index: the serial %d is not positive", ix.Serial)
	}
	for _, e := range ix.Integrations {
		if e.Latest != "" && !update.Valid(e.Latest) {
			return nil, fmt.Errorf("index: %s: latest %q is not a version", e.Key, e.Latest)
		}
		for _, rel := range e.Releases {
			r, err := verifyRelease(rel.Release, rel.Signature, keys)
			if err != nil {
				return nil, fmt.Errorf("index: %s %s: %w", e.Key, rel.Version, err)
			}
			if r.Key != e.Key || r.Version != rel.Version {
				return nil, fmt.Errorf("index: the release listed as %s %s is %s %s", e.Key, rel.Version, r.Key, r.Version)
			}
		}
	}
	return &ix, nil
}

// Find returns the verified release document of key at version from an index VerifyIndex
// returned.
func (ix *Index) Find(key, version string) (*Release, *IndexRelease, bool) {
	for _, e := range ix.Integrations {
		if e.Key != key {
			continue
		}
		for i, rel := range e.Releases {
			if rel.Version == version {
				var r Release
				if json.Unmarshal(rel.Release, &r) != nil {
					return nil, nil, false
				}
				return &r, &e.Releases[i], true
			}
		}
	}
	return nil, nil, false
}
