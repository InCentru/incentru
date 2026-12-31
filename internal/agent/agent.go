// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package agent runs the agent: one stream to the control plane at a time, the tasks it assigns,
// and the Results they produce, as agent.proto describes.
package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/history"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/oversight"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/values"
)

// Revision is the revision of agent.proto this agent implements.
const Revision = 1

const (
	defaultStatusInterval = 10 * time.Second
	maxStatusInterval     = 20 * time.Second
	welcomeTimeout        = 30 * time.Second
	minBackoff            = time.Second
	maxBackoff            = 60 * time.Second
	stopGrace             = 25 * time.Second
	// HealthFile is written after every acknowledged Status; `health` reads its age.
	HealthFile = "heartbeat"
)

// Config is what an Agent runs with.
type Config struct {
	// Systems tells the organisation which systems this node holds itself; nil sends nothing.
	Systems  *SystemsConfig
	Activity func(activity.Entry)
	Store    *identity.Store
	State    identity.State
	Registry *connector.Registry
	// Slots is the most tasks run at once.
	Slots int
	Info  *agentv2.AgentInfo
	Log   *slog.Logger
	// StateDir holds the heartbeat file.
	StateDir string
	// FieldClassesDir holds FieldClassesFile; empty means StateDir, and both empty keep what the
	// schemas say in memory only.
	FieldClassesDir string
	// SchemaEvery is how often a connection's schema is read at most, counting the reads of every
	// process that shares FieldClassesDir; 0 means once an hour for each Agent, whatever the others
	// read. A run that hands data to an AI tool leaves it 0, so a new field's class is known at once.
	// Below 0 no schema is read, for a run whose answer somebody waits for.
	SchemaEvery time.Duration
	// Secrets resolves a secret the agent holds under a name; nil holds none.
	Secrets func(name string) (string, bool)
	// Locks are the settings this node's owner locked: the control plane can tighten them but
	// never loosen them. The zero value locks nothing, so the org key is shared and
	// Surface tasks reveal what the control plane allows.
	Locks locks.Locks
	// Recorder records refused attempts to loosen a lock; nil records them in the log only.
	Recorder *locks.Recorder
	// Local is the envelope for the node's local key (local.Store.Key), which only RunLocal
	// resolves connection secrets with; nil when the node has none.
	Local *secrets.Envelope
	// LocalStore keeps the connections Local opens. A credential a target replaces during a
	// RunLocal run, such as a rotated refresh token, is saved into its connection there; nil
	// keeps it in memory only.
	LocalStore *local.Store
	// Changed, when set, is told of every change a local run made: the connection, the action
	// and its input. The index uses it to tell changes made through incentru apart.
	Changed func(conn *agentv2.Connection, action string, input []byte)
	// Masking is the node's own masking until the control plane sends its own; nil is the
	// default (level masked).
	Masking *agentv2.Masking
	// Summarizer writes the summaries of free text whose rule is summary: a model on this
	// machine. nil means none, and such text goes out as its placeholder.
	Summarizer masking.Summarizer
	// FieldModel, when set, is a local model that reads what fields hold from their names and
	// descriptions; nil means none.
	FieldModel FieldModel
	// History is the node's local copy of sealed run data; nil keeps none.
	History *history.Store
	// Rules, when set, says who may do what: RunLocal and its kin refuse a call that the rules in
	// force don't allow to the caller in its context (package rules).
	Rules *rules.Source
	// Admins is the node's trust in the administrators' keys, as saved in StateDir: its pin and
	// verified head. The zero value is unpinned.
	Admins roster.File
	// Updater moves the node to the release the control plane offers; nil never updates.
	Updater *update.Updater
	// Restart stops the agent so the base binary starts again, into a staged release. It is
	// called once the release is staged and running tasks finished.
	Restart func()
}

type key struct {
	id      string
	attempt uint32
}

type task struct {
	progress   atomic.Pointer[[]byte]
	parent     *task
	assign     *agentv2.Assign
	cancel     context.CancelFunc
	leaseUntil time.Time
	ttl        time.Duration
	result     *agentv2.Result
	local      bool           // run by RunLocal: secrets open with the local key, never the org key
	seal       bool           // report run data sealed under the current org key (Task.seal_run_data or Scope.sealed)
	keys       *keyring       // the org keys taken at assign, so a key withdrawn mid-task cannot leave the result unsealable
	rotated    rotatedSecrets // the connection secrets a stream task opened and those its target replaced
	sentAt     time.Time
	started    time.Time
	stop       string // why it was stopped, if it was
	// detail is the target's own text about a local task's failure, kept out of the failure
	// message so that RunLocalDetail can return it apart.
	detail string
	done   chan struct{}
	// parts, on a local run of an action that only reads, takes a long list in parts, as JSON.
	// streamed says the connector gave it that way, and then the result holds none of it.
	parts    func(part []byte) error
	streamed bool
}

