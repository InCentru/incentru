// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

const assetsModule = `{"contract":1,"key":"assets","name":"Example Assets","kind":"builtin","version":"1","language":18,"category":"it",
"index":{"kinds":[{"kind":"device","label":"Devices","action":"list","rows":"out.devices","fields":{"id":"row.id","title":"row.name","ref":"row.tag"}}]},
"actions":{"list":{"read_only":true},"hand_out":{"undo":false,"input_schema":{"type":"object","properties":{"device":{"type":"string","x-kind":"device"},"login":{"type":"string"}},"required":["device"]}},
 "check":{"read_only":true,"input_schema":{"type":"object","properties":{"devices":{"type":"array","items":{"type":"string"},"x-kind":"device"}}}}},
"tasks":[{"key":"joining","title":"Give them a device","recipe":"someone_joining","steps":[
  {"key":"device","title":"Give them the device","action":"hand_out","when":"input.device.found","optional":true,
   "input":{"device":"input.device.id","login":"input.login"}}]}]}`

// withAssets adds a system with devices to the joining engine. With listed false, incentru has no
// list of it yet.
func withAssets(t *testing.T, listed bool) *Engine {
	t.Helper()
	e, _ := joiningEngine(t, nil, nil)
	m, err := contract.Parse([]byte(assetsModule))
	if err != nil {
		t.Fatal(err)
	}
	conns, _ := e.cfg.Conns()
	conns = append(conns, Conn{Connection: local.Connection{ID: "c3", Name: "assets", Connector: "assets"}, C: fakeConn{m}})
	snaps := joiningIndex().Snaps
	if listed {
		snaps = append(snaps, &index.Snapshot{Conn: "c3", ConnName: "assets", Records: []index.Record{
			{Kind: "licence", ID: "101", Title: "Example Office"},
			{Kind: "device", ID: "101", Title: "Sales laptop 1", Ref: "LAP-0001"},
			{Kind: "device", ID: "102", Title: "Spare laptop", Ref: "LAP-0002"},
			{Kind: "device", ID: "103", Title: "Spare laptop", Ref: "LAP-0003"},
			{Kind: "device", ID: "104", Title: "102", Ref: "LAP-0004"}}})
	}
	s := index.NewSearcher(snaps, nil)
	e.cfg.Conns = func() ([]Conn, error) { return conns, nil }
	e.cfg.Index = func(context.Context) (*index.Searcher, error) { return s, nil }
	return e
}

func planDevice(e *Engine, device any, systems map[string]bool) (*Plan, error) {
	return e.Plan(context.Background(), "recipe:someone_joining", Request{Systems: systems, Inputs: map[string]any{
		"first_name": "Lena", "last_name": "Fischer", "login": "lena.fischer", "email": "lena.fischer@example.org", "device": device}}, nil)
}

func assetsOf(p *Plan) *System {
	return p.Systems[slices.IndexFunc(p.Systems, func(s *System) bool { return s.Conn == "assets" })]
}

func TestATypedDeviceIsFoundByItsNameTagOrID(t *testing.T) {
	e := withAssets(t, true)
	for given, want := range map[any]string{
		"101": "101", 101.0: "101", "LAP-0001": "101", " lap-0003 ": "103", "sales laptop 1": "101", "104": "104",
	} {
		p, err := planDevice(e, given, nil)
		if err != nil {
			t.Errorf("%v: %v", given, err)
			continue
		}
		s := assetsOf(p)
		if b := s.Bound["device"].(map[string]any); b["found"] != true || b["id"] != want || b["kind"] != "device" {
			t.Errorf("%v: bound %v, want %s", given, b, want)
		}
		if st := s.Steps[0]; st.Skipped || len(st.Items) != 1 || st.Items[0].Input["device"] != want {
			t.Errorf("%v: the step hands out %+v, want %s", given, st.Items, want)
		}
	}
}

func TestATypedDeviceThatFitsNoneOrSeveralStopsTheTask(t *testing.T) {
	e := withAssets(t, true)
	for given, want := range map[string]string{
		"LAP-9999":     "Laptop to hand out: nothing in assets has the name or number you gave.",
		"Spare laptop": "Laptop to hand out: what you gave fits 2 things in assets. ",
		"102":          "Laptop to hand out: what you gave fits 2 things in assets. ",
	} {
		_, err := planDevice(e, given, nil)
		var in *InputError
		if !errors.As(err, &in) || in.Input != "device" || !strings.HasPrefix(in.Error(), want) {
			t.Errorf("%s: %v, want %s", given, err, want)
		}
	}
	if _, err := planDevice(e, "", nil); err != nil {
		t.Errorf("without a device: %v", err)
	}
}

