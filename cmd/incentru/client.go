// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/version"
)

// runClient serves the InCentru Client, a local dashboard, on 127.0.0.1 until ctx is done.
func runClient(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("client", stderr)
	port := l.flags.Int("port", 0, "the port on 127.0.0.1 to listen on (default: a free one)")
	noBrowser := l.flags.Bool("no-browser", false, "print the link without opening a browser")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "client takes options only, not %q", positional[0])
	}
	if *port < 0 || *port > 65535 {
		return complain(stderr, 2, "--port must be between 0 and 65535")
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	ops := &nodeOps{
		directory: stateDir(*l.dir, getenv), locksFile: *l.locksFile,
		explicitDir: *l.dir != "" || getenv("INCENTRU_STATE_DIR") != "", getenv: getenv, log: log,
	}
	s, err := client.Start(client.Config{Ops: ops, Port: *port, Log: log})
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "InCentru Client: %s\n", s.URL())
	fmt.Fprintln(stdout, "The link works once, within 10 minutes. Stop the Client with Ctrl-C.")
	if !*noBrowser {
		if err := client.OpenBrowser(s.URL(), getenv); err != nil {
			fmt.Fprintf(stdout, "Open the link in a browser on this machine (%v).\n", err)
		}
	}
	if err := s.Serve(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return complain(stderr, 1, "%v", err)
	}
	return 0
}

// nodeOps are the Client's operations on this node, through the same code as the CLI commands.
type nodeOps struct {
	directory, locksFile string
	explicitDir          bool // the state directory was chosen, by flag or INCENTRU_STATE_DIR
	getenv               func(string) string
	log                  *slog.Logger
}

func (o *nodeOps) open() (*local.Store, local.Data, error) {
	store, err := local.Open(o.directory)
	if err != nil {
		return nil, local.Data{}, err
	}
	data, err := store.Load()
	return store, data, err
}

func (o *nodeOps) identity() (identity.State, error) {
	store, err := identity.Open(o.directory)
	if err != nil {
		return identity.State{}, err
	}
	state, err := store.Load()
	if errors.Is(err, identity.ErrNone) {
		err = nil
	}
	return state, err
}

func (o *nodeOps) Overview(ctx context.Context) (client.Overview, error) {
	_, data, err := o.open()
	if err != nil {
		return client.Overview{}, err
	}
	state, err := o.identity()
	if err != nil {
		return client.Overview{}, err
	}
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return client.Overview{}, err
	}
	v := client.Overview{
		Version: version.Version, StateDir: o.directory, Enrolled: state.Enrolled(),
		Connections: len(data.Connections), Masking: maskingSummary(data.Settings.Masking),
		MaskingFloor: inForce.MaskingFloor, Locks: inForce.Summary(), AgentName: state.Name,
	}
	if v.Enrolled {
		v.OrgID, v.AgentID, v.ControlPlane = state.OrgID, state.AgentID, state.URL
		ic, err := loadImportContext(o.directory)
		if err != nil {
			return client.Overview{}, err
		}
		_, _, v.ImportsUndecided = ic.counts(data)
		v.ImportDefault, v.ImportBlocked = state.ImportDefault, ic.blocked(inForce)
	}
	return v, nil
}

func (o *nodeOps) Connectors(ctx context.Context) ([]client.ConnectorInfo, error) {
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return nil, err
	}
	var out []client.ConnectorInfo
	for _, d := range registry.Declared() {
		c, ok := registry.Get(d.GetKey())
		if !ok {
			continue
		}
		m := c.Manifest()
		info := client.ConnectorInfo{Key: m.Key, Version: m.Version, Fields: []client.Field{}}
		for _, f := range m.Fields {
			info.Fields = append(info.Fields, client.Field{Name: f, Secret: masking.SecretShaped(f)})
		}
		out = append(out, info)
	}
	return out, nil
}

