// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"math/big"
	"reflect"
	"strings"
	"testing"
)

func TestAValueThatIsNotTextIsNeverSent(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1)}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString
	photo := b64([]byte("\xff\xd8\xff\xe0" + strings.Repeat("\x9c\x01", 3070)))
	for want, v := range map[string]string{
		Photo: photo, Certificate: b64(der), File: b64([]byte("%PDF-1.7\n" + strings.Repeat("\x9c\x01", 500))),
	} {
		if kind, size := NotText(v); kind != want || size != len(v)/4*3-strings.Count(v, "=") {
			t.Errorf("%s: %q, %d bytes", want, kind, size)
		}
		// Even where everything is shown, and in free text, only a placeholder is sent, and it
		// still stands for the value.
		for _, field := range []string{"department", "notes"} {
			for _, rule := range []string{Real, Record, Summary} {
				s := Default("")
				s.Level = "real"
				s.Exceptions = append(s.Exceptions, Exception{Field: field, Rule: rule})
				table := NewTable()
				in := map[string]any{field: v, "list": []any{v}}
				out := Mask(in, table, s, "c1", "", 0).(map[string]any)
				if tok, _ := out[field].(string); !strings.HasPrefix(tok, "[") || len(tok) > 40 {
					t.Errorf("%s in %s with %s: %.80v", want, field, rule, out[field])
				}
				if got := table.Reveal(out); !reflect.DeepEqual(got, in) {
					t.Errorf("%s in %s with %s does not come back", want, field, rule)
				}
			}
		}
	}
	for _, v := range []string{"", "Ana Popescu", strings.Repeat("abcd", 200), b64([]byte(strings.Repeat("plain words ", 60))), photo[:len(photo)-1]} {
		if kind, _ := NotText(v); kind != "" {
			t.Errorf("%.20q is taken for a %s", v, kind)
		}
	}
}
