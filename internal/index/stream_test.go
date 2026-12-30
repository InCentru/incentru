// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestASnapshotIsReadAndWrittenAsJSON(t *testing.T) {
	at, yes := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC), true
	full := Snapshot{Format: snapFormat, Conn: "c1", ConnName: "Base <1>", Connector: "ldap", At: at, LastFull: at, MembersUnread: true,
		Accounts: []Account{{ID: "1", Name: "Ada \"A\" Example", Emails: []string{"ada@example.org"}, NotKnown: []string{"off"}, TwoStep: &yes, LastSignIn: at}, {ID: "2", Groups: []string{"Staff"}}},
		Groups:   []Group{{ID: "g", Name: "Staff", Members: []string{"1", "2"}, Facts: []Fact{{Label: "Type", Value: "Security"}}}},
		Records:  []Record{{Kind: "ticket", ID: "7", Open: &yes, Links: []Link{{Label: "For", Kind: "person", Values: []string{"1"}}}}},
		Labels:   map[string]string{"person": "People"}, Entries: []SnapshotEntry{{Kind: "person", Label: "People", Short: true}}}
	for name, s := range map[string]Snapshot{"full": full, "without things": {Conn: "c1"}, "only records": {Conn: "c1", Records: full.Records}} {
		plain, err := json.Marshal(&s)
		if err != nil {
			t.Fatal(err)
		}
		var got Snapshot
		if err := got.read(bytes.NewReader(plain)); err != nil || !reflect.DeepEqual(got, s) {
			t.Errorf("%s: read %+v, %v", name, got, err)
		}
		var buf bytes.Buffer
		if err := s.write(&buf); err != nil {
			t.Fatal(err)
		}
		var back Snapshot
		if err := json.Unmarshal(buf.Bytes(), &back); err != nil || !reflect.DeepEqual(back, s) {
			t.Errorf("%s: wrote %s, %v", name, buf.Bytes(), err)
		}
	}
	var got Snapshot
	odd := `{"later":{"a":[1]},"accounts":null,"groups":[],"records":[{"kind":"page","id":"1","later":2}],"conn":"c2"}`
	if err := got.read(strings.NewReader(odd)); err != nil || got.Conn != "c2" || len(got.Accounts)+len(got.Groups) != 0 || len(got.Records) != 1 {
		t.Errorf("unknown keys and empty lists: %+v, %v", got, err)
	}
	for _, bad := range []string{"", "[]", `{"conn":"c1"`, `{"accounts":{}}`, `{"accounts":[{"id":"1"}`} {
		if err := new(Snapshot).read(strings.NewReader(bad)); err == nil {
			t.Errorf("%q was read", bad)
		}
	}
}
