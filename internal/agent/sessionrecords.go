// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/oversight"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	revealed "github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/sessions"
)

const (
	sessionsEvery = 5 * time.Second  // how often the records are looked at
	sessionQuiet  = 20 * time.Second // a session that did nothing for this long is sent
	sessionLatest = 2 * time.Minute  // and one that goes on, at least this often
	maxCollected  = 1000             // the most records looked at
)

// collector is what the agent knows of the session records it sends.
type collector struct {
	terms *oversight.Source

	mu      sync.Mutex
	cache   sessions.Cache
	checked time.Time
	swept   time.Time
	shown   uint64 // the shown_unix_ms last reported
	// sent holds, by session, what was sent on this stream.
	sent map[string]sentRecord
}

type sentRecord struct {
	revision uint64
	last     time.Time // the session's Last when it was sent
	at       time.Time
	acked    bool
}

// sessionContext binds a record to its organisation, person and session, so a record can't be
// passed off as somebody else's.
func sessionContext(keyID, orgID, person, session string) string {
	return "incentru-session:v1:" + keyID + ":" + orgID + ":" + person + ":" + session
}

// maybeSendSessionRecords sends the records the organisation collects that changed. force is set
// after a Welcome: then whatever has no ack goes again.
func (a *Agent) maybeSendSessionRecords(now time.Time, force bool) {
	c, dir, env := &a.collected, a.cfg.StateDir, a.cfg.Local
	if dir == "" || env == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !force && now.Sub(c.checked) < sessionsEvery {
		return
	}
	c.checked = now
	if force || c.sent == nil {
		c.sent = map[string]sentRecord{}
	}
	set := c.terms.Current()
	a.reportShown(set, force)
	since, keep, on := set.Earliest()
	// What was sent stays for the person to see also once nothing is collected any more.
	oldest := now.Add(-sessions.Keep)
	if on {
		oldest = now.AddDate(0, 0, -keep)
	}
	if now.Sub(c.swept) > time.Hour {
		c.swept = now
		if err := sessions.SweepSent(dir, env, oldest); err != nil {
			a.log.Warn("what was sent of old AI sessions cannot be deleted", "error", err)
		}
	}
	a.mu.Lock()
	orgID := a.state.OrgID
	a.mu.Unlock()
	cur := a.orgKeys().cur()
	if !on || cur == nil || orgID == "" || a.cfg.Locks.OrgKeyAtLeast(locks.OrgKeyNever) {
		return
	}
	if since.Before(oldest) {
		since = oldest
	}
	list, err := c.cache.List(dir, env, since, maxCollected)
	if err != nil {
		a.log.Warn("the records of the AI sessions cannot be read", "error", err)
		return
	}
	var known *sessions.Known
	for i := range list {
		s := &list[i]
		t, ok := set.Collects(s)
		if !ok || s.Last.Before(oldest) {
			continue
		}
		was, on := c.sent[s.ID]
		if on && !s.Last.After(was.last) {
			continue // the organisation has it, or will answer
		}
		if s.Ended.IsZero() && now.Sub(s.Last) < sessionQuiet && now.Sub(later(was.at, s.Began)) < sessionLatest {
			continue
		}
		if known == nil {
			k, err := a.knownSystems(orgID)
			if err != nil {
				a.log.Warn("no record of an AI session is sent: the local systems cannot be read", "error", err)
				return
			}
			known = &k
		}
		if !a.sendSessionRecord(s, t, *known, cur, orgID, now) {
			return
		}
	}
}

// reportShown tells the organisation when the app first showed the person the terms. c.mu is held.
func (a *Agent) reportShown(set *oversight.Set, force bool) {
	var shown uint64
	if t, ok := set.Terms(set.Person()); ok {
		if at := oversight.Shown(a.cfg.StateDir, t); !at.IsZero() {
			shown = uint64(at.UnixMilli())
		}
	}
	was := a.collected.shown
	a.collected.shown = shown
	if !force && shown != 0 && shown != was { // Hello said it already
		a.sendOversightStatus()
	}
}

