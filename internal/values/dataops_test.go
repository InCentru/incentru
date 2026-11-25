// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDataOpConformance(t *testing.T) {
	files, err := filepath.Glob("testdata/conformance/dataops/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no dataops fixtures: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := Decode(raw)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for _, c := range decoded.([]any) {
			cs := c.(map[string]any)
			name := cs["name"].(string)
			t.Run(name, func(t *testing.T) {
				config, _ := cs["config"].(map[string]any)
				got, err := ApplyDataOp(cs["op"].(string), config)
				if cs["expect_error"] == true {
					var de DataOpError
					if !errors.As(err, &de) {
						t.Fatalf("want a DataOpError, got %v (result %s)", err, pyJSON(got))
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				// Compare after a round trip, so both sides are plain decoded values.
				gotDecoded, derr := Decode(MustEncode(got))
				if derr != nil {
					t.Fatal(derr)
				}
				if !reflect.DeepEqual(gotDecoded, cs["expect"]) {
					t.Fatalf("got  %s\nwant %s", pyJSON(gotDecoded), pyJSON(cs["expect"]))
				}
			})
		}
	}
}

func TestDataOpNames(t *testing.T) {
	if len(DataOps()) != 17 {
		t.Fatalf("want 17 data ops, got %v", DataOps())
	}
}

func TestDataOpRandom(t *testing.T) {
	got, err := ApplyDataOp("random", map[string]any{"op": "text", "count": int64(5), "length": int64(12), "exclude_ambiguous": true})
	if err != nil || got["count"] != int64(5) || len(got["items"].([]any)) != 5 {
		t.Fatalf("random text: %v %v", got, err)
	}
	if _, err := ApplyDataOp("random", map[string]any{"op": "uuid"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyDataOp("date", map[string]any{"op": "now"}); err != nil {
		t.Fatal(err)
	}
}
