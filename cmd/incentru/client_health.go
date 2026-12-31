// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/desktop"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/health"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

const (
	// healthEvery is how long the network checks' results stand before Health runs them again.
	healthEvery = 10 * time.Minute
	// healthWait bounds one round of checks, and healthTestWait each system's test in it.
	healthWait     = 15 * time.Second
	healthTestWait = 10 * time.Second
	// healthTests is how many systems are tested at once.
	healthTests = 4
	// healthRound is how many systems one round tests: those tested longest ago.
	healthRound = 40
	// healthBrief is how many systems are tested in full. With more, a website's test does not ask
	// the registry of its domain, which answers slowly and limits how often it is asked.
	healthBrief = 10
)

// Replaced in tests.
var (
	// clockOffset is this computer's clock minus the time the release server gives, and false
	// when it can't be told.
	clockOffset = releaseClockOffset
	// openClockSettings opens the system's date and time settings.
	openClockSettings = desktop.OpenClockSettings
)

// healthChecks are the results of the checks that need the network, while the Client runs.
type healthChecks struct {
	run        sync.Mutex // held while a round of checks runs
	checked    time.Time
	address    *health.Item // the check of the address for AI tools
	clock      time.Duration
	clockKnown bool
	update     *client.UpdateCheck
}

func (o *nodeOps) Health(ctx context.Context, here client.HealthLocal, force bool) (health.View, error) {
	o.mu.Lock()
	stale := time.Since(o.health.checked) > healthEvery
	o.mu.Unlock()
	if force || stale {
		o.runHealthChecks(ctx, force)
	}
	s, err := o.healthState(ctx, here)
	if err != nil {
		return health.View{}, err
	}
	s.Lang = i18n.From(ctx)
	return health.Evaluate(s), nil
}

// runHealthChecks tests every system, looks for a newer release and reads the clock, within
// healthWait. A check that doesn't finish in time keeps its last result. With the automatic check
// for a new version turned off, it asks the release server nothing.
func (o *nodeOps) runHealthChecks(ctx context.Context, force bool) {
	o.health.run.Lock()
	defer o.health.run.Unlock()
	o.mu.Lock()
	fresh := time.Since(o.health.checked) <= healthEvery
	o.mu.Unlock()
	if fresh && !force {
		return // another request ran them while this one waited
	}
	// The checks finish even when the page that asked goes away, so the next one finds them.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), healthWait)
	defer cancel()
	if !force {
		ctx = doing.Automatic(ctx)
	}
	var wg sync.WaitGroup
	askReleases := false
	var address *health.Item
	if _, data, err := o.open(); err == nil {
		if raw := data.Settings.AIAddress.URL; raw != "" {
			wg.Add(1)
			go func() {
				defer wg.Done()
				it := o.checkAddress(ctx, raw)
				address = &it
			}()
		}
		askReleases = !data.Settings.UpdateCheckOff
		slots, tests := make(chan struct{}, healthTests), ctx
		if len(data.Connections) > healthBrief {
			tests = connector.WithoutRegistries(ctx)
		}
		for _, c := range o.testedLongestAgo(data.Connections) {
			wg.Add(1)
			go func(name string) {
				defer wg.Done()
				select {
				case slots <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-slots }()
				tctx, cancel := context.WithTimeout(tests, healthTestWait)
				defer cancel()
				_, _ = o.TestConnection(tctx, name)
			}(c.Name)
		}
	}
	var clock time.Duration
	var clockKnown bool
	var check *client.UpdateCheck
	if askReleases {
		wg.Add(2)
		go func() {
			defer wg.Done()
			clock, clockKnown = clockOffset(ctx, o.getenv)
		}()
		go func() {
			defer wg.Done()
			if enrolled(o.directory) {
				return
			}
			if c, err := o.CheckUpdate(ctx); err == nil {
				check = &c
			}
		}()
	}
	wg.Wait()
	o.mu.Lock()
	defer o.mu.Unlock()
	o.health.checked = time.Now()
	o.health.address = address
	if clockKnown {
		o.health.clock, o.health.clockKnown = clock, true
	}
	if check != nil {
		o.health.update = check
	}
}