// sendSessionRecord sends what the organisation gets of s, when it doesn't have it. It reports
// whether the stream still takes messages.
func (a *Agent) sendSessionRecord(s *sessions.Session, t oversight.Terms, known sessions.Known, cur *orgKey, orgID string, now time.Time) bool {
	dir, env, c := a.cfg.StateDir, a.cfg.Local, &a.collected
	fail := func(what string, err error) bool {
		a.log.Warn(what, "session", s.ID, "error", err)
		return true
	}
	sent, err := sessions.LoadSent(dir, env, s.ID)
	if err != nil {
		return fail("what was sent of an AI session cannot be read", err)
	}
	out := s.Out(known)
	if err := out.Fit(sessions.MaxOut); err != nil {
		return fail("the record of an AI session cannot be made", err)
	}
	if sent == nil || !sameOut(sent.Out, out) {
		next := &sessions.Sent{Revision: 1, Person: t.Person, OrgName: t.OrgName, Setting: t.Number, At: now.UTC(), Out: out}
		if sent != nil {
			next.Revision, next.Acked = sent.Revision+1, sent.Acked
		}
		// Kept before it is sent, so a revision never stands for two different records.
		if err := sessions.SaveSent(dir, env, s.ID, next); err != nil {
			return fail("the record of an AI session is not sent, since that cannot be kept", err)
		}
		sent = next
	} else if sent.Acked == sent.Revision {
		c.sent[s.ID] = sentRecord{revision: sent.Revision, last: s.Last, at: now, acked: true}
		return true
	}
	plain, err := json.Marshal(sent.Out)
	if err != nil {
		return fail("the record of an AI session cannot be made", err)
	}
	blob, err := rundata.SealAs(cur.run, sessionContext(cur.id(), orgID, t.Person, s.ID), plain)
	if err != nil {
		return fail("the record of an AI session cannot be encrypted", err)
	}
	m := &agentv2.SessionRecord{SessionId: s.ID, Person: t.Person, SettingNumber: uint64(t.Number), Revision: sent.Revision,
		StartedUnixMs: uint64(s.Began.UnixMilli()), LastUnixMs: uint64(s.Last.UnixMilli()), Ended: !s.Ended.IsZero(), Sealed: blob}
	if !a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_SessionRecord{SessionRecord: m}}) {
		return false
	}
	c.sent[s.ID] = sentRecord{revision: sent.Revision, last: s.Last, at: now}
	return true
}

func sameOut(a, b sessions.Out) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && string(x) == string(y)
}

// onSessionRecordAck keeps that the organisation has a revision of a record.
func (a *Agent) onSessionRecordAck(m *agentv2.SessionRecordAck) {
	c := &a.collected
	c.mu.Lock()
	defer c.mu.Unlock()
	sent, err := sessions.LoadSent(a.cfg.StateDir, a.cfg.Local, m.GetSessionId())
	if err != nil || sent == nil || m.GetRevision() > sent.Revision || m.GetRevision() <= sent.Acked {
		return
	}
	sent.Acked = m.GetRevision()
	if err := sessions.SaveSent(a.cfg.StateDir, a.cfg.Local, m.GetSessionId(), sent); err != nil {
		a.log.Warn("that the organisation has a record cannot be kept", "session", m.GetSessionId(), "error", err)
		return
	}
	if was, ok := c.sent[m.GetSessionId()]; ok && was.revision == sent.Acked {
		was.acked = true
		c.sent[m.GetSessionId()] = was
	}
}

// knownSystems says which of the machine's systems the organisation knows of: those its rules
// name, those imported into it, and all of them when the machine tells it its systems.
func (a *Agent) knownSystems(orgID string) (sessions.Known, error) {
	dir := a.cfg.StateDir
	store, err := local.Open(dir)
	if err != nil {
		return sessions.Known{}, err
	}
	data, err := store.Load()
	if err != nil {
		return sessions.Known{}, err
	}
	told := a.cfg.Systems != nil && a.cfg.Systems.Told != nil && a.cfg.Systems.Told(data, orgID)
	ids := map[string]bool{}
	if doc, _, err := rules.Load(dir); err == nil && doc != nil && doc.Org == orgID {
		for _, s := range doc.Systems {
			ids[s.ID] = true
		}
	}
	if im, err := local.LoadImports(dir); err == nil && im.OrgID == orgID {
		for id, o := range im.Done {
			if o.ConnectionID != "" {
				ids[id] = true
			}
		}
	}
	type system struct{ name, integration string }
	known, untold := map[system]bool{}, map[system]bool{}
	from, integrations := map[string]bool{}, map[string]bool{}
	for _, c := range data.Connections {
		k := system{c.Name, c.Connector}
		if told || ids[c.ID] {
			known[k], from[c.ID], integrations[c.Connector] = true, true, true
		} else {
			untold[k] = true
		}
	}
	k := sessions.Known{System: func(name, integration string) bool {
		s := system{name, integration}
		return known[s] && !untold[s]
	}, From: func(id string) bool { return from[id] }}
	for s := range untold {
		k.Untold = append(k.Untold, s.name)
		if !integrations[s.integration] {
			k.Untold = append(k.Untold, s.integration, strings.NewReplacer("-", " ", "_", " ").Replace(s.integration))
		}
	}
	return k, nil
}

// checkViewedSessions refuses a View of session records whose user is neither the person each is
// about nor somebody the oversight document in force lets look.
func (a *Agent) checkViewedSessions(v *agentv2.View) error {
	if len(v.GetSessions()) != len(v.GetSealed()) {
		return invalid("a View of session records names the session of every blob")
	}
	set := a.collected.terms.Current()
	for id := range v.GetSealed() {
		s := v.GetSessions()[id]
		if !viewBlobID.MatchString(s.GetSessionId()) || s.GetPerson() == "" {
			return invalid("a View of session records names the session and the person of every blob")
		}
		if !set.MayLook(v.GetUser(), s.GetPerson()) {
			return permanent("%s", notYours)
		}
	}
	return nil
}

