// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
)

func TestOpenRunData(t *testing.T) {
	a, k := sealer(t)
	other, _ := rundata.NewKey("another-org-key-material")
	foreign, _ := rundata.Seal(other, []byte(`"x"`))
	got, err := a.OpenRunData(map[string]*agentv2.SealedData{"b1": sealed(t, k, `{"a":1}`), "b2": foreign})
	if err != nil || len(got) != 1 || string(got["b1"]) != `{"a":1}` {
		t.Fatalf("opened %v %v", got, err)
	}
	none, _ := keyHolder(t, "agt_2", Config{})
	if _, err := none.OpenRunData(nil); !errors.Is(err, ErrNoOrgKey) {
		t.Fatalf("no key: %v", err)
	}
}

// What SealRunData seals opens as any run data does, under the node's current key.
func TestSealRunData(t *testing.T) {
	a, _ := sealer(t)
	blobs, err := a.SealRunData(map[string][]byte{"m1": []byte(`"Ada"`), "m2": []byte("42")})
	if err != nil || len(blobs) != 2 {
		t.Fatalf("sealed %v %v", blobs, err)
	}
	got, err := a.OpenRunData(blobs)
	if err != nil || string(got["m1"]) != `"Ada"` || string(got["m2"]) != "42" {
		t.Fatalf("opened %v %v", got, err)
	}
	none, _ := keyHolder(t, "agt_2", Config{})
	if _, err := none.SealRunData(map[string][]byte{"m1": []byte("1")}); !errors.Is(err, ErrNoOrgKey) {
		t.Fatalf("no key: %v", err)
	}
}
