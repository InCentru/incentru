// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package sandbox runs WebAssembly connector modules. A module runs in a fresh instance for every
// call, with a memory cap, a deadline, no files, no environment, no sockets and no arguments. Its
// only way out is the host module incentru_host_1, whose functions hand requests and log lines to
// a Host the caller gives. The package knows nothing of HTTP or secrets: the caller's Host does.
//
// # Module contract (host API 1)
//
// A module exports its memory as "memory" and two functions:
//
//	incentru_alloc(size i32) -> i32          a buffer of size bytes in the module's memory
//	incentru_call(ptr i32, len i32) -> i64   handles the JSON envelope at ptr and returns
//	                                         out_ptr<<32 | out_len, a JSON answer
//
// It may export _initialize, which runs once before the call; it must not export _start (build it
// as a library, or "reactor"). It may import functions from wasi_snapshot_preview1 and from
// incentru_host_1, and nothing else:
//
//	request(ptr i32, len i32) -> i32           sends a JSON request; returns the length of the
//	                                           JSON result, which result then copies
//	result(ptr i32, len i32) -> i32            copies the pending result to ptr and clears it;
//	                                           returns the bytes copied
//	log(level i32, ptr i32, len i32, count i64)  a short log line
//
// Host functions never call back into the module, which is why a result comes in two steps.
package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
)

// HostVersion is the host API version this package provides.
const HostVersion = 1

// HostModule is the name a module imports the host API from.
const HostModule = "incentru_host_1"

// Limits on one call.
const (
	// MemoryPages caps a module's memory: 1024 pages of 64 KiB, 64 MiB.
	MemoryPages = 1024
	// MaxDuration is the longest a call runs, when its context allows longer.
	MaxDuration = 300 * time.Second
	// MaxEnvelope and MaxOutput cap the JSON handed to the module and the JSON it answers.
	MaxEnvelope = 16 << 20
	MaxOutput   = 16 << 20
	// MaxRequest caps one request the module hands the host, base64 bodies included.
	MaxRequest = 24 << 20
	// MaxLogLine is the longest log line kept; a longer one is dropped.
	MaxLogLine = 200
	// MaxLogs is the most log lines one call keeps.
	MaxLogs = 100
	// Parallel is the most calls that run at once in a process.
	Parallel = 4
	// maxStderr is how much of the module's standard error a call keeps, for messages.
	maxStderr = 4 << 10
)

// maxOutput is MaxOutput, lowered by tests.
var maxOutput = MaxOutput

// Host is what a module's host functions reach.
type Host interface {
	// Request handles a JSON request and returns the JSON result.
	Request(ctx context.Context, req []byte) []byte
	// Log records a log line: level 0 (debug) to 3 (error), a short printable message and a count.
	Log(level int, msg string, count int64)
}

// Kind says why a call failed.
type Kind string

const (
	// Load: the module does not compile or does not keep to the module contract.
	Load Kind = "load"
	// Deadline: the call ran past its deadline, or its context ended.
	Deadline Kind = "deadline"
	// Memory: the module ran out of memory under the cap.
	Memory Kind = "memory"
	// Trap: the module trapped, panicked or exited.
	Trap Kind = "trap"
	// Output: the module's answer is missing, too large or out of its memory.
	Output Kind = "output"
)

// Error is a failed call or load.
type Error struct {
	Kind    Kind
	Message string
	// Stderr is the start of what the module wrote to standard error, for a developer's check.
	// It may quote what the module handled, so it is never sent to a model or the cloud.
	Stderr string
}

func (e *Error) Error() string { return e.Message }

func errorf(kind Kind, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

// engine is the process's WebAssembly runtime, with WASI and the host module instantiated once.
type engine struct {
	rt       wazero.Runtime
	slots    chan struct{}
	mu       sync.Mutex
	programs map[[32]byte]*Program
}

var theEngine = sync.OnceValues(func() (*engine, error) {
	ctx := context.Background()
	cfg := wazero.NewRuntimeConfig().
		WithMemoryLimitPages(MemoryPages).
		WithCloseOnContextDone(true).
		WithCompilationCache(compilationCache())
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return nil, err
	}
	b := rt.NewHostModuleBuilder(HostModule)
	b.NewFunctionBuilder().WithFunc(hostRequest).Export("request")
	b.NewFunctionBuilder().WithFunc(hostResult).Export("result")
	b.NewFunctionBuilder().WithFunc(hostLog).Export("log")
	if _, err := b.Instantiate(ctx); err != nil {
		return nil, err
	}
	return &engine{rt: rt, slots: make(chan struct{}, Parallel), programs: map[[32]byte]*Program{}}, nil
})

