// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/oversight"
	"github.com/InCentru/incentru/internal/preflight"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/setupkey"
	"github.com/InCentru/incentru/internal/update"
)

// nodeStopWait is how long leaving waits for the user's node to stop.
const nodeStopWait = 10 * time.Second

func (o *nodeOps) Preflight(ctx context.Context, setupKey, address string) (client.PreflightReport, error) {
	target := strings.TrimSpace(address)
	var options preflight.Options
	if text := strings.TrimSpace(setupKey); text != "" {
		key, err := setupkey.Parse(text)
		if err != nil {
			return client.PreflightReport{}, client.Problemf(http.StatusBadRequest, "%v", err)
		}
		if target == "" {
			target = key.URL
		}
		options.Pin = key.CAPin
	}
	if target == "" {
		return client.PreflightReport{}, client.Problemf(http.StatusBadRequest, "Give the setup key, or InCentru Cloud's address.")
	}
	r := preflight.Check(ctx, target, options)
	return client.PreflightReport{OK: r.OK(), Target: r.Target, Text: r.String()}, nil
}

func (o *nodeOps) Trust(ctx context.Context, fingerprint string) (string, error) {
	fp, err := normaliseFingerprint(fingerprint)
	if err != nil {
		return "", client.Problemf(http.StatusBadRequest, "%v", err)
	}
	if !enrolled(o.directory) {
		return "", client.Problemf(http.StatusConflict, "This computer is not connected to InCentru Cloud.")
	}
	code, err := control.Trust(filepath.Join(o.directory, control.SocketFile), fp)
	if err != nil {
		return "", client.Problemf(http.StatusConflict, "%v", err)
	}
	return code, nil
}

// systemDir says that a system service, rather than this user, owns the state directory.
func (o *nodeOps) systemDir() bool {
	installed, _ := systemService()
	return installed || filepath.Clean(o.directory) == defaultStateDir
}

