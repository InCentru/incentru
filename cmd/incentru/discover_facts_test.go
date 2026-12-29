// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

// An AI tool that reads an old script has to find out where a directory keeps the last sign-in, so
// what discover says about it is not hidden. People still are.
func TestAnAIToolReadsWhichFactsADirectoryKeeps(t *testing.T) {
	r := exampleOrg(t)
	ai := startMCP(t, r.env)
	defer ai.close()
	out := ai.call("discover", map[string]any{"connection": demoDirectoryName}).text
	want(t, "discover", out, `"end_date":{"is_kept":false`, `"read_from":{"authTimestamp":true}`, `"telephoneNumber":true`)
	for _, person := range []string{"mei.chen", "Mei Chen", "uid="} {
		if strings.Contains(out, person) {
			t.Errorf("discover names %q: %s", person, out)
		}
	}
	found := ai.call("read_"+demoDirectoryName+"__search", map[string]any{"input": map[string]any{
		"filter": "(uid=mei.chen)", "facts": []any{"last_sign_in", "turned_off", "end_date"}, "attributes": []any{"uid"}}}).text
	want(t, "search", found, `"turned_off":false`, `"not_kept":{"end_date":true}`)
	t.Log(out, found)
}
