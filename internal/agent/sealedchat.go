// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/internal/assistant"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/localmodel"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

// The kinds of blob a sealed chat keeps. Each opens only as its own kind (chatContext).
const (
	chatState   = "state"
	chatMessage = "message"
	chatTurn    = "turn"
)

// chatContext is a sealed chat blob's HKDF info and GCM additional data. The ids are checked
// against viewBlobID first, so no ':' lets one context read two ways.
func chatContext(kind, keyID, orgID, chatID, userID string) string {
	return "incentru-chat:v1:" + kind + ":" + keyID + ":" + orgID + ":" + chatID + ":" + userID
}

// sealedChatBlobs is every blob a sealed Chat brings, for the admission check on its key.
func sealedChatBlobs(c *agentv2.Chat) map[string]*agentv2.SealedData {
	out := make(map[string]*agentv2.SealedData, len(c.GetBlobs())+1)
	for id, d := range c.GetBlobs() {
		out["blob:"+id] = d
	}
	if c.GetState() != nil {
		out["state"] = c.GetState()
	}
	return out
}

// chatFailed is a failed model call in a sealed chat: the node's own words, with what the
// provider said kept in a sealed turn record (Failed.output_json {"turn": B}).
type chatFailed struct {
	err  *connector.Error
	turn map[string]any
}

func (e *chatFailed) Error() string { return e.err.Error() }
func (e *chatFailed) Unwrap() error { return e.err }

// sealedState is what a chat's state blob opens to.
type sealedState struct {
	Transcript   []any               `json:"transcript"`
	Placeholders json.RawMessage     `json:"placeholders"`
	Origins      map[string][]string `json:"origins"`
}

