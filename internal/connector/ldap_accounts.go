// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// Lists of accounts by an everyday fact: those nobody uses, those with a password that ends soon
// and those that are locked. The accounts are read a page at a time, and only those on the list are
// kept. A directory that doesn't keep the fact gives no rows and says why: an account is never
// listed because something about it is not known.

// aboutAccount are the attributes an account is described with, besides those of the facts.
var aboutAccount = []string{"objectClass", "cn", "displayName", "uid", "sAMAccountName", "mail"}

// uacBit is Active Directory's rule that finds the numbers with a bit set.
const uacBit = "userAccountControl:1.2.840.113556.1.4.803:="

// accountList is one of the lists.
type accountList struct {
	fact  string   // the fact the list goes by
	shows []string // the facts in its rows
	// narrow is a filter that leaves out accounts that can't be on the list, by type of directory.
	narrow func(ad bool) string
	// on says whether an account is on the list.
	on func(facts map[string]any) bool
	// counts says how many accounts the directory keeps no date of, among those that count.
	counts bool
	exact  func(ad bool) string
	// turnedOff keeps the accounts that are turned off.
	turnedOff bool
}

// daysIn is a number of days in the input.
func daysIn(in map[string]any, def int) (int, error) {
	n := num(in["days"], def)
	if f, ok := in["days"].(float64); ok && f != float64(n) || n < 1 || n > 36500 {
		return 0, invalidf("'days' must be a whole number of days, from 1 to 36500")
	}
	return n, nil
}

func dateIn(facts map[string]any, name string) time.Time {
	s, _ := facts[name].(string)
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// unusedAccounts lists who has not signed in for some days.
func (l LDAP) unusedAccounts(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	days, err := daysIn(in, 90)
	if err != nil {
		return nil, err
	}
	since := time.Now().AddDate(0, 0, -days)
	never := boolOr(in["with_never"], false)
	return l.accounts(ctx, conn, in, accountList{
		fact: factLastSignIn, shows: []string{factLastSignIn, factCreatedAt}, counts: true,
		turnedOff: boolOr(in["with_turned_off"], false),
		narrow: func(ad bool) string {
			if !ad {
				return ""
			}
			return fmt.Sprintf("(|(lastLogonTimestamp<=%d)(!(lastLogonTimestamp=*)))", (since.Unix()+11644473600)*1e7)
		},
		on: func(facts map[string]any) bool {
			last := dateIn(facts, factLastSignIn)
			if last.IsZero() {
				// Somebody whose account is new has had no time to sign in.
				made := dateIn(facts, factCreatedAt)
				return never && !made.IsZero() && made.Before(since)
			}
			return last.Before(since)
		},
		exact: func(ad bool) string {
			if ad && days < 15 {
				return "The date can be 14 days behind, so somebody on this list may have signed in since."
			}
			return ""
		},
	})
}

// passwordsEnding lists whose password ends within some days.
func (l LDAP) passwordsEnding(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	days, err := daysIn(in, 14)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	until, ended := now.AddDate(0, 0, days), boolOr(in["with_ended"], false)
	return l.accounts(ctx, conn, in, accountList{
		fact: factPwEnds, shows: []string{factPwEnds, factPwChanged}, counts: true,
		on: func(facts map[string]any) bool {
			ends := dateIn(facts, factPwEnds)
			return !ends.IsZero() && !ends.After(until) && (ended || ends.After(now))
		},
	})
}

// lockedAccounts lists who is locked after failed sign-ins.
func (l LDAP) lockedAccounts(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	return l.accounts(ctx, conn, in, accountList{
		fact: factLockedOut, shows: []string{factLockedOut}, turnedOff: true,
		narrow: func(ad bool) string {
			if ad {
				return "(lockoutTime>=1)"
			}
			return "(|(pwdAccountLockedTime=*)(accountUnlockTime=*))"
		},
		on: func(facts map[string]any) bool { return facts[factLockedOut] == true },
	})
}

func (l LDAP) accounts(ctx context.Context, conn, in map[string]any, list accountList) (map[string]any, error) {
	return l.listPart(ctx, conn, in, "accounts", func(s *listing) error {
		d, err := aboutDirectory(s.c, conn)
		if err != nil {
			return err
		}
		s.says = map[string]any{"is_kept": true}
		base := d.within(conn)
		about := describeFact(ctx, s.c, conn, base, list.fact)
		if about["is_kept"] != true {
			s.end, s.says["is_kept"], s.says["why_not"] = true, about["is_kept"], about["why_not"]
			return nil
		}
		if exact, _ := about["how_exact"].(string); exact != "" {
			s.says["how_exact"] = exact
		}
		if list.exact != nil && list.exact(d.ad) != "" {
			s.says["how_exact"] = strings.TrimSpace(list.exact(d.ad) + " " + str(s.says["how_exact"]))
		}
		filter := "(|(&(objectCategory=person)(objectClass=user))(objectClass=inetOrgPerson)(objectClass=posixAccount))"
		if d.ad {
			filter = "(objectCategory=person)(objectClass=user)"
			if !list.turnedOff {
				filter += "(!(" + uacBit + "2))"
			}
		}
		if list.narrow != nil {
			filter += list.narrow(d.ad)
		}
		facts := append([]string{factTurnedOff, list.fact}, list.shows...)
		all := everyEntry(s.c, base, "(&"+filter+")", append(slices.Clone(aboutAccount), factAttributes(facts)...)...)
		policies, noDate := policyAges{}, 0
		if list.counts {
			s.says["no_date"] = 0
		}
		s.step = func() error {
			err := all.take(partRows, 0, func(e *ldap.Entry) error {
				if d.isCopy(e.DN) {
					return nil
				}
				got := policies.facts(s.c, e, time.Now())
				if !list.turnedOff && got[factTurnedOff] == true {
					return nil
				}
				if list.on(got) {
					row := map[string]any{"dn": e.DN, "name": nameOf(e), "login": loginOf(e),
						"email": e.GetEqualFoldAttributeValue("mail"), "turned_off": got[factTurnedOff]}
					for _, f := range list.shows {
						row[f] = got[f]
					}
					s.add(row)
				} else if list.counts && got[list.fact] == nil {
					noDate++
					s.says["no_date"] = noDate
				}
				return nil
			})
			s.end, s.cut = !all.left(), all.cut
			return err
		}
		return nil
	})
}

// within is where a connection looks: its own base, else the whole directory.
func (d theDirectory) within(conn map[string]any) string {
	if own := str(conn["base_dn"]); own != "" {
		return own
	}
	return d.base
}
