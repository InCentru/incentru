// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package roster

import (
	"errors"
	"fmt"
	"strings"

	"github.com/InCentru/incentru/contract"
)

// OversightContext signs an oversight document (contract.OversightDocument).
const OversightContext = "incentru-oversight:v1"

// VerifyOversight verifies an oversight document against head and returns it with the signer's
// signing key. The signer must be an administrator device of head. Whether the document is newer
// than another is the caller's to check.
func (head *Version) VerifyOversight(statement []byte, signer string, signature []byte) (*contract.OversightDocument, []byte, error) {
	if !strings.HasPrefix(signer, DevicePrefix) {
		return nil, nil, errors.New("only an administrator's device signs what the organisation collects")
	}
	h, ok := head.holder(signer)
	if !ok {
		return nil, nil, fmt.Errorf("%s isn't an administrator any more", signer)
	}
	doc, err := OversightSignedBy(h.SigningKey, statement, signature)
	if err != nil {
		return nil, nil, err
	}
	if doc.Org != head.Org {
		return nil, nil, errors.New("the oversight document is for another organisation")
	}
	return doc, h.SigningKey, nil
}

// OversightSignedBy reads an oversight document that signingKey, a SubjectPublicKeyInfo DER, signed.
func OversightSignedBy(signingKey, statement, signature []byte) (*contract.OversightDocument, error) {
	if !verifySignature(signingKey, OversightContext, statement, signature) {
		return nil, errors.New("the oversight document's signature doesn't verify")
	}
	return contract.ParseOversight(statement)
}
