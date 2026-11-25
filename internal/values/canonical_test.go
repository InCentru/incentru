// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"strings"
	"testing"
)

func TestCanonicalMatchesPython(t *testing.T) {
	// Expected bytes from Python: json.dumps(v, sort_keys=True, separators=(",", ":")).
	v, err := Decode([]byte(`{"b":[1,2.0,1e16,null,true],"a":"é\"\\\n\u0007\u007f😀<>&","c":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Canonical(v)
	if err != nil {
		t.Fatal(err)
	}
	// "%" stands for a backslash-u escape.
	want := strings.ReplaceAll(`{"a":"%00e9\"\\\n%0007%007f%d83d%de00<>&","b":[1,2.0,1e+16,null,true],"c":{}}`, "%", `\`+"u")
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
