// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package checkup

import (
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/when"
)

var none i18n.Msg

// GroupWords is the heading of a group.
func GroupWords(group string) i18n.Msg {
	switch group {
	case FixNow:
		return i18n.F("Fix now")
	case WorthDoing:
		return i18n.F("Worth doing")
	}
	return i18n.F("Fine")
}

// WhoWords says who can usually do something; "" says nothing.
func WhoWords(who string) i18n.Msg {
	switch who {
	case You:
		return i18n.F("You")
	case WebsitePerson:
		return i18n.F("Whoever looks after the website")
	case Hosting:
		return i18n.F("Your hosting company")
	case DomainPerson:
		return i18n.F("Whoever looks after the domain")
	case Admin:
		return i18n.F("An administrator of the system")
	}
	return none
}

// Summary says how much there is to do, such as "2 things to fix now, 3 worth doing".
func (r *Result) Summary() i18n.Msg {
	now, worth := len(r.In(FixNow)), len(r.In(WorthDoing))
	switch {
	case now > 0 && worth > 0:
		return i18n.F("%s, %s", i18n.P(now, "%d thing to fix now", "%d things to fix now"), i18n.P(worth, "%d worth doing", "%d worth doing"))
	case now > 0:
		return i18n.P(now, "%d thing to fix now", "%d things to fix now")
	case worth > 0:
		return i18n.F("Nothing to fix now, %s", i18n.P(worth, "%d worth doing", "%d worth doing"))
	case len(r.Findings) == 0:
		return i18n.F("Nothing could be checked")
	}
	return i18n.F("Nothing to fix")
}

// ChangeWords says what changed since the check-up before, such as "2 fixed, 1 new".
func ChangeWords(c *Change) i18n.Msg {
	switch {
	case c == nil:
		return none
	case len(c.Fixed) > 0 && len(c.New) > 0:
		return i18n.F("%s, %s", i18n.P(len(c.Fixed), "%d fixed", "%d fixed"), i18n.P(len(c.New), "%d new", "%d new"))
	case len(c.Fixed) > 0:
		return i18n.P(len(c.Fixed), "%d fixed", "%d fixed")
	case len(c.New) > 0:
		return i18n.P(len(c.New), "%d new", "%d new")
	}
	return i18n.F("Nothing changed")
}

// SkipWords says what could not be checked, and why.
func SkipWords(s Skip) i18n.Msg {
	return i18n.F("%s: %s", skipWhat(s.Key), skipWhy(s.Why))
}

// PointWords names a thing that was fixed or is new, such as "Certificate" or a broken link.
func PointWords(p Point) i18n.Msg {
	if p.Item != "" {
		return i18n.F("%s: %s", checkName(p.Key), i18n.V(p.Item))
	}
	return checkName(p.Key)
}

func checkName(key string) i18n.Msg {
	switch key {
	case "hidden_pages":
		return i18n.F("Pages hidden from search engines")
	case "no_title":
		return i18n.F("Pages with no title")
	case "no_description":
		return i18n.F("Pages with no description")
	case "mixed":
		return i18n.F("Pages with unprotected content")
	case "wordpress_old":
		return i18n.F("WordPress version")
	case "php_old":
		return i18n.F("PHP version")
	case "dkim_missing":
		return i18n.F("Mail signature (DKIM)")
	case "system_down":
		return i18n.F("Connection to the system")
	}
	switch c := CheckOf(key); c {
	case "answers":
		return i18n.F("Answering")
	case "certificate":
		return i18n.F("Certificate")
	case "http":
		return i18n.F("Leading visitors to https")
	case "domain":
		return i18n.F("Registration of the domain")
	case "mail":
		return i18n.F("Mail in your name")
	case "hidden":
		return i18n.F("Search engines")
	case "broken_links":
		return i18n.F("Broken link")
	default:
		if t, ok := topics[c]; ok {
			return t.what
		}
	}
	if _, rest, ok := strings.Cut(key, ":"); ok {
		return i18n.V(strings.ReplaceAll(rest, "_", " "))
	}
	return i18n.V(key)
}