func view(c local.Connection, ic importContext) client.ConnectionView {
	config := map[string]any{}
	for k, v := range c.Config {
		if local.IsSecret(v) {
			v = "(secret)"
		}
		config[k] = v
	}
	v := client.ConnectionView{Name: c.Name, Connector: c.Connector, ID: c.ID, Config: config,
		Created: c.Created, Updated: c.Updated}
	status, out := ic.status(c)
	v.Import, v.ImportedAs, v.ImportProblem = status, out.Name, out.Problem
	if c.Import != nil && status != "" && status != local.ImportUndecided {
		v.Personal = c.Import.Personal
	}
	return v
}

func (o *nodeOps) Connections(ctx context.Context) ([]client.ConnectionView, error) {
	_, data, err := o.open()
	if err != nil {
		return nil, err
	}
	ic, err := loadImportContext(o.directory)
	if err != nil {
		return nil, err
	}
	out := []client.ConnectionView{}
	for _, c := range data.Connections {
		out = append(out, view(c, ic))
	}
	return out, nil
}

func (o *nodeOps) ChooseImports(ctx context.Context, choices []client.ImportChoice) ([]client.ConnectionView, error) {
	store, data, err := o.open()
	if err != nil {
		return nil, err
	}
	if err := chooseImports(o.directory, o.locksFile, o.getenv, &data, choices, time.Now().UTC()); err != nil {
		return nil, problem(err)
	}
	if err := store.Save(data); err != nil {
		return nil, err
	}
	return o.Connections(ctx)
}

