// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	flagpkg "flag"
	"os"
	"testing"
)

var update = flagpkg.Bool("update", false, "write docs/connectors.md from the bundled modules")

// docs/connectors.md is generated from the bundled modules; go test -run TestConnectorsCatalogue
// -update writes it again.
func TestConnectorsCatalogue(t *testing.T) {
	const path = "../../docs/connectors.md"
	got, err := Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("docs/connectors.md is stale: run go test ./internal/connector -run TestConnectorsCatalogue -update")
	}
}
