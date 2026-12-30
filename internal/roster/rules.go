// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package roster

import (
	"errors"
	"fmt"
	"strings"

	"github.com/InCentru/incentru/contract"
)

// RulesContext signs a rules document (contract.RulesDocument).
const RulesContext = "incentru-rules:v1"

// VerifyRules verifies a rules document against head and returns it with the signer's signing key.
// The signer must be an administrator device of head. Whether the document is newer than another is
// the caller's to check.
func (head *Version) VerifyRules(statement []byte, signer string, signature []byte) (*contract.RulesDocument, []byte, error) {
	if !strings.HasPrefix(signer, DevicePrefix) {
		return nil, nil, errors.New("only an administrator's device signs the rules")
	}
	h, ok := head.holder(signer)
	if !ok {
		return nil, nil, fmt.Errorf("%s isn't an administrator any more", signer)
	}
	doc, err := RulesSignedBy(h.SigningKey, statement, signature)
	if err != nil {
		return nil, nil, err
	}
	if doc.Org != head.Org {
		return nil, nil, errors.New("the rules are for another organisation")
	}
	return doc, h.SigningKey, nil
}

// RulesSignedBy reads a rules document that signingKey, a SubjectPublicKeyInfo DER, signed.
func RulesSignedBy(signingKey, statement, signature []byte) (*contract.RulesDocument, error) {
	if !verifySignature(signingKey, RulesContext, statement, signature) {
		return nil, errors.New("the rules' signature doesn't verify")
	}
	return contract.ParseRules(statement)
}

// Manages reports whether user has an administrator's device in head.
func (head *Version) Manages(user string) bool {
	return user != "" && len(head.RosterDevices(user)) > 0
}
