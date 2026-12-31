// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// Searching a directory. A search gives at most size_limit entries and says whether there are
// more. Read in pages ("page"), it gives everything, however much there is: each page names the
// next one.

const (
	// pageValues is about how many bytes of values a page holds, so that the answer stays well
	// under the largest one an action may give.
	pageValues = 1 << 20
	// searchIdle is how long a search waits for its next page to be asked for, and maxHeld how many
	// searches wait at once.
	searchIdle = 2 * time.Minute
	maxHeld    = 16
)

// dirSearch is a search that is read a part at a time. A directory ties its place in a search to
// the network connection it was asked on, so the search keeps its own.
type dirSearch struct {
	holding
	req    *ldap.SearchRequest
	paging *ldap.ControlPaging
	ready  []*ldap.Entry // read from the directory and not given yet
	end    bool          // the directory has no more to read
	cut    bool          // the directory stopped at a limit of its own
	// attributes and facts are what the search asked for, for all its pages.
	attributes, facts []string
}

// fetch reads the directory's next page.
func (s *dirSearch) fetch() error {
	res, err := s.c.Search(s.req)
	if !usable(res, err) {
		return ldapError("search", err)
	}
	s.ready, s.cut = append(s.ready, res.Entries...), err != nil
	ctl, _ := ldap.FindControl(res.Controls, ldap.ControlTypePaging).(*ldap.ControlPaging)
	if s.end = err != nil || ctl == nil || len(ctl.Cookie) == 0; !s.end {
		s.paging.SetCookie(ctl.Cookie)
	}
	return nil
}

// left says whether entries are still to be given.
func (s *dirSearch) left() bool { return len(s.ready) > 0 || !s.end }

// take gives the next entries: at most n, and no more once their values come to most bytes, when
// most is not 0.
func (s *dirSearch) take(n, most int, each func(*ldap.Entry) error) error {
	for size := 0; n > 0 && (most == 0 || size < most); {
		if len(s.ready) == 0 {
			if s.end {
				return nil
			}
			if err := s.fetch(); err != nil {
				return err
			}
			continue
		}
		e := s.ready[0]
		if err := each(e); err != nil {
			return err
		}
		for _, a := range e.Attributes {
			for _, v := range a.ByteValues {
				size += len(v)
			}
		}
		s.ready, n = s.ready[1:], n-1
	}
	return nil
}

// rangedName is the name of a part of an attribute's values. Active Directory gives at most 1,500
// values at once, the first as "member;range=0-1499"; "*" ends the last part.
var rangedName = regexp.MustCompile(`(?i)^([^;]+);range=(\d+)-(\d+|\*)$`)

// joinRanges puts values given in part under their attribute's own name. next has, for each
// attribute that has more, the number of the first value that was not given.
func joinRanges(e *ldap.Entry) (next map[string]int) {
	for _, a := range e.Attributes {
		m := rangedName.FindStringSubmatch(a.Name)
		if m == nil {
			continue
		}
		// The directory also names the attribute itself, with no values.
		e.Attributes = slices.DeleteFunc(slices.Clone(e.Attributes), func(o *ldap.EntryAttribute) bool {
			return len(o.ByteValues) == 0 && strings.EqualFold(o.Name, m[1])
		})
		a.Name = m[1]
		if last, err := strconv.Atoi(m[3]); err == nil {
			if next == nil {
				next = map[string]int{}
			}
			next[a.Name] = last + 1
		}
	}
	return next
}

// readRest reads the values of e the directory did not give with it. An attribute it refuses the
// rest of stays in next.
func readRest(c ldapReader, e *ldap.Entry, next map[string]int) error {
	for _, a := range e.Attributes {
		for from, ok := next[a.Name]; ok; from, ok = next[a.Name] {
			res, err := c.Search(ldap.NewSearchRequest(e.DN, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 0, 0, false,
				"(objectClass=*)", []string{a.Name + ";range=" + strconv.Itoa(from) + "-*"}, nil))
			if ldap.IsErrorWithCode(err, ldap.ErrorNetwork) {
				return ldapError("search", err)
			}
			if err != nil || len(res.Entries) == 0 {
				break
			}
			part := res.Entries[0]
			then := joinRanges(part)
			i := slices.IndexFunc(part.Attributes, func(p *ldap.EntryAttribute) bool {
				return strings.EqualFold(p.Name, a.Name) && len(p.ByteValues) > 0
			})
			if i < 0 {
				break
			}
			a.Values, a.ByteValues = append(a.Values, part.Attributes[i].Values...), append(a.ByteValues, part.Attributes[i].ByteValues...)
			if n, more := then[part.Attributes[i].Name]; more && n > from {
				next[a.Name] = n
			} else {
				delete(next, a.Name)
			}
		}
	}
	return nil
}

