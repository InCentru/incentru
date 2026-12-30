// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/offers"
)

const orderNotes = `{"title":"List an order's notes","description":"Lists the notes on an order, as WHO asked.","read_only":true,
"input_schema":{"type":"object","properties":{"order_id":{"type":"integer","description":"The order's number.","examples":[12]}},"required":["order_id"]},"require":["order_id"],
"requests":[{"name":"n","method":"GET","path":"'/wc/v3/orders/' + seg(input.order_id) + '/notes'"}],
"output":"{'notes': r.n.body.map(x, {'id': x.id, 'text': x.note, 'by': x.author})}",
"output_schema":{"type":"object","properties":{"notes":{"type":"array","items":{"type":"object","properties":{"id":{"type":"integer"},"text":{"type":"string"},"by":{"type":"string"}}}}}},
"classes":{"id":"text","text":"personal","by":"personal"}}`

// An added action and an own task leave the computer without anything of the organisation, and
// nothing is sent while they are looked at.
func TestOffersEndToEnd(t *testing.T) {
	env := standaloneEnv(t)
	systems := newDemoRig(t, env, func(context.Context, string) error { return nil })
	demoLog := func() string {
		systems.mu.Lock()
		defer systems.mu.Unlock()
		return systems.log.String()
	}
	r := approvalRigFor(t, env, demoLog)
	ask := func(in client.OfferAsk) (client.Offer, string) {
		t.Helper()
		status, body := r.send("POST", "/api/offers", r.session, in, nil)
		var o client.Offer
		if status != http.StatusOK {
			return o, string(body)
		}
		if err := json.Unmarshal(body, &o); err != nil {
			t.Fatal(err)
		}
		return o, ""
	}
	own := func(integration, key, action string) {
		t.Helper()
		if err := (extras.Store{Dir: r.dir}).Save(integration, key, json.RawMessage(action)); err != nil {
			t.Fatal(err)
		}
	}
	// It names somebody of the organisation, who is known here because the index read the staff.
	const who = "Priya Nair"
	own("woocommerce", "list_order_notes", strings.Replace(orderNotes, "WHO", who, 1))
	action := client.OfferAsk{Kind: client.OfferAction, ID: demoShopName + ":own_list_order_notes"}

	if o, failed := ask(action); o.File != "" || !strings.Contains(strings.Join(o.Problems, " "), "Run it once") {
		t.Fatalf("before it ran: %s %+v", failed, o)
	}
	p := startMCP(t, r.env)
	if a := p.call("read_action", map[string]any{"connection": demoShopName, "action": "own_list_order_notes", "input": map[string]any{"order_id": 1003}}); a.isErr {
		t.Fatalf("running it: %+v", a)
	}

	before := demoLog()
	description := "actions.list_order_notes.description"
	o, failed := ask(action)
	i := slices.IndexFunc(o.Texts, func(x client.OfferText) bool { return x.Path == description })
	if failed != "" || o.File != "" || o.Address != "" || i < 0 || len(o.Texts[i].Problems) == 0 || strings.Contains(o.Texts[i].Value, who) {
		t.Fatalf("a name in its description: %s %+v", failed, o)
	}
	action.Texts = map[string]string{description: "Lists the notes on an order, as http://shop.intranet does."}
	if o, _ := ask(action); o.File != "" {
		t.Fatalf("a planted address leaves: %s", o.File)
	}
	action.Texts[description] = "Lists the notes on an order."
	o, failed = ask(action)
	if o.File == "" || !slices.Equal(o.Tested, []string{"List an order's notes"}) || o.Action == nil {
		t.Fatalf("the action: %s %+v", failed, o)
	}
	clean := func(o client.Offer) {
		t.Helper()
		for _, word := range []string{who, "priya", "127.0.0.1", "localhost", "Example Org", "1003", "Hana"} {
			if strings.Contains(o.File, word) {
				t.Errorf("%s holds %q:\n%s", o.Path, word, o.File)
			}
		}
		u, err := url.Parse(o.Address)
		if err != nil || !strings.HasPrefix(o.Address, offers.Repository+"/new/main?") || !o.Paste && u.Query().Get("value") != o.File || u.Query().Get("filename") != o.Path {
			t.Errorf("the address: %s", o.Address)
		}
	}
	clean(o)

	task, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Look up an order","description":"Shows an order and what it holds.",
	 "systems":{"shop":{"integration":"woocommerce","name":"` + demoShopName + `"}},
	 "inputs":[{"key":"order","label":"Order number","type":"text","required":true}],
	 "steps":[{"key":"read","system":"shop","action":"get_order","input":{"order_id":{"ask":"order"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	status, body := r.send("POST", "/api/own-tasks", r.session, map[string]any{"task": task}, nil)
	var saved client.OwnTask
	if status != http.StatusOK || json.Unmarshal(body, &saved) != nil {
		t.Fatalf("saving the task: %d %s", status, body)
	}
	o, failed = ask(client.OfferAsk{Kind: client.OfferTask, ID: saved.ID})
	if o.File == "" || o.Path != "tasks/look-up-an-order/task.json" || o.Look == nil {
		t.Fatalf("the task: %s %+v", failed, o)
	}
	clean(o)
	if o, _ := ask(client.OfferAsk{Kind: client.OfferTask, ID: saved.ID, Texts: map[string]string{"name": "Look up what " + who + " bought"}}); o.File != "" {
		t.Errorf("a planted name leaves: %s", o.File)
	}
	if after := demoLog(); after != before {
		t.Errorf("offering asked the systems: %s", strings.TrimPrefix(after, before))
	}

	out := filepath.Join(t.TempDir(), "offer.json")
	code, said, errs := invoke(t, env, "integrations", "offer", "woocommerce", "list_order_notes", "--text", description+"=Lists the notes on an order.", "--out", out)
	if file, err := os.ReadFile(out); code != 0 || err != nil || !strings.Contains(said, string(file)) || !strings.Contains(said, offers.Repository) {
		t.Errorf("the command: %d %s %s", code, said, errs)
	}
	if code, said, _ := invoke(t, env, "integrations", "offer", "woocommerce", "list_order_notes"); code != 1 || !strings.Contains(said, "--text "+description) {
		t.Errorf("the command, with a name in a text: %d %s", code, said)
	}
	if code, said, errs := invoke(t, env, "tasks", "offer", "own:"+saved.ID); code != 0 || !strings.Contains(said, "tasks/look-up-an-order") {
		t.Errorf("the command for a task: %d %s %s", code, said, errs)
	}

	// What only this computer has cannot be used by others.
	own("http", "ticket_state", ownRead)
	if code, _, errs := invoke(t, env, "integrations", "offer", "http", "ticket_state"); code != 1 || !strings.Contains(errs, "marketplace") {
		t.Errorf("an action beside a plain web connection: %d %s", code, errs)
	}
	task.Inputs[0].Type = "number"
	task.Steps[0].Action, task.Steps[0].Input = "own_list_order_notes", map[string]contract.OwnValue{"order_id": {Ask: "order"}}
	if status, body = r.send("POST", "/api/own-tasks", r.session, map[string]any{"task": task}, nil); status != http.StatusOK || json.Unmarshal(body, &saved) != nil {
		t.Fatalf("saving the task: %d %s", status, body)
	}
	if _, failed := ask(client.OfferAsk{Kind: client.OfferTask, ID: saved.ID}); !strings.Contains(failed, "Offer that action first") {
		t.Errorf("a task with an added action: %s", failed)
	}

	inOrganisation(t, r.dir)
	if _, failed := ask(action); !strings.Contains(failed, "belongs to an organisation") {
		t.Errorf("in an organisation: %s", failed)
	}
}
