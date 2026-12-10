// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package approval

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/secrets"
)

// The Client and every `incentru mcp` session open their own Store on the same directory, each in
// its own process. TestStoreAcrossProcesses runs that for real: the test binary starts copies of
// itself that each open a Store and decide, use, add or sweep the same changes at the same moment.
// The environment variables below tell a copy what to do.
const (
	roleEnv  = "APPROVAL_TEST_ROLE"  // decide, use, add or sweep
	keyEnv   = "APPROVAL_TEST_KEY"   // the key material the changes are sealed with
	dirEnv   = "APPROVAL_TEST_DIR"   // the state directory
	nowEnv   = "APPROVAL_TEST_NOW"   // the time the copy's clock shows (RFC 3339); empty is the real time
	idsEnv   = "APPROVAL_TEST_IDS"   // a file of "session id" lines to decide or use
	goEnv    = "APPROVAL_TEST_GO"    // a file whose creation starts every copy at once
	stopEnv  = "APPROVAL_TEST_STOP"  // a file whose creation stops the sweepers
	countEnv = "APPROVAL_TEST_COUNT" // how many changes an adder adds
)

func TestMain(m *testing.M) {
	if role := os.Getenv(roleEnv); role != "" {
		if err := helper(role); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// op is one operation a copy did, as it prints it.
type op struct {
	Op      string `json:"op"`
	Session string `json:"session,omitempty"`
	ID      string `json:"id,omitempty"`
	OK      bool   `json:"ok,omitempty"`
	Approve bool   `json:"approve,omitempty"`
	Err     string `json:"err,omitempty"`
}

// helper is a copy of the test binary playing one role.
func helper(role string) error {
	env, err := secrets.NewEnvelope(os.Getenv(keyEnv))
	if err != nil {
		return err
	}
	now := time.Now
	if v := os.Getenv(nowEnv); v != "" {
		at, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return err
		}
		now = func() time.Time { return at }
	}
	s, err := New(os.Getenv(dirEnv), env, now)
	if err != nil {
		return err
	}
	var ids [][2]string
	if f := os.Getenv(idsEnv); f != "" {
		raw, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if session, id, ok := strings.Cut(line, " "); ok {
				ids = append(ids, [2]string{session, id})
			}
		}
		rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	}
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	enc := json.NewEncoder(out)
	report := func(o op, err error) {
		o.OK = err == nil
		if err != nil {
			o.Err = err.Error()
		}
		_ = enc.Encode(o)
	}
	for !exists(os.Getenv(goEnv)) {
		time.Sleep(time.Millisecond)
	}
	switch role {
	case "decide":
		for _, c := range ids {
			approve := rand.IntN(2) == 0
			_, err := s.Decide(c[1], approve, "")
			report(op{Op: "decide", Session: c[0], ID: c[1], Approve: approve}, err)
		}
	case "use":
		for _, c := range ids {
			_, err := s.Use(c[0], c[1])
			report(op{Op: "use", Session: c[0], ID: c[1]}, err)
		}
	case "add":
		var n int
		fmt.Sscan(os.Getenv(countEnv), &n)
		for range n {
			c, err := s.Add(sample(NewID()))
			report(op{Op: "add", Session: c.Session, ID: c.ID}, err)
		}
	case "sweep":
		for {
			stop := exists(os.Getenv(stopEnv))
			expired, err := s.Sweep()
			if err != nil {
				report(op{Op: "sweep"}, err)
			}
			for _, c := range expired {
				report(op{Op: "expired", Session: c.Session, ID: c.ID}, nil)
			}
			if stop {
				return nil
			}
		}
	default:
		return fmt.Errorf("unknown role %q", role)
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// procs are copies of the test binary, each with its own Store on dir.
type procs struct {
	t     *testing.T
	dir   string
	key   string
	work  string
	cmds  []*exec.Cmd
	outs  []*bytes.Buffer
	errs  []*bytes.Buffer
	sweep []bool
}

func newProcs(t *testing.T, dir, key string) *procs {
	return &procs{t: t, dir: dir, key: key, work: t.TempDir()}
}

func (p *procs) start(role string, now time.Time, ids string, extra ...string) {
	p.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		p.t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	at := ""
	if !now.IsZero() {
		at = now.Format(time.RFC3339Nano)
	}
	cmd.Env = append(os.Environ(), roleEnv+"="+role, keyEnv+"="+p.key, dirEnv+"="+p.dir, nowEnv+"="+at,
		idsEnv+"="+ids, goEnv+"="+filepath.Join(p.work, "go"), stopEnv+"="+filepath.Join(p.work, "stop"))
	cmd.Env = append(cmd.Env, extra...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Start(); err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { _ = cmd.Process.Kill() })
	p.cmds, p.outs, p.errs = append(p.cmds, cmd), append(p.outs, &out), append(p.errs, &errOut)
	p.sweep = append(p.sweep, role == "sweep")
}

// run lets every copy go and collects their operations.
func (p *procs) run() []op {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.work, "go"), nil, 0o600); err != nil {
		p.t.Fatal(err)
	}
	wait := func(i int) {
		done := make(chan error, 1)
		go func() { done <- p.cmds[i].Wait() }()
		select {
		case err := <-done:
			if err != nil {
				p.t.Fatalf("copy %d: %v\n%s", i, err, p.errs[i])
			}
		case <-time.After(2 * time.Minute):
			p.t.Fatalf("copy %d did not finish", i)
		}
	}
	for i := range p.cmds {
		if !p.sweep[i] {
			wait(i)
		}
	}
	if err := os.WriteFile(filepath.Join(p.work, "stop"), nil, 0o600); err != nil {
		p.t.Fatal(err)
	}
	for i := range p.cmds {
		if p.sweep[i] {
			wait(i)
		}
	}
	var ops []op
	for _, out := range p.outs {
		for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
			if line == "" {
				continue
			}
			var o op
			if err := json.Unmarshal([]byte(line), &o); err != nil {
				p.t.Fatalf("copy printed %q", line)
			}
			ops = append(ops, o)
		}
	}
	return ops
}

