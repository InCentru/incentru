// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/sha256"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// The everyday facts about an account: when it last signed in, whether it is turned off, and so
// on. Every type of directory keeps them elsewhere and writes them differently. Here they have one
// name and one form each: a date in UTC, or yes or no. What is not known is nil, never an old date
// and never "no", because tasks turn off accounts by these values.

const (
	factLastSignIn   = "last_sign_in"
	factTurnedOff    = "turned_off"
	factLockedOut    = "locked_out"
	factPwChanged    = "pw_changed"
	factPwMustChange = "pw_must_change"
	factPwEnds       = "pw_ends"
	factEndDate      = "end_date"
	factCreatedAt    = "created_at"
)

// ldapFact is one fact and where directories keep it.
type ldapFact struct {
	name  string
	title string
	// words name the fact inside a sentence.
	words string
	// from are the attributes the fact is read from.
	from []factSource
	// shownBy are attributes that don't hold the fact and still show that the directory keeps it:
	// an account that has them and none of from has a known "no".
	shownBy []string
}

// factSource is an attribute a fact is read from, and how exact it is.
type factSource struct {
	attr, exact string
	// adds is set when the attribute only makes another one more exact: alone it says nothing.
	adds bool
}

// ldapFacts is the only place that says where a directory keeps what. The documentation of each
// attribute is next to it:
//
//	ad      https://learn.microsoft.com/en-us/windows/win32/adschema/ (the page a-<attribute>)
//	uac     https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-adts/b80798ae-1f8c-4d30-9d80-a1f3281e96e2
//	ppolicy https://man7.org/linux/man-pages/man5/slapo-ppolicy.5.html
//	lastbind https://www.openldap.org/software/man.cgi?query=slapd.conf&sektion=5 (lastbind), slapo-lastbind(5)
//	389     https://github.com/389ds/389-ds-base (ldap/schema/60acctpolicy.ldif, ldap/servers/slapd/pw.c, pw_retry.c)
//	ipa     https://github.com/freeipa/freeipa (install/share/60kerberos.ldif)
//	shadow  RFC 2307
//	core    RFC 4512
var ldapFacts = []ldapFact{
	{name: factLastSignIn, title: "Last sign-in", words: "the last sign-in", from: []factSource{
		{attr: "lastLogonTimestamp", exact: "It can be up to 14 days behind the real last sign-in."},                                                                                  // ad
		{attr: "lastLogon", exact: "It is used when it is newer. It counts only sign-ins on the server that answers.", adds: true},                                                    // ad
		{attr: "pwdLastSuccess", exact: "It is not updated while the directory's lastbind setting is off. With several servers, it may count only sign-ins on the one that answers."}, // lastbind
		{attr: "authTimestamp", exact: "It is not updated while the directory's lastbind overlay is off. With several servers, it may count only sign-ins on the one that answers."},  // lastbind
		{attr: "lastLoginTime", exact: "It is not updated while the directory's Account Policy plugin is off."},                                                                       // 389
	}},
	{name: factTurnedOff, title: "Turned off", words: "whether an account is turned off", from: []factSource{
		{attr: "userAccountControl"}, // ad, uac
		{attr: "pwdAccountLockedTime", exact: "An account counts as turned off when it is locked with no end."}, // ppolicy
		{attr: "nsAccountLock"}, // 389, ipa
	}, shownBy: []string{"pwdChangedTime", "nsUniqueId"}},
	{name: factLockedOut, title: "Locked", words: "whether an account is locked", from: []factSource{
		{attr: "msDS-User-Account-Control-Computed"},                                                         // ad, uac
		{attr: "lockoutTime", exact: "A lock that may have run out is given as not known."},                  // ad
		{attr: "pwdAccountLockedTime", exact: "A lock that has run out still shows until the next sign-in."}, // ppolicy
		{attr: "accountUnlockTime"}, // 389
	}, shownBy: []string{"userAccountControl", "pwdChangedTime", "nsUniqueId"}},
	{name: factPwChanged, title: "Password changed", words: "when a password was changed", from: []factSource{
		{attr: "pwdLastSet"},       // ad
		{attr: "krbLastPwdChange"}, // ipa
		{attr: "pwdUpdateTime"},    // 389
		{attr: "pwdChangedTime"},   // ppolicy
		{attr: "shadowLastChange", exact: "It gives the day only, and only programs that know this attribute update it."}, // shadow
	}},
	{name: factPwMustChange, title: "Password must be changed", words: "whether a password must be changed", from: []factSource{
		{attr: "msDS-User-Account-Control-Computed"}, // ad, uac
		{attr: "pwdLastSet"},                         // ad
		{attr: "krbPasswordExpiration"},              // ipa
		{attr: "pwdReset", exact: "It says that somebody else set the password. A password that is only too old doesn't count."}, // ppolicy, 389
		{attr: "passwordExpirationTime"}, // 389
	}, shownBy: []string{"pwdChangedTime"}},
	{name: factPwEnds, title: "Password ends", words: "when a password ends", from: []factSource{
		{attr: "msDS-UserPasswordExpiryTimeComputed"}, // ad
		{attr: "krbPasswordExpiration"},               // ipa
		{attr: "passwordExpirationTime"},              // 389
		{attr: policyOf, exact: "It is known only for accounts whose entry names its password policy, and not for those on the default one."}, // ppolicy
		{attr: "shadowMax", exact: "It gives the day only, and only programs that know this attribute follow it."},                            // shadow
		{attr: "pwdChangedTime", adds: true},   // ppolicy
		{attr: "shadowLastChange", adds: true}, // shadow
	}, shownBy: []string{"userAccountControl"}},
	{name: factEndDate, title: "End date", words: "an account's end date", from: []factSource{
		{attr: "accountExpires"},                                // ad
		{attr: "krbPrincipalExpiration"},                        // ipa
		{attr: "pwdEndTime"},                                    // ppolicy
		{attr: "shadowExpire", exact: "It gives the day only."}, // shadow
	}},
	{name: factCreatedAt, title: "Created", words: "when an account was created", from: []factSource{
		{attr: "whenCreated"},     // ad
		{attr: "createTimestamp"}, // core
	}},
}

