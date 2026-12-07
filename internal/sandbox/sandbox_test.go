// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/wasmtest"
)

type testHost struct {
	mu       sync.Mutex
	logs     []string
	request  func([]byte) []byte
	inFlight atomic.Int32
	peak     atomic.Int32
}

func (h *testHost) Request(_ context.Context, req []byte) []byte {
	if h.request != nil {
		return h.request(req)
	}
	return []byte(`{"status":200,"headers":{},"body":"ok"}`)
}

func (h *testHost) Log(level int, msg string, count int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.logs = append(h.logs, fmt.Sprintf("%d %s %d", level, msg, count))
}

func hostile(t *testing.T) *Program {
	t.Helper()
	p, err := Compile(t.Context(), wasmtest.Fixture(t, "hostile"), HostVersion)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func invoke(t *testing.T, ctx context.Context, p *Program, h Host, action string, input any) (map[string]any, error) {
	t.Helper()
	env, _ := json.Marshal(map[string]any{"host": 1, "op": "invoke", "action": action, "input": input})
	out, err := p.Call(ctx, env, h)
	if err != nil {
		return nil, err
	}
	var answer map[string]any
	if err := json.Unmarshal(out, &answer); err != nil {
		t.Fatalf("answer %q: %v", out, err)
	}
	return answer, nil
}

// singleThreaded skips a test that runs one call at a time under the race detector, where it
// would find nothing and take long; the tests run in full without it.
func singleThreaded(t *testing.T) {
	if underRace {
		t.Skip("one call at a time: run without -race")
	}
}

func kind(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}

func TestLimits(t *testing.T) {
	singleThreaded(t)
	p := hostile(t)
	h := &testHost{}

	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := invoke(t, ctx, p, h, "spin", nil); kind(err) != Deadline {
		t.Fatalf("a loop that never ends: %v", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the loop ran %s past a 500ms deadline", took)
	}

	if _, err := invoke(t, t.Context(), p, h, "alloc", nil); kind(err) != Memory {
		t.Fatalf("a 1 GiB allocation: %v", err)
	}

	if _, err := invoke(t, t.Context(), p, h, "panic", nil); err != nil {
		t.Fatalf("a panic is an error answer, not a failed call: %v", err)
	}

	// The process is fine after all that.
	out, err := invoke(t, t.Context(), p, h, "sleep", map[string]any{"ms": 5})
	if err != nil || out["output"] == nil {
		t.Fatalf("after the limits: %v %v", out, err)
	}
	if now, _ := out["output"].(map[string]any)["now"].(string); !strings.HasPrefix(now, time.Now().UTC().Format("2006-01-02")) {
		t.Fatalf("the module's clock says %q", now)
	}

	ctx, cancel = context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, err := invoke(t, ctx, p, h, "sleep", map[string]any{"ms": 60000}); kind(err) != Deadline {
		t.Fatalf("a long sleep: %v", err)
	}
}

func TestNoFilesNoEnvironment(t *testing.T) {
	singleThreaded(t)
	t.Setenv("INCENTRU_SANDBOX_PROBE", "visible")
	p := hostile(t)
	out, err := invoke(t, t.Context(), p, &testHost{}, "files", nil)
	if err != nil {
		t.Fatal(err)
	}
	if o := out["output"].(map[string]any); len(o) != 0 {
		t.Fatalf("the module read or wrote files: %v", o)
	}
	out, err = invoke(t, t.Context(), p, &testHost{}, "env", nil)
	if err != nil {
		t.Fatal(err)
	}
	o := out["output"].(map[string]any)
	if env, _ := o["env"].([]any); len(env) != 0 || o["args"].(float64) != 0 {
		t.Fatalf("the module sees an environment or arguments: %v", o)
	}
}

func TestContract(t *testing.T) {
	singleThreaded(t)
	for name, want := range map[string]string{
		"badimport": "imports other.reach",
		"command":   "exports _start",
	} {
		_, err := Compile(t.Context(), wasmtest.Build(t, wasmtest.Root()+"/"+name, name != "command"), HostVersion)
		if kind(err) != Load || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want an error that says %q", name, err, want)
		}
	}
	if _, err := Compile(t.Context(), []byte("\x00asm junk"), HostVersion); kind(err) != Load {
		t.Errorf("junk: %v", err)
	}
	if _, err := Compile(t.Context(), wasmtest.Fixture(t, "hostile"), 2); kind(err) != Load {
		t.Errorf("host API 2: %v", err)
	}
}

func TestOutputAndLogs(t *testing.T) {
	singleThreaded(t)
	p := hostile(t)
	h := &testHost{}
	defer func(n int) { maxOutput = n }(maxOutput)
	maxOutput = 4 << 10
	if _, err := invoke(t, t.Context(), p, h, "big", map[string]any{"bytes": 8 << 10}); kind(err) != Output {
		t.Fatalf("an answer over the limit: %v", err)
	}
	if _, err := invoke(t, t.Context(), p, h, "big", map[string]any{"bytes": 1 << 10}); err != nil {
		t.Fatalf("an answer under the limit: %v", err)
	}

	if _, err := invoke(t, t.Context(), p, h, "log", map[string]any{"message": "fetched page"}); err != nil {
		t.Fatal(err)
	}
	if len(h.logs) != MaxLogs || h.logs[0] != "1 fetched page 0" {
		t.Fatalf("%d log lines, first %q", len(h.logs), h.logs[0])
	}
	h.logs = nil
	for _, msg := range []string{strings.Repeat("y", MaxLogLine+1), "bell\a"} {
		if _, err := invoke(t, t.Context(), p, h, "log", map[string]any{"message": msg}); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.logs) != 0 {
		t.Fatalf("long or unprintable lines were kept: %q", h.logs[0])
	}
}

func TestParallel(t *testing.T) {
	p := hostile(t)
	h := &testHost{}
	h.request = func([]byte) []byte {
		n := h.inFlight.Add(1)
		for {
			peak := h.peak.Load()
			if n <= peak || h.peak.CompareAndSwap(peak, n) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
		h.inFlight.Add(-1)
		return []byte(`{"status":204,"headers":{}}`)
	}
	var wg sync.WaitGroup
	for range 3 * Parallel {
		wg.Go(func() {
			out, err := invoke(t, t.Context(), p, h, "request", map[string]any{"path": "/x"})
			if err != nil || out["output"] == nil {
				t.Errorf("%v %v", out, err)
			}
		})
	}
	wg.Wait()
	if peak := h.peak.Load(); peak < 2 || peak > Parallel {
		t.Fatalf("%d calls ran at once, limit %d", peak, Parallel)
	}
}
