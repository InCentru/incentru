// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// A server in an organisation serves its apps beside the node: one can be paired, and the address
// for AI tools is up under the organisation's rules.
func TestServerInAnOrganisationServesItsApps(t *testing.T) {
	ops, env := enrolledOps(t)
	env["INCENTRU_PAIR_LISTEN"], env["INCENTRU_PAIR_DISCOVERY"] = "127.0.0.1:0", "off"
	signRules(t, ops.directory, 1, contract.Rule{System: "demo", Who: contract.RuleWho{Person: "priya"}, Level: contract.LevelLook})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listen := ln.Addr().String()
	ln.Close()
	store, data, err := ops.open()
	if err != nil {
		t.Fatal(err)
	}
	data.Settings.AIAddress = local.AIAddress{URL: "http://" + listen + "/mcp", Listen: listen}
	if err := store.Save(data); err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(t.Context())
	done := make(chan int, 1)
	go func() {
		done <- serveClient(ctx, clientRun{dir: ops.directory, explicitDir: true, port: 0, portGiven: true, background: true,
			noBrowser: true, headless: true, besideNode: true}, io.Discard, io.Discard, ops.getenv)
	}()
	defer func() {
		stop()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("the app side did not stop")
		}
	}()

	var code client.PairCode
	answers := func() bool {
		if clientSend(ctx, ops.directory, http.MethodPost, "/api/server/pair-code", map[string]string{"rights": "full"}, &code) != nil {
			return false
		}
		res, err := http.Post("http://"+listen+"/mcp", "application/json", nil)
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == http.StatusUnauthorized
	}
	for end := time.Now().Add(20 * time.Second); !answers(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the server does not serve its apps and its AI address")
		}
	}
	if code.Code == "" {
		t.Fatalf("no code to pair an app: %+v", code)
	}
}
