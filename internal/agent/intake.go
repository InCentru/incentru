// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"strings"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/fingerprint"
	"github.com/InCentru/incentru/internal/intake"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/values"
)

// chatCall is the kind of a sealed chat blob that holds a tool call's revealed arguments, which
// an Intake later opens as a run's inputs.
const chatCall = "call"

// intakeInfo is the HKDF info a source sealed to this node must carry for each mode.
var intakeInfo = map[string]string{
	intake.ModeValues:  secrets.RunInputsSealInfo,
	intake.ModeForm:    secrets.RunInputsSealInfo,
	intake.ModePayload: secrets.WebhookSealInfo,
	intake.ModeRows:    secrets.BulkRowsSealInfo,
	intake.ModeEdit:    secrets.DirectoryEditSealInfo,
}

// intakeHeadroom is kept free under MaxOutputBytes for the rest of the result message.
const intakeHeadroom = 64 << 10

// runIntake opens run inputs sealed to this node, a chat call's arguments sealed under the org
// key, (mode event) a Poll event sealed under the org key, or (mode cohort) a finished cohort
// query's outputs under the org key, applies the workflow's input contract to them, and seals
// each run's prepared inputs again as plain run data (contracts/run-inputs.md). The output holds
// only markers, fingerprints and the key id; the blobs go back in Succeeded.sealed. No message and no log line
// carries a value.
func (a *Agent) runIntake(taskID string, in *agentv2.Intake) (map[string]any, map[string]*agentv2.SealedData, error) {
	a.mu.Lock()
	keys := a.keys
	state := a.state
	orgID := state.OrgID
	a.mu.Unlock()
	cur := keys.cur()
	if cur == nil {
		return nil, nil, permanent("this node no longer holds the org key")
	}
	material := cur.material
	mode := in.GetMode()
	info, ok := intakeInfo[mode]
	if !ok && mode != intake.ModeCohort && mode != intake.ModeEvent {
		return nil, nil, invalid("unknown intake mode")
	}
	// A run's outputs open as inputs only in mode cohort, and mode cohort takes nothing else.
	if _, fromRun := in.GetSource().(*agentv2.Intake_RunOutputs); fromRun != (mode == intake.ModeCohort) {
		return nil, nil, invalid(intake.NotOpened)
	}
	// Mode event takes only a Poll event's blob, from the `sealed` source.
	if _, sealed := in.GetSource().(*agentv2.Intake_Sealed); mode == intake.ModeEvent && !sealed {
		return nil, nil, invalid(intake.NotOpened)
	}

	var plain []byte
	var outputs map[string]any
	switch src := in.GetSource().(type) {
	case *agentv2.Intake_SealedForNode:
		if in.GetInfo() != info {
			return nil, nil, invalid(intake.NotOpened)
		}
		private, err := state.EncryptionPrivateKey()
		if err != nil {
			return nil, nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the agent's encryption key is unusable")
		}
		text, err := secrets.Unseal(private, string(src.SealedForNode), info)
		if err != nil {
			return nil, nil, invalid(intake.NotOpened)
		}
		plain = []byte(text)
	case *agentv2.Intake_Sealed:
		// The context names the key the source is sealed under, current or earlier.
		fits := chatCallContext(in.GetContext(), src.Sealed.GetKeyId(), orgID)
		if mode == intake.ModeEvent {
			fits = in.GetContext() == pollEventContext(src.Sealed.GetKeyId())
		}
		if !fits {
			return nil, nil, invalid(intake.NotOpened)
		}
		opened, err := keys.openAs(func(string) string { return in.GetContext() }, src.Sealed)
		if err != nil {
			return nil, nil, invalid(intake.NotOpened)
		}
		plain = opened
	case *agentv2.Intake_RunOutputs:
		outputs = map[string]any{}
		for name, blob := range src.RunOutputs.GetOutputs() {
			opened, err := keys.open(blob)
			if err != nil {
				return nil, nil, invalid(intake.NotOpened)
			}
			v, err := values.Decode(opened)
			if err != nil {
				return nil, nil, invalid(intake.NotOpened)
			}
			outputs[name] = v
		}
	default:
		return nil, nil, invalid("the intake has no sealed inputs")
	}

	spec, err := intakeSpec(in)
	if err != nil {
		return nil, nil, err
	}
	var prepared []intake.Prepared
	if mode == intake.ModeCohort {
		prepared, err = intake.Cohort(spec, outputs)
	} else {
		prepared, err = intake.Run(spec, plain)
	}
	if err != nil {
		return nil, nil, invalid("%s", intake.Message(err))
	}

	sealed := map[string]*agentv2.SealedData{}
	size := 0
	marker := func(p intake.Prepared) (map[string]any, error) {
		raw, err := values.Encode(p.Inputs)
		if err != nil {
			return nil, invalid("the prepared inputs cannot be encoded")
		}
		d, err := rundata.Seal(cur.run, raw)
		if err != nil {
			return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the prepared inputs cannot be sealed")
		}
		id := rundata.NewID()
		sealed[id] = d
		size += len(id) + len(d.GetKeyId()) + len(d.GetSalt()) + len(d.GetCiphertext())
		return rundata.MarkerOf(id), nil
	}
	search := func(p intake.Prepared) ([]any, error) {
		out := []any{}
		if len(p.Search) == 0 {
			return out, nil
		}
		texts := make([][]byte, len(p.Search))
		for i, pair := range p.Search {
			texts[i] = []byte(pair[1])
		}
		hashes, err := fingerprint.Hashes(material, "run-search", "runs", texts)
		if err != nil {
			return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the org key cannot be used for fingerprints")
		}
		for i, pair := range p.Search {
			out = append(out, map[string]any{"field": pair[0], "hash": hashes[i]})
		}
		return out, nil
	}

	output := map[string]any{"key_id": secrets.KeyID(material)}
	bulk := mode == intake.ModeRows || mode == intake.ModeCohort
	if !bulk {
		m, err := marker(prepared[0])
		if err != nil {
			return nil, nil, err
		}
		s, err := search(prepared[0])
		if err != nil {
			return nil, nil, err
		}
		output["inputs"], output["search"] = m, s
	} else {
		scope := in.GetFingerprintScope()
		if scope == "" {
			return nil, nil, invalid("a bulk intake needs a fingerprint_scope")
		}
		ledger, err := ledgerHashes(material, scope, prepared)
		if err != nil {
			return nil, nil, err
		}
		rows := make([]any, len(prepared))
		for i, p := range prepared {
			if p.Err != "" {
				// A cohort row that did not prepare: its message, and nothing sealed.
				rows[i] = map[string]any{"inputs": nil, "ledger": nil, "search": []any{}, "duplicate_of": nil, "error": p.Err}
				continue
			}
			// Every row has its blob, a repeat too: the control plane records a repeat as
			// skipped, and the contract's result has a marker on each row.
			row := map[string]any{"ledger": ledger[i], "duplicate_of": nil}
			if p.DuplicateOf >= 0 {
				row["duplicate_of"] = p.DuplicateOf
			}
			if row["inputs"], err = marker(p); err != nil {
				return nil, nil, err
			}
			if row["search"], err = search(p); err != nil {
				return nil, nil, err
			}
			rows[i] = row
		}
		output["rows"] = rows
	}
	raw, err := values.Encode(output)
	if err != nil {
		return nil, nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the intake result cannot be encoded")
	}
	if len(raw)+size > MaxOutputBytes-intakeHeadroom {
		switch mode {
		case intake.ModeCohort:
			return nil, nil, invalid("too many rows for one bulk: narrow the cohort query")
		case intake.ModeRows:
			return nil, nil, invalid("too many rows for one bulk: split the file")
		}
		return nil, nil, invalid("the prepared inputs are larger than the control plane accepts")
	}
	a.log.Info("took an intake", "task_id", taskID, "mode", mode, "runs", len(sealed))
	return output, sealed, nil
}

