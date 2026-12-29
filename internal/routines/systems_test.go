// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/tasks"
)

func TestARoutineLeavesOutTheSystemsTurnedOff(t *testing.T) {
	w := newWorld(t, time.Now())
	m, err := contract.Parse([]byte(shopModule))
	if err != nil {
		t.Fatal(err)
	}
	conns := []tasks.Conn{
		{Connection: local.Connection{ID: "c1", Name: "North", Connector: "shop"}, C: fakeConn{m}},
		{Connection: local.Connection{ID: "c2", Name: "South", Connector: "shop"}, C: fakeConn{m}},
	}
	own := tasks.NewOwnStore(w.dir, nil)
	task, err := contract.ParseOwnTask([]byte(`{"name":"Post twice","systems":{"n":{"integration":"shop","name":"North"},"s":{"integration":"shop","name":"South"}},"steps":[
		{"key":"first","recipe":"announcement","systems":["n","s"],"input":{"message":{"always":"Hello"}}},
		{"key":"second","recipe":"announcement","systems":["n","s"],"input":{"message":{"always":"Bye"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if task, err = own.Save(task); err != nil {
		t.Fatal(err)
	}
	all := func() ([]tasks.Conn, error) { return conns, nil }
	w.tasks = tasks.New(tasks.Config{Conns: all, Run: w.run, Now: w.clock, Own: own})
	w.e.cfg.Tasks = w.tasks

	ready, made := tasks.PrefixRecipe+"announcement", tasks.PrefixOwn+task.ID
	for _, c := range []struct {
		name, id string
		systems  []string
		want     []string
	}{
		{"a ready-made task on all", ready, nil, []string{"North", "South"}},
		{"a ready-made task on one", ready, []string{"North"}, []string{"North"}},
		{"a made task on all", made, nil, []string{"North@first", "South@first", "North@second", "South@second"}},
		{"one step on one system", made, []string{"North@first"}, []string{"North@first", "North@second", "South@second"}},
		{"by the connection's id", made, []string{"c1@first"}, []string{"North@first", "North@second", "South@second"}},
		{"each step on its own", made, []string{"North@first", "South@second"}, []string{"North@first", "South@second"}},
		{"one step nowhere", made, []string{"@first"}, []string{"North@second", "South@second"}},
		{"a system that is gone", made, []string{"West@first"}, []string{"North@second", "South@second"}},
		{"every step on one system", made, []string{"South"}, []string{"South@first", "South@second"}},
		{"a system and a step", made, []string{"South", "@second"}, []string{"South@first"}},
		{"a step that is gone", made, []string{"North@third"}, []string{"North@first", "South@first", "North@second", "South@second"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := contract.DoTask{ID: c.id, Systems: c.systems}
			if c.id == ready {
				d.Input = map[string]string{"message": "'Hello'"}
			}
			r, err := w.e.Save(t.Context(), contract.Routine{Name: c.name, When: contract.When{Schedule: &contract.Schedule{Every: "day", At: "08:00"}}, Do: []contract.Do{{Task: &d}}})
			if err != nil {
				t.Fatal(err)
			}
			req, err := w.e.request(t.Context(), r, *r.Do[0].Task, map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			p, err := w.tasks.Plan(context.Background(), c.id, req, nil)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, s := range p.Systems {
				if s.Off {
					continue
				}
				name := s.Conn
				if s.Stage != "" {
					name += "@" + s.Stage
				}
				got = append(got, name)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("runs on %v, want %v", got, c.want)
			}
			if n, _ := p.Changes(); n != len(c.want) {
				t.Errorf("%d changes, want %d", n, len(c.want))
			}
		})
	}
}
