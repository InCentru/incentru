// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

type listOps struct {
	fakeOps
	read    *ListFile
	without *[]int
}

func (o listOps) ReadList(_ context.Context, f ListFile) (ListDraft, error) {
	*o.read = f
	return ListDraft{Draft: "d1", Columns: []string{"Product"}, Count: 2, Match: map[string]string{"Product": "product"}}, nil
}
func (o listOps) List(_ context.Context, id string) (ListView, error) {
	return ListView{ID: id, State: "done", ListCounts: ListCounts{Done: 1}, Rows: []ListRow{{N: 2, Name: "Mug", State: "done"}}}, nil
}
func (o listOps) RunList(_ context.Context, id string, without []int) (ListView, error) {
	*o.without = without
	return ListView{ID: id, State: "running"}, nil
}

func TestLists(t *testing.T) {
	h := newHarness(t)
	var read ListFile
	var without []int
	h.s.ops = listOps{read: &read, without: &without}
	if w := h.do("POST", "/api/lists/read", `{"task":"t"}`, nil); w.Code != 401 {
		t.Fatalf("without a session: %d", w.Code)
	}
	auth := map[string]string{"Authorization": "Bearer " + h.session()}
	file := func(size int) string {
		return fmt.Sprintf(`{"task":"t","name":"a.csv","data":%q}`, strings.Repeat("A", size))
	}
	// A spreadsheet of several megabytes is read; one past the limit is not.
	if w := h.do("POST", "/api/lists/read", file(8<<20), auth); w.Code != 200 || len(read.Data) != 8<<20 || !strings.Contains(w.Body.String(), `"draft":"d1"`) {
		t.Errorf("read: %d %.200s", w.Code, w.Body)
	}
	if w := h.do("POST", "/api/lists/read", file(maxListBody), auth); w.Code < 400 {
		t.Errorf("a file past the limit: %d", w.Code)
	}
	if w := h.do("POST", "/api/lists/l1/run", `{"without":[3,5]}`, auth); w.Code != 200 || !slices.Equal(without, []int{3, 5}) {
		t.Errorf("run: %d %v", w.Code, without)
	}
	if w := h.do("GET", "/api/lists/l1", "", auth); !strings.Contains(w.Body.String(), `"name":"Mug"`) {
		t.Errorf("with rows: %s", w.Body)
	}
	if w := h.do("GET", "/api/lists/l1?rows=no", "", auth); w.Code != 200 || strings.Contains(w.Body.String(), "Mug") || !strings.Contains(w.Body.String(), `"done":1`) {
		t.Errorf("progress only: %d %s", w.Code, w.Body)
	}
}