// ipaMarks are the attributes that show FreeIPA and other Kerberos directories: two that only they
// have, and the kinds of entry, for an account that may not read those two. dsMark is one only 389
// Directory Server has, and FreeIPA, which is built on it.
var ipaMarks = []string{"krbPrincipalName", "ipaUniqueID", "objectClass"}

const dsMark = "nsUniqueId"

// policyOf names the password policy of an account in OpenLDAP. The policy says how long a password
// lasts, in seconds, in policyAge.
const (
	policyOf  = "pwdPolicySubentry"
	policyAge = "pwdMaxAge"
)

// computedAttrs are worked out by the directory for each answer, so no search can look for them.
var computedAttrs = set("msds-user-account-control-computed", "msds-userpasswordexpirytimecomputed")

// policyAges reads how long passwords last by the policies accounts name, each policy once.
type policyAges map[string]string

// facts are the facts of an entry read with factAttributes, with the end of a password its policy sets.
func (p policyAges) facts(c ldapReader, e *ldap.Entry, now time.Time) map[string]any {
	dn := e.GetEqualFoldAttributeValue(policyOf)
	if dn == "" {
		return factsOf(e, now)
	}
	age, read := p[dn]
	if !read {
		if policy := readEntry(c, dn, policyAge); policy != nil {
			age = policy.GetEqualFoldAttributeValue(policyAge)
		}
		p[dn] = age
	}
	with := &ldap.Entry{DN: e.DN, Attributes: slices.Clone(e.Attributes)}
	with.Attributes = append(with.Attributes, ldap.NewEntryAttribute(policyAge, []string{age}))
	return factsOf(with, now)
}

