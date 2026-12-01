// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"bytes"
	"encoding/base64"

	"github.com/InCentru/incentru/internal/values"
)

// The modes of an Intake task.
const (
	ModeValues  = "values"
	ModeForm    = "form"
	ModePayload = "payload"
	ModeRows    = "rows"
	ModeCohort  = "cohort"
	ModeEdit    = "edit"
	ModeEvent   = "event"
)

// MaxRows is bulk_runs.MAX_ROWS: the rows one bulk run takes at most.
const MaxRows = 5000

// Spec is what an Intake task says about the inputs besides the sealed plaintext.
type Spec struct {
	Mode string
	// The definition's `inputs` array.
	Inputs []any
	// Mode form: the presets; modes rows and cohort: the values fixed for every row.
	Presets map[string]any
	// Mode form: the inputs whose preset a submitted value never replaces.
	Locked map[string]bool
	// Modes payload and event: the trigger's input map.
	InputMap any
	// Mode cohort: {input name: source column}; empty keeps the columns as they are.
	ColumnMap map[string]string
	// Mode edit: the base DNs an edit may reach, and the attributes it may change.
	Scopes     []string
	Attributes []string
}

// Prepared is one run's inputs after the contract.
type Prepared struct {
	Inputs map[string]any
	// The run-search pairs of Inputs.
	Search [][2]string
	// Inputs as values.Canonical: the bytes a bulk row's ledger entry hashes.
	Canonical []byte
	// Modes rows and cohort: the index of the first row with the same inputs, or -1.
	DuplicateOf int
	// Mode cohort: why this row did not prepare, or "". Such a row has no Inputs.
	Err string
}

// NotOpened is the message for a blob that does not open, whose info does not fit the mode, or
// whose plaintext is not JSON.
const NotOpened = "inputs did not open"

const notRows = "rows are not a JSON array of objects"

// Run opens nothing: it takes the plaintext of the sealed inputs and applies the contract for the
// mode. Mode values, form, payload, event and edit give one Prepared; mode rows one per row, in order.
// Mode cohort takes the cohort query's outputs as a JSON object and runs Cohort on them.
func Run(spec Spec, plaintext []byte) ([]Prepared, error) {
	switch spec.Mode {
	case ModeValues, ModeForm, ModeEdit:
		v, err := values.Decode(plaintext)
		if err != nil {
			return nil, fail(NotOpened)
		}
		given, ok := v.(map[string]any)
		if !ok {
			return nil, fail("inputs are not a JSON object")
		}
		if spec.Mode == ModeForm {
			if given, err = Resolve(spec.Inputs, spec.Presets, given, spec.Locked); err != nil {
				return nil, err
			}
		}
		if spec.Mode == ModeEdit {
			return edit(spec, given)
		}
		return one(spec, given)
	case ModePayload:
		body, err := webhookBody(plaintext)
		if err != nil {
			return nil, err
		}
		return one(spec, MapPayload(spec.InputMap, body), PayloadInput)
	case ModeEvent:
		event, err := values.Decode(plaintext)
		if err != nil {
			return nil, fail(NotOpened)
		}
		return one(spec, MapPayload(spec.InputMap, event), PayloadInput)
	case ModeRows:
		return rows(spec, plaintext)
	case ModeCohort:
		outputs, ok := decodeObject(plaintext)
		if !ok {
			return nil, fail(NotOpened)
		}
		return Cohort(spec, outputs)
	}
	return nil, fail("unknown intake mode")
}

func one(spec Spec, given map[string]any, passthrough ...string) ([]Prepared, error) {
	p, err := prepare(spec, given, passthrough...)
	if err != nil {
		return nil, err
	}
	return []Prepared{p}, nil
}

func prepare(spec Spec, given map[string]any, passthrough ...string) (Prepared, error) {
	in, err := Prepare(spec.Inputs, given, passthrough...)
	if err != nil {
		return Prepared{}, err
	}
	canon, err := values.Canonical(in)
	if err != nil {
		return Prepared{}, fail("the inputs cannot be encoded")
	}
	return Prepared{Inputs: in, Search: SearchPairs(spec.Inputs, in), Canonical: canon, DuplicateOf: -1}, nil
}

func decodeObject(raw []byte) (map[string]any, bool) {
	v, err := values.Decode(raw)
	if err != nil {
		return nil, false
	}
	m, ok := v.(map[string]any)
	return m, ok
}

// webhookBody opens the `{"content_type", "body_b64"}` the control plane sealed and parses the
// body as triggers.py does: an empty body is {}, a UTF-8 byte order mark is skipped, and a body
// that is not JSON is {}.
func webhookBody(plaintext []byte) (any, error) {
	env, ok := decodeObject(plaintext)
	if !ok {
		return nil, fail(NotOpened)
	}
	b64, ok := env["body_b64"].(string)
	if !ok {
		return nil, fail("the webhook delivery has no body_b64")
	}
	body, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fail("the webhook delivery's body_b64 is not base64")
	}
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	if len(body) == 0 {
		return map[string]any{}, nil
	}
	v, err := values.Decode(body)
	if err != nil {
		return map[string]any{}, nil
	}
	return v, nil
}

func rows(spec Spec, plaintext []byte) ([]Prepared, error) {
	v, err := values.Decode(plaintext)
	if err != nil {
		return nil, fail(NotOpened)
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fail(notRows)
	}
	if len(list) == 0 {
		return nil, fail("a bulk run needs at least one input row")
	}
	if len(list) > MaxRows {
		return nil, fail("a bulk run is capped at %d rows (got %d)", MaxRows, len(list))
	}
	objects := make([]map[string]any, len(list))
	for i, r := range list {
		switch t := r.(type) {
		case nil:
			objects[i] = map[string]any{}
		case map[string]any:
			objects[i] = t
		default:
			return nil, fail(notRows)
		}
	}
	shaped := ShapeRows(spec.Inputs, objects, spec.Presets)
	out := make([]Prepared, len(shaped))
	first := map[string]int{}
	for i, row := range shaped {
		p, err := prepare(spec, row)
		if err != nil {
			return nil, fail("row %d: %s", i+1, err.Error())
		}
		if seen, ok := first[string(p.Canonical)]; ok {
			p.DuplicateOf = seen
		} else {
			first[string(p.Canonical)] = i
		}
		out[i] = p
	}
	return out, nil
}

// Message is the text of an intake failure: the contract's own for an Error, a fixed one
// otherwise.
func Message(err error) string {
	if e, ok := err.(*Error); ok {
		return e.msg
	}
	return "the inputs could not be prepared"
}
