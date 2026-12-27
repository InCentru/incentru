// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package locks holds the settings a node's owner fixes on the machine: in a lock file, with
// install flags or environment variables, or added by the setup key the node enrolled with. The
// control plane can tighten them but never loosen them. Every source merges stricter-wins, so no
// source can remove a lock another one set.
package locks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/named"

	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// DefaultFile is where the owner's lock file lives unless --locks-file or INCENTRU_LOCKS_FILE
// says otherwise. It is root-owned, so the agent's own user cannot change it.
const DefaultFile = "/etc/incentru/locks.json"

// The org_key lock's values, from loosest to strictest.
const (
	OrgKeyShare = ""      // the node holds the org key and may wrap it for other nodes
	OrgKeyHold  = "hold"  // it holds the key but never wraps it for others
	OrgKeyNever = "never" // it never holds the key
)

// The run_data lock's values, from loosest to strictest.
const (
	RunDataClear      = ""            // run steps may report their data in clear
	RunDataSealedOnly = "sealed_only" // run steps report their data only sealed under the org key
)

// The names of the locks, as NodeLocks names its fields; LockRefused.lock carries one.
const (
	MaskingFloor     = "masking_floor"
	PublicEgressOnly = "public_egress_only"
	EgressAllow      = "egress_allow"
	OrgKey           = "org_key"
	Connectors       = "connectors"
	ReadOnly         = "read_only"
	NoSecretExposure = "no_secret_exposure"
	NoReveal         = "no_reveal"
	ApproveUpdates   = "approve_updates"
	ApproveChanges   = "approve_changes"
	PinnedVersion    = "pinned_version"
	RunData          = "run_data"
)

// Locks is a set of locks. The zero value locks nothing.
type Locks struct {
	MaskingFloor string `json:"masking_floor,omitempty"`
	Egress       Egress `json:"egress,omitzero"`
	OrgKey       string `json:"org_key,omitempty"`
	// Connectors, when not nil, are the only connectors the node runs; an empty list runs none.
	Connectors       *[]string `json:"connectors,omitempty"`
	ReadOnly         bool      `json:"read_only,omitempty"`
	NoSecretExposure bool      `json:"no_secret_exposure,omitempty"`
	// NoReveal: the node keeps no copy of the values behind an AI session's placeholders, and its
	// Client shows none.
	NoReveal       bool `json:"no_reveal,omitempty"`
	ApproveUpdates bool `json:"approve_updates,omitempty"`
	// ApproveChanges holds every change an AI tool asks for through incentru mcp until a person approves it in the Client.
	ApproveChanges bool   `json:"approve_changes,omitempty"`
	PinnedVersion  string `json:"pinned_version,omitempty"`
	// RunData: with sealed_only, the node runs a workflow step or a trigger poll only when the
	// control plane asks for its data sealed under the org key, so that data never reaches the
	// control plane in clear.
	RunData string `json:"run_data,omitempty"`
}

// Egress locks where actions may connect.
type Egress struct {
	PublicOnly bool `json:"public_only,omitempty"`
	// Allow, when set, lists the only hosts actions reach: exact host names, *.suffix names, IPs
	// or CIDRs.
	Allow []string `json:"allow,omitempty"`
}

var orgKeyOrder = map[string]int{OrgKeyShare: 0, OrgKeyHold: 1, OrgKeyNever: 2}

var runDataOrder = map[string]int{RunDataClear: 0, RunDataSealedOnly: 1}

// Masking levels, strictest first.
var levelOrder = map[string]int{masking.Layout: 0, masking.Masked: 1, masking.Real: 2}

// Parse reads a lock file's JSON. It is strict: an unknown key or a bad value is an error, since
// a lock this build does not understand must never be silently dropped.
func Parse(raw []byte) (Locks, error) {
	var l Locks
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&l); err != nil {
		return Locks{}, fmt.Errorf("the locks are not valid: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Locks{}, errors.New("the locks are not valid: there is more than one JSON object")
	}
	if err := l.normalise(); err != nil {
		return Locks{}, fmt.Errorf("the locks are not valid: %w", err)
	}
	return l, nil
}

