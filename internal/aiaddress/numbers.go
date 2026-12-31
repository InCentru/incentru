// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package aiaddress

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/InCentru/incentru/internal/fileutil"
)

// Reserve disjoint blocks before giving out any number, even to another sign-in.
// Only counters survive a restart. Never send an answer if reservation failed.
var numberMu sync.Mutex

type numbers struct {
	dir    string
	ends   map[string]int
	failed atomic.Bool
}

func (n *numbers) next(kind string, after int) int {
	if after < n.ends[kind] {
		return after + 1
	}
	numberMu.Lock()
	defer numberMu.Unlock()
	const file = "ai-numbers.json"
	counts := map[string]int{}
	raw, e := os.ReadFile(filepath.Join(n.dir, file))
	if e == nil {
		e = json.Unmarshal(raw, &counts)
	} else if errors.Is(e, os.ErrNotExist) {
		e = nil
	}
	if e != nil || counts == nil {
		n.failed.Store(true)
		return after + 1
	}
	start := max(after, counts[kind])
	counts[kind] = start + 100
	b, _ := json.Marshal(counts)
	if fileutil.WriteAtomic(n.dir, file, b, 0600) != nil {
		n.failed.Store(true)
		return after + 1
	}
	if n.ends == nil {
		n.ends = map[string]int{}
	}
	n.ends[kind] = counts[kind]
	return start + 1
}
