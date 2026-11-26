// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Active Directory grants "Reset password" as an extended right in an entry's DACL, not as write
// access to an attribute, so the connection test reads the DACL of a sample account and checks it
// for the bind account's SIDs. Only reads; any doubt is reported as "couldn't tell".

var (
	// The User-Force-Change-Password (Reset Password) extended right.
	guidResetPassword = mustGUID("00299570-246d-11d0-a768-00aa006e0529")
	// The user object class.
	guidUserClass = mustGUID("bf967aba-0de6-11d0-a285-00aa003049e2")
)

const (
	aceAllowed       = 0x00
	aceDenied        = 0x01
	aceAllowedObject = 0x05
	aceDeniedObject  = 0x06

	aceInheritOnly = 0x08

	rightControlAccess = 0x00000100
	rightGenericAll    = 0x10000000
	rightFullControl   = 0x000F01FF

	aceObjectTypePresent    = 0x1
	aceInheritedTypePresent = 0x2
)

var errShortSD = errors.New("the security descriptor is truncated")

// mustGUID turns a GUID string into AD's byte order: the first three groups little-endian, the
// rest as written.
func mustGUID(s string) [16]byte {
	raw, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	if err != nil || len(raw) != 16 {
		panic("bad GUID " + s)
	}
	var g [16]byte
	g[0], g[1], g[2], g[3] = raw[3], raw[2], raw[1], raw[0]
	g[4], g[5] = raw[5], raw[4]
	g[6], g[7] = raw[7], raw[6]
	copy(g[8:], raw[8:])
	return g
}

// sidString renders a binary SID as S-1-5-21-...; n is the number of bytes it takes.
func sidString(b []byte) (s string, n int, err error) {
	if len(b) < 8 {
		return "", 0, errShortSD
	}
	count := int(b[1])
	n = 8 + 4*count
	if len(b) < n {
		return "", 0, errShortSD
	}
	var auth uint64
	for _, x := range b[2:8] {
		auth = auth<<8 | uint64(x)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "S-%d-%d", b[0], auth)
	for i := 0; i < count; i++ {
		fmt.Fprintf(&sb, "-%d", binary.LittleEndian.Uint32(b[8+4*i:]))
	}
	return sb.String(), n, nil
}

// canResetPassword says whether a self-relative security descriptor's DACL lets any of sids
// reset the entry's password. The first matching ACE decides, as in Windows' access check; no
// match is false.
func canResetPassword(sd []byte, sids map[string]bool) (bool, error) {
	if len(sd) < 20 {
		return false, errShortSD
	}
	off := int(binary.LittleEndian.Uint32(sd[16:20]))
	if off == 0 || binary.LittleEndian.Uint16(sd[2:4])&0x0004 == 0 {
		return false, errors.New("the security descriptor has no DACL")
	}
	if off+8 > len(sd) {
		return false, errShortSD
	}
	count := int(binary.LittleEndian.Uint16(sd[off+4:]))
	p := off + 8
	for i := 0; i < count; i++ {
		if p+4 > len(sd) {
			return false, errShortSD
		}
		typ, flags, size := sd[p], sd[p+1], int(binary.LittleEndian.Uint16(sd[p+2:]))
		if size < 8 || p+size > len(sd) {
			return false, errShortSD
		}
		ace := sd[p : p+size]
		p += size
		if flags&aceInheritOnly != 0 {
			continue
		}
		var mask uint32
		var body []byte
		var objType, inherited *[16]byte
		switch typ {
		case aceAllowed, aceDenied:
			mask, body = binary.LittleEndian.Uint32(ace[4:]), ace[8:]
		case aceAllowedObject, aceDeniedObject:
			if len(ace) < 12 {
				return false, errShortSD
			}
			mask = binary.LittleEndian.Uint32(ace[4:])
			of := binary.LittleEndian.Uint32(ace[8:])
			body = ace[12:]
			for _, bit := range []uint32{aceObjectTypePresent, aceInheritedTypePresent} {
				if of&bit == 0 {
					continue
				}
				if len(body) < 16 {
					return false, errShortSD
				}
				var g [16]byte
				copy(g[:], body[:16])
				body = body[16:]
				if bit == aceObjectTypePresent {
					objType = &g
				} else {
					inherited = &g
				}
			}
		default:
			continue
		}
		sid, _, err := sidString(body)
		if err != nil {
			return false, err
		}
		if !sids[sid] {
			continue
		}
		grants := mask&rightGenericAll != 0 || mask&rightFullControl == rightFullControl ||
			(mask&rightControlAccess != 0 && (objType == nil || *objType == guidResetPassword))
		if !grants || (inherited != nil && *inherited != guidUserClass) {
			continue
		}
		return typ == aceAllowed || typ == aceAllowedObject, nil
	}
	return false, nil
}
