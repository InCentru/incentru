// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

type resealVectors struct {
	EarlierKey string `json:"earlier_key"`
	CurrentKey string `json:"current_key"`
	OrgID      string `json:"org_id"`
	Cases      []struct {
		Name        string          `json:"name"`
		Item        json.RawMessage `json:"item"`
		Plaintext   string          `json:"plaintext"`
		Context     string          `json:"context"`
		Search      []any           `json:"search"`
		SecretName  string          `json:"secret_name"`
		SecretValue string          `json:"secret_value"`
		Error       string          `json:"error"`
	} `json:"cases"`
}

func hexMaterial(t *testing.T, h string) string {
	t.Helper()
	b, err := hex.DecodeString(h)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// resealNode is a node of org-example holding earlier as an earlier key and current as its
// current key; either may be empty.
func resealNode(t *testing.T, cfg Config, earlier, current string) (*Agent, chan *agentv2.AgentMessage) {
	t.Helper()
	a, out := keyHolder(t, "agt_1", cfg)
	a.state.OrgID = "org-example"
	if earlier != "" {
		if err := a.setOrgKey(earlier); err != nil {
			t.Fatal(err)
		}
	}
	if current != "" {
		if err := a.setOrgKey(current); err != nil {
			t.Fatal(err)
		}
	}
	return a, out
}

func resealTask(id string, items []*agentv2.ResealItem, set func(*agentv2.Task)) *agentv2.Assign {
	task := &agentv2.Task{TaskId: id, SlotClass: "default", Kind: &agentv2.Task_Reseal{Reseal: &agentv2.Reseal{Items: items}}}
	if set != nil {
		set(task)
	}
	return &agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: task}
}

func blobFromJSON(t *testing.T, v any) *agentv2.SealedData {
	t.Helper()
	m, _ := v.(map[string]any)
	salt, err1 := base64.StdEncoding.DecodeString(fmt.Sprint(m["salt"]))
	ct, err2 := base64.StdEncoding.DecodeString(fmt.Sprint(m["ciphertext"]))
	if err1 != nil || err2 != nil {
		t.Fatalf("blob %v", v)
	}
	return &agentv2.SealedData{KeyId: fmt.Sprint(m["key_id"]), Salt: salt, Ciphertext: ct}
}

// The conformance vectors: every kind moves to the current key and opens there as the same kind.
func TestResealVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/reseal.json")
	if err != nil {
		t.Fatal(err)
	}
	var v resealVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	current := hexMaterial(t, v.CurrentKey)
	a, _ := resealNode(t, Config{}, hexMaterial(t, v.EarlierKey), current)
	a.state.OrgID = v.OrgID
	var items []*agentv2.ResealItem
	for _, c := range v.Cases {
		it := &agentv2.ResealItem{}
		if err := protojson.Unmarshal(c.Item, it); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		items = append(items, it)
	}
	a.onAssign(resealTask("vectors", items, nil))
	r := result(t, a, "vectors")
	out := r.GetSucceeded().GetOutputJson()
	if out == nil {
		t.Fatalf("result %v", r)
	}
	for _, c := range v.Cases {
		if c.Plaintext != "" && len(c.Plaintext) > 6 && strings.Contains(string(out), c.Plaintext) {
			t.Fatalf("%s: the output holds the plaintext", c.Name)
		}
	}
	if strings.Contains(string(out), "example-token") {
		t.Fatal("the output holds a secret")
	}
	var got struct {
		KeyID string           `json:"key_id"`
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	cur := runKeyOf(t, current)
	if got.KeyID != cur.ID() || len(got.Items) != len(v.Cases) {
		t.Fatalf("output key %s with %d items", got.KeyID, len(got.Items))
	}
	env, err := secrets.NewEnvelope(current)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range v.Cases {
		e := got.Items[i]
		if e["id"] != items[i].GetId() {
			t.Fatalf("%s: entry %v", c.Name, e)
		}
		switch {
		case c.Error != "":
			if e["error"] != c.Error || e["sealed"] != nil {
				t.Fatalf("%s: entry %v", c.Name, e)
			}
		case c.SecretName != "":
			ref, _ := e["ref"].(string)
			if id, _ := secrets.RefKeyID(ref); id != cur.ID() {
				t.Fatalf("%s: ref under %s", c.Name, id)
			}
			if name, value, err := env.Get(ref); err != nil || name != c.SecretName || value != c.SecretValue {
				t.Fatalf("%s: ref opens to %q %q, %v", c.Name, name, value, err)
			}
		default:
			d := blobFromJSON(t, e["sealed"])
			if d.GetKeyId() != cur.ID() {
				t.Fatalf("%s: sealed under %s", c.Name, d.GetKeyId())
			}
			var plain []byte
			if c.Context == "" {
				plain, err = rundata.Open(cur, d)
				// Run data never opens as a Poll event.
				if _, perr := rundata.OpenAs(cur, pollEventContext(cur.ID()), d); perr == nil {
					t.Fatalf("%s: run data opens as a Poll event", c.Name)
				}
			} else {
				plain, err = rundata.OpenAs(cur, c.Context, d)
				if _, rerr := rundata.Open(cur, d); rerr == nil {
					t.Fatalf("%s: opens as run data", c.Name)
				}
			}
			if err != nil || string(plain) != c.Plaintext {
				t.Fatalf("%s: opens to %q, %v", c.Name, plain, err)
			}
			if c.Search != nil && !reflect.DeepEqual(e["search"], c.Search) {
				t.Fatalf("%s: search %v, want %v", c.Name, e["search"], c.Search)
			}
			if c.Search == nil && e["search"] != nil {
				t.Fatalf("%s: search %v, want none", c.Name, e["search"])
			}
		}
	}
}

