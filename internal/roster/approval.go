package roster

import (
	"errors"
	"fmt"
	"strings"

	"github.com/InCentru/incentru/internal/strictjson"
)

// Device is a member's device the administrators approved, or an administrator device of the
// head (approved for its own user). Keys are SubjectPublicKeyInfo DER.
type Device struct {
	ID            string
	User          string
	EncryptionKey []byte
	SigningKey    []byte
}

// VerifyApproval verifies an administrator's approval of a member's device against head and
// returns the approved device (TS verifyApproval). The signer must be an administrator device
// of head: the kit never approves, and a removed administrator's approvals stop counting.
//
// Callers pass the current head every time (no cache), and check Device.User is the person
// they encrypt for.
func (head *Version) VerifyApproval(statement []byte, signer string, signature []byte) (Device, error) {
	if !strings.HasPrefix(signer, DevicePrefix) {
		return Device{}, errors.New("only an administrator's device approves members")
	}
	h, ok := head.holder(signer)
	if !ok {
		return Device{}, fmt.Errorf("%s isn't an administrator any more", signer)
	}
	if !verifySignature(h.SigningKey, ApprovalContext, statement, signature) {
		return Device{}, errors.New("the approval's signature doesn't verify")
	}
	d, org, err := parseApproval(statement)
	if err != nil {
		return Device{}, err
	}
	if org != head.Org {
		return Device{}, errors.New("the approval is for another organisation")
	}
	return d, nil
}

// RosterDevices returns the administrator devices of head that belong to user: each counts as
// approved for its own user without an approval.
func (head *Version) RosterDevices(user string) []Device {
	var out []Device
	for _, h := range head.Admins {
		if strings.HasPrefix(h.ID, DevicePrefix) && h.User == user {
			out = append(out, Device{ID: h.ID, User: h.User, EncryptionKey: h.EncryptionKey, SigningKey: h.SigningKey})
		}
	}
	return out
}

func parseApproval(statement []byte) (Device, string, error) {
	const what = "approval"
	if len(statement) > MaxStatement {
		return Device{}, "", errors.New("the approval is too large")
	}
	o, err := strictjson.Parse(statement, what)
	if err != nil {
		return Device{}, "", err
	}
	if err := strictjson.OnlyFields(o, what, "v", "org", "user", "device", "encryption_public_key", "signing_public_key", "approved_at"); err != nil {
		return Device{}, "", err
	}
	if !strictjson.IsOne(o, "v") {
		return Device{}, "", errors.New("the approval is not v1")
	}
	var f [6]string
	for i, key := range []string{"org", "user", "device", "encryption_public_key", "signing_public_key", "approved_at"} {
		if f[i], err = strictjson.Str(o, key, what); err != nil {
			return Device{}, "", err
		}
	}
	org, user, id := f[0], f[1], f[2]
	if !strings.HasPrefix(id, DevicePrefix) {
		return Device{}, "", errors.New("only a device is approved")
	}
	if user == "" {
		return Device{}, "", errors.New("the approval has no user")
	}
	enc, sig, err := checkHolder(id, f[3], f[4])
	if err != nil {
		return Device{}, "", err
	}
	return Device{ID: id, User: user, EncryptionKey: enc, SigningKey: sig}, org, nil
}
