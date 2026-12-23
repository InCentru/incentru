// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/local"
)

// Tool is a tool as an AI tool hands it to the model. The title and the hints that incentru sends
// with it stay in the AI tool, so they are not counted.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// Client is an AI tool's side of one "incentru mcp" process: one session.
type Client struct {
	demo         *Demo
	cmd          *exec.Cmd
	in           io.WriteCloser
	out          *bufio.Reader
	n            int
	Instructions string
	Tools        []Tool
}

func (d *Demo) connect() (*Client, error) {
	c := &Client{demo: d, cmd: exec.Command(d.bin, "mcp", "--state-dir", d.dir, "--tools", d.tools)}
	c.cmd.Env = cleanEnv()
	var err error
	if c.in, err = c.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := c.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	c.out = bufio.NewReader(out)
	if err := c.cmd.Start(); err != nil {
		return nil, err
	}
	var hello struct {
		Instructions string `json:"instructions"`
	}
	err = c.ask("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "ai-usage", "version": "1"}}, &hello)
	if err == nil {
		c.Instructions = hello.Instructions
		_, err = io.WriteString(c.in, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	}
	var list struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
		NextCursor string `json:"nextCursor"`
	}
	if err == nil {
		err = c.ask("tools/list", map[string]any{}, &list)
	}
	if err == nil && list.NextCursor != "" {
		err = fmt.Errorf("the tool list has more than one page, which this client does not read")
	}
	if err != nil {
		c.close()
		return nil, err
	}
	for _, t := range list.Tools {
		c.Tools = append(c.Tools, Tool{t.Name, t.Description, t.InputSchema})
	}
	return c, nil
}

func (c *Client) close() {
	c.in.Close()
	c.cmd.Process.Kill()
	c.cmd.Wait()
}

// ask sends one request and decodes its result into out.
func (c *Client) ask(method string, params, out any) error {
	c.n++
	req, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": c.n, "method": method, "params": params})
	if err != nil {
		return err
	}
	if _, err := c.in.Write(append(req, '\n')); err != nil {
		return err
	}
	for {
		line, err := c.out.ReadBytes('\n')
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		var answer struct {
			ID     *int            `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(line, &answer); err != nil {
			return err
		}
		if answer.ID == nil || *answer.ID != c.n {
			continue // a notification
		}
		if len(answer.Error) > 0 {
			return fmt.Errorf("%s: %s", method, answer.Error)
		}
		return json.Unmarshal(answer.Result, out)
	}
}

// call calls a tool and returns the call as the model writes it and the text it reads.
func (c *Client) call(tool string, args map[string]any) (written, read Piece, err error) {
	var result struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := c.ask("tools/call", map[string]any{"name": tool, "arguments": args}, &result); err != nil {
		return written, read, err
	}
	var texts []string
	for _, part := range result.Content {
		texts = append(texts, part.Text)
	}
	kind := Placeholders
	if tool == "connections" || tool == "tasks" || tool == "read_action_help" {
		kind = Guides
	}
	read = Piece{kind, tool, strings.Join(texts, "\n")}
	if result.IsError && !approvalLink.MatchString(read.Text) { // a held change is not a failure
		err = fmt.Errorf("%s: %s", tool, read.Text)
	}
	return Piece{Calls, tool, callText(tool, args)}, read, err
}

var approvalLink = regexp.MustCompile(`https?://\S+#approvals/([a-z2-7]{8})`)

// approve says yes to the changes the results wait for, as the user does in the app, and returns
// the message in which the model gives the user the links, and the user's answer.
func (c *Client) approve(results []Piece) (written, read Piece, err error) {
	store, err := local.Open(c.demo.dir)
	if err != nil {
		return written, read, err
	}
	key, err := store.Key()
	if err != nil {
		return written, read, err
	}
	changes, err := approval.New(c.demo.dir, key, nil)
	if err != nil {
		return written, read, err
	}
	message := "Please approve this in the app, then tell me:"
	for _, r := range results {
		link := approvalLink.FindStringSubmatch(r.Text)
		if link == nil {
			return written, read, fmt.Errorf("%s did not wait for approval: %s", r.Label, r.Text)
		}
		if _, err := changes.Decide(link[1], true, ""); err != nil {
			return written, read, err
		}
		message += "\n" + link[0]
	}
	return Piece{Notes, "approval links", message}, Piece{Notes, "approval", "Approved."}, nil
}

// definitions is the text of the tools given, one a line.
func definitions(tools []Tool, want func(name string) bool) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for _, t := range tools {
		if want(t.Name) {
			enc.Encode(t)
		}
	}
	return b.String()
}
