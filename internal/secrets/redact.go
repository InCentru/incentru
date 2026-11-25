// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package secrets

import "regexp"

// SecretKeyRE matches a key whose value is secret, anywhere in the key and in any case. It is
// the control plane's SECRET_KEY_RE (control_plane services/redaction.py); keep them the same.
var SecretKeyRE = regexp.MustCompile(`(?i)pass(word|wd)?|secret|token|credential|api[_-]?key|unicodepwd|userpassword`)

// SecretMask stands for a masked value, as the control plane's SECRET_MASK and the browser show it.
const SecretMask = "🔒 •••"

// IsSecretKey reports whether key names a secret.
func IsSecretKey(key string) bool { return SecretKeyRE.MatchString(key) }