type sentStatus struct {
	at    time.Time
	tasks []key
}

// Agent is a running agent.
type Agent struct {
	systems    systemsTracker // used only by the connected loop
	collected  collector
	files      fileRuns
	cfg        Config
	log        *slog.Logger
	instanceID string

	// rotMu guards lastRotated: per connection and field, the latest credential this process
	// sealed after a target replaced it, so a task that carried an older reference reports both.
	rotMu       sync.Mutex
	lastRotated map[string]rotatedRef

	mu       sync.Mutex
	state    identity.State
	tasks    map[key]*task
	draining bool
	stopping bool
	interval time.Duration
	slots    int
	seq      uint64
	statuses map[uint64]sentStatus
	out      chan *agentv2.AgentMessage // the current stream's writer; nil between streams
	// admitWait receives the control plane's AdmitResult for the setup key admitKeyID while Admit
	// waits for it; nil otherwise.
	admitWait  chan *agentv2.AdmitResult
	admitKeyID string
	reconnects uint64
	renewSent  time.Time
	wg         sync.WaitGroup
	// The org keys this node holds, once the control plane delivered its copies; nil while it
	// holds none.
	keys *keyring
	// pendingRecovery holds the recovery kit's copies of org keys, by key id, that the control
	// plane sent while this node holds none of them; RestoreOrgKey opens them with the kit the
	// owner types.
	pendingRecovery map[string]*agentv2.OrgKey
	// rotation is the key RotateOrgKey made to replace the current key, kept until the control
	// plane sends it back, so a repeated request sends the same key.
	rotation *pendingRotation
	// retireMu runs one RetireOrgKey at a time. It is taken before mu, never after it.
	retireMu sync.Mutex
	// What the agent may hand to a model; on (level masked) until the control plane says more.
	masking masking.Settings
	// classes are what each connection's connector and schema say its fields hold.
	classes *fieldClasses
	// The node's tags and whether it may hold the org key, from the latest Welcome.
	tags          []string
	mayHoldOrgKey bool

	// adminsMu guards admins and is taken before mu, never after it.
	adminsMu  sync.Mutex
	admins    adminState
	rules     rulesState
	oversight oversightState

	// imports throttles sending the owner's chosen imports; mu guards it.
	imports importTracker

	// heads tracks the reports of each record's head, by record name; mu guards it.
	heads map[string]*headTracker

	// conn is the current session's connection, for FetchRelease; nil between sessions.
	conn *grpc.ClientConn
}

// New returns an agent; Run starts it.
func New(cfg Config) *Agent {
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	if cfg.Recorder == nil {
		cfg.Recorder = locks.NewRecorder("", log)
	}
	a := &Agent{
		cfg: cfg, log: log, instanceID: hex.EncodeToString(id), state: cfg.State,
		tasks: map[key]*task{}, interval: defaultStatusInterval, slots: max(cfg.Slots, 1),
		statuses:    map[uint64]sentStatus{},
		admins:      adminState{file: cfg.Admins},
		lastRotated: map[string]rotatedRef{},
		collected:   collector{terms: oversight.NewSource(cfg.StateDir)},
	}
	dir := cfg.FieldClassesDir
	if dir == "" {
		dir = cfg.StateDir
	}
	a.classes = newFieldClasses(cfg.Registry, dir, log)
	a.classes.every = cfg.SchemaEvery
	if cfg.FieldModel != nil {
		a.classes.model = cfg.FieldModel
		a.classes.modelCtx, a.classes.cancelModel = context.WithCancel(context.Background())
		a.classes.asking = make(map[string]bool)
	}
	a.masking = a.maskingFrom(cfg.Masking)
	cfg.Recorder.SetSend(func(m *agentv2.LockRefused) bool {
		return a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_LockRefused{LockRefused: m}})
	})
	return a
}

