// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/intake"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/values"
)

// errOrgKeyUnavailable releases a task with RELEASE_REASON_ORG_KEY_UNAVAILABLE.
var errOrgKeyUnavailable = errors.New("this node does not hold the org key the task needs")

// maxResealItems bounds a Reseal, as the control plane batches it.
const maxResealItems = 1000

// errNotOpen is the fixed per-item answer for an item that does not open. It never says why, so
// it cannot tell anything about the data.
const errNotOpen = "does not open"

// resealKeyID is the id of the key an item names, or "" for an item with no blob or reference;
// such an item fails the task in runReseal. A malformed reference names no key either, and is
// answered as an item that does not open.
func resealKeyID(it *agentv2.ResealItem) string {
	switch k := it.GetKind().(type) {
	case *agentv2.ResealItem_RunData:
		return k.RunData.GetKeyId()
	case *agentv2.ResealItem_PollEvent:
		return k.PollEvent.GetKeyId()
	case *agentv2.ResealItem_Chat:
		return k.Chat.GetBlob().GetKeyId()
	case *agentv2.ResealItem_Session:
		return k.Session.GetBlob().GetKeyId()
	case *agentv2.ResealItem_SecretRef:
		id, _ := secrets.RefKeyID(k.SecretRef)
		return id
	}
	return ""
}

// checkReseal is the release reason for a Reseal this node cannot run: no current key to seal
// under, or an item under a key it does not hold.
func checkReseal(t *agentv2.Task, r *agentv2.Reseal, keys *keyring) agentv2.ReleaseReason {
	if t.GetSealRunData() || t.GetScope() != nil {
		return agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED
	}
	if keys.cur() == nil {
		return agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE
	}
	for _, it := range r.GetItems() {
		if id := resealKeyID(it); id != "" && keys.find(id) == nil {
			return agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE
		}
	}
	return agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED
}

// runReseal opens each item under the key it names and seals it again under the current key of
// keys, as the same kind with the same context but the key id (Reseal in agent.proto). Only
// ciphertext, references, fingerprints and fixed words leave; nothing opened is logged.
func (a *Agent) runReseal(t *agentv2.Task, r *agentv2.Reseal, keys *keyring) (map[string]any, error) {
	items := r.GetItems()
	if len(items) > maxResealItems {
		return nil, invalid("a Reseal takes at most %d items", maxResealItems)
	}
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		if !viewBlobID.MatchString(it.GetId()) {
			return nil, invalid("an item id must be 1 to 64 characters of [A-Za-z0-9_-]")
		}
		if seen[it.GetId()] {
			return nil, invalid("the item id %s appears twice", it.GetId())
		}
		seen[it.GetId()] = true
		if err := checkResealItem(it); err != nil {
			return nil, err
		}
	}
	// The keys may have changed since the task was admitted: a key this node no longer holds
	// releases the task rather than answering that an item does not open.
	if checkReseal(t, r, keys) != agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED {
		return nil, errOrgKeyUnavailable
	}
	cur := keys.cur()
	var orgID string
	a.mu.Lock()
	orgID = a.state.OrgID
	a.mu.Unlock()
	out := make([]any, 0, len(items))
	for _, it := range items {
		entry, err := resealItem(it, keys, cur, orgID)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	a.log.Info("moved encrypted data to the current org key", "key_id", cur.id(), "items", len(items))
	return map[string]any{"key_id": cur.id(), "items": out}, nil
}

// checkResealItem refuses an item whose shape the task cannot run, before anything opens.
func checkResealItem(it *agentv2.ResealItem) error {
	searches := len(it.GetSearchFields()) > 0 || it.GetSearchAs() != ""
	switch k := it.GetKind().(type) {
	case *agentv2.ResealItem_RunData:
		if k.RunData == nil {
			return invalid("the item %s has no blob", it.GetId())
		}
		if len(it.GetSearchFields()) > 0 && it.GetSearchAs() != "" {
			return invalid("the item %s sets both search_fields and search_as", it.GetId())
		}
		return nil
	case *agentv2.ResealItem_PollEvent:
		if k.PollEvent == nil {
			return invalid("the item %s has no blob", it.GetId())
		}
	case *agentv2.ResealItem_Chat:
		c := k.Chat
		if c.GetBlob() == nil {
			return invalid("the item %s has no blob", it.GetId())
		}
		switch c.GetKind() {
		case chatState, chatMessage, chatTurn, chatCall:
		default:
			return invalid("the item %s names an unknown chat blob kind", it.GetId())
		}
		if !viewBlobID.MatchString(c.GetChatId()) || !viewBlobID.MatchString(c.GetUserId()) {
			return invalid("a chat item's chat_id and user_id must be 1 to 64 characters of [A-Za-z0-9_-]")
		}
	case *agentv2.ResealItem_Session:
		if k.Session.GetBlob() == nil {
			return invalid("the item %s has no blob", it.GetId())
		}
		if !viewBlobID.MatchString(k.Session.GetSessionId()) || k.Session.GetPerson() == "" {
			return invalid("a session item names its session and its person")
		}
	case *agentv2.ResealItem_SecretRef:
	default:
		return invalid("the item %s has no kind", it.GetId())
	}
	if searches {
		return invalid("only a run_data item makes search fingerprints")
	}
	return nil
}