func skipWhat(key string) i18n.Msg {
	switch key {
	case "domain":
		return i18n.F("Until when the domain is registered")
	case "mail":
		return i18n.F("Whether others can send mail in your name")
	case "dkim":
		return i18n.F("Whether your mail is signed (DKIM)")
	case "certificate":
		return i18n.F("Certificate")
	case "pages":
		return i18n.F("What is on the pages, and whether search engines may show them")
	case "more_pages":
		return i18n.F("The other pages and their links")
	case "site":
		return i18n.F("The website")
	}
	if t, ok := topics[key]; ok {
		return t.what
	}
	return i18n.V(key)
}

func skipWhy(why string) i18n.Msg {
	switch why {
	case WhyDown:
		return i18n.F("the website did not answer")
	case WhyRobots:
		return i18n.F("the website's robots.txt asks visitors like incentru not to read it")
	case WhyRefused:
		return i18n.F("the website did not let incentru read it")
	case WhyNoAnswer:
		return i18n.F("there was no answer")
	case WhyNotSaid:
		return i18n.F("the system does not say")
	case WhyOutside:
		return i18n.F("this can't be seen from outside")
	case WhyTime:
		return i18n.F("there was not enough time")
	case WhyCertificate:
		return i18n.F("the certificate is not trusted, so nothing was read")
	case WhyElsewhere:
		return i18n.F("the address leads to another website")
	case WhyNoPage:
		return i18n.F("there is no page at this address")
	case WhyLocked:
		return i18n.F("the locks on this computer do not allow it")
	}
	return i18n.V(why)
}

func date(f Finding, key string, made time.Time) i18n.Msg {
	t, err := time.Parse(time.RFC3339, f.Values[key])
	if err != nil {
		return i18n.V(f.Values[key])
	}
	return when.Date(t, made)
}

// past says the date in f's value key was before the check-up.
func past(f Finding, key string, made time.Time) bool {
	t, err := time.Parse(time.RFC3339, f.Values[key])
	return err == nil && t.Before(made)
}