// maskingFrom returns the control plane's masking settings, or the default ones when m is
// nil, with the classes each connection's connector and schema give its fields.
func (a *Agent) maskingFrom(m *agentv2.Masking) masking.Settings {
	s := masking.Default(a.cfg.Locks.MaskingFloor)
	if m != nil {
		s = masking.From(m, a.cfg.Locks.MaskingFloor)
	}
	s.Summarizer = a.cfg.Summarizer
	s.Schemas = a.classes
	return s
}

// closed is how a stream ended on purpose: the control plane's Close, or a new certificate.
type closed struct {
	reason agentv2.CloseReason
	msg    string
	wait   time.Duration
}

func (c *closed) Error() string { return fmt.Sprintf("closed (%s): %s", c.reason, c.msg) }

// Run holds a stream until ctx ends, reconnecting as the protocol says. When ctx ends it
// drains: running tasks get stopGrace to finish, and their Results a few seconds to land.
func (a *Agent) Run(ctx context.Context) error {
	streamCtx, stopStreams := context.WithCancel(context.Background())
	defer stopStreams()
	swept := make(chan struct{})
	go func() { defer close(swept); a.sweepFiles(streamCtx) }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.loop(streamCtx)
	}()
	<-ctx.Done()
	a.StopFieldClassification()
	a.log.Info("stopping: finishing running tasks", "grace", stopGrace)
	a.mu.Lock()
	a.stopping, a.draining = true, true
	a.mu.Unlock()
	a.sendStatus()
	a.waitTasks(stopGrace)
	a.stopAll("the node is stopping")
	a.waitTasks(5 * time.Second)
	a.waitAcks(5 * time.Second)
	stopStreams()
	<-done
	<-swept
	return nil
}

func (a *Agent) loop(ctx context.Context) {
	backoff := minBackoff
	for ctx.Err() == nil {
		welcomed, err := a.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if welcomed {
			backoff = minBackoff
		}
		wait := jitter(backoff)
		var c *closed
		if errors.As(err, &c) {
			a.log.Warn("InCentru Cloud closed the stream", "reason", c.reason.String(), "message", c.msg)
			if c.wait > 0 {
				wait = c.wait
			}
		} else if err != nil {
			a.log.Warn("stream ended", "error", err, "retry_in", wait.Round(time.Millisecond))
		}
		backoff = min(backoff*2, maxBackoff)
		a.mu.Lock()
		a.reconnects++
		a.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

var connectDesc = &grpc.StreamDesc{StreamName: "Connect", ServerStreams: true, ClientStreams: true}

// onWelcome applies a Welcome: its config, the node's tags (kept in the state when they change)
// and whether the node may hold the org key. A node that may no longer hold it drops the key.
func (a *Agent) onWelcome(w *agentv2.Welcome) {
	a.applyConfig(w.GetConfig())
	a.takeRecordHeads(w.GetRecordHeads())
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tags = w.GetTags()
	a.mayHoldOrgKey = w.GetMayHoldOrgKey()
	if !a.mayHoldKeyLocked() {
		a.dropOrgKeyLocked()
	}
	if slices.Equal(a.tags, a.state.Tags) {
		return
	}
	next := a.state
	next.Tags = a.tags
	if err := a.cfg.Store.Save(next); err != nil {
		a.log.Warn("saving the node's tags", "error", err)
		return
	}
	a.state = next
}

// MayHoldOrgKey reports the control plane's decision from the latest Welcome. It is false until
// the first Welcome arrives, and when the control plane does not say: deny by default.
func (a *Agent) MayHoldOrgKey() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.mayHoldOrgKey
}

// session holds one stream until it ends. It reports whether a Welcome arrived.
func (a *Agent) session(parent context.Context) (bool, error) {
	a.mu.Lock()
	state := a.state
	a.mu.Unlock()
	if state.Expired(time.Now()) {
		return false, &closed{reason: agentv2.CloseReason_CLOSE_REASON_IDENTITY_REJECTED,
			msg: "the certificate has expired: enrol this node again", wait: 5 * time.Minute}
	}
	host, _, err := net.SplitHostPort(state.StreamEndpoint)
	if err != nil {
		return false, fmt.Errorf("stream endpoint %q: %w", state.StreamEndpoint, err)
	}
	tlsConfig, err := state.StreamTLS(host)
	if err != nil {
		return false, err
	}
	creds := credentials.NewTLS(tlsConfig)
	conn, err := grpc.NewClient(state.StreamEndpoint, grpc.WithTransportCredentials(creds),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: 30 * time.Second, Timeout: 10 * time.Second}),
		// A task's scope carries the step outputs it refers to, which can exceed gRPC's 4 MiB default.
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(maxReceiveBytes)))
	if err != nil {
		return false, err
	}
	defer conn.Close()
	return a.connected(parent, state, conn)
}

