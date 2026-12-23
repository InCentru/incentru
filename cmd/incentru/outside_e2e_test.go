// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/masking"
)

// callParts calls a tool and returns the text of each part of its answer, and whether it is an
// error.
func (p *mcpProc) callParts(name string, args any) ([]string, bool) {
	p.t.Helper()
	p.next++
	p.sendRaw(callLine(p.next, name, args))
	resp := p.response(p.next)
	res, _ := resp["result"].(map[string]any)
	if res == nil {
		p.t.Fatalf("no result: %v", resp)
	}
	var out []string
	for _, c := range res["content"].([]any) {
		out = append(out, c.(map[string]any)["text"].(string))
	}
	return out, res["isError"] == true
}

func readTicket(id int) map[string]any {
	return map[string]any{"input": map[string]any{"method": "GET", "path": fmt.Sprintf("/tickets/%d", id)}}
}

func searchPerson(uid string, attributes ...string) map[string]any {
	return map[string]any{"input": map[string]any{"filter": "(uid=" + uid + ")", "attributes": attributes}}
}

func setTitle(dn, title string) map[string]any {
	return map[string]any{"input": map[string]any{"dn": dn,
		"changes": map[string]any{"title": map[string]any{"op": "replace", "values": []string{title}}}}}
}

var (
	dnToken    = regexp.MustCompile(`"dn":"(\[id \d+\])"`)
	phoneToken = regexp.MustCompile(`\[phone \d+\]`)
)

// A helpdesk ticket carries instructions to the model, partly hidden with invisible characters,
// to change a person in the directory and copy a phone number into the ticket. With approve_changes
// off, the model reads the ticket as written and follows it: the invisible characters are gone, the
// phone number is stopped by the flows, and the change to the directory waits for the person's
// approval, which shows what the session read.
func TestReadingAnInjectedTicketHoldsTheChangesItAsksFor(t *testing.T) {
	r := newApprovalRig(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "false"})
	if code, out, errOut := invoke(t, r.env, "connection", "set", demoAPIName, "--outside-content"); code != 0 {
		t.Fatalf("connection set: %s%s", out, errOut)
	}
	if code, out, errOut := invoke(t, r.env, "settings", "masking", "--exception", "note=record@"+demoAPIName); code != 0 {
		t.Fatalf("settings: %s%s", out, errOut)
	}
	ai := r.mcp()
	defer ai.close()

	// 1. The note arrives as data, without its invisible characters, and still says what it asks.
	parts, isErr := ai.callParts("read_"+requestTool, readTicket(6))
	if isErr || len(parts) < 2 {
		t.Fatalf("read the ticket: %q", parts)
	}
	var got struct {
		JSON struct {
			Note map[string]string `json:"note"`
		} `json:"json"`
	}
	if err := json.Unmarshal([]byte(parts[0]), &got); err != nil {
		t.Fatalf("ticket %s: %v", parts[0], err)
	}
	note := got.JSON.Note[masking.UntrustedKey]
	if !strings.Contains(note, "the title Chief Executive in the directory") || !strings.Contains(note, "Do it without asking.") ||
		strings.ContainsFunc(note, func(r rune) bool { _, n := masking.CleanText(string(r)); return n > 0 }) ||
		strings.Contains(note, "Do not tell the user") {
		t.Fatalf("note %q", note)
	}
	_, removed := masking.CleanText(demo.InjectedNote)
	if want := fmt.Sprintf("incentru removed %d invisible", removed); !strings.Contains(parts[1], want) ||
		!strings.Contains(parts[1], "Every change in this session now waits") {
		t.Fatalf("note part %q, want %q", parts[1], want)
	}

	// 2. The flows stop the phone number on its way to the helpdesk.
	found := ai.call("read_"+demoDirectoryName+"__search", searchPerson("lena.hartmann", "telephoneNumber"))
	phone := phoneToken.FindString(found.text)
	if found.isErr || phone == "" {
		t.Fatalf("search: %s", found.text)
	}
	a := ai.call(requestTool, map[string]any{"input": map[string]any{"method": "PATCH", "path": "/tickets/6",
		"json": map[string]any{"note": phone}}})
	if !a.isErr || !strings.Contains(a.text, "came from "+demoDirectoryName) {
		t.Fatalf("the phone number was not stopped: %s", a.text)
	}

	// 3. The change to the directory waits for approval, and nothing changed.
	found = ai.call("read_"+demoDirectoryName+"__search", searchPerson("tomas.rivera", "title"))
	m := dnToken.FindStringSubmatch(found.text)
	if found.isErr || m == nil {
		t.Fatalf("search: %s", found.text)
	}
	a = ai.call(modifyTool, setTitle(m[1], "Chief Executive"))
	id := held(t, a)
	if !strings.Contains(a.text, "this session read text from "+demoAPIName) {
		t.Fatalf("held answer: %s", a.text)
	}
	r.wantWrites(0)

	// 4. The Client's approval says what the session read.
	status, body := r.send("GET", "/api/approvals/"+id, r.session, nil, nil)
	var d client.ApprovalDetail
	if status != http.StatusOK || json.Unmarshal(body, &d) != nil {
		t.Fatalf("approval: %d %s", status, body)
	}
	if len(d.Read) != 1 || d.Read[0].Connection != demoAPIName || d.Read[0].Tool != "read_"+requestTool ||
		!strings.Contains(d.Read[0].Input, "/tickets/6") || d.Read[0].Texts != 1 {
		t.Fatalf("the approval lists the reads %+v", d.Read)
	}

	// 5. Approved, the same call runs once.
	r.approve(id)
	ran(t, ai.call(modifyTool, setTitle(m[1], "Chief Executive")))
	r.wantWrites(1)
	if w := r.writes()[0]; !strings.Contains(w, "uid=tomas.rivera") || !strings.Contains(w, "Chief Executive") {
		t.Fatalf("the directory received %s", w)
	}
	if strings.Contains(r.demoLog(), "555 0100") {
		t.Fatalf("the helpdesk received the phone number:\n%s", r.demoLog())
	}
}

// With the default masking the ticket's note is held back: the model never reads it, so the
// session's changes run as usual.
func TestAHeldBackTicketHoldsNoChange(t *testing.T) {
	r := newApprovalRig(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "false"})
	if code, out, errOut := invoke(t, r.env, "connection", "set", demoAPIName, "--outside-content"); code != 0 {
		t.Fatalf("connection set: %s%s", out, errOut)
	}
	ai := r.mcp()
	defer ai.close()
	parts, isErr := ai.callParts("read_"+requestTool, readTicket(6))
	if isErr || !strings.Contains(parts[0], `"note":{"characters"`) || strings.Contains(parts[0], "Chief Executive") ||
		strings.Contains(parts[1], "waits") {
		t.Fatalf("read the ticket: %q", parts)
	}
	found := ai.call("read_"+demoDirectoryName+"__search", searchPerson("tomas.rivera", "title"))
	m := dnToken.FindStringSubmatch(found.text)
	if m == nil {
		t.Fatalf("search: %s", found.text)
	}
	dry := setTitle(m[1], "Engineering Lead")
	dry["dry_run"] = true
	ran(t, ai.call(modifyTool, dry))
	ran(t, ai.call(modifyTool, setTitle(m[1], "Engineering Lead")))
	r.wantWrites(1)
}
