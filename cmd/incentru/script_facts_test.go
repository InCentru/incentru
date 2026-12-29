// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/demo"
)

// The example that turns off unused accounts is one file for every type of directory. Here it runs
// on entries as Active Directory and FreeIPA write them. Nobody whose last sign-in is not known may
// be turned off.
func TestTheUnusedAccountsExampleOnOtherDirectories(t *testing.T) {
	windows := func(days int) string { return windowsTime(time.Now().AddDate(0, 0, -days)) }
	ago := func(days int) string { return time.Now().UTC().AddDate(0, 0, -days).Format("20060102150405Z") }
	const base = "dc=example,dc=org"
	for _, c := range []struct {
		name, kind string
		add        func(d *demo.Directory, person func(name string, attrs ...string))
		off        string // the accounts the task turns off, by name
		says       string
	}{
		{"Active Directory", "active_directory", func(d *demo.Directory, person func(string, ...string)) {
			person("Old", "userAccountControl", "512", "lastLogonTimestamp", windows(200), "lastLogon", "0")
			person("Recent", "userAccountControl", "512", "lastLogonTimestamp", windows(20))
			person("Recent here", "userAccountControl", "512", "lastLogonTimestamp", windows(190), "lastLogon", windows(2))
			person("Never", "userAccountControl", "512", "lastLogonTimestamp", "0", "lastLogon", "0")
			person("New", "userAccountControl", "512")
			person("Elsewhere", "userAccountControl", "512", "lastLogon", windows(900))
			person("Off already", "userAccountControl", "514", "lastLogonTimestamp", windows(300))
			person("Hidden flags", "lastLogonTimestamp", windows(300))
			d.Add("CN=PC1,"+base, "objectClass", "user", "objectClass", "computer", "objectCategory", "computer", "cn", "PC1",
				"userAccountControl", "4096", "lastLogonTimestamp", windows(400))
		}, "Old", "3 left out: Last sign-in is not known."},
		{"FreeIPA", "other", func(_ *demo.Directory, person func(string, ...string)) {
			person("Ann", "krbPrincipalName", "ann@EXAMPLE.ORG", "krbLastSuccessfulAuth", ago(900), "lastLoginTime", ago(900))
		}, "", "dir does not keep Last sign-in, so nothing is picked by it: 1 left out."},
		{"no last sign-in", "other", func(_ *demo.Directory, person func(string, ...string)) {
			person("Ann", "pwdChangedTime", ago(900))
		}, "", "dir does not keep Last sign-in, so nothing is picked by it: 1 left out."},
	} {
		t.Run(c.name, func(t *testing.T) {
			run := directoryWithTask(t, c.kind, c.add, string(readScriptExampleFile(t, filepath.Join("..", "..", "examples", "scripts", "2-turn-off-unused", "task.json"))))
			code, out, changed := run()
			if !strings.Contains(out, c.says) {
				t.Errorf("the run does not say %q: %d %s", c.says, code, out)
			}
			switch {
			case c.off == "" && len(changed) > 0:
				t.Errorf("changed %v", changed)
			case c.off != "" && (code != 0 || len(changed) != 1 || !strings.Contains(changed[0], "CN="+c.off+",dc=example,dc=org: set userAccountControl to 514")):
				t.Errorf("changed %v, want only %s turned off: %d %s", changed, c.off, code, out)
			}
		})
	}
}