func (a *Agent) connected(parent context.Context, state identity.State, conn *grpc.ClientConn) (bool, error) {

	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stream, err := conn.NewStream(ctx, connectDesc, "/incentru.agent.v2.AgentService/Connect")
	if err != nil {
		return false, err
	}
	hello := a.hello()
	reportSystems := slices.Contains(hello.Capabilities, "rules")
	if err := stream.SendMsg(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_Hello{Hello: hello}}); err != nil {
		return false, err
	}

	first := make(chan error, 1)
	var welcome agentv2.ControlMessage
	go func() { first <- stream.RecvMsg(&welcome) }()
	select {
	case err := <-first:
		if err != nil {
			return false, err
		}
	case <-time.After(welcomeTimeout):
		return false, errors.New("no Welcome within 30 s")
	}
	if c := welcome.GetClose(); c != nil {
		return false, a.onClose(c)
	}
	w := welcome.GetWelcome()
	if w == nil {
		return false, fmt.Errorf("the first message was %T, not Welcome", welcome.GetKind())
	}
	a.onWelcome(w)
	a.log.Info("connected", "endpoint", state.StreamEndpoint, "agent_id", state.AgentID,
		"tags", w.GetTags(), "may_hold_org_key", w.GetMayHoldOrgKey())
	if next := w.GetStreamEndpoint(); next != "" && next != state.StreamEndpoint {
		go a.adoptEndpoint(ctx, state.StreamEndpoint, next)
	}
	if state.Trying() {
		a.mu.Lock()
		a.state = a.state.Promote()
		err := a.cfg.Store.Save(a.state)
		a.mu.Unlock()
		if err != nil {
			return true, err
		}
		a.log.Info("now using the renewed certificate")
	}

	out := make(chan *agentv2.AgentMessage, 256)
	writeErr := make(chan error, 1)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-out:
				if err := stream.SendMsg(m); err != nil {
					writeErr <- err
					return
				}
			}
		}
	}()
	a.mu.Lock()
	a.out = out
	a.conn = conn
	a.statuses = map[uint64]sentStatus{}
	a.renewSent = time.Time{}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.out, a.conn = nil, nil
		a.mu.Unlock()
	}()

	a.sendStatus() // the first message after Welcome lists every task held
	address := "-"
	a.sendAIAddress(&address)
	a.resendResults(true)
	a.cfg.Recorder.Flush() // refusals recorded while there was no stream
	a.sendUpdateReport()
	a.maybeRenew(false)
	a.maybeSendImports(time.Now(), true)
	a.maybeSendRecordHeads(time.Now(), true)
	a.maybeSendSessionRecords(time.Now(), true)
	if reportSystems {
		a.maybeSendSystems(time.Now(), true)
	}

	readErr := make(chan error, 1)
	go func() {
		for {
			var m agentv2.ControlMessage
			if err := stream.RecvMsg(&m); err != nil {
				readErr <- err
				return
			}
			if err := a.handle(&m); err != nil {
				readErr <- err
				return
			}
		}
	}()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	lastStatus := time.Now()
	for {
		select {
		case err := <-readErr:
			return true, err
		case err := <-writeErr:
			return true, err
		case <-ctx.Done():
			return true, ctx.Err()
		case now := <-ticker.C:
			a.mu.Lock()
			interval := a.interval
			unacked := a.oldestUnacked()
			a.mu.Unlock()
			if !unacked.IsZero() && now.Sub(unacked) > 3*interval {
				return true, errors.New("a Status was not acknowledged within three intervals")
			}
			if now.Sub(lastStatus) >= interval {
				a.sendStatus()
				lastStatus = now
			}
			a.expireLeases(now)
			a.resendResults(false)
			a.maybeRenew(false)
			a.maybeSendImports(now, false)
			a.sendAIAddress(&address)
			a.maybeSendRecordHeads(now, false)
			a.maybeSendSessionRecords(now, false)
			if reportSystems {
				a.maybeSendSystems(now, false)
			}
		}
	}
}