// resealItem moves one item to cur. The opened value stays in this function.
func resealItem(it *agentv2.ResealItem, keys *keyring, cur *orgKey, orgID string) (map[string]any, error) {
	entry := map[string]any{"id": it.GetId()}
	notOpen := func() (map[string]any, error) {
		entry["error"] = errNotOpen
		return entry, nil
	}
	var blob *agentv2.SealedData
	switch k := it.GetKind().(type) {
	case *agentv2.ResealItem_SecretRef:
		name, value, err := keys.Get(k.SecretRef)
		if err != nil {
			return notOpen()
		}
		ref, err := cur.env.Put(name, value)
		if err != nil {
			return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "a secret reference cannot be written under the current org key")
		}
		entry["ref"] = ref
		return entry, nil
	case *agentv2.ResealItem_RunData:
		plain, err := keys.open(k.RunData)
		if err != nil {
			return notOpen()
		}
		if blob, err = rundata.Seal(cur.run, plain); err != nil {
			return nil, errResealSeal
		}
		if names := searchNames(it); names != nil {
			search, err := searchHashes(cur.material, intake.SearchFieldPairs(names, searchValues(it, plain)))
			if err != nil {
				return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "%s", errSearchKey.Error())
			}
			entry["search"] = search
		}
	case *agentv2.ResealItem_PollEvent:
		plain, err := keys.openAs(pollEventContext, k.PollEvent)
		if err != nil {
			return notOpen()
		}
		if blob, err = rundata.SealAs(cur.run, pollEventContext(cur.id()), plain); err != nil {
			return nil, errResealSeal
		}
	case *agentv2.ResealItem_Chat:
		c := k.Chat
		if orgID == "" {
			return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "this node is not enrolled in an organisation")
		}
		ctx := func(keyID string) string {
			return chatContext(c.GetKind(), keyID, orgID, c.GetChatId(), c.GetUserId())
		}
		plain, err := keys.openAs(ctx, c.GetBlob())
		if err != nil {
			return notOpen()
		}
		if blob, err = rundata.SealAs(cur.run, ctx(cur.id()), plain); err != nil {
			return nil, errResealSeal
		}
	}
	if k, ok := it.GetKind().(*agentv2.ResealItem_Session); ok {
		if orgID == "" {
			return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "this node is not enrolled in an organisation")
		}
		ctx := func(keyID string) string {
			return sessionContext(keyID, orgID, k.Session.GetPerson(), k.Session.GetSessionId())
		}
		plain, err := keys.openAs(ctx, k.Session.GetBlob())
		if err != nil {
			return notOpen()
		}
		if blob, err = rundata.SealAs(cur.run, ctx(cur.id()), plain); err != nil {
			return nil, errResealSeal
		}
	}
	entry["sealed"] = blobJSON(blob)
	return entry, nil
}

var errResealSeal = connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "data cannot be encrypted under the current org key")

// searchNames is the fields a run_data item's fingerprints cover, or nil when it asks for none.
func searchNames(it *agentv2.ResealItem) []string {
	if as := it.GetSearchAs(); as != "" {
		return []string{as}
	}
	if f := it.GetSearchFields(); len(f) > 0 {
		return f
	}
	return nil
}

// searchValues is what a run_data item's fingerprints are made from: the members of the opened
// object, or, with search_as, the whole opened value as that one field. A value that is not JSON,
// or not an object without search_as, gives nothing.
func searchValues(it *agentv2.ResealItem, plain []byte) map[string]any {
	v, err := values.Decode(plain)
	if err != nil {
		return nil
	}
	if as := it.GetSearchAs(); as != "" {
		return map[string]any{as: v}
	}
	obj, _ := v.(map[string]any)
	return obj
}
