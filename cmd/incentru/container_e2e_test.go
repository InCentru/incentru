// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/pairing"
)

// These run the container image INCENTRU_TEST_IMAGE names, for INCENTRU_TEST_PLATFORM when it is
// set, the way deploy/compose/compose.yaml sets it up. INCENTRU_TEST_LABEL labels the containers.

func testImage(t *testing.T) string {
	t.Helper()
	image := os.Getenv("INCENTRU_TEST_IMAGE")
	if image == "" {
		t.Skip("set INCENTRU_TEST_IMAGE to the container image to test")
	}
	return image
}

func docker(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	return string(out), err
}

func mustDocker(t *testing.T, ctx context.Context, args ...string) string {
	t.Helper()
	out, err := docker(ctx, args...)
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// platformArgs choose the platform and label for a `docker run`.
func platformArgs() []string {
	var out []string
	if p := os.Getenv("INCENTRU_TEST_PLATFORM"); p != "" {
		out = append(out, "--platform", p)
	}
	if l := os.Getenv("INCENTRU_TEST_LABEL"); l != "" {
		out = append(out, "--label", l)
	}
	return out
}

// stateParent is a folder whose data folder a container fills with files of another user, which
// only a container can remove again.
func stateParent(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "incentru-container-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		args := append([]string{"run", "--rm"}, platformArgs()...)
		_, _ = docker(context.Background(), append(args, "-v", dir+":/parent", "alpine:3", "rm", "-rf", "/parent/data")...)
		_ = os.RemoveAll(dir)
	})
	return dir
}

