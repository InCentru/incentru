// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/secrets"
)

const (
	// maxViewBlobs and maxViewBytes bound a View: the output (about 1.4 times the ciphertext
	// plus some 170 bytes per blob) stays under MaxOutputBytes and a stream message.
	maxViewBlobs = 1000
	maxViewBytes = 2 << 20
)

var viewBlobID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// runView opens run data sealed under the org key and seals it again for one member's device.
// The device's encryption key comes from an approval verified against the pinned
// head, or from the head itself for an administrator's own device, never from the task. Only
// ids and counts are logged, and no error message contains a plaintext. With View.chat the
// blobs are a sealed chat's messages and turns: each opens only under the chat
// context for the person the verified approval (or head) names, so a device sees only its own
// person's chats.
func (a *Agent) runView(taskID string, v *agentv2.View) (map[string]any, error) {
	sealed := v.GetSealed()
	switch {
	case v.GetUser() == "":
		return nil, invalid("a View names no user")
	case !strings.HasPrefix(v.GetDevice(), roster.DevicePrefix) || len(v.GetDevice()) == len(roster.DevicePrefix):
		return nil, invalid("a View's device must be %q followed by its fingerprint", roster.DevicePrefix)
	case len(sealed) == 0:
		return nil, invalid("a View has no blobs to show")
	case len(sealed) > maxViewBlobs:
		return nil, invalid("a View shows at most %d blobs, not %d", maxViewBlobs, len(sealed))
	case v.GetApproval() != nil && len(v.GetApproval().GetSignatures()) != 1:
		return nil, invalid("a View's approval must carry exactly one signature")
	}
	c := v.GetChat()
	if c != nil && v.GetQuery() != nil {
		return nil, invalid("a View shows a chat's blobs or queries one blob, not both")
	}
	if len(v.GetSessions()) > 0 && (c != nil || v.GetQuery() != nil) {
		return nil, invalid("a View shows session records, a chat's blobs or a query, one of them")
	}
	if v.GetQuery() != nil {
		return a.runViewQuery(taskID, v)
	}
	total := 0
	for id, d := range sealed {
		if !viewBlobID.MatchString(id) {
			return nil, invalid("a View's blob ids are 1 to 64 characters of letters, digits, '_' and '-'")
		}
		if d == nil {
			return nil, invalid("the blob %s is empty", id)
		}
		total += len(d.GetCiphertext())
	}
	if total > maxViewBytes {
		return nil, invalid("a View shows at most %d bytes of ciphertext, not %d", maxViewBytes, total)
	}
	if c != nil {
		if !viewBlobID.MatchString(c.GetChatId()) {
			return nil, invalid("a View's chat_id must be 1 to 64 characters of [A-Za-z0-9_-]")
		}
		kinds := c.GetKinds()
		ok := len(kinds) == len(sealed)
		for id := range sealed {
			if kind := kinds[id]; kind != chatMessage && kind != chatTurn {
				ok = false
			}
		}
		if !ok {
			return nil, invalid("a View shows chat blobs of kinds message and turn only")
		}
	}

	records := v.GetSessions()
	if len(records) > 0 {
		if err := a.checkViewedSessions(v); err != nil {
			return nil, err
		}
	}

	device, approvedBy, err := a.viewDevice(v.GetUser(), v.GetDevice(), v.GetApproval())
	if err != nil {
		return nil, permanent("%s", err)
	}
	var orgID string
	if c != nil || len(records) > 0 {
		a.mu.Lock()
		orgID = a.state.OrgID
		a.mu.Unlock()
		if orgID == "" {
			return nil, permanent("this node is not enrolled in an organisation")
		}
	}
	keys := a.orgKeys()
	if keys.empty() {
		return nil, permanent("this node no longer holds the org key")
	}
	ids := make([]string, 0, len(sealed))
	for id := range sealed {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make(map[string]any, len(ids))
	for _, id := range ids {
		var plain []byte
		if c != nil {
			// device.User is the person the verified approval (or head) names; viewDevice
			// checked it equals View.user. A blob of another person, chat or kind does not open.
			kind := c.GetKinds()[id]
			// The context names the key the blob is sealed under, current or earlier.
			plain, err = keys.openAs(func(keyID string) string {
				return chatContext(kind, keyID, orgID, c.GetChatId(), device.User)
			}, sealed[id])
			if err != nil {
				return nil, permanent("the blob %s does not open as that chat's %s", id, kind)
			}
		} else if len(records) > 0 {
			plain, err = keys.openAs(func(keyID string) string {
				return sessionContext(keyID, orgID, records[id].GetPerson(), records[id].GetSessionId())
			}, sealed[id])
			if err != nil {
				return nil, permanent("the blob %s does not open as that session's record", id)
			}
		} else if plain, err = keys.open(sealed[id]); err != nil {
			return nil, permanent("the blob %s does not open under the org key", id)
		}
		s, err := secrets.Seal(device.EncryptionKey, string(plain), secrets.ViewInfo(device.ID, id))
		if err != nil {
			e := connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the device's encryption key cannot be used")
			e.NoSideEffects = true
			return nil, e
		}
		out[id] = s
	}
	if c != nil {
		turns := 0
		for _, kind := range c.GetKinds() {
			if kind == chatTurn {
				turns++
			}
		}
		a.log.Info("showed chat data to a device", "task_id", taskID, "user", device.User, "device", device.ID,
			"approved_by", approvedBy, "chat_id", c.GetChatId(), "messages", len(ids)-turns, "turns", turns)
		return map[string]any{"device": device.ID, "sealed": out}, nil
	}
	if len(records) > 0 {
		a.log.Info("showed session records to a device", "task_id", taskID, "user", device.User, "device", device.ID,
			"approved_by", approvedBy, "records", len(ids))
		return map[string]any{"device": device.ID, "sealed": out}, nil
	}
	a.log.Info("showed the run's data to a device", "task_id", taskID, "user", device.User, "device", device.ID,
		"approved_by", approvedBy, "blobs", len(ids))
	return map[string]any{"device": device.ID, "sealed": out}, nil
}

// permanent is a PERMANENT failure that changed nothing.
func permanent(format string, args ...any) error {
	e := connector.Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, format, args...)
	e.NoSideEffects = true
	return e
}