// seed adds n pending changes over a few sessions at the store's time and writes their ids file.
func seed(t *testing.T, s *Store, n int) ([]Change, string) {
	t.Helper()
	sessions := []string{NewID(), NewID(), NewID(), NewID(), NewID(), NewID()}
	var added []Change
	var lines strings.Builder
	for i := range n {
		c, err := s.Add(sample(sessions[i%len(sessions)]))
		if err != nil {
			t.Fatal(err)
		}
		added = append(added, c)
		fmt.Fprintf(&lines, "%s %s\n", c.Session, c.ID)
	}
	file := filepath.Join(t.TempDir(), "ids")
	if err := os.WriteFile(file, []byte(lines.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return added, file
}

// TestStoreAcrossProcesses checks that the Client and the `incentru mcp` sessions, each with its
// own Store in its own process, never decide or use a change twice, never lose a decision to an
// expiry, and never fail to keep a new change while another process sweeps.
func TestStoreAcrossProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("starts processes")
	}
	key := secrets.NewOrgKey()
	env, err := secrets.NewEnvelope(key)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	const n = 120

	t.Run("decisions and expiry", func(t *testing.T) {
		dir := t.TempDir()
		parent := &clock{t: t0}
		s, _ := New(dir, env, parent.now)
		added, ids := seed(t, s, n)
		p := newProcs(t, dir, key)
		for range 4 {
			// One second before the changes expire: a decision is still in time.
			p.start("decide", t0.Add(Expiry-time.Second), ids)
		}
		for range 2 {
			// The moment they expire: a sweeper removes every change still pending.
			p.start("sweep", t0.Add(Expiry), "")
		}
		decided := map[string][]op{}
		expired := map[string]int{}
		for _, o := range p.run() {
			switch {
			case o.Op == "decide" && o.OK:
				decided[o.ID] = append(decided[o.ID], o)
			case o.Op == "decide" && o.Err != ErrNotFound.Error() && o.Err != ErrDecided.Error():
				t.Errorf("decide %s: %s", o.ID, o.Err)
			case o.Op == "expired":
				expired[o.ID]++
			case o.Op == "sweep":
				t.Errorf("sweep: %s", o.Err)
			}
		}
		parent.t = t0.Add(Expiry - time.Second)
		for _, c := range added {
			d, e := decided[c.ID], expired[c.ID]
			if len(d)+e != 1 {
				t.Errorf("change %s: %d decisions and %d expiries, want exactly one of them", c.ID, len(d), e)
				continue
			}
			kept, err := s.Get(c.Session, c.ID)
			if e == 1 {
				if err == nil {
					t.Errorf("change %s expired but is still kept as %s", c.ID, kept.State)
				}
				continue
			}
			want := Rejected
			if d[0].Approve {
				want = Approved
			}
			if err != nil || kept.State != want {
				t.Errorf("change %s decided %s but kept as %q (%v)", c.ID, want, kept.State, err)
			}
		}
	})

	t.Run("use and expiry", func(t *testing.T) {
		dir := t.TempDir()
		parent := &clock{t: t0}
		s, _ := New(dir, env, parent.now)
		added, ids := seed(t, s, n)
		for _, c := range added {
			if _, err := s.Decide(c.ID, true, ""); err != nil {
				t.Fatal(err)
			}
		}
		p := newProcs(t, dir, key)
		for range 4 {
			p.start("use", t0.Add(Expiry-time.Second), ids)
		}
		for range 2 {
			p.start("sweep", t0.Add(Expiry), "")
		}
		used := map[string]int{}
		expired := map[string]int{}
		for _, o := range p.run() {
			switch {
			case o.Op == "use" && o.OK:
				used[o.ID]++
			case o.Op == "use" && o.Err != ErrNotFound.Error() && o.Err != ErrNotApproved.Error():
				t.Errorf("use %s: %s", o.ID, o.Err)
			case o.Op == "expired":
				expired[o.ID]++
			case o.Op == "sweep":
				t.Errorf("sweep: %s", o.Err)
			}
		}
		for _, c := range added {
			if used[c.ID]+expired[c.ID] != 1 {
				t.Errorf("change %s: used %d times and expired %d times, want exactly one of them", c.ID, used[c.ID], expired[c.ID])
			}
		}
	})

	t.Run("new changes while sweeping", func(t *testing.T) {
		dir := t.TempDir()
		s, _ := New(dir, env, nil)
		p := newProcs(t, dir, key)
		for range 4 {
			p.start("add", time.Time{}, "", countEnv+"=50")
		}
		for range 2 {
			p.start("sweep", time.Time{}, "")
		}
		adds := 0
		for _, o := range p.run() {
			switch {
			case o.Op == "add" && !o.OK:
				t.Errorf("add: %s", o.Err)
			case o.Op == "add":
				adds++
				if _, err := s.Get(o.Session, o.ID); err != nil {
					t.Errorf("added change %s is not kept: %v", o.ID, err)
				}
			case o.Op == "sweep":
				t.Errorf("sweep: %s", o.Err)
			}
		}
		if adds != 200 {
			t.Errorf("%d changes added, want 200", adds)
		}
	})
}