// ledgerHashes is each row's bulk-ledger fingerprint: its canonical inputs under the bulk-row
// purpose and the workflow's scope, as bulk_row_memory computes them for a clear bulk. A row that
// did not prepare has none ("").
func ledgerHashes(material, scope string, prepared []intake.Prepared) ([]string, error) {
	var index []int
	for i, p := range prepared {
		if p.Err == "" {
			index = append(index, i)
		}
	}
	out := make([]string, len(prepared))
	for start := 0; start < len(index); start += fingerprint.MaxValues {
		end := min(start+fingerprint.MaxValues, len(index))
		chunk := make([][]byte, 0, end-start)
		for _, i := range index[start:end] {
			chunk = append(chunk, prepared[i].Canonical)
		}
		hashes, err := fingerprint.Hashes(material, "bulk-row", scope, chunk)
		if err != nil {
			return nil, invalid("a row cannot be fingerprinted for the bulk ledger")
		}
		for j, h := range hashes {
			out[index[start+j]] = h
		}
	}
	return out, nil
}

// chatCallContext reports whether context is a chat call blob's for this key and organisation:
// "incentru-chat:v1:call:<key id>:<org>:<chat>:<user>". Besides these, the `sealed` source opens
// only a Poll event's blob, and only in mode event (pollEventContext). It opens no other kind of
// org-key blob, so a control plane cannot have it re-seal a chat's state or a run's data as new
// inputs. A run's outputs open as inputs only through `run_outputs` in mode cohort, whose result
// again holds only markers, fingerprints and fixed messages.
func chatCallContext(context, keyID, orgID string) bool {
	if orgID == "" {
		return false
	}
	prefix := chatContext(chatCall, keyID, orgID, "", "")
	prefix = strings.TrimSuffix(prefix, ":")
	rest, ok := strings.CutPrefix(context, prefix)
	if !ok {
		return false
	}
	chat, user, ok := strings.Cut(rest, ":")
	return ok && viewBlobID.MatchString(chat) && viewBlobID.MatchString(user)
}

