// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package admission_test

import (
	"testing"

	"github.com/InCentru/incentru/internal/admission"
	"github.com/InCentru/incentru/internal/admission/admissiontest"
)

// TestSetupKeyAdmissionVectors runs the console's setup key vectors through the check: every
// valid admission is admitted, every refusal refused.
func TestSetupKeyAdmissionVectors(t *testing.T) {
	valid, invalid := admissiontest.Load(t)
	for _, c := range valid {
		t.Run(c.Name, func(t *testing.T) {
			if err := admission.Admitted(c.Head, c.Admission, c.EncryptionKey, c.At); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
	for _, c := range invalid {
		t.Run(c.Name, func(t *testing.T) {
			if err := admission.Admitted(c.Head, c.Admission, c.EncryptionKey, c.At); err == nil {
				t.Errorf("admitted, but %s", c.Reason)
			} else {
				t.Logf("%s: %v", c.Reason, err)
			}
		})
	}
}

// TestVerifyIgnoresExpiry checks that Verify accepts an admission whose setup key has expired
// since: the node was admitted when it enrolled.
func TestVerifyIgnoresExpiry(t *testing.T) {
	_, invalid := admissiontest.Load(t)
	for _, c := range invalid {
		if c.Name != "expired" {
			continue
		}
		if _, err := admission.Verify(c.Head, c.Admission, c.EncryptionKey); err != nil {
			t.Fatalf("refused: %v", err)
		}
		return
	}
	t.Fatal("no expired vector")
}