// testedLongestAgo are the connections one round of checks tests, those never tested first.
func (o *nodeOps) testedLongestAgo(conns []local.Connection) []local.Connection {
	if len(conns) <= healthRound {
		return conns
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	conns = slices.Clone(conns)
	slices.SortStableFunc(conns, func(a, b local.Connection) int { return o.tested[a.Name].Compare(o.tested[b.Name]) })
	return conns[:healthRound]
}

// healthState gathers what Health shows from this machine and the last checks' results.
func (o *nodeOps) healthState(ctx context.Context, here client.HealthLocal) (health.State, error) {
	_, data, err := o.open()
	if err != nil {
		return health.State{}, err
	}
	_, running := nodeContact("", o.directory, enrolled(o.directory))
	s := health.State{
		Version: version.Version, NodeRunning: running, Paused: statedir.Paused(o.directory),
		PhoneProblem: here.PhoneSet && !here.PhoneOn,
		Tools:        o.healthTools(),
	}
	if o.movedPort != 0 && here.Port == o.movedPort {
		s.Port, s.UsualPort = o.movedPort, client.DefaultPort
	}
	down, looked := o.sitesWatched(ctx)
	o.mu.Lock()
	s.Checked = o.health.checked
	s.Update.Managed, s.Update.Off = enrolled(o.directory), data.Settings.UpdateCheckOff
	if !s.Update.Off {
		s.Clock, s.ClockKnown = o.health.clock, o.health.clockKnown
	}
	if u := o.health.update; u != nil && !s.Update.Off {
		s.Update.Known, s.Update.Newer, s.Update.Latest, s.Update.CanApply = true, u.Waiting(), u.Latest, u.CanApply
	}
	for _, c := range data.Connections {
		sys := health.System{Name: c.Name}
		if r, ok := o.tests[c.Name]; ok {
			sys.Tested, sys.Works, sys.Problem = true, r.Works, r.Problem
			sys.Watched = down[c.ID] || looked[c.ID].After(r.Tested)
		}
		s.Systems = append(s.Systems, sys)
	}
	o.mu.Unlock()
	if raw := data.Settings.AIAddress.URL; raw != "" {
		o.mu.Lock()
		s.Address = o.health.address
		o.mu.Unlock()
		if s.Address == nil || s.Address.Subject != raw {
			it := o.checkAddress(ctx, raw) // set or changed since the last round of checks
			s.Address = &it
			o.mu.Lock()
			o.health.address = &it
			o.mu.Unlock()
		}
	}
	s.Withdrawn = withdrawnInUse(o.directory, data)
	return s, nil
}

// withdrawnInUse are the integrations of the machine's connections whose version was withdrawn, by
// the marketplace's index as it was last fetched.
func withdrawnInUse(directory string, data local.Data) []health.Withdrawn {
	ix := keptIndex(directory)
	if ix == nil {
		return nil
	}
	installed, _ := installedByKey(directory)
	_, stay := updatesOn(ix, installed)
	var out []health.Withdrawn
	for _, s := range stay {
		if s.Withdrawn != "" && slices.ContainsFunc(data.Connections, func(c local.Connection) bool { return c.Connector == s.Key }) {
			out = append(out, health.Withdrawn{Name: s.Name, Version: s.Current, Reason: s.Withdrawn})
		}
	}
	return out
}

// sitesWatched is what the routines that tell when a website is down say of the connections.
// Without an answer, Health speaks for every system itself.
func (o *nodeOps) sitesWatched(ctx context.Context) (down map[string]bool, looked map[string]time.Time) {
	e, err := o.routineEngine()
	if err == nil {
		down, looked, err = e.SitesWatched(ctx)
	}
	if err != nil {
		o.log.Warn("what the routines say of the websites could not be read", "error", err)
	}
	return down, looked
}

// healthTools says, for every AI tool, whether its settings reach this incentru.
func (o *nodeOps) healthTools() []health.Tool {
	if o.server {
		return nil
	}
	env := aitoolsEnv(o.getenv)
	want, err := mcpServer(o.directory, o.explicitDir, o.locksFile, "")
	if err != nil {
		want = aitools.Server{}
	}
	last := ""
	if t := activity.LastTool(o.directory); t != "" {
		last = aitools.DisplayName(t)
	}
	var out []health.Tool
	for _, t := range aitools.Tools() {
		if t.UserFile == nil && t.ServerFile == nil {
			continue
		}
		ht := health.Tool{ID: t.ID, Name: t.Name, Found: t.Found(env, lookCommand, pathExists), Writable: t.UserFile != nil,
			Entry: health.EntryNone, Used: last == t.Name}
		got, st := t.Entry(env)
		switch st {
		case aitools.EntryFound:
			ht.Entry = health.EntryStale
			if sameServer(got, want) {
				ht.Entry = health.EntryCurrent
			}
		case aitools.EntryUnreadable:
			ht.Entry = health.EntryUnreadable
		}
		out = append(out, ht)
	}
	return out
}

// sameServer says an AI tool's entry starts this program with the arguments it should. The
// programs are compared as files, so a link to this program counts as this program.
func sameServer(got, want aitools.Server) bool {
	if want.Command == "" || !slices.Equal(got.Args, want.Args) {
		return false
	}
	if got.Command == want.Command {
		return true
	}
	a, errA := os.Stat(got.Command)
	b, errB := os.Stat(want.Command)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

func (o *nodeOps) FixHealth(ctx context.Context, local client.HealthLocal, action, subject string) (health.View, error) {
	var message string
	switch action {
	case health.ActionSetUpAI, health.ActionUpdateAITool:
		t, ok := aitools.Find(subject)
		if !ok || t.UserFile == nil {
			return health.View{}, client.Problemf(http.StatusBadRequest, "That AI tool can't be set up from here.")
		}
		if _, err := o.SetUpTool(ctx, client.ToolSetup{ID: subject}); err != nil {
			return health.View{}, err
		}
		message = strings.TrimSpace(i18n.Tc(ctx, "%s is connected to incentru.", t.Name) + " " + i18n.Tc(ctx, t.Restart))
	case health.ActionTestSystem:
		tctx, cancel := context.WithTimeout(ctx, healthTestWait)
		defer cancel()
		r, err := o.TestConnection(tctx, subject)
		if err != nil {
			return health.View{}, err
		}
		message = i18n.Tc(ctx, "%s answers.", subject)
		if !r.Works {
			message = i18n.Tc(ctx, "%s still doesn't answer as expected.", subject)
		}
	case health.ActionClock:
		if err := openClockSettings(); err != nil {
			return health.View{}, client.Problemf(http.StatusConflict,
				"incentru couldn't open the clock settings. Open your computer's Date & Time settings and turn on setting the time automatically.")
		}
		message = i18n.Tc(ctx, "Turn on setting the time automatically, then check again.")
	default:
		return health.View{}, client.Problemf(http.StatusBadRequest, "That can't be fixed from here.")
	}
	v, err := o.Health(ctx, local, false)
	v.Message = message
	return v, err
}

func (o *nodeOps) Diagnostics(ctx context.Context, local client.HealthLocal) ([]byte, error) {
	v, err := o.Health(ctx, local, false)
	if err != nil {
		return nil, err
	}
	s, err := o.healthState(ctx, local)
	if err != nil {
		return nil, err
	}
	_, data, err := o.open()
	if err != nil {
		return nil, err
	}
	inForce, _, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return nil, err
	}
	d := health.DiagState{
		Version: version.Version, OS: runtime.GOOS, Arch: runtime.GOARCH, Created: time.Now(),
		Background: background.Installed(userService(io.Discard)), Tray: o.getenv(trayEnv) == "1",
		Service: "none", NodeRunning: s.NodeRunning, Enrolled: enrolled(o.directory), Paused: s.Paused,
		UsualPort: local.Port == client.DefaultPort, PhoneSet: local.PhoneSet, PhoneOn: local.PhoneOn,
		ClockKnown: s.ClockKnown, Clock: s.Clock, LocalModel: data.Settings.LocalModel != nil,
		Update: s.Update, View: v,
	}
	if installed, active := systemService(); active {
		d.Service = "running"
	} else if installed {
		d.Service = "installed"
	}
	if inForce.ApproveChanges {
		d.Locks = append(d.Locks, "approve-changes")
	}
	if inForce.ReadOnly {
		d.Locks = append(d.Locks, "read-only")
	}
	if len(inForce.Egress.Allow) > 0 {
		d.Locks = append(d.Locks, "egress-limited")
	}
	for _, t := range s.Tools {
		d.Tools = append(d.Tools, health.DiagTool{ID: t.ID, Found: t.Found, Entry: t.Entry})
	}
	installed, _ := integrations.Load(integrations.Dir(o.directory), integrationKeys)
	installed = usedHere(o.directory, installed, connector.Builtin())
	o.mu.Lock()
	for _, c := range data.Connections {
		ds := health.DiagSystem{Connector: c.Connector}
		for _, in := range installed {
			if in.Key == c.Connector {
				ds.Integration, ds.IntegrationVersion = in.Key, in.Version
			}
		}
		if r, ok := o.tests[c.Name]; ok {
			ds.Tested, ds.Works, ds.Problem, ds.Fields = true, r.Works, r.Problem, len(r.Found) > 0
		}
		d.Systems = append(d.Systems, ds)
	}
	o.mu.Unlock()
	return health.Diagnostics(d), nil
}

// releaseClockOffset compares this computer's clock with the Date the release server sends.
func releaseClockOffset(ctx context.Context, getenv func(string) string) (time.Duration, bool) {
	base := strings.TrimRight(getenv("INCENTRU_DOWNLOAD_URL"), "/")
	if base == "" {
		base = releaseURL
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, base+"/"+update.ManifestFile, nil)
	if err != nil {
		return 0, false
	}
	sent := time.Now()
	resp, err := releaseClient.Do(req)
	if err != nil {
		return 0, false
	}
	resp.Body.Close()
	server, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return 0, false
	}
	// The server's time is somewhere in the round trip; take its middle.
	local := sent.Add(time.Since(sent) / 2)
	return local.Sub(server), true
}