// compilationCache keeps compiled modules in the user's cache directory, so that a module compiles
// once per machine, or in memory when there is no such directory.
func compilationCache() wazero.CompilationCache {
	if dir, err := os.UserCacheDir(); err == nil {
		dir = filepath.Join(dir, "incentru", "wasm")
		if err := os.MkdirAll(dir, 0o700); err == nil {
			if c, err := wazero.NewCompilationCacheWithDir(dir); err == nil {
				return c
			}
		}
	}
	return wazero.NewCompilationCache()
}

// Program is a compiled module, ready to call.
type Program struct {
	compiled wazero.CompiledModule
	start    bool
}

// hostFunctions are the functions of incentru_host_1 a module may import.
var hostFunctions = map[string]bool{"request": true, "result": true, "log": true}

// Compile compiles a module built for host API version host and checks its imports and exports.
// The same bytes compile once per process.
func Compile(ctx context.Context, wasm []byte, host int) (*Program, error) {
	if host != HostVersion {
		return nil, errorf(Load, "the module is built for host API %d, and this incentru provides host API %d", host, HostVersion)
	}
	e, err := theEngine()
	if err != nil {
		return nil, errorf(Load, "the WebAssembly runtime does not start: %v", err)
	}
	sum := sha256.Sum256(wasm)
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.programs[sum]; p != nil {
		return p, nil
	}
	compiled, err := e.rt.CompileModule(ctx, wasm)
	if err != nil {
		return nil, errorf(Load, "the module does not compile: %v", err)
	}
	if err := checkContract(compiled); err != nil {
		_ = compiled.Close(ctx)
		return nil, err
	}
	_, start := compiled.ExportedFunctions()["_initialize"]
	p := &Program{compiled: compiled, start: start}
	e.programs[sum] = p
	return p, nil
}

func checkContract(m wazero.CompiledModule) error {
	for _, f := range m.ImportedFunctions() {
		mod, name, _ := f.Import()
		switch {
		case mod == wasi_snapshot_preview1.ModuleName:
		case mod == HostModule && hostFunctions[name]:
		case mod == HostModule:
			return errorf(Load, "the module imports %s.%s, which host API %d does not have", mod, name, HostVersion)
		default:
			return errorf(Load, "the module imports %s.%s: a module imports only from %s and %s",
				mod, name, HostModule, wasi_snapshot_preview1.ModuleName)
		}
	}
	if len(m.ImportedMemories()) > 0 {
		return errorf(Load, "the module imports a memory: it must export its own as \"memory\"")
	}
	if _, ok := m.ExportedMemories()["memory"]; !ok {
		return errorf(Load, "the module does not export its memory as \"memory\"")
	}
	fns := m.ExportedFunctions()
	if _, ok := fns["_start"]; ok {
		return errorf(Load, "the module exports _start, so it is a program: build it as a library (a reactor)")
	}
	want := map[string]struct{ params, results []api.ValueType }{
		"incentru_alloc": {[]api.ValueType{api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}},
		"incentru_call":  {[]api.ValueType{api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI64}},
	}
	for name, sig := range want {
		f, ok := fns[name]
		if !ok {
			return errorf(Load, "the module does not export %s", name)
		}
		if !bytes.Equal(f.ParamTypes(), sig.params) || !bytes.Equal(f.ResultTypes(), sig.results) {
			return errorf(Load, "the module's %s has the wrong signature", name)
		}
	}
	return nil
}

// callState is what the host functions of one call share, carried in the call's context.
type callState struct {
	ctx     context.Context
	host    Host
	pending []byte
	logs    int
}

type stateKey struct{}

func state(ctx context.Context) *callState {
	s, _ := ctx.Value(stateKey{}).(*callState)
	if s == nil {
		panic(errors.New("a host function ran outside a call"))
	}
	return s
}

// read copies n bytes at ptr out of the module's memory, or panics, which traps the module.
func read(m api.Module, ptr, n uint32) []byte {
	b, ok := m.Memory().Read(ptr, n)
	if !ok {
		panic(errors.New("the module handed the host memory outside its own"))
	}
	return bytes.Clone(b)
}

func hostRequest(ctx context.Context, m api.Module, ptr, n uint32) uint32 {
	s := state(ctx)
	if n > MaxRequest {
		s.pending = []byte(`{"error":{"code":"limit","message":"the request is too large"}}`)
		return uint32(len(s.pending))
	}
	s.pending = s.host.Request(s.ctx, read(m, ptr, n))
	return uint32(len(s.pending))
}

func hostResult(ctx context.Context, m api.Module, ptr, n uint32) uint32 {
	s := state(ctx)
	k := min(int(n), len(s.pending))
	if k > 0 && !m.Memory().Write(ptr, s.pending[:k]) {
		panic(errors.New("the module handed the host memory outside its own"))
	}
	s.pending = nil
	return uint32(k)
}