// Words says a finding in plain words: what was found, what it means and what to do. A finding
// that is fine says only the first. made is when the check-up was made.
func Words(f Finding, made time.Time) (title, means, do i18n.Msg) {
	if f.Say != nil {
		return *f.Say, none, i18n.V(f.Fix)
	}
	v := func(k string) i18n.Msg { return i18n.V(f.Values[k]) }
	switch f.Key {
	case "down":
		if f.Values["why"] == "name" {
			return i18n.F("There is no website at this address"),
				i18n.F("The address does not lead to any computer, so no browser can open it."),
				i18n.F("Check that the address is typed right. If it is, ask whoever looks after the domain whether it is still registered and where it should lead.")
		}
		title = i18n.F("The website does not answer")
		if f.Values["status"] != "" {
			title = i18n.F("The website answers with an error (%s)", v("status"))
		}
		return title, i18n.F("Visitors see an error instead of the website."),
			i18n.F("Try the address in a browser. If it does not open there either, ask the hosting company what is wrong.")
	case "not_found":
		return i18n.F("The page at this address is not found (404)"),
			i18n.F("The website answers, but there is no page at the address that was checked."),
			i18n.F("Check that the address is typed right. If it is, put the page back, or send its visitors to another page.")
	case "slow":
		return i18n.F("The website takes %s to answer", seconds(f)),
			i18n.F("People leave when a page takes more than a few seconds to open."),
			i18n.F("Ask the hosting company why it is slow. A cache or a larger plan often helps.")
	case "system_down":
		return i18n.F("incentru can't use this system"),
			i18n.F("The connection test failed, so nothing else could be checked: %s", v("message")),
			i18n.F("Open the system's settings in incentru, correct the address or the sign-in, and test it again.")
	case "system_ok":
		return i18n.F("incentru can use this system"), none, none
	case "answers":
		return i18n.F("The website answers in %s", seconds(f)), none, none

	case "cert_bad":
		means = i18n.F("Browsers show visitors a warning page instead of the website.")
		do = i18n.F("Ask the hosting company for a new certificate that renews by itself. Most include one at no cost.")
		switch f.Values["why"] {
		case "expired":
			return i18n.F("The certificate ran out on %s", date(f, "expires", made)), means, do
		case "name":
			return i18n.F("The certificate is for another address"), means,
				i18n.F("Ask the hosting company for a certificate that covers %s.", v("host"))
		}
		return i18n.F("Browsers do not trust the certificate"), means, do
	case "cert_soon":
		return i18n.F("The certificate runs out on %s", date(f, "expires", made)),
			i18n.F("Once it runs out, browsers show visitors a warning page instead of the website. Certificates usually renew by themselves before this, so the renewal may have stopped working."),
			i18n.F("Ask the hosting company to renew it, and to check that it renews by itself.")
	case "cert_ok":
		return i18n.F("The certificate is valid until %s", date(f, "expires", made)), none, none
	case "no_https":
		return i18n.F("The website has no protected address (https)"),
			i18n.F("Browsers mark it as not secure, and what visitors type into it can be read on the way."),
			i18n.F("Ask the hosting company to turn on https. Most include a certificate at no cost.")
	case "http_stays":
		return i18n.F("Visitors who come without https stay unprotected"),
			i18n.F("The website also answers at its http:// address and does not lead people on to https, so some visitors use it without protection."),
			i18n.F("Ask the hosting company to send all visitors from http to https.")
	case "http_moves":
		return i18n.F("Visitors who come without https are led to it"), none, none

	case "domain_soon":
		title = i18n.F("The domain is registered until %s", date(f, "expires", made))
		means = i18n.F("If nobody renews it, the website and the email addresses at %s stop working, and someone else can buy the name.", v("domain"))
		do = i18n.F("Renew it where it was bought. If it renews by itself, check that the card there still works.")
		if past(f, "expires", made) {
			title = i18n.F("The registration of the domain ran out on %s", date(f, "expires", made))
		}
		if r := f.Values["registrar"]; r != "" {
			do = i18n.F("Renew it at %s. If it renews by itself, check that the card there still works.", i18n.V(r))
		}
		return title, means, do
	case "domain_ok":
		return i18n.F("The domain is registered until %s", date(f, "expires", made)), none, none

	case "mail_open", "mail_part":
		return mailWords(f)
	case "mail_ok":
		if f.Values["dkim"] == "ok" {
			return i18n.F("Mail sent by others in your name is turned away, and your own is signed"), none, none
		}
		return i18n.F("Mail sent by others in your name is turned away"), none, none
	case "dkim_missing":
		return i18n.F("No mail signature (DKIM) was found for %s", v("provider")),
			i18n.F("Signed mail is less likely to land in spam. The signature may exist under a name that can't be guessed from outside."),
			i18n.F("Look for DKIM in the mail settings of %s. If it is off, turn it on and add the DNS record it shows.", v("provider"))

	case "hidden":
		means = i18n.F("People who search for you may not find the website.")
		if f.Values["how"] == "robots" {
			return i18n.F("The website asks search engines to stay away"), means,
				i18n.F("If you want to be found, remove the line \"Disallow: /\" from the website's robots.txt. In WordPress it is under Settings, Reading: \"Discourage search engines\".")
		}
		return i18n.F("The website is hidden from search engines"), means,
			i18n.F("If you want to be found, remove the \"noindex\" mark. In WordPress it is under Settings, Reading: \"Discourage search engines\".")
	case "visible":
		return i18n.F("Search engines may show the website"), none, none
	case "hidden_pages":
		return i18n.P(f.Count, "%d page is hidden from search engines", "%d pages are hidden from search engines"),
			i18n.F("A \"noindex\" mark keeps a page out of search results. That is right for a basket or a thank-you page, and a mistake for a page people should find."),
			i18n.F("Go through the list, and take the mark off the pages people should find.")
	case "no_title":
		return i18n.P(f.Count, "%d page has no title", "%d pages have no title"),
			i18n.F("The title is what people click in search results and see on the browser's tab."),
			i18n.F("Give each page a short title of its own that says what is on it.")
	case "no_description":
		return i18n.P(f.Count, "%d page has no description", "%d pages have no description"),
			i18n.F("Search engines often show the description under the title. Without one they pick some text from the page."),
			i18n.F("Write one or two sentences for each page, in its search engine (SEO) settings.")
	case "titles_ok":
		return i18n.F("The pages have a title and a description"), none, none
	case "mixed":
		return i18n.P(f.Count, "%d page loads unprotected content", "%d pages load unprotected content"),
			i18n.F("The pages are protected with https, but bring in pictures, scripts or forms over http. Browsers may block those parts, or warn visitors."),
			i18n.F("Change the http:// addresses on these pages to https://.")

	case "broken_links":
		return i18n.P(f.Count, "%d link leads nowhere", "%d links lead nowhere"),
			i18n.F("Visitors who click get an error page."),
			i18n.F("Correct or remove each link on the page it was found on.")
	case "links_ok":
		return i18n.F("No broken links on the pages read"), none, none

	case "wordpress_old":
		return i18n.F("The website runs an old WordPress (%s)", v("version")),
			i18n.F("This version line came out on %s. Old versions stop getting repairs, and known holes in them are how many websites are broken into.", date(f, "released", made)),
			i18n.F("Make a backup, then update WordPress, its plugins and its theme from the Updates page.")
	case "php_old":
		return i18n.F("The website runs an old PHP (%s)", v("version")),
			i18n.F("PHP is what the website is built on. This version got its last security repairs on %s, unless the hosting company makes its own.", date(f, "ended", made)),
			i18n.F("Ask the hosting company for a newer PHP. Update the website first, and check that it still works afterwards.")
	}
	return topicWords(f)
}