// runSealedChat takes one turn of a sealed chat: it opens the state, appends what the control
// plane sent, builds the model request from the parts, masks it, asks the model and seals the
// result. Only the model's tool calls leave in clear. See Chat in agent.proto.
func (a *Agent) runSealedChat(ctx context.Context, task *agentv2.Task, c *agentv2.Chat, f *filled) (map[string]any, error) {
	chatID, userID := c.GetChatId(), c.GetUserId()
	if !viewBlobID.MatchString(chatID) || !viewBlobID.MatchString(userID) {
		return nil, invalid("an encrypted chat's chat_id and user_id must be 1 to 64 characters of [A-Za-z0-9_-]")
	}
	if len(c.GetModel().GetInputJson()) > 0 || len(c.GetPlaceholdersJson()) > 0 || len(c.GetOriginsJson()) > 0 {
		return nil, invalid("an encrypted chat sends no model input, no placeholder table and no origins")
	}
	ids := make([]string, 0, len(c.GetBlobs()))
	for id := range c.GetBlobs() {
		if !viewBlobID.MatchString(id) {
			return nil, invalid("a blob id must be 1 to 64 characters of [A-Za-z0-9_-]")
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	a.mu.Lock()
	orgID := a.state.OrgID
	a.mu.Unlock()
	if orgID == "" {
		return nil, permanent("this node is not enrolled in an organisation")
	}
	keys := a.orgKeys()
	k := keys.cur()
	if k == nil {
		return nil, permanent("this node no longer holds the org key")
	}
	// The context names a key: a blob opens under the key it names, and the new state and turns
	// are sealed under the current key.
	ctxFor := func(kind, keyID string) string { return chatContext(kind, keyID, orgID, chatID, userID) }
	ctxOf := func(kind string) string { return ctxFor(kind, k.id()) }

	parts, err := assistant.ParseParts(c.GetPartsJson())
	if err != nil {
		return nil, invalid("the request parts: %v", err)
	}

	var state sealedState
	if d := c.GetState(); d != nil {
		plain, err := keys.openAs(func(keyID string) string { return ctxFor(chatState, keyID) }, d)
		if err != nil {
			return nil, permanent("the chat's state does not open under the org key")
		}
		dec := json.NewDecoder(bytes.NewReader(plain))
		dec.UseNumber()
		if err := dec.Decode(&state); err != nil {
			return nil, permanent("the chat's state is not in the encrypted chat format")
		}
	}
	table, err := masking.ParseTable(state.Placeholders)
	if err != nil {
		return nil, permanent("the chat's state is not in the encrypted chat format")
	}
	for tok, conns := range state.Origins {
		table.AddOrigins(tok, conns)
	}
	reach, err := parseReach(c.GetReachJson())
	if err != nil {
		return nil, invalid("the reach is not valid: %v", err)
	}

	blobs := make(map[string]any, len(ids))
	for _, id := range ids {
		plain, err := keys.open(c.GetBlobs()[id])
		if err != nil {
			return nil, permanent("the blob %s does not open under the org key", id)
		}
		v, err := decodeNumbers(plain)
		if err != nil {
			return nil, permanent("the blob %s does not open under the org key", id)
		}
		blobs[id] = v
	}

	var appended []any
	if raw := c.GetAppendJson(); len(bytes.TrimSpace(raw)) > 0 {
		v, err := decodeNumbers(raw)
		list, ok := v.([]any)
		if err != nil || !ok {
			return nil, invalid("append_json is not a JSON array")
		}
		appended = list
	}
	for i, e := range appended {
		m, ok := e.(map[string]any)
		if !ok {
			return nil, invalid("an entry of append_json is not a JSON object")
		}
		if _, sealed := m["sealed"]; sealed {
			opened, err := a.openChatMessage(m)
			if err != nil {
				return nil, err
			}
			appended[i] = opened
			continue
		}
		appended[i] = rundata.Expand(e, blobs)
	}
	transcript := append(slices.Clip(state.Transcript), appended...)

	input := assistant.Assemble(parts, transcript)
	s := a.maskingSettings()
	s.Summarizer = localmodel.ForAnswer(s.Summarizer) // one turn is one answer
	if err := maskInput(input, table, s); err != nil {
		return nil, err
	}
	answer, err := a.ask(ctx, task, c.GetModel(), input, f)
	if err != nil {
		return nil, a.chatFailure(ctx, err, f, k.run, ctxOf(chatTurn), input)
	}

	// The model's message, as it wrote it (with stand-ins), for the next turn.
	said := map[string]any{"role": "assistant", "content": nil}
	if text, ok := answer["content"].(string); ok && text != "" {
		said["content"] = text
	}
	if calls := objects(answer["tool_calls"]); len(calls) > 0 {
		said["tool_calls"] = calls
	}
	transcript = append(transcript, said)
	shown := reveal(answer, table, parts.KeepStandIns(), reach)

	seal := func(kind string, v any) (map[string]any, error) {
		raw, err := json.Marshal(f.scrubValue(v))
		if err != nil {
			return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the chat cannot be encoded")
		}
		d, err := rundata.SealAs(k.run, ctxOf(kind), raw)
		if err != nil {
			return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the chat cannot be encrypted")
		}
		return blobJSON(d), nil
	}
	calls := objects(shown["tool_calls"])
	callBlobs := map[string]any{}
	if len(parts.SealArgs) > 0 {
		for _, c := range calls {
			if err := sealCallArgs(c.(map[string]any), parts.SealArgs, seal, callBlobs); err != nil {
				return nil, err
			}
		}
	}
	out := map[string]any{"shown": nil, "said": []any{}, "calls": calls, "blobs": callBlobs}
	if out["state"], err = seal(chatState, map[string]any{"transcript": transcript, "placeholders": table.Map(), "origins": table.Origins()}); err != nil {
		return nil, err
	}
	if out["turn"], err = seal(chatTurn, map[string]any{"sent": input, "answer": answer}); err != nil {
		return nil, err
	}
	saidBlobs := []any{}
	for _, e := range appended {
		if m := e.(map[string]any); m["role"] == "user" {
			b, err := seal(chatMessage, m["content"])
			if err != nil {
				return nil, err
			}
			saidBlobs = append(saidBlobs, b)
		}
	}
	out["said"] = saidBlobs
	if text, ok := shown["content"].(string); ok && text != "" {
		if out["shown"], err = seal(chatMessage, text); err != nil {
			return nil, err
		}
	}
	a.log.Info("took an encrypted chat turn", "task_id", task.GetTaskId(), "chat_id", chatID,
		"appended", len(appended), "blobs", len(ids), "calls", len(out["calls"].([]any)))
	return out, nil
}

// chatFailure is a failed model call as a sealed chat reports it. Failures that say nothing of
// the provider's (a secret that cannot be resolved, a stop, a timeout, a lock) pass through;
// any other keeps its code but says the node's own words, with the original message only in a
// sealed turn record of {"sent", "error"}.
func (a *Agent) chatFailure(ctx context.Context, err error, f *filled, k *rundata.Key, turnContext string, sent map[string]any) error {
	var egress *connector.EgressRefused
	if errors.Is(err, errSecretUnavailable) || ctx.Err() != nil || errors.Is(err, errTimeout) ||
		errors.As(err, &egress) {
		return err
	}
	e := &connector.Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT}
	var ce *connector.Error
	if errors.As(err, &ce) {
		if ce.Code == agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY {
			return err // the node's own refusal, in its own words
		}
		e.Code, e.RetryAfter, e.NoSideEffects = ce.Code, ce.RetryAfter, ce.NoSideEffects
	}
	switch e.Code {
	case agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED:
		e.Message = "the model's provider asked to slow down"
	case agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED:
		e.Message = "the model's provider refused the connection's credentials"
	case agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, agentv2.ErrorCode_ERROR_CODE_TIMEOUT, agentv2.ErrorCode_ERROR_CODE_TRANSIENT:
		e.Message = "the model's provider could not be reached"
	default:
		e.Message = "the model's provider refused the request"
	}
	raw, jerr := json.Marshal(f.scrubValue(map[string]any{"sent": sent, "error": err.Error()}))
	if jerr != nil {
		return e
	}
	d, serr := rundata.SealAs(k, turnContext, raw)
	if serr != nil {
		return e
	}
	return &chatFailed{err: e, turn: blobJSON(d)}
}

// blobJSON is a sealed blob as a sealed chat's output carries it.
func blobJSON(d *agentv2.SealedData) map[string]any {
	return map[string]any{
		"key_id":     d.GetKeyId(),
		"salt":       base64.StdEncoding.EncodeToString(d.GetSalt()),
		"ciphertext": base64.StdEncoding.EncodeToString(d.GetCiphertext()),
	}
}

// objects is the JSON objects in v when it is an array; never nil.
func objects(v any) []any {
	out := []any{}
	list, _ := v.([]any)
	for _, e := range list {
		if m, ok := e.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// decodeNumbers decodes JSON keeping numbers as json.Number.
func decodeNumbers(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("unexpected data after the JSON value")
	}
	return v, nil
}

// openChatMessage opens a message the person typed into a sealed chat, which the browser sealed
// to this node's encryption key (`{"role": "user", "sealed": B}`, contracts/assistant-chat.md).
// It becomes an ordinary user message, so the model sees the text and the node seals it into
// the state and the said blobs as a clear message. A refusal never quotes the blob.
func (a *Agent) openChatMessage(m map[string]any) (map[string]any, error) {
	blob, ok := m["sealed"].(string)
	if !ok || m["role"] != "user" {
		return nil, invalid("an encrypted entry of append_json must be a user message with an encrypted string")
	}
	if _, both := m["content"]; both {
		return nil, invalid("an encrypted entry of append_json has content too")
	}
	a.mu.Lock()
	state := a.state
	a.mu.Unlock()
	private, err := state.EncryptionPrivateKey()
	if err != nil {
		return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "this node's encryption key is unusable")
	}
	text, err := secrets.Unseal(private, blob, secrets.ChatMessageSealInfo)
	if err != nil {
		return nil, invalid("the message was not encrypted to this node's key")
	}
	return map[string]any{"role": "user", "content": text}, nil
}

// sealCallArgs seals the part of a call's revealed arguments that parts.seal_args names under
// the org key, as a chat call blob, and leaves a marker in its place; the blob goes in the
// output's "blobs" by id. A pointer that does not resolve leaves the call as it is. When
// the arguments do not parse, the whole text is sealed, so a revealed value never leaves clear.
func sealCallArgs(call map[string]any, sealArgs map[string]string, seal func(string, any) (map[string]any, error), blobs map[string]any) error {
	fn, _ := call["function"].(map[string]any)
	name, _ := fn["name"].(string)
	pointer, ok := sealArgs[name]
	if !ok {
		return nil
	}
	text, _ := fn["arguments"].(string)
	put := func(v any) (any, error) {
		blob, err := seal(chatCall, v)
		if err != nil {
			return nil, err
		}
		id := rundata.NewID()
		blobs[id] = blob
		return rundata.MarkerOf(id), nil
	}
	args, err := decodeNumbers([]byte(text))
	if err != nil {
		marker, err := put(text)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(marker)
		fn["arguments"] = string(raw)
		return nil
	}
	replaced, found, err := replaceAt(args, pointer, put)
	if err != nil || !found {
		return err
	}
	raw, err := json.Marshal(replaced)
	if err != nil {
		return connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the chat cannot be encoded")
	}
	fn["arguments"] = string(raw)
	return nil
}

// replaceAt replaces the value at a JSON pointer (RFC 6901; "" is the whole document) with what
// with returns for it. found is false when the pointer does not resolve.
func replaceAt(doc any, pointer string, with func(any) (any, error)) (any, bool, error) {
	if pointer == "" {
		v, err := with(doc)
		return v, err == nil, err
	}
	if !strings.HasPrefix(pointer, "/") {
		return doc, false, nil
	}
	tokens := strings.Split(pointer[1:], "/")
	for i, t := range tokens {
		tokens[i] = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
	}
	parent := doc
	for i, t := range tokens {
		last := i == len(tokens)-1
		switch p := parent.(type) {
		case map[string]any:
			child, ok := p[t]
			if !ok {
				return doc, false, nil
			}
			if last {
				v, err := with(child)
				if err != nil {
					return doc, false, err
				}
				p[t] = v
				return doc, true, nil
			}
			parent = child
		case []any:
			n, err := strconv.Atoi(t)
			if err != nil || n < 0 || n >= len(p) || (len(t) > 1 && t[0] == '0') {
				return doc, false, nil
			}
			if last {
				v, err := with(p[n])
				if err != nil {
					return doc, false, err
				}
				p[n] = v
				return doc, true, nil
			}
			parent = p[n]
		default:
			return doc, false, nil
		}
	}
	return doc, false, nil
}