func (o *nodeOps) SaveConnection(ctx context.Context, edit client.ConnectionEdit) (client.ConnectionView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.ConnectionView{}, err
	}
	ch, err := editChanges(edit)
	if err != nil {
		return client.ConnectionView{}, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	ic, err := loadImportContext(o.directory)
	if err != nil {
		return client.ConnectionView{}, err
	}
	now := time.Now().UTC()
	var c local.Connection
	i := data.Find(edit.Name)
	if edit.New {
		if i >= 0 {
			return client.ConnectionView{}, client.Problemf(http.StatusConflict, "a local connection called %q exists already", edit.Name)
		}
		if c, err = newConnection(o.directory, o.locksFile, o.getenv, data, edit.Connector, edit.Name, now); err != nil {
			return client.ConnectionView{}, problem(err)
		}
	} else {
		if i < 0 {
			return client.ConnectionView{}, client.Problemf(http.StatusNotFound, "there is no local connection called %q", edit.Name)
		}
		c = data.Connections[i]
		if err := ic.refuseImported(c); err != nil {
			return client.ConnectionView{}, problem(err)
		}
		c.Config = cloneConfig(c.Config)
		c.Updated = now
	}
	if err := applyChanges(store, &c, ch); err != nil {
		return client.ConnectionView{}, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	if edit.New {
		data.Connections = append(data.Connections, c)
	} else {
		data.Connections[i] = c
	}
	if err := store.Save(data); err != nil {
		return client.ConnectionView{}, err
	}
	return view(c, ic), nil
}

// editChanges checks the Client's edit as the CLI checks its flags: each field once, with a name.
func editChanges(edit client.ConnectionEdit) (fieldChanges, error) {
	ch := fieldChanges{plain: map[string]any{}}
	seen := map[string]bool{}
	once := func(field string) error {
		if strings.TrimSpace(field) != field || field == "" {
			return fmt.Errorf("a field needs a name without spaces around it, not %q", field)
		}
		if seen[field] {
			return fmt.Errorf("%s is given twice", field)
		}
		seen[field] = true
		return nil
	}
	for _, field := range slices.Sorted(maps.Keys(edit.Set)) {
		if err := once(field); err != nil {
			return ch, err
		}
		ch.plain[field] = edit.Set[field]
	}
	for _, field := range slices.Sorted(maps.Keys(edit.Secrets)) {
		if err := once(field); err != nil {
			return ch, err
		}
		ch.secrets = append(ch.secrets, secretValue{field, edit.Secrets[field]})
	}
	for _, field := range edit.Unset {
		if err := once(field); err != nil {
			return ch, err
		}
		ch.unset = append(ch.unset, field)
	}
	return ch, nil
}

// problem gives the CLI helpers' errors their status.
func problem(err error) error {
	var u usageError
	var l lockRefusal
	var c conflictError
	var n notFoundError
	switch {
	case errors.As(err, &u):
		return client.Problemf(http.StatusBadRequest, "%v", err)
	case errors.As(err, &l):
		return client.Problemf(http.StatusForbidden, "%v", err)
	case errors.As(err, &c):
		return client.Problemf(http.StatusConflict, "%v", err)
	case errors.As(err, &n):
		return client.Problemf(http.StatusNotFound, "%v", err)
	}
	return err
}

func (o *nodeOps) RemoveConnection(ctx context.Context, name string) error {
	store, data, err := o.open()
	if err != nil {
		return err
	}
	i := data.Find(name)
	if i < 0 {
		return client.Problemf(http.StatusNotFound, "there is no local connection called %q", name)
	}
	removeConnection(&data, i)
	return store.Save(data)
}

func (o *nodeOps) TestConnection(ctx context.Context, name string) (client.TestResult, error) {
	store, data, err := o.open()
	if err != nil {
		return client.TestResult{}, err
	}
	i := data.Find(name)
	if i < 0 {
		return client.TestResult{}, client.Problemf(http.StatusNotFound, "there is no local connection called %q", name)
	}
	out, err := testConnection(ctx, o.directory, o.locksFile, o.getenv, store, data, data.Connections[i], o.log)
	var failed testConnectionFailed
	if errors.As(err, &failed) {
		return client.TestResult{Works: false, Message: failed.message}, nil
	}
	if err != nil {
		return client.TestResult{}, err
	}
	r := client.TestResult{Works: true}
	if len(out) > 0 && json.Valid(out) && string(out) != "{}" && string(out) != `{"ok":true}` {
		r.Output = out
	}
	return r, nil
}

func (o *nodeOps) maskingView(data local.Data, floor string) client.MaskingView {
	v := client.MaskingView{Level: masking.Masked, Plain: []string{}, Exceptions: []client.Exception{},
		Floor: floor, Enrolled: enrolled(o.directory)}
	if m := data.Settings.Masking; m != nil {
		v.Level = m.Level
		v.Plain = append(v.Plain, m.PlainFields...)
		for _, e := range m.Exceptions {
			x := client.Exception{Field: e.Field, Rule: e.Rule}
			if e.ConnectionID != "" {
				x.Connection = e.ConnectionID
				if i := data.FindID(e.ConnectionID); i >= 0 {
					x.Connection = data.Connections[i].Name
				}
			}
			v.Exceptions = append(v.Exceptions, x)
		}
	}
	return v
}

func (o *nodeOps) Masking(ctx context.Context) (client.MaskingView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.MaskingView{}, err
	}
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return client.MaskingView{}, err
	}
	return o.maskingView(data, inForce.MaskingFloor), nil
}

