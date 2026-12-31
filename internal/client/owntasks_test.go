// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func (fakeOps) ReadyTask(_ context.Context, key string) (OwnTaskLook, error) {
	return OwnTaskLook{Task: contract.OwnTask{Name: key}}, nil
}

func TestOpenReadyTask(t *testing.T) {
	h := newHarness(t)
	w := h.do("GET", "/api/ready-tasks/announcement", "", map[string]string{"Authorization": "Bearer " + h.session()})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "announcement") {
		t.Fatalf("open: %d %s", w.Code, w.Body.String())
	}
}

func (fakeOps) OpenOwnTask(_ context.Context, file string, systems map[string]string) (OwnTaskLook, error) {
	return OwnTaskLook{Task: contract.OwnTask{Name: systems["s"]}, Problem: file[:4]}, nil
}

func TestTheLargestTaskFileCanBeOpened(t *testing.T) {
	h := newHarness(t)
	header := map[string]string{"Authorization": "Bearer " + h.session(), "Content-Type": "application/json"}
	open := func(size int) (int, string) {
		body, err := json.Marshal(map[string]any{"file": strings.Repeat("\"\\", size/2), "systems": map[string]string{"s": "Example Shop"}})
		if err != nil {
			t.Fatal(err)
		}
		w := h.do("POST", "/api/own-tasks/open", string(body), header)
		return w.Code, w.Body.String()
	}
	if code, body := open(contract.MaxOwnFile); code != http.StatusOK || !strings.Contains(body, "Example Shop") {
		t.Fatalf("a file as large as a task's may be: %d %s", code, body)
	}
	if code, _ := open(4 * contract.MaxOwnFile); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("a file far too large: %d", code)
	}
}
