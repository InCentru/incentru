// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package local

import "testing"

func TestParseKeys(t *testing.T) {
	for in, want := range map[string]string{
		"Ctrl+Alt+Shift+C": "Ctrl+Alt+Shift+C", "shift+ctrl+7": "Ctrl+Shift+7", "Cmd+f12": "Cmd+F12",
		"C": "", "Ctrl+C": "", "F5": "", "Ctrl+Ctrl+C": "", "Ctrl+Alt+F13": "", "Ctrl+Alt+Delete": "", "": "", "+": "", "Hyper+Alt+C": "",
	} {
		k, err := ParseKeys(in)
		if want == "" {
			if err == nil {
				t.Errorf("%q was taken as %q", in, k)
			}
			continue
		}
		if err != nil || k.String() != want {
			t.Errorf("%q: got %q, %v", in, k, err)
		}
	}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		s := Settings{}.Shortcut(goos)
		if s.On {
			t.Errorf("%s: the shortcuts are on by themselves", goos)
		}
		for _, keys := range []string{s.Safe, s.Back} {
			if k, err := ParseKeys(keys); err != nil || k.String() != keys {
				t.Errorf("%s: %q: %v", goos, keys, err)
			}
		}
	}
}
