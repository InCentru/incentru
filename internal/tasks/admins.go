// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// adminParts are the connections the index lists people of: those the recipe for administrators
// answers for. It has no steps of a module.
func (e *Engine) adminParts(ctx context.Context, cs []Conn) []Part {
	s := e.searcher(ctx)
	var out []Part
	for _, c := range cs {
		if snap := snapOf(s, c); c.Module() != nil && snap != nil && len(snap.Accounts) > 0 {
			out = append(out, Part{Conn: c})
		}
	}
	return out
}

func isAdmins(d Def) bool { return d.ID == PrefixRecipe+contract.RecipeAdmins }

// planAdmins answers who is an administrator of each system from the list incentru keeps of its
// people. Nothing is asked of the systems.
func (e *Engine) planAdmins(p *Plan, d Def, searcher *index.Searcher) {
	for _, part := range d.Parts {
		s := &System{Conn: part.Conn.Name, ConnID: part.Conn.ID, Connector: part.Conn.Connector, conn: part.Conn}
		if on, ok := p.req.Systems[s.Conn]; ok && !on {
			s.Off = true
		}
		p.Systems = append(p.Systems, s)
		snap := snapOf(searcher, part.Conn)
		var list []access.AdminOf
		says := false
		if snap != nil {
			list, says = access.AdminsOf(snap)
		}
		if !says {
			s.LeftOut = note(i18n.F("%s does not say who is an administrator.", i18n.V(s.Conn)))
			continue
		}
		if s.Off {
			continue
		}
		slices.SortStableFunc(list, func(a, b access.AdminOf) int {
			return strings.Compare(index.Fold(a.Account.Name), index.Fold(b.Account.Name))
		})
		sh := &Shown{Label: i18n.F("Administrators").Key, Columns: []string{i18n.F("Name").Key, i18n.F("Email").Key, i18n.F("Login").Key,
			i18n.F("Administrator by").Key, i18n.F("Two-step sign-in").Key, i18n.F("Last sign-in").Key}, Rows: [][]string{}}
		out := []any{}
		for _, x := range list {
			a := x.Account
			row := map[string]any{"name": a.Name, "email": a.Email, "login": a.Login}
			two, last := "–", "–"
			if a.TwoStep != nil {
				row["two_step"] = *a.TwoStep
				if two = "✗"; *a.TwoStep {
					two = "✓"
				}
			}
			if !a.LastSignIn.IsZero() {
				last = a.LastSignIn.Local().Format(dayLayout)
				row["last_sign_in"] = last
			}
			if x.By != "" {
				row["group"] = x.By
			}
			out = append(out, row)
			if len(sh.Rows) < MaxShownRows {
				sh.Rows = append(sh.Rows, []string{a.Name, a.Email, a.Login, x.By, two, last})
			} else {
				sh.More++
			}
		}
		id := s.Conn + "/" + contract.RecipeAdmins
		s.Steps = []*Step{{ID: id, Key: contract.RecipeAdmins, Title: i18n.F("Read the list of its people").Key, On: true, State: StateRead,
			Items: []*Item{{ID: id, State: StateRead, Out: map[string]any{"administrators": out}, Shown: sh}}}}
	}
}
