// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/binary"
	"testing"
)

// sidBytes encodes S-1-5-21-a-b-c-rid.
func sidBytes(subs ...uint32) []byte {
	b := []byte{1, byte(len(subs)), 0, 0, 0, 0, 0, 5}
	for _, s := range subs {
		b = binary.LittleEndian.AppendUint32(b, s)
	}
	return b
}

// objectACE builds an object ACE granting or denying mask, for an optional object type.
func objectACE(typ byte, mask uint32, objType *[16]byte, sid []byte) []byte {
	body := binary.LittleEndian.AppendUint32(nil, mask)
	var flags uint32
	var guids []byte
	if objType != nil {
		flags |= aceObjectTypePresent
		guids = append(guids, objType[:]...)
	}
	body = binary.LittleEndian.AppendUint32(body, flags)
	body = append(append(body, guids...), sid...)
	h := []byte{typ, 0}
	h = binary.LittleEndian.AppendUint16(h, uint16(4+len(body)))
	return append(h, body...)
}

// securityDescriptor wraps ACEs in a self-relative security descriptor with only a DACL.
func securityDescriptor(aces ...[]byte) []byte {
	var all []byte
	for _, a := range aces {
		all = append(all, a...)
	}
	acl := []byte{2, 0}
	acl = binary.LittleEndian.AppendUint16(acl, uint16(8+len(all)))
	acl = binary.LittleEndian.AppendUint16(acl, uint16(len(aces)))
	acl = append(append(acl, 0, 0), all...)
	sd := []byte{1, 0}
	sd = binary.LittleEndian.AppendUint16(sd, 0x8004) // self-relative, DACL present
	sd = binary.LittleEndian.AppendUint32(sd, 0)
	sd = binary.LittleEndian.AppendUint32(sd, 0)
	sd = binary.LittleEndian.AppendUint32(sd, 0)
	sd = binary.LittleEndian.AppendUint32(sd, 20)
	return append(sd, acl...)
}

func TestCanResetPassword(t *testing.T) {
	helpdesk := sidBytes(21, 1, 2, 3, 1105)
	other := sidBytes(21, 1, 2, 3, 1200)
	sids := map[string]bool{"S-1-5-21-1-2-3-1105": true, "S-1-1-0": true}
	allow := objectACE(aceAllowedObject, rightControlAccess, &guidResetPassword, helpdesk)
	deny := objectACE(aceDeniedObject, rightControlAccess, &guidResetPassword, helpdesk)
	cases := []struct {
		name string
		sd   []byte
		want bool
	}{
		{"allowed", securityDescriptor(objectACE(aceAllowedObject, rightControlAccess, &guidResetPassword, other), allow), true},
		{"denied first", securityDescriptor(deny, allow), false},
		{"another right", securityDescriptor(objectACE(aceAllowedObject, rightControlAccess, &guidUserClass, helpdesk)), false},
		{"full control", securityDescriptor(objectACE(aceAllowedObject, rightFullControl, nil, helpdesk)), true},
		{"no ACE", securityDescriptor(), false},
	}
	for _, c := range cases {
		got, err := canResetPassword(c.sd, sids)
		if err != nil || got != c.want {
			t.Errorf("%s: got %v, %v; want %v", c.name, got, err, c.want)
		}
	}
	whole := securityDescriptor(allow)
	if _, err := canResetPassword(whole[:len(whole)-6], sids); err == nil {
		t.Error("a truncated security descriptor was read")
	}
}

func TestSIDString(t *testing.T) {
	if s, n, err := sidString(sidBytes(21, 1, 2, 3, 500)); err != nil || s != "S-1-5-21-1-2-3-500" || n != 28 {
		t.Fatalf("got %q %d %v", s, n, err)
	}
}