// nodeAnswers says that a node answers on the state directory's control socket.
func nodeAnswers(dir string) bool {
	c, err := net.DialTimeout("unix", filepath.Join(dir, control.SocketFile), time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (o *nodeOps) Node(ctx context.Context) (client.NodeView, error) {
	sys := userService(io.Discard)
	v := client.NodeView{On: background.Node.Installed(sys)}
	state, err := o.identity()
	if err != nil {
		return v, err
	}
	if state.Enrolled() {
		_, data, err := o.open()
		if err != nil {
			return v, err
		}
		v.SystemsTold = tellsSystems(data, state.OrgID, isServer(o.directory, o.getenv))
	}
	v.Status, v.Running = nodeContact(i18n.From(ctx), o.directory, state.Enrolled())
	switch {
	case o.systemDir():
		v.Problem = i18n.Tc(ctx, "A system service keeps incentru running here. An administrator starts and stops it.")
		v.Command = "sudo systemctl restart incentru"
	case o.explicitDir:
		v.Problem = i18n.Tc(ctx, "The background incentru serves the default folder; this Client serves %s.", o.directory)
		v.Command = "incentru up --state-dir " + o.directory
	case forRoot():
		v.Problem = i18n.Tc(ctx, "This Client runs as the administrator. Install the system service instead.")
		v.Command = asAdmin("incentru server install")
	case !state.Enrolled():
		v.Problem = i18n.Tc(ctx, "Join an organisation first.")
	}
	return v, nil
}

func (o *nodeOps) SetNodeSystems(ctx context.Context, on bool) (client.NodeView, error) {
	state, err := o.identity()
	if err != nil {
		return client.NodeView{}, err
	}
	if !state.Enrolled() || state.OrgID == "" {
		return client.NodeView{}, client.Problemf(http.StatusConflict, "Join an organisation first.")
	}
	if err := saveTellSystems(o.directory, state.OrgID, on); err != nil {
		return client.NodeView{}, err
	}
	return o.Node(ctx)
}

func (o *nodeOps) SetNode(ctx context.Context, on bool) (client.NodeView, error) {
	v, err := o.Node(ctx)
	if err != nil {
		return v, err
	}
	if v.Problem != "" {
		return v, &client.Problem{Status: http.StatusConflict, Message: v.Problem}
	}
	sys := userService(io.Discard)
	if on {
		exe, err := binaryPath()
		if err != nil {
			return v, err
		}
		if _, err := background.Node.Install(sys, exe); err != nil {
			if errors.Is(err, background.ErrUnsupported) {
				return v, client.Problemf(http.StatusConflict,
					"This computer can't keep incentru running in the background. Open a terminal and run `incentru up` to stay connected.")
			}
			return v, err
		}
	} else if err := background.Node.Uninstall(sys); err != nil && !errors.Is(err, background.ErrUnsupported) {
		return v, err
	}
	return o.Node(ctx)
}

// joinedFiles are what joining an organisation writes in the state directory, and what leaving
// it deletes: the identity (whose key opens the node's copy of the org key), the administrators'
// keys, its rules, what it collects of AI sessions and which records it has, the locks the setup key
// added and the ones in force, the organisation's masking and its rule for AI changes, the choices of
// connections to import, staged releases, the heartbeat and the run history, which is sealed with the
// org key.
var joinedFiles = []string{
	agent.SignInFile,
	roster.FileName, locks.AddedFile, locks.InForceFile, agent.MaskingInForceFile, agent.AIChangesInForceFile,
	local.ImportsFile, rules.FileName, oversight.FileName, oversight.ShownFile, sessions.SentDir,
	update.Dir, "history", agent.OrgTasksDir, agent.HealthFile,
}

func (o *nodeOps) Leave(ctx context.Context, confirm string) (client.Overview, error) {
	state, err := o.identity()
	if err != nil {
		return client.Overview{}, err
	}
	if !state.Enrolled() {
		return client.Overview{}, client.Problemf(http.StatusConflict, "This computer is not in an organisation.")
	}
	name := state.Name
	if name == "" {
		name = state.AgentID
	}
	if strings.TrimSpace(confirm) != name {
		return client.Overview{}, client.Problemf(http.StatusBadRequest, "Type this computer's name, %s, to leave.", name)
	}
	if o.systemDir() {
		return client.Overview{}, client.Problemf(http.StatusConflict,
			"A system service keeps incentru running here. An administrator removes it with `%s`.", asAdmin("incentru server uninstall --purge"))
	}
	// The background node serves the default state directory only, so a Client on another
	// directory leaves it alone.
	sys := userService(io.Discard)
	if !o.explicitDir && background.Node.Installed(sys) {
		if err := background.Node.Uninstall(sys); err != nil && !errors.Is(err, background.ErrUnsupported) {
			return client.Overview{}, err
		}
		for deadline := time.Now().Add(nodeStopWait); time.Now().Before(deadline) && nodeAnswers(o.directory); {
			time.Sleep(200 * time.Millisecond)
		}
	}
	if nodeAnswers(o.directory) {
		return client.Overview{}, client.Problemf(http.StatusConflict,
			"incentru is still running on this computer. Stop it first, then leave.")
	}
	// A person's API token for the organisation does not outlast the membership: it goes first,
	// so a leave that fails later can be tried again with the token already gone.
	localStore, data, err := o.open()
	if err != nil {
		return client.Overview{}, err
	}
	data.Settings.Workflows = nil
	data.Settings.TellSystems = nil
	if err := localStore.Save(data); err != nil {
		return client.Overview{}, err
	}
	store, err := identity.Open(o.directory)
	if err != nil {
		return client.Overview{}, err
	}
	if err := store.Wipe(); err != nil {
		return client.Overview{}, err
	}
	for _, f := range joinedFiles {
		if err := os.RemoveAll(filepath.Join(o.directory, f)); err != nil {
			return client.Overview{}, err
		}
	}
	return o.Overview(ctx)
}