func (l LDAP) search(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	filter := str(in["filter"])
	if filter == "" {
		return nil, invalidf("'filter' is required (escape values with the ldap_escape transform)")
	}
	// The library's own error can quote the filter, and with it a value.
	if _, err := ldap.CompileFilter(filter); err != nil {
		return nil, invalidf("'filter' is not a valid LDAP filter. A condition goes in parentheses, and several " +
			"conditions go together inside (&...), for example (&(objectClass=person)(sn=Smith))")
	}
	scope, err := scopeOf(in)
	if err != nil {
		return nil, err
	}
	attributes, ok := strings_(in["attributes"])
	if !ok {
		return nil, invalidf("'attributes' must be a list of names")
	}
	facts, err := factsIn(in)
	if err != nil {
		return nil, err
	}
	sizeLimit := max(1, num(in["size_limit"], 1000))
	pageSize := min(max(1, num(in["page_size"], 500)), sizeLimit)
	page, paged := in["page"].(string)
	if in["page"] != nil && !paged {
		return nil, invalidf("'page' must be text: empty for the first page, then the 'next' of the page before")
	}

	var s *dirSearch
	if page != "" && !l.inputOnly {
		if s = takeHeld(&held, page, connOf(conn), func(*dirSearch) bool { return true }); s == nil {
			return nil, invalidf("this page is no longer there to read: search again with an empty 'page'")
		}
		s.c.SetTimeout(ldapTimeout(ctx))
	} else {
		c, err := l.open(ctx, conn)
		if err != nil {
			return nil, err
		}
		base, err := searchBase(c, conn, in)
		if err != nil {
			_ = c.Close()
			return nil, err
		}
		most := sizeLimit
		if paged {
			most = 0 // the pages end where the entries do
		}
		s = &dirSearch{holding: holding{c: c, of: connOf(conn)}, paging: ldap.NewControlPaging(uint32(pageSize)), attributes: attributes, facts: facts}
		s.req = ldap.NewSearchRequest(base, scope, ldap.NeverDerefAliases, most, 0, false, filter, withFacts(attributes, facts), []ldap.Control{s.paging})
	}
	keep := false
	defer func() {
		if !keep {
			_ = s.c.Close()
		}
	}()

	attributes, facts = s.attributes, s.facts
	values := 0
	if paged {
		values = pageValues
	}
	entries, rows := []any{}, []any{}
	unknown, fromKerberos, now, policies := slices.Clone(facts), false, time.Now(), policyAges{}
	if err := s.take(sizeLimit, values, func(e *ldap.Entry) error {
		next := joinRanges(e)
		if paged {
			if err := readRest(s.c, e, next); err != nil {
				return err
			}
		}
		var about map[string]any
		if len(facts) > 0 {
			about, fromKerberos = policies.facts(s.c, e, now), fromKerberos || LDAPKerberosAccount(e)
			dropUnasked(e, attributes, facts)
		}
		attrs, row := entryJSON(e)
		entry := map[string]any{"dn": e.DN, "attributes": attrs}
		if len(facts) > 0 {
			asked := map[string]any{}
			for _, f := range facts {
				asked[f], row[f] = about[f], about[f]
			}
			entry["facts"] = asked
			unknown = slices.DeleteFunc(unknown, func(f string) bool { return about[f] != nil })
		}
		if len(next) > 0 {
			more := []any{}
			for _, name := range slices.Sorted(maps.Keys(next)) {
				more = append(more, name)
			}
			entry["more_values"] = more
		}
		entries, rows = append(entries, entry), append(rows, row)
		return nil
	}); err != nil {
		return nil, err
	}
	out := map[string]any{"entries": entries, "rows": rows, "count": len(entries), "more": s.left() || s.cut}
	if len(facts) > 0 {
		out["not_kept"] = map[string]any{}
		if len(entries) > 0 && len(unknown) > 0 {
			out["not_kept"] = asKeys(l.notKept(ctx, conn, s.req.BaseDN, unknown, fromKerberos))
		}
	}
	if paged && s.left() {
		keep, out["next"] = true, held.hold(s)
	}
	return out, nil
}

// withFacts are the attributes to ask the directory for: those a search names, all when it names
// none, and those its facts are read from.
func withFacts(attributes, facts []string) []string {
	if len(facts) == 0 {
		return attributes
	}
	if len(attributes) == 0 {
		attributes = []string{"*"}
	}
	return append(slices.Clone(attributes), slices.DeleteFunc(factAttributes(facts), func(n string) bool {
		return slices.ContainsFunc(attributes, func(a string) bool { return strings.EqualFold(a, n) })
	})...)
}

// dropUnasked takes the attributes that only the facts needed out of an entry. A search that names
// no attributes gets all but the raw values its facts stand for.
func dropUnasked(e *ldap.Entry, attributes, facts []string) {
	if slices.Contains(attributes, "+") {
		return // it asked for everything the directory writes itself
	}
	drop := factAttributes(facts)
	if len(attributes) == 0 || slices.Contains(attributes, "*") {
		drop = slices.DeleteFunc(drop, func(n string) bool { return slices.Contains(ipaMarks, n) })
	}
	e.Attributes = slices.DeleteFunc(slices.Clone(e.Attributes), func(a *ldap.EntryAttribute) bool {
		same := func(n string) bool { return strings.EqualFold(n, a.Name) }
		return slices.ContainsFunc(drop, same) && !slices.ContainsFunc(attributes, same)
	})
}

