// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import "regexp"

// secretShapes match values that are secrets whatever field holds them: private keys, signed
// tokens, the access keys of well-known services, webhook addresses that work without any other
// credential, and addresses that carry a password or a secret parameter. Each shape is specific
// enough that ordinary values (GUIDs, hashes, base64 data, emails, plain web addresses) do not
// match it; there is no guessing from how random a value looks.
var secretShapes = regexp.MustCompile(`(?s)` + joinAlt(
	// a PEM private key, from its first line to its last, or to the end of the value when the
	// last line is missing
	`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----(?:.*?-----END (?:[A-Z0-9]+ )*PRIVATE KEY-----|.*)`,
	// a JSON Web Token
	`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{16,}`,
	// GitHub, GitLab and Slack tokens
	`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{60,})`,
	`\bglpat-[A-Za-z0-9_-]{20,}`,
	`\bxox[abposr]-[A-Za-z0-9-]{10,}`,
	// AWS access key ids, Google API keys, Stripe and other "sk-" keys, npm and SendGrid tokens
	`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`,
	`\bAIza[A-Za-z0-9_-]{35}\b`,
	`\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{20,}`,
	`\bsk-[A-Za-z0-9_-]{32,}`,
	`\bnpm_[A-Za-z0-9]{36}\b`,
	`\bSG\.[A-Za-z0-9_-]{22}\.[A-Za-z0-9_-]{43}\b`,
	// webhook addresses: whoever has one can post
	`https://hooks\.slack\.com/(?:services|workflows|triggers)/\S+`,
	`https://(?:[a-z]+\.)?discord(?:app)?\.com/api/webhooks/\d+/[A-Za-z0-9_-]+`,
	`https://[A-Za-z0-9.-]+\.webhook\.office\.com/webhookb2/\S+`,
	`https://[A-Za-z0-9.-]+\.logic\.azure\.com\S*[?&]sig=[^&\s]+`,
	`https://chat\.googleapis\.com/v1/spaces/\S+key=\S+`,
	// an address with a password in it, and a secret query parameter
	`\b[a-z][a-z0-9+.-]*://[^/\s:@]+:[^/\s@]+@`,
	`[?&](?:access_token|api[_-]?key|apikey|token|secret|password|sig|signature|client_secret)=[^&\s#]{8,}`,
	// an Authorization header's bearer token
	`(?i:\bbearer\s+)[A-Za-z0-9._~+/-]{20,}=*`,
))

func joinAlt(parts ...string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += "|"
		}
		out += "(?:" + p + ")"
	}
	return out
}

// SecretValue reports whether s holds a value shaped like a secret: a private key, a signed
// token, a service's access key, a webhook address or an address with a password in it.
func SecretValue(s string) bool { return secretShapes.MatchString(s) }

// HideSecrets returns text with each value shaped like a secret replaced by Withheld.
func HideSecrets(text string) string { return secretShapes.ReplaceAllLiteralString(text, Withheld) }

// ReplaceSecrets returns text with each value shaped like a secret replaced by with.
func ReplaceSecrets(text, with string) string {
	return secretShapes.ReplaceAllLiteralString(text, with)
}

// SecretSpans returns byte offsets so a local preview can mark each secret in place.
func SecretSpans(text string) [][]int { return secretShapes.FindAllStringIndex(text, -1) }