// A fact that is not known picks nobody in a list made by a filter, in a condition of a step in a
// block and in a block over a filtered list.
func TestAFactThatIsNotKnownPicksNobodyInAnyKindOfStep(t *testing.T) {
	people := func(_ *demo.Directory, person func(string, ...string)) {
		person("Old", "userAccountControl", "512", "lastLogonTimestamp", windowsTime(time.Now().AddDate(0, 0, -200)))
		person("Recent", "userAccountControl", "512", "lastLogonTimestamp", windowsTime(time.Now().AddDate(0, 0, -20)))
		person("Never", "userAccountControl", "512")
	}
	const find = `{"key":"list","system":"dir","action":"search","input":{"filter":{"always":"(objectClass=inetOrgPerson)"},"facts":{"always":["last_sign_in"]}}}`
	const old = `"is":"older_than_days","value":180}`
	task := func(steps string) string {
		return `{"version":2,"name":"Old accounts","systems":{"dir":{"integration":"ldap"}},"steps":[` + steps + `]}`
	}
	for name, steps := range map[string]string{ // by the kind of step
		"filter": find + `,{"key":"old","list":{"step":"list","list":"rows","do":"filter","where":[{"field":"last_sign_in",` + old + `]}},
			{"key":"each","each":{"step":"old","list":"items","steps":[{"key":"off","system":"dir","action":"disable","input":{"dn":{"item":"dn"}}}]}}`,
		"if": find + `,{"key":"each","each":{"step":"list","list":"rows","steps":[
			{"key":"off","system":"dir","action":"disable","if":[{"item":"last_sign_in",` + old + `],"input":{"dn":{"item":"dn"}}}]}}`,
		"block": find + `,{"key":"each","each":{"step":"list","list":"rows","where":[{"field":"last_sign_in",` + old + `],"steps":[
			{"key":"off","system":"dir","action":"disable","input":{"dn":{"item":"dn"}}}]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			code, out, changed := directoryWithTask(t, "active_directory", people, task(steps))()
			if code != 0 || len(changed) != 1 || !strings.Contains(changed[0], "CN=Old,") {
				t.Errorf("changed %v: %d %s", changed, code, out)
			}
			if says := strings.Contains(out, "1 left out: Last sign-in is not known."); says != (name != "if") {
				t.Errorf("says who was left out: %v: %s", says, out)
			}
		})
	}
}

// directoryWithTask serves a directory, connects it as dir and keeps the task. The function it
// gives runs the task and says how that ended, what it printed and what changed in the directory.
func directoryWithTask(t *testing.T, kind string, add func(d *demo.Directory, person func(name string, attrs ...string)), task string) func() (int, string, []string) {
	t.Helper()
	const base = "dc=example,dc=org"
	var mu sync.Mutex
	var changed []string
	d := &demo.Directory{BindDN: "cn=admin," + base, Password: "admin-pass", Log: func(format string, a ...any) {
		if line := fmt.Sprintf(format, a...); strings.Contains(line, "directory: changed ") {
			mu.Lock()
			defer mu.Unlock()
			changed = append(changed, line)
		}
	}}
	d.Add(base, "objectClass", "domain")
	add(d, func(name string, attrs ...string) {
		d.Add("CN="+name+","+base, append([]string{"objectClass", "person", "objectClass", "user", "objectClass", "inetOrgPerson",
			"objectCategory", "person", "cn", name, "uid", name}, attrs...)...)
	})
	at, err := d.ListenAndServe(t.Context(), "127.0.0.1:0", make(chan error, 1))
	if err != nil {
		t.Fatal(err)
	}
	env := standaloneEnv(t)
	password, file := filepath.Join(t.TempDir(), "password"), filepath.Join(env["INCENTRU_STATE_DIR"], "tasks.d", "example.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{password: d.Password, file: task} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"connection", "add", "ldap", "--name", "dir", "--set", "uri=ldap://" + at, "--set", "bind_dn=" + d.BindDN,
			"--secret-file", "bind_password=" + password, "--set", "base_dn=" + base, "--set", "directory_type=" + kind},
		{"tasks", "check", file},
	} {
		if code, out, errOut := invoke(t, env, args...); code != 0 {
			t.Fatalf("%v: %d %s%s", args, code, out, errOut)
		}
	}
	return func() (int, string, []string) {
		code, out, errOut := invoke(t, env, "tasks", "run", "own:example", "--yes")
		mu.Lock()
		defer mu.Unlock()
		return code, out + errOut, changed
	}
}

// windowsTime is a time as Active Directory writes it.
func windowsTime(t time.Time) string { return strconv.FormatInt((t.Unix()+11644473600)*1e7, 10) }
