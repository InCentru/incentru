// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/fileutil"
)

// demoFile records, in the state directory, that the Client runs the demo, so that it starts the
// sample systems again each time it starts.
const demoFile = "client-demo.json"

// demoLines is how many of the sample systems' requests the Client keeps to show.
const demoLines = 200

// The demo's addresses, as `incentru demo` has them by default.
const (
	demoDirectoryAddress = "127.0.0.1:10389"
	demoAPIAddress       = "127.0.0.1:10080"
	demoSiteAddress      = "127.0.0.1:10443"
)

// clientDemo is the demo the Client runs: the sample systems, their stop and their last requests.
type clientDemo struct {
	mu      sync.Mutex
	sys     *demoSystems
	cancel  context.CancelFunc
	lines   []client.DemoLine
	problem string
}

func (d *clientDemo) log(line string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lines = append(d.lines, client.DemoLine{Time: time.Now().UTC(), Text: line})
	if n := len(d.lines); n > demoLines {
		d.lines = append([]client.DemoLine(nil), d.lines[n-demoLines:]...)
	}
}

func (d *clientDemo) stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cancel != nil {
		d.cancel()
	}
	d.sys, d.cancel = nil, nil
}

// demoAddresses are where the sample systems listen, and how the integrations the demo website
// needs are installed: from the marketplace, except when the addresses are set for tests.
func (o *nodeOps) demoAddresses() (demoAddresses, demoInstall) {
	if o.demoAddrs[0] != "" {
		return demoAddresses{o.demoAddrs[0], o.demoAddrs[1], o.demoAddrs[2]}, nil
	}
	return demoAddresses{demoDirectoryAddress, demoAPIAddress, demoSiteAddress}, marketInstall(o.directory, o.getenv)
}

func (o *nodeOps) Demo(ctx context.Context) (client.DemoView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.DemoView{}, err
	}
	d := &o.demo
	d.mu.Lock()
	defer d.mu.Unlock()
	v := client.DemoView{DirectoryName: demoName(data, "directory"), APIName: demoName(data, "helpdesk"), Problem: d.problem,
		Connections: len(demoNames(data)) > 0,
		Lines:       append([]client.DemoLine{}, d.lines...)}
	if d.sys != nil {
		v.Running, v.DirectoryAddress, v.APIAddress = true, d.sys.directoryAddress, d.sys.apiAddress
		v.SiteAddress, v.Notice = d.sys.siteAddress, d.sys.notice
	}
	return v, nil
}

func (o *nodeOps) StartDemo(ctx context.Context) (client.DemoView, error) {
	if err := o.startDemo(ctx); err != nil {
		return client.DemoView{}, err
	}
	if err := setDemoOn(o.directory, true); err != nil {
		return client.DemoView{}, err
	}
	return o.Demo(ctx)
}

// startDemo starts the sample systems for as long as the Client runs, and tests the demo
// connections against them.
func (o *nodeOps) startDemo(ctx context.Context) error {
	d := &o.demo
	d.mu.Lock()
	running := d.sys != nil
	d.mu.Unlock()
	if running {
		return nil
	}
	store, _, err := o.open()
	if err != nil {
		return err
	}
	base := o.base
	if base == nil {
		base = context.Background()
	}
	runCtx, cancel := context.WithCancel(base)
	addrs, install := o.demoAddresses()
	sys, err := startDemo(runCtx, store, o.directory, o.locksFile, o.getenv, addrs, install, d.log)
	if err != nil {
		cancel()
		if errors.Is(err, syscall.EADDRINUSE) {
			return client.Problemf(http.StatusConflict,
				"Example Org is already running in another copy of incentru on this computer. Stop it there first, then try again.")
		}
		if p := problem(err); p != err {
			return p
		}
		return client.Problemf(http.StatusConflict, "%v", err)
	}
	d.mu.Lock()
	d.sys, d.cancel, d.problem = sys, cancel, ""
	d.mu.Unlock()
	go func() {
		select {
		case <-runCtx.Done():
		case err := <-sys.errs:
			d.mu.Lock()
			if d.sys == sys {
				d.problem = "the demo stopped: " + err.Error()
				d.sys, d.cancel = nil, nil
			}
			d.mu.Unlock()
			cancel()
		}
	}()

	store, data, err := o.open()
	if err != nil {
		return err
	}
	for _, name := range demoNames(data) {
		c := data.Connections[data.Find(name)]
		r, err := o.test(ctx, store, data, c, true)
		if err != nil {
			return err
		}
		o.mu.Lock()
		if o.tests == nil {
			o.tests = map[string]client.TestResult{}
		}
		o.tests[name] = r
		o.mu.Unlock()
	}
	return nil
}

func (o *nodeOps) StopDemo(ctx context.Context) (client.DemoView, error) {
	o.demo.stop()
	if err := setDemoOn(o.directory, false); err != nil {
		return client.DemoView{}, err
	}
	return o.Demo(ctx)
}

func (o *nodeOps) RemoveDemo(ctx context.Context) (client.DemoView, error) {
	o.demo.stop()
	if err := setDemoOn(o.directory, false); err != nil {
		return client.DemoView{}, err
	}
	store, data, err := o.open()
	if err != nil {
		return client.DemoView{}, err
	}
	names := demoNames(data)
	if _, err := removeDemoConnections(store, data, o.directory); err != nil {
		return client.DemoView{}, problem(err)
	}
	o.mu.Lock()
	for _, name := range names {
		delete(o.tests, name)
	}
	o.mu.Unlock()
	o.demo.mu.Lock()
	o.demo.lines = nil
	o.demo.mu.Unlock()
	return o.Demo(ctx)
}

// resumeDemo starts the demo again when the Client ran it last time.
func (o *nodeOps) resumeDemo(ctx context.Context) {
	if !demoOn(o.directory) {
		return
	}
	if err := o.startDemo(ctx); err != nil {
		o.demo.mu.Lock()
		o.demo.problem = "the demo could not start again: " + err.Error()
		o.demo.mu.Unlock()
	}
}

func demoOn(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, demoFile))
	if err != nil {
		return false
	}
	var f struct {
		Running bool `json:"running"`
	}
	return json.Unmarshal(raw, &f) == nil && f.Running
}

func setDemoOn(dir string, on bool) error {
	path := filepath.Join(dir, demoFile)
	if !on {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return fileutil.WriteAtomic(dir, demoFile, []byte(`{"running":true}`+"\n"), 0o600)
}
