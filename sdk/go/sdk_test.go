// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !wasip1

package incentru

import (
	"encoding/json"
	"strings"
	"testing"
)

func answer(t *testing.T, env string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(handle([]byte(env)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestHandle(t *testing.T) {
	Action("echo", func(c *Call) (any, error) {
		var in struct{ Text string }
		if err := c.Decode(&in); err != nil {
			return nil, err
		}
		return map[string]any{"text": in.Text, "region": c.Config("region")}, nil
	})
	Action("fail", func(*Call) (any, error) { return nil, Errorf(CodeNotFound, "no such ticket") })
	Action("list", func(*Call) (any, error) { return []int{1}, nil })
	Action("boom", func(*Call) (any, error) { panic("boom") })
	Test(func(*Call) (any, error) { return map[string]any{"ok": true}, nil })

	out := answer(t, `{"host":1,"op":"describe"}`)
	d, _ := json.Marshal(out["output"])
	if string(d) != `{"actions":["boom","echo","fail","list"],"capabilities":["test"]}` {
		t.Fatalf("describe: %s", d)
	}
	out = answer(t, `{"host":1,"op":"invoke","action":"echo","input":{"text":"hi"},"connection":{"region":"eu"}}`)
	if o, _ := out["output"].(map[string]any); o["text"] != "hi" || o["region"] != "eu" {
		t.Fatalf("echo: %v", out)
	}
	for env, code := range map[string]string{
		`{"op":"invoke","action":"fail"}`: CodeNotFound,
		`{"op":"invoke","action":"list"}`: CodePermanent,
		`{"op":"invoke","action":"boom"}`: CodePermanent,
		`{"op":"invoke","action":"nope"}`: CodeInvalidInput,
		`{"op":"search"}`:                 CodePermanent,
		`{"host":2,"op":"test"}`:          CodePermanent,
	} {
		e, _ := answer(t, env)["error"].(map[string]any)
		if e["code"] != code {
			t.Errorf("%s: %v, want %s", env, e, code)
		}
	}
}

func TestSend(t *testing.T) {
	var sent map[string]any
	roundTrip = func(req []byte) []byte {
		_ = json.Unmarshal(req, &sent)
		return []byte(`{"status":200,"headers":{"content-type":"application/json"},"body":"{\"id\":7}"}`)
	}
	secretTag = "0123456789abcdef0123456789abcdef"
	defer func() { secretTag = "" }()
	resp, err := Send(Request{Method: "POST", Path: "/tickets", JSON: map[string]any{"subject": "x"},
		Header: map[string]string{"X-Key": Secret("api_key")}, NoAuth: true})
	if err != nil || resp.Status != 200 {
		t.Fatal(resp, err)
	}
	var body struct{ ID int }
	if err := resp.JSON(&body); err != nil || body.ID != 7 {
		t.Fatal(body, err)
	}
	if sent["auth"] != false || sent["headers"].(map[string]any)["X-Key"] != "{{secret.api_key@0123456789abcdef0123456789abcdef}}" {
		t.Fatalf("sent %v", sent)
	}
	if Base64(Secret("k")) != "{{secret.k|base64@0123456789abcdef0123456789abcdef}}" {
		t.Fatal(Base64(Secret("k")))
	}
	roundTrip = func([]byte) []byte {
		return []byte(`{"error":{"code":"refused","message":"the request would leave the API"}}`)
	}
	if _, err := Get("//elsewhere", nil); err == nil || !strings.Contains(err.Error(), "leave") {
		t.Fatal(err)
	}
}