func (l *Locks) normalise() error {
	l.MaskingFloor = strings.ToLower(strings.TrimSpace(l.MaskingFloor))
	if l.MaskingFloor != "" && !masking.ValidLevel(l.MaskingFloor) {
		return fmt.Errorf("masking_floor must be layout, masked or real, not %q", l.MaskingFloor)
	}
	l.OrgKey = strings.ToLower(strings.TrimSpace(l.OrgKey))
	if l.OrgKey == "share" {
		l.OrgKey = OrgKeyShare
	}
	if _, ok := orgKeyOrder[l.OrgKey]; !ok {
		return fmt.Errorf("org_key must be share, hold or never, not %q", l.OrgKey)
	}
	l.RunData = strings.ToLower(strings.TrimSpace(l.RunData))
	if l.RunData == "clear" {
		l.RunData = RunDataClear
	}
	if _, ok := runDataOrder[l.RunData]; !ok {
		return fmt.Errorf("run_data must be clear or sealed_only, not %q", l.RunData)
	}
	if l.Egress.Allow != nil {
		if len(l.Egress.Allow) == 0 {
			return errors.New("egress.allow lists no host; leave it out to set no allowlist")
		}
		allow := make([]string, 0, len(l.Egress.Allow))
		for _, e := range l.Egress.Allow {
			e = strings.ToLower(strings.TrimSpace(e))
			if err := validEntry(e); err != nil {
				return err
			}
			if !slices.Contains(allow, e) {
				allow = append(allow, e)
			}
		}
		l.Egress.Allow = allow
	}
	if l.Connectors != nil {
		keys := make([]string, 0, len(*l.Connectors))
		for _, k := range *l.Connectors {
			k = strings.TrimSpace(k)
			if k == "" {
				return errors.New("connectors lists an empty key")
			}
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		l.Connectors = &keys
	}
	l.PinnedVersion = strings.TrimPrefix(strings.TrimSpace(l.PinnedVersion), "v")
	return nil
}

// validEntry accepts an egress allowlist entry: a host name, *.suffix, an IP or a CIDR.
func validEntry(e string) error {
	if e == "" {
		return errors.New("egress.allow lists an empty entry")
	}
	if strings.Contains(e, "/") {
		if _, err := netip.ParsePrefix(e); err != nil {
			return fmt.Errorf("egress.allow: %q is not a CIDR", e)
		}
		return nil
	}
	if _, err := netip.ParseAddr(e); err == nil {
		return nil
	}
	name := strings.TrimPrefix(e, "*.")
	if name == "" || strings.ContainsAny(name, "*:/ ") || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") {
		return fmt.Errorf("egress.allow: %q is not a host name, *.suffix, IP or CIDR", e)
	}
	return nil
}

// Load reads the lock file at path. A missing file means no locks unless required, when the
// owner named the file and it must exist.
func Load(path string, required bool) (Locks, error) { return load(os.ReadFile, path, required) }

// LoadNamed is Load for a lock file somebody named on the command line or in the environment.
func LoadNamed(path string, required bool) (Locks, error) {
	return load(named.ReadFile, path, required)
}

func load(read func(string) ([]byte, error), path string, required bool) (Locks, error) {
	raw, err := read(path)
	if errors.Is(err, os.ErrNotExist) && !required {
		return Locks{}, nil
	}
	if err != nil {
		return Locks{}, fmt.Errorf("the lock file cannot be read: %w", err)
	}
	l, err := Parse(raw)
	if err != nil {
		return Locks{}, fmt.Errorf("%s: %w", path, err)
	}
	return l, nil
}

// FromEnv maps the environment variables that locked settings before the lock file existed.
func FromEnv(getenv func(string) string) (Locks, error) {
	var l Locks
	if getenv("INCENTRU_PUBLIC_EGRESS_ONLY") == "true" {
		l.Egress.PublicOnly = true
	}
	if getenv("INCENTRU_ALLOW_SURFACE") == "false" {
		l.NoSecretExposure = true
	}
	if getenv("INCENTRU_SHARE_ORG_KEY") == "false" {
		l.OrgKey = OrgKeyHold
	}
	if getenv("INCENTRU_APPROVE_CHANGES") == "true" {
		l.ApproveChanges = true
	}
	if floor := strings.ToLower(strings.TrimSpace(getenv("INCENTRU_MASKING_FLOOR"))); floor != "" {
		if !masking.ValidLevel(floor) {
			return Locks{}, fmt.Errorf("INCENTRU_MASKING_FLOOR must be layout, masked or real, not %q", floor)
		}
		l.MaskingFloor = floor
	}
	return l, nil
}

// ForSetupKey checks locks a setup key carries. One key serves many nodes, so it may not carry
// an egress allowlist or a pinned version: those belong to each machine's owner.
func (l Locks) ForSetupKey() error {
	if l.Egress.Allow != nil {
		return errors.New("a setup key cannot carry egress.allow")
	}
	if l.PinnedVersion != "" {
		return errors.New("a setup key cannot carry pinned_version")
	}
	return nil
}

