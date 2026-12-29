// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/local"
)

// Demo is a running "incentru demo" with a state directory of its own.
type Demo struct {
	bin, dir string
	tools    string // what `incentru mcp --tools` lists
	cmd      *exec.Cmd
	env      []string          // for commands: addresses and sign-ins, and the stand-in LDAP tools
	addr     map[string]string // the same addresses, by variable name
}

// startDemo starts Example Org's systems in the size given, on free ports, and reads them once so
// that incentru's search has something to find.
func startDemo(ctx context.Context, bin, work, size string) (*Demo, error) {
	dir, err := os.MkdirTemp(work, "demo-") // mode 0700
	if err != nil {
		return nil, err
	}
	d := &Demo{bin: bin, dir: dir}
	free := "127.0.0.1:0"
	d.cmd = exec.CommandContext(ctx, bin, "demo", "--state-dir", dir, "--size", size,
		"--directory-address", free, "--api-address", free, "--site-address", free)
	d.cmd.Env = cleanEnv()
	out, err := d.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr strings.Builder
	d.cmd.Stderr = &stderr
	if err := d.cmd.Start(); err != nil {
		return nil, err
	}
	ready := make(chan bool, 1)
	go func() {
		lines := bufio.NewScanner(out)
		for lines.Scan() {
			if strings.HasPrefix(lines.Text(), "Connect your AI tool") {
				ready <- true
				break
			}
		}
		io.Copy(io.Discard, out)
		close(ready)
	}()
	select {
	case ok := <-ready:
		if !ok {
			d.stop()
			return nil, fmt.Errorf("the demo did not start: %s", stderr.String())
		}
	case <-time.After(time.Minute):
		d.stop()
		return nil, errors.New("the demo did not start within a minute")
	}
	if err := d.readSignIns(); err != nil {
		d.stop()
		return nil, err
	}
	if _, err := d.incentru("settings", "masking", "--preset", "hide-people"); err != nil {
		d.stop()
		return nil, err
	}
	if _, err := d.incentru("index", "refresh"); err != nil {
		d.stop()
		return nil, err
	}
	return d, nil
}

func (d *Demo) stop() {
	d.cmd.Process.Kill()
	d.cmd.Wait()
	os.RemoveAll(d.dir)
}

// cleanEnv is the environment without incentru's own settings, so that the person's setup neither
// changes the results nor is touched.
func cleanEnv() []string {
	var out []string
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "INCENTRU_") {
			out = append(out, v)
		}
	}
	return out
}

// incentru runs an incentru command on the demo's state directory and returns what it prints.
func (d *Demo) incentru(args ...string) (string, error) {
	cmd := exec.Command(d.bin, append(args, "--state-dir", d.dir)...)
	cmd.Env = cleanEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("incentru %s: %w: %s", strings.Join(args, " "), err, out)
	}
	return string(out), nil
}

// readSignIns puts the systems' addresses and sign-ins into the environment of the commands an AI
// tool runs, from the connections the demo made. Every way of doing a job uses the same systems.
func (d *Demo) readSignIns() error {
	store, err := local.Open(d.dir)
	if err != nil {
		return err
	}
	data, err := store.Load()
	if err != nil {
		return err
	}
	key, err := store.Key()
	if err != nil {
		return err
	}
	config := map[string]map[string]string{}
	for _, c := range data.Connections {
		m := map[string]string{}
		for field, v := range c.Config {
			switch t := v.(type) {
			case string:
				m[field] = t
			case map[string]any:
				ref, _ := t["secret_ref"].(string)
				if _, m[field], err = key.Get(ref); err != nil {
					return err
				}
			}
		}
		config[c.Demo] = m
	}
	wp, shop, dir, desk := config["wordpress"], config["shop"], config["directory"], config["helpdesk"]
	if wp == nil || shop == nil || dir == nil || desk == nil {
		return errors.New("the demo has not made all its connections")
	}
	d.addr = map[string]string{
		"SITE": wp["base_url"], "WP_LOGIN": wp["username"] + ":" + wp["app_password"],
		"SHOP_LOGIN": shop["consumer_key"] + ":" + shop["consumer_secret"],
		"HELPDESK":   desk["base_url"], "HELPDESK_LOGIN": desk["email"] + "/token:" + desk["api_token"],
		"LDAP_URI": dir["uri"], "LDAP_BIND_DN": dir["bind_dn"], "LDAP_PASSWORD": dir["bind_password"],
	}
	// The website's certificate is its own, so curl is told to trust it.
	cert := filepath.Join(d.dir, "site.pem")
	if err := os.WriteFile(cert, []byte(wp["ca_cert"]), 0o600); err != nil {
		return err
	}
	tools, err := standIns(d.dir)
	if err != nil {
		return err
	}
	d.env = append(cleanEnv(), "CURL_CA_BUNDLE="+cert, "PATH="+tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	for name, value := range d.addr {
		d.env = append(d.env, name+"="+value)
	}
	return nil
}

// shell runs a command as an AI tool's shell does, and returns what it prints.
func (d *Demo) shell(command string) (string, error) {
	cmd := exec.Command("bash", "-c", command)
	cmd.Env, cmd.Dir = d.env, d.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w: %s\n%s", err, command, out)
	}
	return string(out), nil
}

// shellCall is a shell command as the model writes it, and its result.
func (d *Demo) shellCall(label, command string) (written, read Piece, err error) {
	out, err := d.shell(command)
	return Piece{Calls, label, callText("shell", map[string]any{"command": command})}, Piece{Results, label, out}, err
}

// callText is a tool call as the model writes it: the tool's name and its arguments as JSON.
func callText(tool string, args map[string]any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(args)
	return tool + " " + strings.TrimSpace(b.String())
}
