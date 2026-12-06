// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// An incentru connector for Example Org's helpdesk API, written in Go and run as WebAssembly. The
// host signs every request in with the connection's API key (connector.json's auth), so this
// code never holds it.
package main

import (
	"fmt"
	"net/url"
	"strconv"

	incentru "github.com/InCentru/incentru/sdk/go"
)

func init() {
	incentru.Action("list_tickets", listTickets)
	incentru.Action("get_ticket", getTicket)
	incentru.Action("create_ticket", createTicket)
	incentru.Test(test)
}

func main() {}

type ticket struct {
	ID        int    `json:"id"`
	Subject   string `json:"subject"`
	Status    string `json:"status"`
	Requester string `json:"requester_email"`
	Assignee  string `json:"assignee_email,omitempty"`
	Note      string `json:"note,omitempty"`
	Created   string `json:"created"`
}

func listTickets(c *incentru.Call) (any, error) {
	q := url.Values{}
	for _, k := range []string{"status", "requester_email"} {
		if v := c.String(k); v != "" {
			q.Set(k, v)
		}
	}
	var body struct{ Tickets []ticket }
	if err := get("tickets", q, &body); err != nil {
		return nil, err
	}
	incentru.Log("listed tickets", int64(len(body.Tickets)))
	return map[string]any{"tickets": body.Tickets, "count": len(body.Tickets)}, nil
}

func getTicket(c *incentru.Call) (any, error) {
	id, err := ticketID(c)
	if err != nil {
		return nil, err
	}
	var t ticket
	if err := get("tickets/"+id, nil, &t); err != nil {
		return nil, err
	}
	return t, nil
}

func createTicket(c *incentru.Call) (any, error) {
	var in struct {
		Subject   string `json:"subject"`
		Requester string `json:"requester_email"`
		Note      string `json:"note"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if in.Subject == "" || in.Requester == "" {
		return nil, incentru.Errorf(incentru.CodeInvalidInput, "a ticket needs a subject and the requester's email address")
	}
	resp, err := incentru.Send(incentru.Request{Method: "POST", Path: "tickets", JSON: in})
	if err != nil {
		return nil, err
	}
	if err := check(resp); err != nil {
		return nil, err
	}
	var t ticket
	if err := resp.JSON(&t); err != nil {
		return nil, err
	}
	return t, nil
}

func test(*incentru.Call) (any, error) {
	var index struct{ Name string }
	if err := get("", nil, &index); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "name": index.Name}, nil
}

// ticketID is the input's id, a number or a string of digits.
func ticketID(c *incentru.Call) (string, error) {
	switch v := c.Input["id"].(type) {
	case float64:
		return strconv.Itoa(int(v)), nil
	case string:
		if _, err := strconv.Atoi(v); err == nil {
			return v, nil
		}
	}
	return "", incentru.Errorf(incentru.CodeInvalidInput, "id is the ticket's number")
}

// get sends a GET request and decodes the answer into v.
func get(path string, q url.Values, v any) error {
	resp, err := incentru.Get(path, q)
	if err != nil {
		return err
	}
	if err := check(resp); err != nil {
		return err
	}
	return resp.JSON(v)
}

// check turns an error status into an error, with the helpdesk's own message.
func check(resp *incentru.Response) error {
	if resp.OK() {
		return nil
	}
	var body struct{ Error string }
	_ = resp.JSON(&body)
	code := incentru.CodePermanent
	switch {
	case resp.Status == 400:
		code = incentru.CodeInvalidInput
	case resp.Status == 401 || resp.Status == 403:
		code = incentru.CodePermissionDenied
	case resp.Status == 404:
		code = incentru.CodeNotFound
	case resp.Status >= 500:
		code = incentru.CodeTransient
	}
	return incentru.Errorf(code, "%s", fmt.Sprintf("HTTP %d: %s", resp.Status, body.Error))
}
