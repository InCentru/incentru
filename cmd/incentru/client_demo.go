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

func (o *nodeOps) demoAddresses() (string, string) {
	if o.demoAddrs[0] != "" {
		return o.demoAddrs[0], o.demoAddrs[1]
	}
	return demoDirectoryAddress, demoAPIAddress
}

func (o *nodeOps) Demo(ctx context.Context) (client.DemoView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.DemoView{}, err
	}
	d := &o.demo
	d.mu.Lock()
	defer d.mu.Unlock()
	v := client.DemoView{DirectoryName: demoDirectoryName, APIName: demoAPIName, Problem: d.problem,
		Connections: data.Find(demoDirectoryName) >= 0 || data.Find(demoAPIName) >= 0,
		Lines:       append([]client.DemoLine{}, d.lines...)}
	if d.sys != nil {
		v.Running, v.DirectoryAddress, v.APIAddress = true, d.sys.directoryAddress, d.sys.apiAddress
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
	dirAddr, apiAddr := o.demoAddresses()
	sys, err := startDemo(runCtx, store, o.directory, o.locksFile, o.getenv, dirAddr, apiAddr, d.log)
	if err != nil {
		cancel()
		if errors.Is(err, syscall.EADDRINUSE) {
			return client.Problemf(http.StatusConflict,
				"The demo's ports are in use. Another demo may be running: stop `incentru demo` first.")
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
	for _, name := range []string{demoDirectoryName, demoAPIName} {
		c := data.Connections[data.Find(name)]
		r, err := o.test(ctx, store, data, c)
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
	if _, err := removeDemoConnections(store, data, o.directory); err != nil {
		return client.DemoView{}, problem(err)
	}
	o.mu.Lock()
	delete(o.tests, demoDirectoryName)
	delete(o.tests, demoAPIName)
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