// ipaNotKept are the facts a FreeIPA directory can't be trusted on, and why. Each server counts for
// itself, so an old date there can belong to somebody who signed in today on another one.
var ipaNotKept = map[string]string{
	factLastSignIn: "FreeIPA does not keep one last sign-in: each server keeps its own, and only when that is turned on.",
	factLockedOut:  "FreeIPA does not say whether an account is locked: each server counts failed sign-ins for itself.",
}

func ldapFactNames() []string {
	names := make([]string, len(ldapFacts))
	for i, f := range ldapFacts {
		names[i] = f.name
	}
	return names
}

// factsIn is the list of facts a search asks for.
func factsIn(in map[string]any) ([]string, error) {
	names, ok := strings_(in["facts"])
	if !ok {
		return nil, invalidf("'facts' must be a list of names: %s", strings.Join(ldapFactNames(), ", "))
	}
	for _, n := range names {
		if !slices.Contains(ldapFactNames(), n) {
			return nil, invalidf("'facts' doesn't know %q. It takes %s. Anything else goes in 'attributes'", n, strings.Join(ldapFactNames(), ", "))
		}
	}
	return names, nil
}

// factAttributes are the attributes to ask the directory for to work out these facts. The type of
// directory is not known for sure, so they are those of every type: a directory ignores the ones it
// doesn't have. Most must be named, because "all attributes" leaves them out.
func factAttributes(facts []string) []string {
	if len(facts) == 0 {
		return nil
	}
	names := append(slices.Clone(ipaMarks), dsMark, "userAccountControl")
	for _, f := range ldapFacts {
		if !slices.Contains(facts, f.name) {
			continue
		}
		for _, s := range f.from {
			names = append(names, s.attr)
		}
		names = append(names, f.shownBy...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// account reads one entry's values.
type account struct {
	values map[string]string // the first value, by lower-case name
	now    time.Time
}

func (a account) has(names ...string) bool {
	return slices.ContainsFunc(names, func(n string) bool { _, ok := a.values[strings.ToLower(n)]; return ok })
}

func (a account) get(name string) string { return a.values[strings.ToLower(name)] }

// number is an attribute's whole number; ok is false when it is missing or not one.
func (a account) number(name string) (int64, bool) {
	n, err := strconv.ParseInt(a.get(name), 10, 64)
	return n, err == nil
}

// yes is an attribute's TRUE or FALSE; nil is neither.
func (a account) yes(name string) any {
	switch strings.ToLower(a.get(name)) {
	case "true":
		return true
	case "false":
		return false
	}
	return nil
}

// generalized is an attribute written as an LDAP time, such as 20260101080000Z.
func (a account) generalized(name string) time.Time { return generalizedTime(a.get(name)) }

// windows is an attribute written in steps of 100 ns since 1601. 0 and the largest number mean that
// there is no time.
func (a account) windows(name string) time.Time {
	n, ok := a.number(name)
	if !ok || n == math.MaxInt64 {
		return time.Time{}
	}
	const to1970 = 11644473600
	return known(time.Unix(n/1e7-to1970, 0))
}

// day is an attribute written in days since 1970.
func (a account) day(name string) time.Time {
	n, ok := a.number(name)
	if !ok || n <= 0 || n > 3_000_000 {
		return time.Time{}
	}
	return time.Unix(n*24*60*60, 0).UTC()
}

// after is the time in one attribute and the seconds in another together; 0 seconds is no end.
func (a account) after(start, seconds string) time.Time {
	t := a.generalized(start)
	n, _ := a.number(seconds)
	if t.IsZero() || n <= 0 || n > 1e10 {
		return time.Time{}
	}
	return known(t.Add(time.Duration(n) * time.Second))
}

// shadowEnd is the day a password lasts to by the shadow attributes. 99999 days stand for no end.
func (a account) shadowEnd() time.Time {
	changed := a.day("shadowLastChange")
	days, _ := a.number("shadowMax")
	if changed.IsZero() || days <= 0 || days >= 99999 {
		return time.Time{}
	}
	return known(changed.AddDate(0, 0, int(days)))
}

// known drops the times that stand for "no time": 1970 and everything before.
func known(t time.Time) time.Time {
	if t.Unix() <= 0 || t.Year() > 9999 {
		return time.Time{}
	}
	return t.UTC()
}

var generalizedForm = regexp.MustCompile(`^(\d{10})(\d{2})?(\d{2})?(?:[.,]\d+)?(Z|[+-]\d{2}(?:\d{2})?)$`)

// generalizedTime reads RFC 4517's Generalized Time. It is the zero time for anything else, a date
// that doesn't exist and 1970 included.
func generalizedTime(s string) time.Time {
	m := generalizedForm.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}
	}
	zone := m[4]
	switch {
	case zone == "Z":
		zone = "+0000"
	case len(zone) == 3:
		zone += "00"
	}
	t, err := time.Parse("20060102150405-0700", m[1]+(m[2] + "00")[:2]+(m[3] + "00")[:2]+zone)
	if err != nil {
		return time.Time{}
	}
	return known(t)
}

// asDate is a time as a fact: nil when there is none.
func asDate(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

func newestTime(ts ...time.Time) time.Time {
	var out time.Time
	for _, t := range ts {
		if t.After(out) {
			out = t
		}
	}
	return out
}

func earliestTime(ts ...time.Time) time.Time {
	var out time.Time
	for _, t := range ts {
		if !t.IsZero() && (out.IsZero() || t.Before(out)) {
			out = t
		}
	}
	return out
}

func firstTime(ts ...time.Time) time.Time {
	for _, t := range ts {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

// Bits of userAccountControl and msDS-User-Account-Control-Computed.
const (
	uacDisabled       = 0x2
	uacLocked         = 0x10
	uacNeverExpires   = 0x10000
	uacPasswordTooOld = 0x800000
)

// factsOf works out every fact about an entry read with factAttributes. The entry itself shows
// which type of directory it is from: the type a connection names is only a person's choice.
func factsOf(e *ldap.Entry, now time.Time) map[string]any {
	a := account{values: map[string]string{}, now: now}
	for _, at := range e.Attributes {
		if len(at.Values) > 0 {
			a.values[strings.ToLower(at.Name)] = strings.TrimSpace(at.Values[0])
		}
	}
	switch {
	case a.has("userAccountControl", "lastLogonTimestamp", "lastLogon", "pwdLastSet", "accountExpires", "msDS-User-Account-Control-Computed"):
		return a.activeDirectory()
	case LDAPKerberosAccount(e):
		return a.ipa()
	}
	return a.other()
}

// LDAPKerberosAccount says whether an entry is from FreeIPA, or another directory that Kerberos signs in with.
func LDAPKerberosAccount(e *ldap.Entry) bool {
	return slices.ContainsFunc(e.Attributes, func(at *ldap.EntryAttribute) bool {
		return isIPAName(at.Name) || strings.EqualFold(at.Name, "objectClass") && slices.ContainsFunc(at.Values, isIPAName)
	})
}

// isIPAName tells the names of FreeIPA's and Kerberos' attributes and kinds of entry.
func isIPAName(name string) bool {
	low := strings.ToLower(name)
	return strings.HasPrefix(low, "ipa") || strings.HasPrefix(low, "krb")
}

func (a account) activeDirectory() map[string]any {
	// Every server has lastLogonTimestamp. lastLogon alone can be old for somebody who signs in on
	// another server.
	signIn := a.windows("lastLogonTimestamp")
	if !signIn.IsZero() {
		signIn = newestTime(signIn, a.windows("lastLogon"))
	}
	out := map[string]any{
		factLastSignIn: asDate(signIn),
		factPwChanged:  asDate(a.windows("pwdLastSet")),
		factPwEnds:     asDate(a.windows("msDS-UserPasswordExpiryTimeComputed")),
		factEndDate:    asDate(a.windows("accountExpires")),
		factCreatedAt:  asDate(firstTime(a.generalized("whenCreated"), a.generalized("createTimestamp"))),
		factTurnedOff:  nil, factLockedOut: nil, factPwMustChange: nil,
	}
	uac, readable := a.number("userAccountControl")
	if readable {
		out[factTurnedOff] = uac&uacDisabled != 0
	}
	if now, ok := a.number("msDS-User-Account-Control-Computed"); ok {
		out[factLockedOut], out[factPwMustChange] = now&uacLocked != 0, now&uacPasswordTooOld != 0
		return out
	}
	if !readable {
		return out
	}
	// lockoutTime stays after the lock has run out, so another value than 0 says nothing for sure.
	if a.get("lockoutTime") == "" || a.get("lockoutTime") == "0" {
		out[factLockedOut] = false
	}
	if a.get("pwdLastSet") == "0" && uac&uacNeverExpires == 0 {
		out[factPwMustChange] = true
	}
	return out
}

func (a account) ipa() map[string]any {
	out := map[string]any{
		factLastSignIn: nil, factLockedOut: nil, // see ipaNotKept
		factTurnedOff:    a.yes("nsAccountLock"),
		factPwChanged:    asDate(a.generalized("krbLastPwdChange")),
		factPwMustChange: nil,
		factPwEnds:       asDate(a.generalized("krbPasswordExpiration")),
		factEndDate:      asDate(a.generalized("krbPrincipalExpiration")),
		factCreatedAt:    asDate(a.generalized("createTimestamp")),
	}
	if !a.has("nsAccountLock") {
		out[factTurnedOff] = false
	}
	if t := a.generalized("krbPasswordExpiration"); !t.IsZero() {
		out[factPwMustChange] = !t.After(a.now)
	}
	return out
}

// LDAP389Locked interprets accountUnlockTime. An unreadable date leaves the state unknown.
func LDAP389Locked(until string, now time.Time) (locked, known bool) {
	if until == "19700101000000Z" { // until an administrator unlocks it
		return true, true
	}
	if t := generalizedTime(until); !t.IsZero() {
		return t.After(now), true
	}
	return false, false
}

// other is OpenLDAP, 389 Directory Server and any directory that keeps to the standards.
func (a account) other() map[string]any {
	ds, policy := a.has(dsMark), a.has("pwdChangedTime")
	out := map[string]any{
		factLastSignIn:   asDate(newestTime(a.generalized("pwdLastSuccess"), a.generalized("authTimestamp"), a.generalized("lastLoginTime"))),
		factTurnedOff:    nil,
		factLockedOut:    nil,
		factPwChanged:    asDate(firstTime(a.generalized("pwdUpdateTime"), a.generalized("pwdChangedTime"), a.day("shadowLastChange"))),
		factPwMustChange: a.yes("pwdReset"),
		factPwEnds:       asDate(firstTime(a.generalized("passwordExpirationTime"), a.after("pwdChangedTime", policyAge), a.shadowEnd())),
		factEndDate:      asDate(earliestTime(a.generalized("pwdEndTime"), a.day("shadowExpire"))),
		factCreatedAt:    asDate(a.generalized("createTimestamp")),
	}
	switch lock := a.get("pwdAccountLockedTime"); {
	case strings.HasPrefix(lock, "0000010100"): // locked with no end
		out[factTurnedOff], out[factLockedOut] = true, false
	case lock != "":
		out[factTurnedOff] = false
		if !generalizedTime(lock).IsZero() {
			out[factLockedOut] = true
		}
	case ds || policy:
		out[factTurnedOff], out[factLockedOut] = false, false
	}
	if a.has("nsAccountLock") {
		out[factTurnedOff] = a.yes("nsAccountLock")
	}
	if until := a.get("accountUnlockTime"); until != "" {
		out[factLockedOut] = nil
		if locked, known := LDAP389Locked(until, a.now); known {
			out[factLockedOut] = locked
		}
	}
	if out[factPwMustChange] != true {
		if ends := a.get("passwordExpirationTime"); ends == "19700101000000Z" {
			out[factPwMustChange] = true
		} else if t := generalizedTime(ends); !t.IsZero() {
			out[factPwMustChange] = !t.After(a.now)
		} else if policy && !a.has("pwdReset") {
			out[factPwMustChange] = false
		}
	}
	return out
}

const (
	// factLook is how long the directory may take to say whether any entry has an attribute, and
	// factLooks how long all these questions of one search may take together.
	factLook  = 5 * time.Second
	factLooks = 15 * time.Second
	// factFor is how long the answers hold.
	factFor = 10 * time.Minute
)

// keptNames are the attributes at least one entry of a directory has, of those facts are read from.
type keptNames struct {
	mu    sync.Mutex
	of    [sha256.Size]byte
	until time.Time
	has   map[string]bool // by lower-case name; one that is missing could not be found out
	ipa   bool
}

var keptIn = struct {
	mu sync.Mutex
	m  map[[sha256.Size]byte]*keptNames
}{m: map[[sha256.Size]byte]*keptNames{}}

// keptOf is what is known so far about the directory a connection reads under base.
func keptOf(conn map[string]any, base string) *keptNames {
	key := connOf(map[string]any{"conn": conn, "base": base})
	keptIn.mu.Lock()
	defer keptIn.mu.Unlock()
	now := time.Now()
	for k, v := range keptIn.m {
		if now.After(v.until) {
			delete(keptIn.m, k)
		}
	}
	if keptIn.m[key] == nil {
		keptIn.m[key] = &keptNames{until: now.Add(factFor), has: map[string]bool{}}
	}
	return keptIn.m[key]
}

// look asks the directory which of the attributes these facts are read from any entry has. It reads
// names, never values.
func (k *keptNames) look(ctx context.Context, open func() (ldapReader, error), base string, facts []string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	names := factAttributes(facts)
	var c ldapReader
	started := time.Now()
	for _, name := range names {
		low := strings.ToLower(name)
		if _, done := k.has[low]; done || computedAttrs[low] || low == "objectclass" {
			continue
		}
		if time.Since(started) > factLooks || ctx.Err() != nil {
			return nil
		}
		if c == nil {
			var err error
			if c, err = open(); err != nil {
				return err
			}
		}
		res, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 1,
			int(factLook/time.Second), true, "("+name+"=*)", names, nil))
		switch {
		case usable(res, err) && len(res.Entries) > 0:
			k.has[low] = true
			for _, a := range res.Entries[0].Attributes {
				k.has[strings.ToLower(a.Name)] = true
				k.ipa = k.ipa || isIPAName(a.Name)
			}
		case err == nil, ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchAttribute), ldap.IsErrorWithCode(err, ldap.LDAPResultUndefinedAttributeType):
			k.has[low] = false
		case ldap.IsErrorWithCode(err, ldap.ErrorNetwork):
			return nil
		}
	}
	return nil
}

// kerberos says whether the directory looks like FreeIPA.
func (k *keptNames) kerberos() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.ipa
}

// sources are the attributes this directory keeps a fact in. kept is whether it keeps the fact at
// all; sure is false when the directory did not answer.
func (k *keptNames) sources(f ldapFact) (from []factSource, kept, sure bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.ipa && ipaNotKept[f.name] != "" {
		return nil, false, true
	}
	sure = true
	for _, s := range f.from {
		has, asked := k.has[strings.ToLower(s.attr)]
		if has {
			from = append(from, s)
		}
		sure = sure && (asked || computedAttrs[strings.ToLower(s.attr)])
	}
	kept = slices.ContainsFunc(from, func(s factSource) bool { return !s.adds })
	for _, name := range f.shownBy {
		has, asked := k.has[strings.ToLower(name)]
		kept, sure = kept || has, sure && asked
	}
	return from, kept, sure || kept
}
