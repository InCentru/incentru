// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package access

import "github.com/InCentru/incentru/internal/index"

// AdminOf is an administrator's account, and the group or the role that makes it one: "" when
// the system says so itself.
type AdminOf struct {
	Account *index.Account
	By      string
}

// AdminsOf lists the administrators of one system by the rule the table uses, without the
// accounts that are turned off. says is false when the system tells of no account whether it is
// an administrator's: an empty list then means nothing.
func AdminsOf(s *index.Snapshot) (list []AdminOf, says bool) {
	g := findAdminGroups(s)
	for i := range s.Accounts {
		a := &s.Accounts[i]
		admin, by := g.admin(a)
		if admin == nil {
			continue
		}
		says = true
		if on := a.On(); *admin && (on == nil || *on) {
			list = append(list, AdminOf{a, by})
		}
	}
	return list, says
}