func (o *nodeOps) SetMasking(ctx context.Context, edit client.MaskingEdit) (client.MaskingView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.MaskingView{}, err
	}
	if !masking.ValidLevel(edit.Level) {
		return client.MaskingView{}, client.Problemf(http.StatusBadRequest, "the level must be %s, %s or %s",
			masking.Layout, masking.Masked, masking.Real)
	}
	m := local.Masking{Level: edit.Level}
	for _, f := range edit.Plain {
		if f = strings.ToLower(strings.TrimSpace(f)); f != "" {
			m.PlainFields = append(m.PlainFields, f)
		}
	}
	for _, e := range edit.Exceptions {
		field := strings.ToLower(strings.TrimSpace(e.Field))
		if field == "" {
			return client.MaskingView{}, client.Problemf(http.StatusBadRequest, "an exception needs a field")
		}
		if e.Rule != masking.Never && e.Rule != masking.Standin && e.Rule != masking.Real {
			return client.MaskingView{}, client.Problemf(http.StatusBadRequest, "the rule for %s must be %s, %s or %s",
				field, masking.Never, masking.Standin, masking.Real)
		}
		x := local.Exception{Field: field, Rule: e.Rule}
		if e.Connection != "" {
			i := data.Find(e.Connection)
			if i < 0 {
				return client.MaskingView{}, client.Problemf(http.StatusBadRequest, "there is no local connection called %q", e.Connection)
			}
			x.ConnectionID = data.Connections[i].ID
		}
		m.Exceptions = append(m.Exceptions, x)
	}
	floor, err := checkMaskingFloor(m, o.directory, o.locksFile, o.getenv)
	if err != nil {
		return client.MaskingView{}, problem(err)
	}
	data.Settings.Masking = &m
	if err := store.Save(data); err != nil {
		return client.MaskingView{}, err
	}
	return o.maskingView(data, floor), nil
}

func (o *nodeOps) MCPConfig(ctx context.Context) (client.MCPConfig, error) {
	srv, err := mcpServer(o.directory, o.explicitDir, o.locksFile, "")
	if err != nil {
		return client.MCPConfig{}, err
	}
	env := aitoolsEnv(o.getenv)
	cfg := client.MCPConfig{Instructions: aitools.Guide}
	for _, t := range aitools.Tools() {
		file := t.ProjectFile
		if t.UserFile != nil {
			file = t.UserFile(env)
		}
		cfg.Tools = append(cfg.Tools, client.AITool{ID: t.ID, Name: t.Name, How: t.How, File: file,
			Snippet: t.Snippet(srv), Command: t.AddCommand(srv, runtime.GOOS)})
	}
	return cfg, nil
}

// Recover hands the kit to the running node through its control socket, as `incentru
// recover` does, and shows the node's answer as it is. The caller wipes kit.
func (o *nodeOps) Recover(ctx context.Context, kit []byte) (string, error) {
	if !enrolled(o.directory) {
		return "", client.Problemf(http.StatusConflict, "this node is not enrolled with a control plane, so it holds no org key")
	}
	keyID, err := control.Recover(filepath.Join(o.directory, control.SocketFile), kit)
	if err != nil {
		return "", client.Problemf(http.StatusConflict, "%v", err)
	}
	return keyID, nil
}

func (o *nodeOps) Join(ctx context.Context, setupKey, name string) (client.JoinResult, error) {
	setupKey = strings.TrimSpace(setupKey)
	if setupKey == "" {
		return client.JoinResult{}, client.Problemf(http.StatusBadRequest, "give the setup key")
	}
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return client.JoinResult{}, err
	}
	store, err := identity.Open(o.directory)
	if err != nil {
		return client.JoinResult{}, err
	}
	state, err := store.Load()
	if err != nil && !errors.Is(err, identity.ErrNone) {
		return client.JoinResult{}, err
	}
	if state.Enrolled() {
		return client.JoinResult{}, client.Problemf(http.StatusConflict, "this node is in an organisation already")
	}
	state, _, err = enrolNode(ctx, enrolInput{
		directory: o.directory, keyText: setupKey, name: strings.TrimSpace(name), getenv: o.getenv,
		store: store, state: state, info: agentInfo(), inForce: inForce, log: o.log,
	})
	if err != nil {
		return client.JoinResult{}, client.Problemf(http.StatusBadRequest, "the node could not join: %v", err)
	}
	r := client.JoinResult{AgentID: state.AgentID, OrgID: state.OrgID, ControlPlane: state.URL,
		Next: "Restart the node to connect: restart `incentru up` (or `sudo systemctl restart incentru`)."}
	if f, err := roster.Load(o.directory); err == nil && f.Pin != "" {
		r.AdminsCode = roster.Code(f.Pin)
	}
	return r, nil
}
