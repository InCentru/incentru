// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
)

func TestTaskFileLongTable(t *testing.T) {
	if testing.Short() {
		t.Skip("measures heap use")
	}
	defer debug.SetGCPercent(debug.SetGCPercent(20))
	small, large := tableHeap(t, 5000), tableHeap(t, 50000)
	t.Logf("peak heap for 5,000 and 50,000 rows: %d and %d MiB", small>>20, large>>20)
	if large > 150<<20 || large > small+60<<20 {
		t.Error("too much of the list was kept in memory")
	}
}

func tableHeap(t *testing.T, n int) uint64 {
	runtime.GC()
	var peak atomic.Uint64
	stop, stopped := make(chan struct{}), make(chan struct{})
	defer func() { close(stop); <-stopped }()
	go func() {
		defer close(stopped)
		var m runtime.MemStats
		tick := time.NewTicker(30 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				runtime.ReadMemStats(&m)
				peak.Store(max(peak.Load(), m.HeapInuse))
			}
		}
	}()

	file := strings.Replace(blockFile, `"action":"note"`, `"action":"list"`, 1)
	s := testFileStream(t, file)
	var rows bytes.Buffer
	rows.WriteString(`{"people":[`)
	for i := range n {
		if i > 0 {
			rows.WriteByte(',')
		}
		fmt.Fprintf(&rows, `{"uid":"example-%d"}`, i)
	}
	rows.WriteString("]}")
	s.f.TablesJson = rows.Bytes()
	for _, op := range []agentv2.TaskFile_Op{agentv2.TaskFile_OP_CHECK, agentv2.TaskFile_OP_START} {
		s.sendFile(t, op, true)
		r := s.receive(t)
		if f := r.GetFailed(); f != nil {
			msg, _ := rundata.Open(s.orgKeys().cur().run, f.GetError().GetMessageSealed())
			t.Fatal(string(msg))
		}
		var out fileObject
		if proto.Size(r) > maxSealedResult || json.Unmarshal(r.GetSucceeded().GetOutputJson(), &out) != nil || out["truncated"] != (n == 50000) || out["counts"].(fileObject)["things"] != float64(n) {
			t.Fatalf("%v: %d bytes, %v, %v", op, proto.Size(r), out, r.GetFailed())
		}
	}
	return peak.Load()
}
