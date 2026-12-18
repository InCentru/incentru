// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import "time"

// restartCode is the exit code the Client gives after it put a new version in place: the tray
// starts it again at once.
const restartCode = 75

// appUpdatedCode is the exit code the Client gives after it also put a new build of the app in
// place of this one: the app starts that build, which runs the Client again, and quits.
const appUpdatedCode = 76

// The Client is started again after it fails, waiting longer each time; after maxFailures
// failures within failureWindow the tray stops trying until the owner asks.
const (
	maxFailures   = 5
	failureWindow = 2 * time.Minute
	firstWait     = time.Second
	longestWait   = 30 * time.Second
)

// next is what the tray does when the Client it runs exits.
type next struct {
	again bool          // start the Client again
	wait  time.Duration // after this long
	// gaveUp is set when the Client failed too often: the tray says so and waits for the owner.
	gaveUp bool
	// replace is set when a new build of the app is in place: it takes over from this one.
	replace bool
}

// supervisor decides when the Client is started again.
type supervisor struct {
	failures []time.Time
}

// exited is called when the Client exits with code at now.
func (s *supervisor) exited(code int, now time.Time) next {
	switch code {
	case restartCode:
		s.failures = nil
		return next{again: true}
	case appUpdatedCode:
		s.failures = nil
		return next{replace: true}
	case 0:
		// The Client was stopped on purpose, or another one already runs.
		s.failures = nil
		return next{}
	}
	kept := s.failures[:0]
	for _, t := range s.failures {
		if now.Sub(t) < failureWindow {
			kept = append(kept, t)
		}
	}
	s.failures = append(kept, now)
	if len(s.failures) >= maxFailures {
		s.failures = nil
		return next{gaveUp: true}
	}
	wait := firstWait << (len(s.failures) - 1)
	if wait > longestWait {
		wait = longestWait
	}
	return next{again: true, wait: wait}
}