// notKept are those of the facts this directory doesn't keep for anybody, out of those no entry of
// an answer has. A fact is left out when the directory doesn't say.
func (l LDAP) notKept(ctx context.Context, conn map[string]any, base string, facts []string, kerberos bool) []string {
	out := []string{}
	ask := []string{}
	for _, f := range facts {
		if kerberos && ipaNotKept[f] != "" {
			out = append(out, f)
		} else {
			ask = append(ask, f)
		}
	}
	if len(ask) == 0 {
		return out
	}
	base = widest(conn, base)
	kept := keptOf(conn, base)
	// The search may go on where it is, so the questions go over a connection of their own.
	var c *ldap.Conn
	err := kept.look(ctx, func() (ldapReader, error) {
		var err error
		c, err = l.open(ctx, conn)
		return c, err
	}, base, ask)
	if c != nil {
		_ = c.Close()
	}
	if err != nil {
		return out
	}
	for _, f := range ldapFacts {
		if !slices.Contains(ask, f.name) {
			continue
		}
		if _, has, sure := kept.sources(f); sure && !has {
			out = append(out, f.name)
		}
	}
	return out
}

// widest is the connection's own base when a search looked under it: whether a directory keeps a
// fact is not for one part of it to say.
func widest(conn map[string]any, base string) string {
	own := str(conn["base_dn"])
	if own == "" || boundary(conn, base, "base_dn") != nil {
		return base
	}
	return own
}

// searchBase is where a search looks: where it says, else where its connection says, else in the
// whole directory.
func searchBase(c ldapReader, conn, in map[string]any) (string, error) {
	if b := cmp.Or(str(in["base_dn"]), str(conn["base_dn"]), wholeDirectory(readEntry(c, "", "defaultNamingContext", "namingContexts"))); b != "" {
		return b, nil
	}
	return "", invalidf("the directory doesn't say where its entries are: give base_dn, such as dc=example,dc=org")
}

// wholeDirectory is the base of everything in the directory, from its root entry: the domain of an
// Active Directory, else the first tree it names. It is empty when the directory names none.
func wholeDirectory(root *ldap.Entry) string {
	if root == nil {
		return ""
	}
	return cmp.Or(root.GetAttributeValue("defaultNamingContext"), root.GetAttributeValue("namingContexts"))
}

// ldapTimeout is how long one request to the directory may take.
func ldapTimeout(ctx context.Context) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		return time.Until(deadline)
	}
	return 60 * time.Second
}

// connOf stands for a connection's settings, so that a page is only given to the connection its
// search was made with.
func connOf(conn map[string]any) [sha256.Size]byte {
	raw, _ := json.Marshal(conn)
	return sha256.Sum256(raw)
}

// holding is the network connection of a read that goes on in a later call, and whose it is.
type holding struct {
	c     *ldap.Conn
	of    [sha256.Size]byte
	since time.Time
	idle  *time.Timer
}

func (h *holding) hold() *holding { return h }

// heldRead is a read with a part still to be asked for.
type heldRead interface {
	comparable
	hold() *holding
}

// heldReads are the reads with a part still to be asked for, by the name of that part.
type heldReads struct {
	mu sync.Mutex
	m  map[string]interface{ hold() *holding }
}

var held = heldReads{m: map[string]interface{ hold() *holding }{}}

// hold keeps r until its next part is asked for, and returns that part's name. The read that has
// waited longest makes room.
func (h *heldReads) hold(r interface{ hold() *holding }) string {
	name, s := rand.Text(), r.hold()
	h.mu.Lock()
	s.since = time.Now()
	s.idle = time.AfterFunc(searchIdle, func() { h.drop(name) })
	h.m[name] = r
	oldest := ""
	if len(h.m) > maxHeld {
		for n, o := range h.m {
			if oldest == "" || o.hold().since.Before(h.m[oldest].hold().since) {
				oldest = n
			}
		}
	}
	h.mu.Unlock()
	if oldest != "" {
		h.drop(oldest)
	}
	return name
}

// takeHeld gives the read whose next part has this name to the connection it was made with, when it
// is one of the kind asked for.
func takeHeld[T heldRead](h *heldReads, name string, of [sha256.Size]byte, fits func(T) bool) (none T) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, ok := h.m[name].(T)
	if !ok || r.hold().of != of || !fits(r) {
		return none
	}
	r.hold().idle.Stop()
	delete(h.m, name)
	return r
}

func (h *heldReads) drop(name string) {
	h.mu.Lock()
	r := h.m[name]
	delete(h.m, name)
	h.mu.Unlock()
	if r != nil {
		r.hold().idle.Stop()
		_ = r.hold().c.Close()
	}
}
