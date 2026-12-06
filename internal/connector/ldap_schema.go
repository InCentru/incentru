// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

// InputSchema describes the input of each LDAP and Active Directory action, from the ldap module.
func (LDAP) InputSchema(action string, _ bool) map[string]any {
	return builtinModule("ldap").InputSchema(action)
}