// Merge returns the stricter of l and o on every lock.
func (l Locks) Merge(o Locks) Locks {
	out := l
	if o.MaskingFloor != "" && (out.MaskingFloor == "" || levelOrder[o.MaskingFloor] < levelOrder[out.MaskingFloor]) {
		out.MaskingFloor = o.MaskingFloor
	}
	out.Egress.PublicOnly = l.Egress.PublicOnly || o.Egress.PublicOnly
	out.Egress.Allow = intersect(l.Egress.Allow, o.Egress.Allow)
	if orgKeyOrder[o.OrgKey] > orgKeyOrder[out.OrgKey] {
		out.OrgKey = o.OrgKey
	}
	if runDataOrder[o.RunData] > runDataOrder[out.RunData] {
		out.RunData = o.RunData
	}
	if l.Connectors != nil || o.Connectors != nil {
		var keys []string
		switch {
		case l.Connectors == nil:
			keys = slices.Clone(*o.Connectors)
		case o.Connectors == nil:
			keys = slices.Clone(*l.Connectors)
		default:
			keys = []string{}
			for _, k := range *l.Connectors {
				if slices.Contains(*o.Connectors, k) {
					keys = append(keys, k)
				}
			}
		}
		out.Connectors = &keys
	}
	out.ReadOnly = l.ReadOnly || o.ReadOnly
	out.NoSecretExposure = l.NoSecretExposure || o.NoSecretExposure
	out.NoReveal = l.NoReveal || o.NoReveal
	out.ApproveUpdates = l.ApproveUpdates || o.ApproveUpdates
	out.ApproveChanges = l.ApproveChanges || o.ApproveChanges
	if out.PinnedVersion == "" {
		out.PinnedVersion = o.PinnedVersion
	}
	return out
}

// intersect keeps the entries both lists allow; nil means no list.
func intersect(a, b []string) []string {
	switch {
	case a == nil:
		return slices.Clone(b)
	case b == nil:
		return slices.Clone(a)
	}
	out := []string{}
	for _, e := range a {
		if slices.Contains(b, e) {
			out = append(out, e)
		}
	}
	return out
}

// Empty reports whether l locks nothing.
func (l Locks) Empty() bool {
	return l.MaskingFloor == "" && !l.Egress.PublicOnly && l.Egress.Allow == nil && l.OrgKey == "" &&
		l.Connectors == nil && !l.ReadOnly && !l.NoSecretExposure && !l.NoReveal && !l.ApproveUpdates && !l.ApproveChanges && l.PinnedVersion == "" &&
		l.RunData == ""
}

// OrgKeyAtLeast reports whether the org_key lock is level or stricter.
func (l Locks) OrgKeyAtLeast(level string) bool { return orgKeyOrder[l.OrgKey] >= orgKeyOrder[level] }

// SealedOnly reports whether run steps must seal their data.
func (l Locks) SealedOnly() bool { return l.RunData == RunDataSealedOnly }

// AllowsConnector reports whether the connectors lock lets the node run key.
func (l Locks) AllowsConnector(key string) bool {
	return l.Connectors == nil || slices.Contains(*l.Connectors, key)
}

// Proto is the locks as Hello reports them.
func (l Locks) Proto() *agentv2.NodeLocks {
	if l.Empty() {
		return nil
	}
	p := &agentv2.NodeLocks{
		MaskingFloor: l.MaskingFloor, PublicEgressOnly: l.Egress.PublicOnly, EgressAllow: l.Egress.Allow,
		OrgKey: l.OrgKey, ReadOnly: l.ReadOnly, NoSecretExposure: l.NoSecretExposure,
		NoReveal:       l.NoReveal,
		ApproveUpdates: l.ApproveUpdates, ApproveChanges: l.ApproveChanges, PinnedVersion: l.PinnedVersion, RunData: l.RunData,
	}
	if l.Connectors != nil {
		p.Connectors = &agentv2.ConnectorLock{Keys: *l.Connectors}
	}
	return p
}

// Summary is the locks on one line, for logs and `status`.
func (l Locks) Summary() string {
	if l.Empty() {
		return "none"
	}
	var parts []string
	add := func(s string) { parts = append(parts, s) }
	if l.MaskingFloor != "" {
		add("masking_floor=" + l.MaskingFloor)
	}
	if l.Egress.PublicOnly {
		add("public_egress_only")
	}
	if l.Egress.Allow != nil {
		add("egress_allow=" + strings.Join(l.Egress.Allow, ","))
	}
	if l.OrgKey != "" {
		add("org_key=" + l.OrgKey)
	}
	if l.Connectors != nil {
		add("connectors=" + strings.Join(*l.Connectors, ","))
	}
	if l.ReadOnly {
		add("read_only")
	}
	if l.NoSecretExposure {
		add("no_secret_exposure")
	}
	if l.NoReveal {
		add("no_reveal")
	}
	if l.ApproveUpdates {
		add("approve_updates")
	}
	if l.ApproveChanges {
		add("approve_changes")
	}
	if l.PinnedVersion != "" {
		add("pinned_version=" + l.PinnedVersion)
	}
	if l.RunData != "" {
		add("run_data=" + l.RunData)
	}
	return strings.Join(parts, " ")
}

