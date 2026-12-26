// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package control

import (
	"context"
	"net"
	"os"
	"testing"
)

func TestTheSocketIsCreatedForItsOwnerOnly(t *testing.T) {
	path := socketPath(t)
	lc := net.ListenConfig{Control: ownerOnly}
	ln, err := lc.Listen(context.Background(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket %v %v", info, err)
	}
}
