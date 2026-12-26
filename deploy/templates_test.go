// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"encoding/xml"
	"os"
	"strings"
	"testing"
)

const (
	image  = "ghcr.io/incentru/incentru:latest"
	folder = "/var/lib/incentru"
	port   = "7438"
)

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTemplatesAgree(t *testing.T) {
	dockerfile := read(t, "../Dockerfile")
	for _, want := range []string{"INCENTRU_STATE_DIR=" + folder, "EXPOSE " + port, `CMD ["server", "run"]`, "INCENTRU_CONTAINER=1"} {
		if !strings.Contains(dockerfile, want) {
			t.Errorf("the Dockerfile has no %q", want)
		}
	}
	const rights = "cap_drop: [ALL]\n    cap_add: [CHOWN, DAC_OVERRIDE, SETGID, SETUID]\n    security_opt: [\"no-new-privileges:true\"]\n    read_only: true\n"
	for name, wants := range map[string][]string{
		"compose/compose.yaml":                      {"image: " + image, port + ":" + port, ":" + folder, `user: "0:0"`, rights},
		"casaos/compose.yaml":                       {"image: " + image, "target: " + port, "target: " + folder, `user: "0:0"`, rights},
		"umbrel/incentru-server/docker-compose.yml": {"image: " + image, port + ":" + port, ":" + folder},
		"umbrel/incentru-server/umbrel-app.yml":     {"id: incentru-server", "port: " + port},
		"umbrel/umbrel-app-store.yml":               {"id: incentru\n"},
		"home-assistant/incentru/Dockerfile":        {"FROM " + image, "USER 0:0", "INCENTRU_STATE_DIR=/data"},
		"home-assistant/incentru/config.yaml":       {port + "/tcp: " + port},
	} {
		text := read(t, name)
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s has no %q", name, want)
			}
		}
	}
}

func TestUnraidTemplate(t *testing.T) {
	var c struct {
		Repository, ExtraParams string
		Config                  []struct {
			Target string `xml:"Target,attr"`
			Type   string `xml:"Type,attr"`
		}
	}
	if err := xml.Unmarshal([]byte(read(t, "unraid/incentru.xml")), &c); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, x := range c.Config {
		got[x.Type] += x.Target + " "
	}
	if c.Repository != image || got["Port"] != port+" " || got["Path"] != folder+" " {
		t.Errorf("template: %s %v", c.Repository, got)
	}
	for _, want := range []string{"--user=0:0", "--cap-drop=ALL", "--cap-add=CHOWN", "--cap-add=DAC_OVERRIDE", "--cap-add=SETGID", "--cap-add=SETUID", "--read-only"} {
		if !strings.Contains(c.ExtraParams, want) {
			t.Errorf("no %s", want)
		}
	}
}