func TestTheComposeFileMakesAServerAnAppPairsWith(t *testing.T) {
	image := testImage(t)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	dir := stateParent(t)
	addr := freeAddress(t)
	_, port, _ := net.SplitHostPort(addr)
	file, err := filepath.Abs("../../deploy/compose/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	service := map[string]any{"image": image, "container_name": filepath.Base(dir), "pull_policy": "never"}
	if p := os.Getenv("INCENTRU_TEST_PLATFORM"); p != "" {
		service["platform"] = p
	}
	if k, v, ok := strings.Cut(os.Getenv("INCENTRU_TEST_LABEL"), "="); ok {
		service["labels"] = map[string]string{k: v}
	}
	raw, _ := json.Marshal(map[string]any{"services": map[string]any{"incentru": service}})
	over := strings.Replace(string(raw), `"container_name"`, `"ports": !override ["127.0.0.1:`+port+`:7438"], "container_name"`, 1)
	override := filepath.Join(dir, "override.yaml")
	if err := os.WriteFile(override, []byte(over), 0o600); err != nil {
		t.Fatal(err)
	}
	compose := func(args ...string) string {
		t.Helper()
		return mustDocker(t, ctx, append([]string{"compose", "-p", filepath.Base(dir), "--project-directory", dir, "-f", file, "-f", override}, args...)...)
	}
	t.Cleanup(func() {
		_, _ = docker(context.Background(), "compose", "-p", filepath.Base(dir), "--project-directory", dir, "-f", file, "-f", override, "down", "-v")
	})
	name := filepath.Base(dir)
	logs := func() string { out, _ := docker(ctx, "logs", name); return out }
	healthy := func() {
		t.Helper()
		for {
			out, _ := docker(ctx, "inspect", "-f", "{{.State.Status}} {{.State.Health.Status}}", name)
			if strings.TrimSpace(out) == "running healthy" {
				return
			}
			if ctx.Err() != nil {
				t.Fatalf("not healthy: %s\n%s", out, logs())
			}
			time.Sleep(time.Second)
		}
	}
	// Docker makes the data folder, as root.
	compose("up", "-d")
	healthy()
	out := logs()
	code := shownCode.FindStringSubmatch(out)
	if code == nil || !strings.Contains(out, "Pairing code for Home server:") {
		t.Fatalf("no pairing code in the log:\n%s", out)
	}
	if user := mustDocker(t, ctx, "top", name, "-eo", "pid,uid,gid,args"); !regexp.MustCompile(`(?m)^ *\d+ +65532 +65532 .*incentru server run`).MatchString(user) {
		t.Fatalf("it runs as:\n%s", user)
	}
	servers, err := pairing.OpenServers(t.TempDir(), "laptop")
	if err != nil {
		t.Fatal(err)
	}
	paired, err := pairing.Pair(ctx, servers.Identity(), "laptop", addr, code[1], "")
	if err != nil {
		t.Fatalf("pair: %v\n%s", err, logs())
	}
	app := &http.Client{Transport: pairing.Transport(servers.Identity(), paired.Fingerprint, func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	})}
	ask := func(method, path, body string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, "https://"+addr+path, bytes.NewReader([]byte(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: %d %s\n%s", method, path, resp.StatusCode, b, logs())
		}
		return string(b)
	}
	ask("GET", "/api/me", "")
	// A routine runs there.
	ask("POST", "/api/routines", `{"routine":{"id":"check","name":"Check","when":{"schedule":{"every":"day","at":"08:00"}},"do":[{"check_up":{}},{"tell":{"here":true}}]}}`)
	ask("POST", "/api/routines/check/run", "{}")
	for {
		got := ask("GET", "/api/routines", "")
		if strings.Contains(got, `"last_state":"nothing"`) || strings.Contains(got, `"last_state":"done"`) {
			break
		}
		if strings.Contains(got, `"last_state":"failed"`) || ctx.Err() != nil {
			t.Fatalf("the routine did not run: %s", got)
		}
		time.Sleep(200 * time.Millisecond)
	}

	if got := mustDocker(t, ctx, "exec", name, "incentru", "server", "apps"); !strings.Contains(got, "laptop") {
		t.Fatalf("server apps: %s", got)
	}
	if got := mustDocker(t, ctx, "exec", name, "incentru", "server", "status"); !strings.Contains(got, "runs in this container") || !strings.Contains(got, "1 paired") {
		t.Fatalf("server status: %s", got)
	}

	// Started again it knows the app and shows no code.
	compose("restart")
	healthy()
	ask("GET", "/api/me", "")
	out = logs()
	if n := strings.Count(out, "Pairing code for"); n != 1 {
		t.Fatalf("%d codes after a restart:\n%s", n, out)
	}
	if strings.Contains(out, "cannot run here") {
		t.Fatalf("routines or tasks do not run:\n%s", out)
	}
}

func TestTheFolderAContainerIsGiven(t *testing.T) {
	image := testImage(t)
	for _, c := range []struct {
		name    string
		user    string
		prepare string // run by root in the data folder
		want    string // in the log
	}{
		{"its own user's", "1000:1000", "chown 1000:1000 .", "Pairing code for"},
		{"another user's", "1000:1000", "true", "cannot write to its state folder"},
		{"with someone's files", "0:0", "mkdir photos && touch photos/1.jpg", "already holds something else (photos)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			dir := stateParent(t)
			run := append([]string{"run"}, platformArgs()...)
			mustDocker(t, ctx, append(run, "--rm", "-v", dir+"/data:/data", "-w", "/data", "alpine:3", "sh", "-c", c.prepare)...)
			name := filepath.Base(dir)
			mustDocker(t, ctx, append(run, "-d", "--name", name, "--user", c.user, "-v", dir+"/data:/var/lib/incentru", image)...)
			t.Cleanup(func() { _, _ = docker(context.Background(), "rm", "-f", "-v", name) })
			for {
				out, _ := docker(ctx, "logs", name)
				if strings.Contains(out, c.want) {
					break
				}
				if ctx.Err() != nil {
					t.Fatalf("no %q in:\n%s", c.want, out)
				}
				time.Sleep(200 * time.Millisecond)
			}
			owner := mustDocker(t, ctx, append(run, "--rm", "-v", dir+"/data:/data", "alpine:3", "stat", "-c", "%u %a", "/data")...)
			if c.user == "0:0" && strings.TrimSpace(owner) != fmt.Sprintf("0 %o", 0o755) {
				t.Fatalf("the refused folder changed: %s", owner)
			}
		})
	}
}
