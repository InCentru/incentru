// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net"
	"net/http"
	"testing"
)

func TestClientRunsTheDemo(t *testing.T) {
	ops := testOps(t, nil)
	ops.base, ops.demoAddrs = t.Context(), [3]string{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}
	ctx := context.Background()
	v, err := ops.StartDemo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer ops.demo.stop()
	if !v.Running || !v.Connections || v.DirectoryAddress == "" || v.APIAddress == "" || v.SiteAddress == "" ||
		v.Notice != demoMissingIntegrations {
		t.Fatalf("started: %+v", v)
	}
	// The connection tests reached the systems, and the Client shows what they received.
	if len(v.Lines) == 0 {
		t.Fatal("no request shown")
	}
	for _, name := range []string{demoDirectoryName, demoAPIName, demoSiteName} {
		d, err := ops.Connection(ctx, name)
		if err != nil || d.LastTest == nil || !d.LastTest.Works {
			t.Fatalf("%s: %+v %v", name, d.LastTest, err)
		}
	}
	if !demoOn(ops.directory) {
		t.Fatal("the demo is not recorded as running")
	}

	// A Client starting on the same state directory starts the demo again.
	again := testOps(t, nil)
	again.directory, again.getenv = ops.directory, ops.getenv
	again.base, again.demoAddrs = t.Context(), ops.demoAddrs
	again.resumeDemo(ctx)
	if v, _ := again.Demo(ctx); !v.Running {
		t.Fatalf("not started again: %+v", v)
	}
	again.demo.stop()

	if v, err = ops.StopDemo(ctx); err != nil || v.Running || !v.Connections || demoOn(ops.directory) {
		t.Fatalf("stopped: %+v %v", v, err)
	}
	if v, err = ops.RemoveDemo(ctx); err != nil || v.Running || v.Connections {
		t.Fatalf("removed: %+v %v", v, err)
	}
}

func TestClientDemoPortInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ops := testOps(t, nil)
	ops.base, ops.demoAddrs = t.Context(), [3]string{l.Addr().String(), "127.0.0.1:0", "127.0.0.1:0"}
	_, err = ops.StartDemo(context.Background())
	wantProblem(t, err, http.StatusConflict)
	if demoOn(ops.directory) {
		t.Fatal("a demo that did not start is recorded as running")
	}
}