// The control plane's names for the locks a setup key adds.
const (
	NameNoKeys           = "no-keys"
	NameReadOnly         = "read-only"
	NameNoSecretExposure = "no-secret-exposure"
	NameApprovedUpdates  = "approved-updates"
	NameApproveChanges   = "approve-changes"
	NameSealedOnly       = "sealed-only"
)

// FromNames turns the control plane's lock names into locks. Names it does not know come back in
// unknown: the node cannot enforce them, so the caller logs and ignores them.
func FromNames(names []string) (l Locks, unknown []string) {
	for _, n := range names {
		switch n {
		case NameNoKeys:
			l.OrgKey = OrgKeyNever
		case NameReadOnly:
			l.ReadOnly = true
		case NameNoSecretExposure:
			l.NoSecretExposure = true
		case NameApprovedUpdates:
			l.ApproveUpdates = true
		case NameApproveChanges:
			l.ApproveChanges = true
		case NameSealedOnly:
			l.RunData = RunDataSealedOnly
		default:
			unknown = append(unknown, n)
		}
	}
	return l, unknown
}

// AddedFile holds the locks setup keys added, in the state directory.
const AddedFile = "setup-key-locks.json"

// InForceFile is the merged locks the running agent holds, for `status`.
const InForceFile = "locks-in-force.json"

// LoadAdded reads the locks setup keys added; none when the file is missing.
func LoadAdded(stateDir string) (Locks, error) {
	l, err := Load(filepath.Join(stateDir, AddedFile), false)
	if err != nil {
		return Locks{}, fmt.Errorf("the setup key's locks: %w", err)
	}
	return l, nil
}

// SaveAdded merges l into the locks setup keys added before, so a later key never removes one.
func SaveAdded(stateDir string, l Locks) error {
	had, err := LoadAdded(stateDir)
	if err != nil {
		return err
	}
	return write(filepath.Join(stateDir, AddedFile), had.Merge(l))
}

// UserFile holds the locks the machine's user added for themselves, in the state directory. They
// are merged like the others, so they only ever make the node stricter.
const UserFile = "user-locks.json"

// ForUser checks locks the user adds for themselves. The masking floor and reveals have
// settings of their own, and a pinned version would stop this build, so those are the
// machine's administrator's alone.
func (l Locks) ForUser() error {
	switch {
	case l.MaskingFloor != "":
		return errors.New("masking_floor is set by the machine's administrator; choose the masking level instead")
	case l.NoReveal:
		return errors.New("no_reveal is set by the machine's administrator; set how long AI sessions are kept instead")
	case l.PinnedVersion != "":
		return errors.New("pinned_version is set by the machine's administrator")
	}
	return nil
}

// UserDefaults are the user's own locks until they choose their own: every change an AI tool
// asks for waits for their approval in the Client.
var UserDefaults = Locks{ApproveChanges: true}

// LoadUser reads the locks the user added, or UserDefaults when they never chose any.
func LoadUser(stateDir string) (Locks, error) {
	path := filepath.Join(stateDir, UserFile)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return UserDefaults, nil
	}
	l, err := Load(path, false)
	if err != nil {
		return Locks{}, fmt.Errorf("your own locks: %w", err)
	}
	if err := l.ForUser(); err != nil {
		return Locks{}, fmt.Errorf("your own locks: %w", err)
	}
	return l, nil
}

// SaveUser replaces the locks the user added. The file stays even with none, so a choice to
// turn every lock off is kept rather than replaced by UserDefaults.
func SaveUser(stateDir string, l Locks) error {
	if err := l.ForUser(); err != nil {
		return err
	}
	return write(filepath.Join(stateDir, UserFile), l)
}

// SaveInForce writes the locks the agent runs with, for `status` to print.
func SaveInForce(stateDir string, l Locks) error {
	return write(filepath.Join(stateDir, InForceFile), l)
}

func write(path string, l Locks) error {
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	// Each writer has a temporary file of its own, so `incentru up` and an `incentru mcp` that
	// write the same file at once never rename each other's.
	return fileutil.WriteAtomic(filepath.Dir(path), filepath.Base(path), append(raw, '\n'), 0o600)
}