func TestResealReleases(t *testing.T) {
	m1, m2 := secrets.NewOrgKey(), secrets.NewOrgKey()
	k1 := runKeyOf(t, m1)
	item := []*agentv2.ResealItem{{Id: "a", Kind: &agentv2.ResealItem_RunData{RunData: sealed(t, k1, `1`)}}}
	released := func(a *Agent, id string, set func(*agentv2.Task)) agentv2.ReleaseReason {
		a.onAssign(resealTask(id, item, set))
		return result(t, a, id).GetReleased().GetReason()
	}

	onlyEarlier, _ := resealNode(t, Config{}, "", "")
	if err := onlyEarlier.addEarlierOrgKey(m1); err != nil {
		t.Fatal(err)
	}
	if got := released(onlyEarlier, "no-current", nil); got != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
		t.Fatalf("with no current key: %v", got)
	}
	notHeld, _ := resealNode(t, Config{}, "", m2)
	if got := released(notHeld, "not-held", nil); got != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
		t.Fatalf("with an item under a key it does not hold: %v", got)
	}
	both, _ := resealNode(t, Config{}, m1, m2)
	if got := released(both, "sealed", func(t *agentv2.Task) { t.SealRunData = true }); got != agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED {
		t.Fatalf("with seal_run_data: %v", got)
	}
}

func TestResealRefusesMalformedItems(t *testing.T) {
	m1, m2 := secrets.NewOrgKey(), secrets.NewOrgKey()
	a, _ := resealNode(t, Config{}, m1, m2)
	k1 := runKeyOf(t, m1)
	runItem := func(id string) *agentv2.ResealItem {
		return &agentv2.ResealItem{Id: id, Kind: &agentv2.ResealItem_RunData{RunData: sealed(t, k1, `1`)}}
	}
	many := make([]*agentv2.ResealItem, maxResealItems+1)
	for i := range many {
		many[i] = runItem(fmt.Sprint("i", i))
	}
	chat := &agentv2.ResealItem{Id: "c", Kind: &agentv2.ResealItem_Chat{Chat: &agentv2.ResealChat{
		Kind: "secret", ChatId: "chat-1", UserId: "user-1", Blob: sealed(t, k1, `1`)}}}
	pollSearch := &agentv2.ResealItem{Id: "p", Kind: &agentv2.ResealItem_PollEvent{PollEvent: sealed(t, k1, `1`)}, SearchAs: "x"}
	for name, items := range map[string][]*agentv2.ResealItem{
		"too many":         many,
		"a repeated id":    {runItem("a"), runItem("a")},
		"a malformed id":   {runItem("a:b")},
		"no kind":          {{Id: "a"}},
		"a bad chat kind":  {chat},
		"search on a poll": {pollSearch},
	} {
		id := strings.ReplaceAll(name, " ", "-")
		a.onAssign(resealTask(id, items, nil))
		if r := result(t, a, id); r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
			t.Fatalf("%s: %v", name, r)
		}
	}
}

func TestResealIsRefusedUnderOrgKeyNever(t *testing.T) {
	a, _ := resealNode(t, Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}}, "", "")
	a.onAssign(resealTask("locked", []*agentv2.ResealItem{{Id: "a"}}, nil))
	refusedWith(t, result(t, a, "locked"))
}