func (a *Agent) hello() *agentv2.Hello {
	// org-key: the node can hold the org key. It is not declared when the owner locked
	// keys out (no-keys) or the node is tagged local. The control plane decides the rest, from the
	// tags the org grants keys to, and says so in Welcome (may_hold_org_key).
	a.mu.Lock()
	local := a.taggedLocalLocked()
	a.mu.Unlock()
	// values: the node resolves values and conditions itself, so the control plane may
	// send tasks in the unresolved form.
	// admin-keys: the node verifies the administrators' keys from its pin, so the
	// control plane sends it AdminKeys.
	// record-heads: the node reports the heads of its activity and lock refusal records.
	// chat-reach: in a chat's tool calls the node fills placeholders in only where Chat.reach_json
	// says their values may go, and marks the other calls refused.
	// text-summary: the node knows the masking rule summary, so the control plane may send it.
	// ai-changes: `incentru mcp` on this node applies AgentConfig.ai_changes, the organisation's
	// rule that changes AI tools make wait for an approver.
	// field-classes: the node applies Masking.classes, so the control plane may send them.
	// rules: the node takes Rules, the organisation's signed rules about who may do what, and keeps to them.
	capabilities := []string{"values", "admin-keys", "record-heads", "chat-reach", "text-summary", "masking-hints", "ai-changes", "field-classes", "rules", "ai-address"}
	if a.cfg.Locks.OrgKey != locks.OrgKeyNever && !local {
		// sealed-run-data: the node seals run data under the org key. The control
		// plane sets Task.seal_run_data only for nodes that declare it. org-key-recovery: the node
		// restores the org key from a recovery kit, so the control plane may send it
		// the kit's copy when no holder is connected. fingerprint: the node computes keyed
		// fingerprints of values under the org key. view: the node seals run data
		// again for an approved member's device. sealed-chat: the node opens a sealed
		// assistant chat, builds and masks its model request and seals the turn.
		// fingerprint-sealed-term: the node opens a run-search term sealed in the browser to it,
		// normalises it and fingerprints it. view-query: the node filters, sorts and
		// pages the rows of one large blob and seals only the page for the device.
		// view-chat: the node opens a sealed chat's message and turn blobs for the chat's owner
		// and seals them for the owner's device. intake: the node opens run inputs
		// sealed to it, applies the input contract and seals them again under the org key.
		// intake-cohort: intake mode cohort, a sealed cohort query's outputs as bulk rows.
		// sealed-message: a sealed chat's typed message arrives sealed to the node, and the tool
		// arguments named in parts.seal_args leave sealed under the org key.
		// intake-edit: the node takes intake mode edit, a directory edit checked against the
		// scopes and attributes the task allows.
		// admit: the node's operator can send AdmitNode (`incentru admit`), so the console may
		// offer admitting it.
		// sealed-poll-events: the node seals each Poll event under the org key when the control
		// plane asks, and opens such an event only through intake mode event.
		// org-key-rotation: the node keeps earlier org keys to open what names them, takes
		// RotateOrgKey and ShareOrgKey.key_id, and restores earlier keys from the recovery kit.
		// fingerprint-key-id: the node fingerprints under the org key a Fingerprint task names,
		// current or earlier.
		// org-key-retire: the node takes Reseal, which moves sealed data to the current org key,
		// and RetireOrgKey, which makes it forget an earlier key.
		// session-records: the node takes Oversight, sends SessionRecord to an organisation whose
		// administrators signed that it collects them, and runs View.sessions and OpenSession.
		capabilities = append(capabilities, "org-key", "sealed-run-data", "org-key-recovery", "fingerprint", "fingerprint-sealed-term", "fingerprint-key-id", "view", "view-query", "view-chat", "sealed-chat", "intake", "intake-cohort", "intake-edit", "sealed-message", "admit", "sealed-poll-events", "org-key-rotation", "org-key-retire", "task-file", "task-file-every", "session-records")
	}
	if a.cfg.Updater != nil {
		// self-update: the node takes UpdateOffer, downloads with FetchRelease and sends
		// UpdateReport.
		capabilities = append(capabilities, "self-update")
	}
	return &agentv2.Hello{
		Revision:     Revision,
		Agent:        a.cfg.Info,
		InstanceId:   a.instanceID,
		Connectors:   a.cfg.Registry.Declared(),
		Capabilities: capabilities,
		Transforms:   values.TransformNames(),
		Slots:        []*agentv2.Slots{{SlotClass: "default", Count: uint32(a.slots)}},
		Resources:    &agentv2.Resources{CpuCount: uint32(runtime.NumCPU())},
		Locks:        a.cfg.Locks.Proto(),
		AdminKeys:    a.AdminKeysStatus(),
		Rules:        a.RulesStatus(),
		Oversight:    a.OversightStatus(),
	}
}

