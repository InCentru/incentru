// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/applink"
)

func TestNonceWorksOnceForItsChange(t *testing.T) {
	n := newNonces()
	now := time.Now()
	n.now = func() time.Time { return now }
	code := n.mint("aaaaaaaa")
	if _, err := applink.Parse(applink.ForApproval("aaaaaaaa", code)); err != nil {
		t.Fatalf("the approve link is refused: %v", err)
	}
	if n.use("bbbbbbbb", code) {
		t.Fatal("a code approved another change")
	}
	code = n.mint("aaaaaaaa")
	if !n.use("aaaaaaaa", code) {
		t.Fatal("the code did not work")
	}
	if n.use("aaaaaaaa", code) {
		t.Fatal("the code worked twice")
	}
	code = n.mint("aaaaaaaa")
	now = now.Add(nonceLife + time.Second)
	if n.use("aaaaaaaa", code) {
		t.Fatal("an old code worked")
	}
	if n.use("aaaaaaaa", "made-up-code-0000000") {
		t.Fatal("a made-up code worked")
	}
}

func TestRequestsAreCheckedAgain(t *testing.T) {
	for r, want := range map[request]bool{
		{Cmd: "open"}: true,
		{Cmd: "open", Route: "approvals/aaaaaaaa"}: true,
		{Cmd: "open", Route: "../etc"}:             false,
		{Cmd: "link", URL: "incentru://settings"}:  true,
		{Cmd: "link", URL: "https://example.com"}:  false,
		{Cmd: "start"}:                           true,
		{Cmd: "quit", Route: "x"}:                false,
		{Cmd: "run", URL: "incentru://settings"}: false,
	} {
		if got := r.valid(); got != want {
			t.Errorf("%+v valid = %v, want %v", r, got, want)
		}
	}
}
