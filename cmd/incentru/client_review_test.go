// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/reveal"
)

// reviewSession keeps a session that read the demo system with every value sent as read: its
// contact field was shown and looked like email addresses, its name field was hidden.
func reviewSession(t *testing.T) (*nodeOps, context.Context, string) {
	t.Helper()
	ops, ctx := testOps(t, nil), context.Background()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "demo", Connector: "echo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.SetMasking(ctx, client.MaskingEdit{Level: masking.Real}); err != nil {
		t.Fatal(err)
	}
	store, err := local.Open(ops.directory)
	if err != nil {
		t.Fatal(err)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	w, err := reveal.New(ops.directory, env, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Add(reveal.Line{Kind: reveal.KindCall, Tool: "demo__find", Connection: "demo", OK: true,
		Output: "[name 1]", Fields: []reveal.FieldCount{
			{Field: "contact", Shown: 3, Looks: map[string]int{masking.DetectEmail: 3}},
			{Field: "name", Hidden: 3},
			{Field: "password", LeftOut: 3},
		}}); err != nil {
		t.Fatal(err)
	}
	return ops, ctx, w.ID()
}

func TestSessionFieldsCountsAndSuggests(t *testing.T) {
	ops, ctx, id := reviewSession(t)
	got, err := ops.SessionFields(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Shown != 3 || got.Hidden != 3 || got.LeftOut != 3 || len(got.Systems) != 1 || len(got.Systems[0].Fields) != 3 {
		t.Fatalf("fields = %+v", got)
	}
	if len(got.Suggestions) != 1 || got.Suggestions[0].Field != "contact" || got.Suggestions[0].Do != "hide" ||
		!strings.Contains(got.Suggestions[0].Why, "3 of the values your AI saw looked like email addresses") {
		t.Fatalf("suggestions = %+v", got.Suggestions)
	}
	for _, f := range got.Systems[0].Fields {
		if f.Field == "password" && (f.Share.OK || f.Share.Why != whyCredential) {
			t.Fatalf("password can be shared: %+v", f)
		}
	}
}

func TestCorrectFieldSavesAnException(t *testing.T) {
	ops, ctx, id := reviewSession(t)
	v, err := ops.CorrectField(ctx, client.FieldCorrection{Connection: "demo", Field: "contact", Do: "hide"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Exceptions) != 1 || v.Exceptions[0] != (client.Exception{Field: "contact", Connection: "demo", Rule: masking.Standin}) {
		t.Fatalf("exceptions = %+v", v.Exceptions)
	}
	got, _ := ops.SessionFields(ctx, id)
	if len(got.Suggestions) != 0 {
		t.Fatalf("a field the owner chose is still suggested: %+v", got.Suggestions)
	}

	// Sharing everywhere replaces the field's choice for the one system.
	v, err = ops.CorrectField(ctx, client.FieldCorrection{Field: "contact", Do: "share", Everywhere: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Exceptions) != 1 || v.Exceptions[0] != (client.Exception{Field: "contact", Rule: masking.Real}) {
		t.Fatalf("exceptions = %+v", v.Exceptions)
	}

	_, err = ops.CorrectField(ctx, client.FieldCorrection{Connection: "demo", Field: "password", Do: "share"})
	wantProblem(t, err, http.StatusConflict)
}