// adoptEndpoint takes the stream address the control plane gives (the agent hostname moved), for
// the next connection, once a TLS handshake to it succeeds with this agent's certificate and the
// roots it holds. Until then, and if it never does, the address in use is kept.
func (a *Agent) adoptEndpoint(ctx context.Context, from, to string) {
	a.mu.Lock()
	state := a.state
	a.mu.Unlock()
	cfg, err := state.StreamTLS("")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := identity.Reaches(ctx, to, cfg); err != nil {
		a.log.Warn("keeping the stream address: the one InCentru Cloud gives cannot be reached",
			"address", to, "error", err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.StreamEndpoint != from {
		return // changed meanwhile
	}
	next := a.state
	next.StreamEndpoint = to
	if err := a.cfg.Store.Save(next); err != nil {
		a.log.Error("saving the new stream address", "error", err)
		return
	}
	a.state = next
	a.log.Info("the stream address changes, from the next connection", "from", from, "to", to)
}

func (a *Agent) applyConfig(c *agentv2.AgentConfig) {
	if c == nil {
		return
	}
	var over []string
	defer func() { // outside the lock: recording sends to the control plane
		if len(over) > 0 {
			a.cfg.Recorder.Record(locks.Refusal{Lock: locks.MaskingFloor,
				What: "masking looser than " + a.cfg.Locks.MaskingFloor + ": " + strings.Join(over, ", ")})
		}
	}()
	a.mu.Lock()
	defer a.mu.Unlock()
	if ms := c.GetStatusIntervalMs(); ms > 0 {
		a.interval = min(time.Duration(ms)*time.Millisecond, maxStatusInterval)
	}
	for _, s := range c.GetSlots() {
		if s.GetSlotClass() == "default" && s.GetCount() > 0 {
			a.slots = min(int(s.GetCount()), max(a.cfg.Slots, 1))
		}
	}
	if m := c.GetMasking(); m != nil {
		a.masking = a.maskingFrom(m)
		over = a.masking.Loosened()
		if a.cfg.StateDir != "" {
			if err := saveMaskingInForce(a.cfg.StateDir, m); err != nil {
				a.log.Warn("saving the masking in force", "error", err)
			}
		}
	}
	if r := c.GetAiChanges(); r != nil && a.cfg.StateDir != "" {
		if err := saveAIChangesInForce(a.cfg.StateDir, r); err != nil {
			a.log.Warn("saving the organisation's rule for AI changes", "error", err)
		}
	}
}

// send queues m on the current stream. It reports false when there is none.
func (a *Agent) send(m *agentv2.AgentMessage) bool {
	a.mu.Lock()
	out := a.out
	a.mu.Unlock()
	if out == nil {
		return false
	}
	select {
	case out <- m:
		return true
	default:
		return false
	}
}

func (a *Agent) sendStatus() {
	a.mu.Lock()
	if a.out == nil {
		a.mu.Unlock()
		return
	}
	a.seq++
	st := &agentv2.Status{Seq: a.seq, State: agentv2.AgentState_AGENT_STATE_ACTIVE, Reconnects: a.reconnects}
	if a.draining {
		st.State = agentv2.AgentState_AGENT_STATE_DRAINING
	}
	free := a.slots - a.active()
	if a.draining || free < 0 {
		free = 0
	}
	st.FreeSlots = []*agentv2.Slots{{SlotClass: "default", Count: uint32(free)}}
	var listed []key
	for k, t := range a.tasks {
		state := agentv2.TaskState_TASK_STATE_RUNNING
		if t.result != nil {
			state = agentv2.TaskState_TASK_STATE_FINISHED
		}
		held := &agentv2.HeldTask{TaskId: k.id, Attempt: k.attempt, State: state}
		if p := t.progress.Load(); p != nil && t.result == nil {
			held.ProgressJson = *p
		}
		st.Tasks = append(st.Tasks, held)
		listed = append(listed, k)
	}
	a.statuses[a.seq] = sentStatus{at: time.Now(), tasks: listed}
	a.mu.Unlock()
	a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_Status{Status: st}})
}

// active counts the tasks that occupy a slot. The caller holds a.mu.
func (a *Agent) active() int {
	n := 0
	for _, t := range a.tasks {
		if t.result == nil {
			n++
		}
	}
	return n
}