// intakeSpec decodes the task's JSON fields. A malformed one fails with its name, never its
// content.
func intakeSpec(in *agentv2.Intake) (intake.Spec, error) {
	spec := intake.Spec{Mode: in.GetMode()}
	decode := func(field string, raw []byte) (any, error) {
		if len(bytes.TrimSpace(raw)) == 0 {
			return nil, nil
		}
		v, err := values.Decode(raw)
		if err != nil {
			return nil, invalid("%s is not JSON", field)
		}
		return v, nil
	}
	v, err := decode("declared_json", in.GetDeclaredJson())
	if err != nil {
		return spec, err
	}
	if v != nil {
		list, ok := v.([]any)
		if !ok {
			return spec, invalid("declared_json is not a JSON array")
		}
		spec.Inputs = list
	}
	if v, err = decode("presets_json", in.GetPresetsJson()); err != nil {
		return spec, err
	}
	if v != nil {
		m, ok := v.(map[string]any)
		if !ok {
			return spec, invalid("presets_json is not a JSON object")
		}
		spec.Presets = m
	}
	if len(in.GetLocked()) > 0 {
		spec.Locked = map[string]bool{}
		for _, name := range in.GetLocked() {
			spec.Locked[name] = true
		}
	}
	if spec.InputMap, err = decode("input_map_json", in.GetInputMapJson()); err != nil {
		return spec, err
	}
	if v, err = decode("column_map_json", in.GetColumnMapJson()); err != nil {
		return spec, err
	}
	if v != nil {
		m, ok := v.(map[string]any)
		if !ok {
			return spec, invalid("column_map_json is not a JSON object of strings")
		}
		spec.ColumnMap = make(map[string]string, len(m))
		for input, column := range m {
			col, ok := column.(string)
			if !ok {
				return spec, invalid("column_map_json is not a JSON object of strings")
			}
			spec.ColumnMap[input] = col
		}
	}
	if spec.Mode == intake.ModeEdit {
		if spec.Scopes, spec.Attributes, err = editScope(in.GetEditJson()); err != nil {
			return spec, err
		}
	}
	return spec, nil
}

// editScope decodes edit_json: a JSON object whose "scopes" and "attributes", each when present,
// are arrays of strings. An empty field allows no edit.
func editScope(raw []byte) (scopes, attributes []string, err error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil, nil
	}
	bad := invalid("edit_json is not a JSON object of scopes and attributes")
	v, derr := values.Decode(raw)
	m, ok := v.(map[string]any)
	if derr != nil || !ok {
		return nil, nil, bad
	}
	strs := func(key string) ([]string, bool) {
		raw, present := m[key]
		if !present {
			return nil, true
		}
		list, ok := raw.([]any)
		if !ok {
			return nil, false
		}
		out := make([]string, 0, len(list))
		for _, item := range list {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	if scopes, ok = strs("scopes"); !ok {
		return nil, nil, bad
	}
	if attributes, ok = strs("attributes"); !ok {
		return nil, nil, bad
	}
	return scopes, attributes, nil
}
