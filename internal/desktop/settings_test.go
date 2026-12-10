// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package desktop

import (
	"errors"
	"testing"
)

func TestClockCommand(t *testing.T) {
	none := func(string) (string, error) { return "", errors.New("not found") }
	gnome := func(p string) (string, error) {
		if p == "gnome-control-center" {
			return "/usr/bin/" + p, nil
		}
		return none(p)
	}
	for _, c := range []struct {
		goos string
		look func(string) (string, error)
		want string
	}{{"windows", none, "explorer.exe"}, {"darwin", none, "open"}, {"linux", gnome, "gnome-control-center"}, {"linux", none, ""}} {
		if got, _ := clockCommand(c.goos, c.look); got != c.want {
			t.Errorf("%s: got %q, want %q", c.goos, got, c.want)
		}
	}
}