// oldestUnacked returns when the oldest unacknowledged Status was sent. The caller holds a.mu.
func (a *Agent) oldestUnacked() time.Time {
	var oldest time.Time
	for _, s := range a.statuses {
		if oldest.IsZero() || s.at.Before(oldest) {
			oldest = s.at
		}
	}
	return oldest
}

func (a *Agent) handle(m *agentv2.ControlMessage) error {
	switch k := m.GetKind().(type) {
	case *agentv2.ControlMessage_Assign:
		a.onAssign(k.Assign)
	case *agentv2.ControlMessage_Cancel:
		a.stop(key{k.Cancel.GetTaskId(), k.Cancel.GetAttempt()}, "cancelled by InCentru Cloud")
	case *agentv2.ControlMessage_StatusAck:
		a.onStatusAck(k.StatusAck)
	case *agentv2.ControlMessage_ResultAck:
		a.mu.Lock()
		kk := key{k.ResultAck.GetTaskId(), k.ResultAck.GetAttempt()}
		if t, ok := a.tasks[kk]; ok && t.result != nil {
			delete(a.tasks, kk)
		}
		a.mu.Unlock()
	case *agentv2.ControlMessage_Config:
		a.applyConfig(k.Config)
	case *agentv2.ControlMessage_Drain:
		a.onDrain(time.Duration(k.Drain.GetDeadlineMs()) * time.Millisecond)
	case *agentv2.ControlMessage_Resume:
		a.mu.Lock()
		if !a.stopping {
			a.draining = false
		}
		a.mu.Unlock()
		a.log.Info("resumed")
		a.sendStatus()
	case *agentv2.ControlMessage_Certificate:
		return a.onCertificate(k.Certificate)
	case *agentv2.ControlMessage_RenewCertificate:
		a.maybeRenew(true)
	case *agentv2.ControlMessage_Close:
		return a.onClose(k.Close)
	case *agentv2.ControlMessage_Welcome:
		a.onWelcome(k.Welcome)
		a.maybeSendImports(time.Now(), true)
		a.maybeSendRecordHeads(time.Now(), true)
		a.maybeSendSessionRecords(time.Now(), true)
	case *agentv2.ControlMessage_OrgKey:
		a.onOrgKey(k.OrgKey)
	case *agentv2.ControlMessage_CreateOrgKey:
		a.onCreateOrgKey()
	case *agentv2.ControlMessage_ShareOrgKey:
		a.onShareOrgKey(k.ShareOrgKey)
	case *agentv2.ControlMessage_RotateOrgKey:
		a.onRotateOrgKey(k.RotateOrgKey)
	case *agentv2.ControlMessage_RetireOrgKey:
		// Moving the run history can take a while; retirements run one at a time.
		go a.onRetireOrgKey(k.RetireOrgKey)
	case *agentv2.ControlMessage_AdminKeys:
		a.onAdminKeys(k.AdminKeys)
	case *agentv2.ControlMessage_Rules:
		a.onRules(k.Rules)
	case *agentv2.ControlMessage_SignIn:
		a.onSignIn(k.SignIn)
	case *agentv2.ControlMessage_Oversight:
		a.onOversight(k.Oversight)
	case *agentv2.ControlMessage_SessionRecordAck:
		a.onSessionRecordAck(k.SessionRecordAck)
	case *agentv2.ControlMessage_ImportResult:
		a.onImportResult(k.ImportResult)
	case *agentv2.ControlMessage_UpdateOffer:
		if a.cfg.Updater != nil {
			go a.onUpdateOffer(k.UpdateOffer)
		}
	case *agentv2.ControlMessage_AdmitResult:
		a.onAdmitResult(k.AdmitResult)
	}
	return nil
}

func (a *Agent) onStatusAck(ack *agentv2.StatusAck) {
	a.mu.Lock()
	sent, ok := a.statuses[ack.GetSeq()]
	if !ok {
		a.mu.Unlock()
		return
	}
	for seq := range a.statuses {
		if seq <= ack.GetSeq() {
			delete(a.statuses, seq)
		}
	}
	dropped := map[key]bool{}
	for _, h := range ack.GetNotHeld() {
		dropped[key{h.GetTaskId(), h.GetAttempt()}] = true
	}
	for _, k := range sent.tasks {
		if t, ok := a.tasks[k]; ok && !dropped[k] {
			if until := sent.at.Add(t.ttl); until.After(t.leaseUntil) {
				t.leaseUntil = until
			}
		}
	}
	a.mu.Unlock()
	for k := range dropped {
		a.stop(k, "InCentru Cloud no longer holds it for this node")
	}
	a.heartbeat()
}