func seconds(f Finding) i18n.Msg {
	s, _ := strconv.ParseFloat(f.Values["seconds"], 64)
	return when.Seconds(time.Duration(s * float64(time.Second)))
}

// The answers of the mail check in a finding's values: spf is missing, two, open, weak or ok, and
// dmarc missing, watch or ok. mx is "no" for a domain that takes no mail.
func mailWords(f Finding) (title, means, do i18n.Msg) {
	spf, dmarc := f.Values["spf"], f.Values["dmarc"]
	domain := i18n.V(f.Values["domain"])
	if f.Key == "mail_open" {
		title = i18n.F("Others can send mail in your name")
		means = i18n.F("Nothing tells mail services which mail from %s is really yours, so anyone can send a false invoice from your address.", domain)
		if spf == "open" {
			means = i18n.F("The SPF record of %s says that every computer may send its mail, so anyone can send a false invoice from your address.", domain)
		}
	} else {
		title = i18n.F("Mail sent by others in your name is only partly stopped")
		switch {
		case spf == "two":
			means = i18n.F("%s has more than one SPF record. Mail services then ignore them all.", domain)
		case spf == "missing":
			means = i18n.F("%s has no SPF record, the list of who may send its mail.", domain)
		case spf == "weak" && dmarc == "ok":
			means = i18n.F("The SPF record of %s does not say what to do with mail from others.", domain)
		case dmarc == "missing":
			means = i18n.F("%s has no DMARC record, which tells mail services what to do with false mail.", domain)
		default:
			means = i18n.F("The DMARC record of %s only watches: false mail is still delivered.", domain)
		}
	}
	switch {
	case f.Values["mx"] == "no":
		do = i18n.F("If nothing sends mail from this domain, add two DNS records: \"v=spf1 -all\" for the domain, and \"v=DMARC1; p=reject\" for _dmarc. If something does, list it in the SPF record first.")
	case spf == "two":
		do = i18n.F("Join the SPF records into one that lists everyone who sends your mail.")
	case spf == "missing" || spf == "open" || spf == "weak":
		do = i18n.F("List everyone who sends your mail (your mail provider, newsletter, shop) in one SPF record that ends in \"~all\". Then add a DMARC record that starts with \"p=none\" and sends you reports. Make it stricter only when the reports show that all your own mail passes, or real mail can get lost.")
	case dmarc == "missing":
		do = i18n.F("Add a DMARC record that starts with \"p=none\" and sends you reports. Change it to \"p=quarantine\" only when the reports show that all your own mail passes, or real mail can get lost.")
	default:
		do = i18n.F("Read the DMARC reports. When they show that all your own mail passes, change \"p=none\" to \"p=quarantine\". Doing it sooner can lose real mail.")
	}
	return title, means, do
}