func hostLog(ctx context.Context, m api.Module, level, ptr, n uint32, count int64) {
	s := state(ctx)
	if s.logs >= MaxLogs || n > MaxLogLine || level > 3 {
		return
	}
	msg := string(read(m, ptr, n))
	for _, r := range msg {
		if !unicode.IsPrint(r) {
			return
		}
	}
	s.logs++
	s.host.Log(int(level), msg, count)
}

// limitedBuffer keeps the first max bytes written to it.
type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.max - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Call runs the module once on envelope, in a fresh instance, and returns its answer. It waits for
// a free slot while ctx allows, and stops the module at ctx's deadline or after MaxDuration.
func (p *Program) Call(ctx context.Context, envelope []byte, h Host) ([]byte, error) {
	if len(envelope) > MaxEnvelope {
		return nil, errorf(Output, "the call is larger than %d bytes", MaxEnvelope)
	}
	e, err := theEngine()
	if err != nil {
		return nil, errorf(Load, "the WebAssembly runtime does not start: %v", err)
	}
	select {
	case e.slots <- struct{}{}:
		defer func() { <-e.slots }()
	case <-ctx.Done():
		return nil, errorf(Deadline, "the module did not get to run: %v", ctx.Err())
	}
	ctx, cancel := context.WithTimeout(ctx, MaxDuration)
	defer cancel()
	stderr := &limitedBuffer{max: maxStderr}
	s := &callState{ctx: ctx, host: h}
	ctx = context.WithValue(ctx, stateKey{}, s)

	cfg := wazero.NewModuleConfig().
		WithName("").
		WithStdout(io.Discard).
		WithStderr(stderr).
		WithRandSource(rand.Reader).
		WithWalltime(func() (int64, int32) {
			now := time.Now()
			return now.Unix(), int32(now.Nanosecond())
		}, sys.ClockResolution(time.Millisecond)).
		WithNanotime(func() int64 { return time.Now().UnixNano() }, sys.ClockResolution(time.Millisecond)).
		WithNanosleep(func(ns int64) {
			t := time.NewTimer(time.Duration(ns))
			defer t.Stop()
			select {
			case <-t.C:
			case <-ctx.Done():
			}
		})
	if p.start {
		cfg = cfg.WithStartFunctions("_initialize")
	} else {
		cfg = cfg.WithStartFunctions()
	}
	mod, err := e.rt.InstantiateModule(ctx, p.compiled, cfg)
	if err != nil {
		return nil, failure(ctx, err, stderr, "the module did not start")
	}
	defer mod.Close(context.Background())

	res, err := mod.ExportedFunction("incentru_alloc").Call(ctx, uint64(len(envelope)))
	if err != nil {
		return nil, failure(ctx, err, stderr, "the module did not take the call")
	}
	in := uint32(res[0])
	if in == 0 && len(envelope) > 0 || !mod.Memory().Write(in, envelope) {
		return nil, failure(ctx, nil, stderr, "the module did not give room for the call")
	}
	res, err = mod.ExportedFunction("incentru_call").Call(ctx, uint64(in), uint64(len(envelope)))
	if err != nil {
		return nil, failure(ctx, err, stderr, "the module failed")
	}
	outPtr, outLen := uint32(res[0]>>32), uint32(res[0])
	if outLen > uint32(maxOutput) {
		return nil, errorf(Output, "the module's answer is larger than %d bytes", maxOutput)
	}
	out, ok := mod.Memory().Read(outPtr, outLen)
	if !ok {
		return nil, errorf(Output, "the module's answer is outside its memory")
	}
	if len(out) == 0 {
		return nil, errorf(Output, "the module gave no answer")
	}
	return bytes.Clone(out), nil
}

// failure types the error of a call that did not finish.
func failure(ctx context.Context, err error, stderr *limitedBuffer, what string) *Error {
	text := stderr.String()
	out := &Error{Kind: Trap, Message: what, Stderr: text}
	var exit *sys.ExitError
	switch {
	case ctx.Err() != nil || errors.As(err, &exit) && (exit.ExitCode() == sys.ExitCodeDeadlineExceeded || exit.ExitCode() == sys.ExitCodeContextCanceled):
		out.Kind, out.Message = Deadline, what+": it ran past its time limit"
	case strings.Contains(text, "out of memory") || strings.Contains(text, "memory allocation of"):
		out.Kind, out.Message = Memory, fmt.Sprintf("%s: it ran out of memory (the limit is %d MiB)", what, MemoryPages/16)
	case errors.As(err, &exit):
		out.Message = fmt.Sprintf("%s: it exited with code %d", what, exit.ExitCode())
	case err != nil:
		msg := err.Error()
		if i := strings.IndexByte(msg, '\n'); i > 0 {
			msg = msg[:i] // drop the stack trace
		}
		out.Message = what + ": " + msg
	}
	return out
}