func (a *Agent) onDrain(deadline time.Duration) {
	a.mu.Lock()
	a.draining = true
	a.mu.Unlock()
	a.log.Info("draining", "deadline", deadline)
	a.sendStatus()
	go func() {
		time.Sleep(deadline)
		a.mu.Lock()
		still := a.draining
		a.mu.Unlock()
		if still {
			a.stopAll("the drain deadline passed")
		}
	}()
}

func (a *Agent) onClose(c *agentv2.Close) error {
	wait := time.Duration(c.GetRetryAfterMs()) * time.Millisecond
	switch c.GetReason() {
	case agentv2.CloseReason_CLOSE_REASON_IDENTITY_REJECTED, agentv2.CloseReason_CLOSE_REASON_UNREGISTERED:
		a.mu.Lock()
		trying := a.state.Trying()
		if trying {
			a.state = a.state.Discard()
			_ = a.cfg.Store.Save(a.state)
		}
		a.mu.Unlock()
		if !trying {
			a.stopAll("InCentru Cloud does not accept this node's identity")
			wait = max(wait, 5*time.Minute)
		}
	case agentv2.CloseReason_CLOSE_REASON_UNSUPPORTED_VERSION:
		wait = max(wait, time.Minute)
	}
	return &closed{reason: c.GetReason(), msg: c.GetMessage(), wait: wait}
}

// maybeRenew sends a CertificateRequest when renewal is due or asked for: on every new stream
// (renewSent is reset then), when asked, and once an hour, never more than once a minute.
func (a *Agent) maybeRenew(asked bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if a.state.Trying() || (a.state.Next == nil && !asked && !a.state.RenewalDue(now)) {
		return
	}
	since := now.Sub(a.renewSent)
	if !a.renewSent.IsZero() && (since < time.Minute || (!asked && since < time.Hour)) {
		return
	}
	if a.state.Next == nil {
		next, err := a.state.BeginRenewal()
		if err == nil {
			err = a.cfg.Store.Save(next)
		}
		if err != nil {
			a.log.Error("certificate renewal", "error", err)
			return
		}
		a.state = next
	}
	if a.out == nil {
		return
	}
	select {
	case a.out <- &agentv2.AgentMessage{Kind: &agentv2.AgentMessage_CertificateRequest{
		CertificateRequest: &agentv2.CertificateRequest{Csr: a.state.Next.CSR}}}:
		a.renewSent = now
		a.log.Info("asked for a renewed certificate")
	default:
	}
}

func (a *Agent) onCertificate(c *agentv2.Certificate) error {
	a.mu.Lock()
	next, err := a.state.AcceptCertificate(c.GetCertificateChain(), time.Now())
	if err == nil {
		err = a.cfg.Store.Save(next)
	}
	if err == nil {
		a.state = next
	}
	a.mu.Unlock()
	if errors.Is(err, identity.ErrOtherKey) {
		return nil
	}
	if err != nil {
		a.log.Error("the renewed certificate was not accepted", "error", err)
		return nil
	}
	a.log.Info("received a renewed certificate; reconnecting with it")
	return &closed{reason: agentv2.CloseReason_CLOSE_REASON_RESTARTING, msg: "reconnecting with the renewed certificate", wait: time.Millisecond}
}

func (a *Agent) heartbeat() { writeHeartbeat(a.cfg.StateDir, "") }

// writeHeartbeat writes HealthFile in dir: prefix, then the time.
func writeHeartbeat(dir, prefix string) {
	if dir == "" {
		return
	}
	path := filepath.Join(dir, HealthFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(prefix+time.Now().UTC().Format(time.RFC3339)), 0o600); err == nil {
		_ = os.Rename(tmp, path)
	}
}

func (a *Agent) waitTasks(limit time.Duration) {
	done := make(chan struct{})
	go func() { a.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

func (a *Agent) waitAcks(limit time.Duration) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		n := len(a.tasks)
		a.mu.Unlock()
		if n == 0 {
			return
		}
		a.resendResults(true)
		time.Sleep(200 * time.Millisecond)
	}
}

func jitter(d time.Duration) time.Duration {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(d)))
	if err != nil {
		return d
	}
	return d/2 + time.Duration(n.Int64())
}
