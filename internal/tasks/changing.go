// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// The groups someone who changes team leaves and joins, as the steps see them on the person's input.
const (
	oldGroups      = "old_groups"
	oldAdminGroups = "old_admin_groups"
	newGroups      = "new_groups"
	newAdminGroups = "new_admin_groups"
)

// changing says the task moves someone to another team: it has an input for a person whose groups
// theirs become like.
func (d Def) changing() bool {
	_, _, ok := contract.Like(d.Inputs)
	return ok
}

// checkTeams refuses a colleague nobody matches, and the person themselves as the colleague, in a
// task that moves someone to another team.
func checkTeams(d Def, in map[string]any, s *index.Searcher) error {
	who, like, ok := contract.Like(d.Inputs)
	if !ok || s == nil {
		return nil
	}
	colleague := personOf(in[like], s)
	if colleague == nil {
		return &InputError{like, i18n.F("Nobody in your systems matches the colleague you gave.")}
	}
	if colleague == personOf(in[who], s) {
		return &InputError{like, i18n.F("Choose a colleague, not the person who changes team.")}
	}
	return nil
}

// compareTeams adds the groups the bound person leaves and joins to be in the same ones as the
// bound colleague. left is why the system is left out already, or nil; compareTeams returns it, or
// its own reason: a group is only left when it is certain that the colleague is not in it.
func compareTeams(inputs []contract.TaskInput, bound map[string]any, snap *index.Snapshot, conn string, left *i18n.Msg) *i18n.Msg {
	who, like, _ := contract.Like(inputs)
	person, _ := bound[who].(map[string]any)
	colleague, _ := bound[like].(map[string]any)
	if person == nil {
		return left
	}
	for _, k := range []string{oldGroups, oldAdminGroups, newGroups, newAdminGroups} {
		person[k] = []any{}
	}
	theirs, name := i18n.V(fmt.Sprint(person["name"])), i18n.V("")
	if colleague != nil {
		name = i18n.V(fmt.Sprint(colleague["name"]))
	}
	switch {
	case left != nil:
		if person["found"] == true && colleague != nil && colleague["found"] != true {
			return note(i18n.F("%s has no account in %s. Check there yourself whether %s still needs theirs.", name, i18n.V(conn), theirs))
		}
		return left
	case snap == nil || !snap.GroupsWhole():
		return note(i18n.F("incentru does not have the whole list of people and groups in %s, so it cannot tell which groups to change.", i18n.V(conn)))
	case person["found"] != true || colleague["found"] != true:
		return note(i18n.F("%s has no account in %s.", theirs, i18n.V(conn)))
	case slices.ContainsFunc(snap.Accounts, func(a index.Account) bool { return a.ID == colleague["id"] && a.Off }):
		return note(i18n.F("%s’s account in %s is turned off, so their groups say nothing about the team.", name, i18n.V(conn)))
	}

	// The groups of a person may hold the administrator groups or not (apart), so both lists count.
	list := func(b map[string]any, key string) []any { l, _ := b[key].([]any); return l }
	without := func(from []any, lists ...[]any) []any {
		out := []any{}
		for _, g := range from {
			if !slices.Contains(out, g) && !slices.ContainsFunc(lists, func(l []any) bool { return slices.Contains(l, g) }) {
				out = append(out, g)
			}
		}
		return out
	}
	has, hasAdmin := list(person, "groups"), list(person, "admin_groups")
	wants, wantsAdmin := list(colleague, "groups"), list(colleague, "admin_groups")
	change := map[string][]any{
		oldGroups:      without(has, hasAdmin, wants, wantsAdmin),
		oldAdminGroups: without(hasAdmin, wants, wantsAdmin),
		newGroups:      without(wants, wantsAdmin, has, hasAdmin),
		newAdminGroups: without(wantsAdmin, has, hasAdmin),
	}
	for _, groups := range change {
		// A step goes through no more, and half a change of team is worse than none.
		if len(groups) > contract.MaxStepItems {
			return note(i18n.F("More than %s groups would change in %s: change them there.",
				i18n.V(strconv.Itoa(contract.MaxStepItems)), i18n.V(conn)))
		}
	}
	for k, groups := range change {
		person[k] = groups
	}
	return nil
}

// teamSteps, in a task that moves someone to another team, skips the steps with no group to change, and
// tells, on each group the person leaves, when nobody else is in it.
func (s *System) teamSteps(d Def, snap *index.Snapshot) {
	who, _, ok := contract.Like(d.Inputs)
	if !ok || s.LeftOut != nil || s.Off {
		return
	}
	person, _ := s.Bound[who].(map[string]any)
	for _, st := range s.Steps {
		cs, ok := specOf(s.Spec.Steps, st.Key)
		if ok && cs.Each != "" && st.On && !st.Later && len(st.Items) == 0 {
			st.Skipped = true
		}
		if !ok || !contract.ReadsInput(cs.Each, who) ||
			!strings.Contains(cs.Each, oldGroups) && !strings.Contains(cs.Each, oldAdminGroups) {
			continue
		}
		for _, it := range st.Items {
			if id, _ := it.Item.(string); id != "" && snap != nil && onlyMember(snap, person["id"], id) {
				it.Warnings = append(it.Warnings, onlyMemberMsg())
			}
		}
	}
}

func onlyMemberMsg() i18n.Msg {
	return i18n.F("They are the only member of this group: nobody else would have its access, and some systems refuse to empty a group.")
}

// onlyMember says nobody but the account with the id account is in the group.
func onlyMember(snap *index.Snapshot, account any, group string) bool {
	i := slices.IndexFunc(snap.Groups, func(g index.Group) bool { return g.ID == group })
	if i < 0 {
		return false
	}
	g := snap.Groups[i]
	for j := range snap.Accounts {
		a := &snap.Accounts[j]
		if a.ID == account {
			keys := memberKeys(a)
			if slices.ContainsFunc(g.Members, func(m string) bool { return !keys[strings.ToLower(strings.TrimSpace(m))] }) {
				return false
			}
		} else if slices.ContainsFunc(a.Groups, func(n string) bool { return n == g.ID || strings.EqualFold(n, g.Name) }) {
			return false
		}
	}
	return true
}