func TestATypedDeviceStaysAsGivenWithoutAList(t *testing.T) {
	p, err := planDevice(withAssets(t, false), "101", nil)
	if err != nil {
		t.Fatal(err)
	}
	if b := assetsOf(p).Bound["device"].(map[string]any); b["found"] != true || b["id"] != "101" {
		t.Errorf("bound %v", b)
	}
}

func TestAnOwnTaskFindsAThingByItsName(t *testing.T) {
	plan := func(e *Engine, given string) (*Plan, error) {
		e.cfg.Own = NewOwnStore(t.TempDir(), nil)
		saveOwn(t, e, "x", `{"name":"Hand out","systems":{"assets":{"integration":"assets"}},"inputs":[{"key":"device","label":"Device","type":"text"}],
			"steps":[{"key":"a","system":"assets","action":"hand_out","input":{"device":{"ask":"device"}}}]}`)
		return e.Plan(context.Background(), PrefixOwn+"x", Request{Inputs: map[string]any{"device": given}}, nil)
	}
	for given, want := range map[string]string{"sales laptop 1": "101", "101": "101", "LAP-0003": "103", "4711": "4711"} {
		p, err := plan(withAssets(t, true), given)
		if err != nil {
			t.Errorf("%s: %v", given, err)
			continue
		}
		if it := assetsOf(p).Steps[0].Items; len(it) != 1 || it[0].Input["device"] != want {
			t.Errorf("%s: sends %+v, want %s", given, it, want)
		}
	}
	for given, want := range map[string]string{"LAP-9999": "nothing in assets has the name", "Spare laptop": "fits 2 things in assets"} {
		if _, err := plan(withAssets(t, true), given); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %s", given, err, want)
		}
	}
	e := withAssets(t, false)
	p, err := plan(e, "Sales laptop 1")
	if err != nil {
		t.Fatal(err)
	}
	if it := assetsOf(p).Steps[0].Items; len(it) != 1 || it[0].Input["device"] != "Sales laptop 1" {
		t.Errorf("without a list: %+v", it)
	}
	d, err := e.Def(context.Background(), PrefixOwn+"x")
	if err != nil || d.Own.Inputs[0].Type != "text" || d.Inputs[0].Type != "device" {
		t.Errorf("the task itself was changed: %+v, asks %+v, %v", d.Own.Inputs, d.Inputs, err)
	}
}

func TestAnOwnTaskFindsSeveralThingsByTheirNames(t *testing.T) {
	plan := func(given any) (*Plan, error) {
		e := withAssets(t, true)
		e.cfg.Own = NewOwnStore(t.TempDir(), nil)
		saveOwn(t, e, "x", `{"name":"Check","systems":{"assets":{"integration":"assets"}},"inputs":[{"key":"devices","label":"Devices","type":"text"}],
			"steps":[{"key":"a","system":"assets","action":"check","input":{"devices":{"ask":"devices"}}}]}`)
		return e.Plan(context.Background(), PrefixOwn+"x", Request{Inputs: map[string]any{"devices": given}}, nil)
	}
	picked := map[string]any{"id": "101", "system": "assets", "kind": "device", "title": "Sales laptop 1"}
	for _, given := range []any{"Sales laptop 1, LAP-0003, 4711", []any{"101", "103", "4711"}, []any{picked, "LAP-0003", "4711"}} {
		p, err := plan(given)
		if err != nil {
			t.Errorf("%v: %v", given, err)
			continue
		}
		if it := assetsOf(p).Steps[0].Items; len(it) != 1 || !reflect.DeepEqual(it[0].Input["devices"], []any{"101", "103", "4711"}) {
			t.Errorf("%v: sends %+v", given, it)
		}
	}
	if _, err := plan([]any{"101", "LAP-9999"}); err == nil || !strings.Contains(err.Error(), "nothing in assets has the name") {
		t.Errorf("one that is not there: %v", err)
	}
}
