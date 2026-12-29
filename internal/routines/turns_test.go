// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

// manySites is a world with n websites that are looked at in turns, and when each was.
type manySites struct {
	*sites
	mu     sync.Mutex
	looked map[string][]time.Time
	off    map[string]bool
}

func newManySites(t *testing.T, n int) *manySites {
	t.Helper()
	m := &manySites{sites: newSites(t), looked: map[string][]time.Time{}, off: map[string]bool{}}
	site := m.conns[0]
	m.conns = nil
	for i := range n {
		m.add(site, i+1)
	}
	m.e.cfg.Tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return m.conns, nil }, Now: m.clock,
		Run: func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
			id := task.GetInvoke().GetConnection().GetId()
			m.mu.Lock()
			defer m.mu.Unlock()
			m.looked[id] = append(m.looked[id], m.clock())
			out := `{"found":false,"items":[]}`
			if m.off[id] {
				out = `{"found":true,"items":[{"address":"` + id + `.example.org"}]}`
			}
			return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(out)}}}, ""
		}})
	return m
}

func (m *manySites) add(like tasks.Conn, i int) {
	like.Connection = local.Connection{ID: fmt.Sprintf("s%d", i), Name: fmt.Sprintf("site-%d", i), Connector: "site"}
	m.conns = append(m.conns, like)
}

// minutes looks once a minute for n minutes, and gives what was told and the most sites looked at
// in one of them.
func (m *manySites) minutes(n int) (told string, most int) {
	count := func() (n int) {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, l := range m.looked {
			n += len(l)
		}
		return n
	}
	for range n {
		before := count()
		m.set(m.clock().Add(time.Minute))
		m.tick()
		most = max(most, count()-before)
	}
	return m.told(), most
}

func TestManyWebsitesAreCheckedInTurns(t *testing.T) {
	m := newManySites(t, 100)
	_, most := m.minutes(47)
	if most > 10 {
		t.Errorf("%d websites were asked in one minute", most)
	}
	for _, c := range m.conns {
		l := m.looked[c.ID]
		if len(l) < 3 || len(l) > 4 {
			t.Fatalf("%s was looked at %d times in 47 minutes", c.Name, len(l))
		}
		for i := 1; i < len(l); i++ {
			if gap := l[i].Sub(l[i-1]); gap < quarter-turnSlack || gap > quarter+2*time.Minute {
				t.Errorf("%s waited %s between two looks", c.Name, gap)
			}
		}
	}
	it, err := m.e.Get("site-down")
	if err != nil || it.Checked.IsZero() {
		t.Errorf("nothing says every website was looked at: %v %+v", err, it)
	}
}

func TestAWebsiteThatWaitsItsTurnIsNeitherBackNorDownAgain(t *testing.T) {
	m := newManySites(t, 40)
	m.minutes(16)
	m.off["s7"] = true
	told, _ := m.minutes(16)
	if told != "s7.example.org is down" {
		t.Fatalf("down: told %q", told)
	}
	if told, _ = m.minutes(40); told != "" {
		t.Fatalf("still down: told %q", told)
	}
	m.off["s7"] = false
	if told, _ = m.minutes(16); !strings.HasPrefix(told, "s7.example.org is back.") || strings.Contains(told, "|") {
		t.Fatalf("back: told %q", told)
	}
	if told, _ = m.minutes(20); told != "" {
		t.Fatalf("up: told %q", told)
	}
}

func TestTheTurnsFollowTheWebsitesThereAre(t *testing.T) {
	m := newManySites(t, 30)
	m.minutes(5)
	m.add(m.conns[0], 99)
	m.minutes(15)
	if len(m.looked["s99"]) != 1 {
		t.Error("a website that was added is not looked at within the time between two checks")
	}
	m.conns = slices.Delete(m.conns, 0, 1)
	m.minutes(16)
	st, err := m.e.st.state()
	if err != nil {
		t.Fatal(err)
	}
	if ran := st.of("site-down").Ran; len(ran) != 30 || !ran["s1:down"].IsZero() {
		t.Errorf("the turns of %d websites are kept", len(ran))
	}
}

func TestFewWebsitesAreAllCheckedAtOnce(t *testing.T) {
	m := newManySites(t, askedAtOnce)
	m.minutes(1)
	for _, c := range m.conns {
		if len(m.looked[c.ID]) != 1 {
			t.Errorf("%s was looked at %d times", c.Name, len(m.looked[c.ID]))
		}
	}
	st, _ := m.e.st.state()
	if st.of("site-down").Ran != nil {
		t.Error("few websites take turns")
	}
}

func TestARunLeftByAStoppedProcessIsEnded(t *testing.T) {
	m := newManySites(t, 1)
	r, err := m.e.Get("site-down")
	if err != nil {
		t.Fatal(err)
	}
	run := m.e.newRun(r.Routine, TriggerSchedule, m.clock())
	run.State = StateRunning
	if err := m.e.st.saveRun(run); err != nil {
		t.Fatal(err)
	}
	m.minutes(1)
	got, err := m.e.Run(run.ID)
	if err != nil || got.State != StateFailed || len(got.Did) != 1 {
		t.Errorf("the run: %v %+v", err, got)
	}
}

func TestALongRunLetsTheOtherRoutinesGoOn(t *testing.T) {
	m := newManySites(t, longOver+2)
	r, err := m.e.Save(t.Context(), contract.Routine{Name: "Look over", When: contract.When{Schedule: &contract.Schedule{Every: "day", At: "07:02"}},
		Do: []contract.Do{{CheckUp: &contract.DoCheckUp{}}}})
	if err != nil {
		t.Fatal(err)
	}
	hold := make(chan struct{})
	m.e.cfg.Test = func(context.Context, string) (TestResult, error) { <-hold; return TestResult{}, nil }
	for i := range m.conns {
		mod := *m.conns[i].Module()
		mod.Capabilities = []string{"test"}
		m.conns[i].C = fakeConn{&mod}
	}
	m.minutes(5)
	runs := m.e.Runs(r.ID)
	if len(runs) != 1 || runs[0].State != StateRunning {
		t.Fatalf("while it goes on: %+v", runs)
	}
	if len(m.looked["s3"]) == 0 {
		t.Error("the websites wait for the long run")
	}
	if _, err := m.e.RunSoon(context.Background(), r.ID); err == nil {
		t.Error("the routine runs twice at once")
	}
	close(hold)
	m.e.WaitApart()
	if runs = m.e.Runs(r.ID); len(runs) != 1 || runs[0].State == StateRunning || runs[0].Finished.IsZero() {
		t.Errorf("after it: %+v", runs)
	}
}
