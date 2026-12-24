// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"net"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/InCentru/incentru/internal/checkup"
)

// ownDomain is the domain someone registered for host, or "" when there is none: an IP address, a
// local name, or a name under a service that gives names away, whose DNS is not its user's.
func ownDomain(host string) string {
	d := registrable(host)
	if d == "" {
		return ""
	}
	if _, icann := publicsuffix.PublicSuffix(d); !icann {
		return ""
	}
	return d
}

// mailDNSTime is the longest the questions about a domain's mail take.
const mailDNSTime = 15 * time.Second

// mail says whether others can send mail in the domain's name, by its SPF record (RFC 7208) and
// its DMARC record (RFC 7489), and whether its own mail is signed where that can be known. A
// question that fails gives a check that was skipped, never a record that is missing.
func (w Website) mail(ctx context.Context, domain string) checkup.Result {
	ctx, cancel := context.WithTimeout(ctx, mailDNSTime)
	defer cancel()
	res := checkup.Result{Complete: true}
	skip := func(key, why string) {
		res.Skipped = append(res.Skipped, checkup.Skip{Key: key, Site: domain, Why: why})
	}
	r := w.resolver()
	mx, errMX := r.LookupMX(ctx, domain)
	txt, errTXT := r.LookupTXT(ctx, domain)
	policy, errPolicy := r.LookupTXT(ctx, "_dmarc."+domain)
	if lookupFailed(errMX) || lookupFailed(errTXT) || lookupFailed(errPolicy) {
		skip("mail", checkup.WhyNoAnswer)
		return res
	}
	if len(mx)+len(txt)+len(policy) == 0 {
		// A name nobody registered, such as a mistyped one, has no name servers either.
		if ns, _ := r.LookupNS(ctx, domain); len(ns) == 0 {
			skip("mail", checkup.WhyNoAnswer)
			return res
		}
	}
	spf, record, ok := w.spf(ctx, txt)
	if !ok {
		skip("mail", checkup.WhyNoAnswer)
		return res
	}
	dmarc := dmarcState(policy)
	takesMail := false
	for _, m := range mx {
		// A lone "." says the domain takes no mail (RFC 7505).
		takesMail = takesMail || strings.TrimSuffix(m.Host, ".") != ""
	}
	f := checkup.Finding{Site: domain, Who: checkup.DomainPerson,
		Values: map[string]string{"domain": domain, "spf": spf, "dmarc": dmarc}}
	if !takesMail {
		f.Values["mx"] = "no"
	}
	switch {
	case spf == "open" || spf == "missing" && dmarc == "missing":
		f.Key, f.Group = "mail_open", checkup.FixNow
	case spf != "ok" || dmarc != "ok":
		f.Key, f.Group = "mail_part", checkup.WorthDoing
	default:
		f.Key, f.Group, f.Who = "mail_ok", checkup.Fine, ""
	}
	res.Done("mail", domain)

	provider, selectors := mailProvider(mx, record)
	signed, failed := false, false
	for _, s := range selectors {
		recs, err := r.LookupTXT(ctx, s+"._domainkey."+domain)
		failed = failed || lookupFailed(err)
		for _, t := range recs {
			for tag, v := range tags(t) {
				signed = signed || tag == "p" && v != ""
			}
		}
	}
	switch {
	case signed:
		f.Values["dkim"] = "ok"
		res.Done("dkim_missing", domain)
	case failed:
		skip("dkim", checkup.WhyNoAnswer)
	case provider != "":
		res.Findings = append(res.Findings, checkup.Finding{Key: "dkim_missing", Site: domain, Group: checkup.WorthDoing,
			Who: checkup.DomainPerson, Values: map[string]string{"provider": provider}})
		res.Done("dkim_missing", domain)
	case takesMail:
		skip("dkim", checkup.WhyOutside)
	}
	res.Findings = append([]checkup.Finding{f}, res.Findings...)
	return res
}

// spf reads the SPF record among a domain's TXT records: "missing", "two" for more than one,
// "open" when it lets everyone send, "weak" when it does not say what to do with the rest, or
// "ok". It follows redirect= a few times; ok is false when that question fails.
func (w Website) spf(ctx context.Context, txt []string) (state, record string, ok bool) {
	for hop := 0; ; hop++ {
		var recs []string
		for _, t := range txt {
			if l := strings.ToLower(strings.TrimSpace(t)); l == "v=spf1" || strings.HasPrefix(l, "v=spf1 ") {
				recs = append(recs, l)
			}
		}
		switch len(recs) {
		case 0:
			if hop > 0 {
				return "weak", record, true
			}
			return "missing", "", true
		case 1:
		default:
			return "two", strings.Join(recs, " "), true
		}
		record += recs[0] + " "
		redirect := ""
		for _, term := range strings.Fields(recs[0])[1:] {
			switch term {
			case "all", "+all":
				return "open", record, true
			case "?all":
				return "weak", record, true
			case "-all", "~all":
				return "ok", record, true
			}
			if to, is := strings.CutPrefix(term, "redirect="); is {
				redirect = to
			}
		}
		if redirect == "" || hop == 3 {
			return "weak", record, true
		}
		if strings.Contains(redirect, "%") {
			// A macro names a record that depends on the mail, so this can't be known here.
			return "", "", false
		}
		var err error
		if txt, err = w.resolver().LookupTXT(ctx, redirect); lookupFailed(err) {
			return "", "", false
		}
	}
}

// dmarcState reads a domain's DMARC record: "missing", "watch" when it lets false mail through,
// or "ok".
func dmarcState(txt []string) string {
	var policies []string
	for _, t := range txt {
		if x := tags(t); strings.EqualFold(x["v"], "DMARC1") {
			policies = append(policies, strings.ToLower(x["p"]))
		}
	}
	// More than one record counts as none (RFC 7489 §6.6.3).
	if len(policies) != 1 {
		return "missing"
	}
	if policies[0] == "quarantine" || policies[0] == "reject" {
		return "ok"
	}
	return "watch"
}

// tags reads a record of tag=value pairs separated by semicolons; the names in lower case.
func tags(record string) map[string]string {
	out := map[string]string{}
	for _, p := range strings.Split(record, ";") {
		if k, v, ok := strings.Cut(p, "="); ok {
			out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return out
}

// mailProvider is who the domain's mail is with, and the names its DKIM keys are kept under, when
// that is known.
func mailProvider(mx []*net.MX, spf string) (name string, selectors []string) {
	is := func(include string, hosts ...string) bool {
		for _, m := range mx {
			h := "." + strings.ToLower(strings.TrimSuffix(m.Host, "."))
			for _, x := range hosts {
				if strings.HasSuffix(h, "."+x) {
					return true
				}
			}
		}
		return strings.Contains(spf, "include:"+include)
	}
	switch {
	case is("_spf.google.com", "google.com", "googlemail.com"):
		return "Google Workspace", []string{"google"}
	case is("spf.protection.outlook.com", "mail.protection.outlook.com", "mx.microsoft"):
		return "Microsoft 365", []string{"selector1", "selector2"}
	}
	return "", nil
}