const notYours = "the organisation's signed setting doesn't let this person look at the session"

// runOpenSession gives a member's device the values behind the placeholders of a session's record.
// Who asked, when and why is in the record, for the person it is about, before anything is given.
func (a *Agent) runOpenSession(taskID string, o *agentv2.OpenSession) (map[string]any, error) {
	why := strings.Join(strings.Fields(o.GetReason()), " ")
	switch n := utf8.RuneCountInString(why); {
	case !sessions.ValidID(o.GetSessionId()) || o.GetPerson() == "" || o.GetUser() == "":
		return nil, invalid("an OpenSession names a session, its person and who asks")
	case !strings.HasPrefix(o.GetDevice(), roster.DevicePrefix) || len(o.GetDevice()) == len(roster.DevicePrefix):
		return nil, invalid("an OpenSession's device must be %q followed by its fingerprint", roster.DevicePrefix)
	case o.GetApproval() != nil && len(o.GetApproval().GetSignatures()) != 1:
		return nil, invalid("an OpenSession's approval must carry exactly one signature")
	case n < 3 || n > 500 || !utf8.ValidString(why):
		return nil, invalid("opening the names of a session takes a reason of 3 to 500 characters")
	}
	device, approvedBy, err := a.viewDevice(o.GetUser(), o.GetDevice(), o.GetApproval())
	if err != nil {
		return nil, permanent("%s", err)
	}
	set := a.collected.terms.Current()
	if !set.MayLook(device.User, o.GetPerson()) {
		return nil, permanent("%s", notYours)
	}
	dir, env, id := a.cfg.StateDir, a.cfg.Local, o.GetSessionId()
	if dir == "" || env == nil {
		return nil, permanent("this node keeps no AI sessions")
	}
	sent, err := sessions.LoadSent(dir, env, id)
	if err != nil || sent == nil || sent.Person != o.GetPerson() || !sessions.Has(dir, id) {
		return nil, permanent("this node has sent no record of that session")
	}
	values, kept, err := a.sessionValues(id, sent.Out.Placeholders())
	if err != nil {
		return nil, permanent("the values of the session cannot be read")
	}
	now := time.Now()
	name := set.Name(device.User)
	if err := sessions.Append(dir, env, id, sessions.Line{At: now, Look: &sessions.Look{
		User: device.User, Name: name, Why: why, At: now.UTC(), Values: len(values)}}); err != nil {
		a.log.Warn("the names of an AI session stay closed: who asked cannot be written down", "session", id, "error", err)
		return nil, permanent("the node can't write down who opened the names, so they stay closed")
	}
	if name == "" {
		name = device.User
	}
	if err := (&activity.Recorder{Dir: dir}).Record(activity.Entry{Time: now, Tool: name, Action: "reveal", OK: true,
		Reveal: activity.RevealOrganisation, Revealed: len(values), Session: id, Person: device.User}); err != nil {
		a.log.Warn("the names of an AI session stay closed: the activity log cannot be written", "session", id, "error", err)
		return nil, permanent("the node can't write down who opened the names, so they stay closed")
	}
	a.log.Info("opened the names of an AI session for a device", "task_id", taskID, "session", id, "user", device.User,
		"device", device.ID, "approved_by", approvedBy, "values", len(values))
	if !kept {
		return map[string]any{"device": device.ID, "kept": false}, nil
	}
	plain, err := json.Marshal(values)
	if err != nil {
		return nil, permanent("the values of the session cannot be read")
	}
	sealed, err := secrets.Seal(device.EncryptionKey, string(plain), secrets.SessionValuesInfo(device.ID, id))
	if err != nil {
		e := connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the device's encryption key cannot be used")
		e.NoSideEffects = true
		return nil, e
	}
	return map[string]any{"device": device.ID, "kept": true, "sealed": sealed}, nil
}

// sessionValues are the values behind wanted that the machine still keeps of a session. kept is
// false when it keeps none, or its owner locked them.
func (a *Agent) sessionValues(id string, wanted []string) (values map[string]any, kept bool, err error) {
	values = map[string]any{}
	if a.cfg.Locks.NoReveal {
		return values, false, nil
	}
	store, err := local.Open(a.cfg.StateDir)
	if err != nil {
		return nil, false, err
	}
	data, err := store.Load()
	if err != nil {
		return nil, false, err
	}
	keep := local.RevealKeep(data.Settings)
	if keep <= 0 {
		return values, false, nil
	}
	s, err := revealed.Open(a.cfg.StateDir, id, a.cfg.Local, keep, nil)
	if err != nil {
		return values, false, nil //nolint:nilerr // a session that is gone keeps nothing
	}
	for _, l := range s.Lines {
		for token, v := range l.Values {
			if slices.Contains(wanted, token) {
				values[token] = v
			}
		}
	}
	return values, len(values) > 0 || len(wanted) == 0, nil
}
