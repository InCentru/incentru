// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"fmt"
	"strings"
	"testing"
)

// The secrets below are made up and shaped like the real ones.
var secretSamples = map[string]string{
	"pem":       "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAx\n-----END RSA PRIVATE KEY-----",
	"pem2":      "-----BEGIN PRIVATE KEY-----",
	"jwt":       "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
	"github":    "ghp_" + strings.Repeat("a1B2", 9),
	"github2":   "github_pat_" + strings.Repeat("a1B2_", 13),
	"gitlab":    "glpat-" + strings.Repeat("x", 20),
	"slack":     "xoxb-1234567890-abcdef",
	"aws":       "AKIA" + strings.Repeat("Z", 16),
	"google":    "AIza" + strings.Repeat("b", 35),
	"stripe":    "sk_live_" + strings.Repeat("c", 24),
	"sk":        "sk-" + strings.Repeat("d", 40),
	"npm":       "npm_" + strings.Repeat("e", 36),
	"sendgrid":  "SG." + strings.Repeat("f", 22) + "." + strings.Repeat("g", 43),
	"slackhook": "https://hooks.slack.com/services/T000/B000/XXXX",
	"discord":   "https://discord.com/api/webhooks/123456/abc_DEF",
	"teams":     "https://example.webhook.office.com/webhookb2/abc@def/IncomingWebhook/123",
	"logicapp":  "https://prod-01.westeurope.logic.azure.com/workflows/abc/triggers/manual/paths/invoke?api-version=1&sig=abcdef123",
	"gchat":     "https://chat.googleapis.com/v1/spaces/AAAA/messages?key=abc&token=def",
	"userinfo":  "postgres://app:s3cret@db.example.org/app",
	"query":     "https://api.example.org/v1/items?access_token=abcdefgh1234",
	"bearer":    "Authorization: Bearer abcdefghijklmnopqrstuvwxyz012345",
}

var notSecrets = []string{
	"3f2504e0-4f89-11d3-9a0c-0305e82c3301",     // a GUID
	"da39a3ee5e6b4b0d3255bfef95601890afd80709", // a git SHA
	"4IHoA6R7Pk6p2Y/XGzI6Jg==",                 // a base64 objectGUID
	"ada@example.org",
	"https://www.example.org/help?page=2",
	"eyJ",
	"skip-the-line-for-the-printer-queue-today-please",
	"CN=Ada Example,OU=Staff,DC=example,DC=org",
	"bearer of good news",
}

func TestSecretShapes(t *testing.T) {
	for name, v := range secretSamples {
		if !SecretValue(v) {
			t.Errorf("%s: %q is not seen as a secret", name, v)
		}
	}
	for _, v := range notSecrets {
		if SecretValue(v) {
			t.Errorf("%q is seen as a secret", v)
		}
	}
}

func TestSecretValueIsNeverSent(t *testing.T) {
	token := secretSamples["github"]
	rec := map[string]any{"department": token, "groups": []any{"Staff", token}, "status": "active"}
	for _, level := range []string{Masked, Real} {
		got := maskOne(settings(level, Exception{"department", "", Real}), "a", rec)
		if got["department"] != Withheld {
			t.Errorf("%s: department = %v", level, got["department"])
		}
		if groups := got["groups"].([]any); groups[1] != Withheld {
			t.Errorf("%s: list item = %v", level, groups[1])
		}
		if got["status"] != "active" {
			t.Errorf("%s: status = %v", level, got["status"])
		}
	}
}

func TestHideSecretsCutsAKeyToItsEnd(t *testing.T) {
	whole := "Key: -----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBg\n-----END PRIVATE KEY----- thanks"
	if got := HideSecrets(whole); got != "Key: "+Withheld+" thanks" {
		t.Fatalf("whole key: %q", got)
	}
	cut := "Key: -----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBg\nkLm0pQ"
	if got := HideSecrets(cut); got != "Key: "+Withheld {
		t.Fatalf("key without its last line: %q", got)
	}
}

func TestSecretCutFromFreeText(t *testing.T) {
	hook := secretSamples["slackhook"]
	rec := map[string]any{"note": "Post the result to " + hook + " when Ada Example is done.", "name": "Ada Example"}
	got := maskOne(textSettings(Masked, Exception{"note", "", Record}), "a", rec)["note"]
	if got != "Post the result to "+Withheld+" when [name 1] is done." {
		t.Fatalf("record: %v", got)
	}
	got = maskOne(textSettings(Real), "a", rec)["note"]
	if got != "Post the result to "+Withheld+" when Ada Example is done." {
		t.Fatalf("real: %v", got)
	}
	got = maskOne(textSettings(Masked), "a", rec)["note"]
	if got != Withheld {
		t.Fatalf("standin: %v", got)
	}
}

func TestASecretInAListOfTextsIsCutOut(t *testing.T) {
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	for _, rule := range []string{Real, Record, Summary} {
		model := &fakeModel{}
		s := settings(Masked)
		s.Text, s.Summarizer = TextSet(), model
		s.Exceptions = []Exception{{Field: "comments", Rule: rule}}
		got := fmt.Sprint(maskOne(s, "c", map[string]any{"comments": []any{"the key is " + secret, "thanks"}}))
		if strings.Contains(got, secret) {
			t.Errorf("%s: a secret is sent: %s", rule, got)
		}
		if read := fmt.Sprintf("%+v", *model); strings.Contains(read, secret) {
			t.Errorf("%s: the local model reads a secret: %s", rule, read)
		}
	}
}
