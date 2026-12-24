// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package checkup

import "github.com/InCentru/incentru/internal/i18n"

// topic says how a check-up tells what a system's watches about one topic found.
type topic struct {
	group string
	who   string
	// what names the check, and fine says it found nothing.
	what, fine i18n.Msg
	// title says what was found, with the count in it.
	title     func(n int) i18n.Msg
	means, do i18n.Msg
}

// topics are the watch topics a check-up tells about. Those that report an event, such as a paid
// order, are left out: they are nothing to fix.
var topics = map[string]topic{
	"left_with_access": {FixNow, Admin,
		i18n.F("People who left and still have an account"), i18n.F("Nobody who left still has an account"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d person who left still has an account", "%d people who left still have an account")
		},
		i18n.F("They, or whoever has their password, can still get in."),
		i18n.F("Turn the accounts off, and hand over what they own.")},
	"public_files": {FixNow, You,
		i18n.F("Files open to anyone"), i18n.F("No files are open to anyone"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d file is open to anyone", "%d files are open to anyone")
		},
		i18n.F("Anyone who has the link can read them without signing in."),
		i18n.F("Go through the list, and share each file only with the people who need it.")},
	"security_alerts": {FixNow, Admin,
		i18n.F("Known security problems"), i18n.F("No known security problems"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d known security problem is open", "%d known security problems are open")
		},
		i18n.F("The way to use them against you is public."),
		i18n.F("Update the parts they are in, the most serious first.")},
	"sign_in_expiring": {FixNow, Admin,
		i18n.F("Sign-in secrets that run out"), i18n.F("No sign-in secret is about to run out"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d sign-in secret is about to run out", "%d sign-in secrets are about to run out")
		},
		i18n.F("When one runs out, the apps that use it stop working."),
		i18n.F("Make a new one, and put it in every app that uses the old one before that day.")},
	"backup_old": {FixNow, Admin,
		i18n.F("Backups"), i18n.F("The backups are recent"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d backup is missing or old", "%d backups are missing or old")
		},
		i18n.F("If something breaks today, the newest work can't be brought back."),
		i18n.F("Find out why the backup stopped, run it again, and try to restore something from it.")},
	"no_two_step": {WorthDoing, Admin,
		i18n.F("Accounts without a second step"), i18n.F("Every account that says so uses a second step to sign in"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d account signs in without a second step", "%d accounts sign in without a second step")
		},
		i18n.F("A stolen password is enough to get in."),
		i18n.F("Ask people to turn on 2-step sign-in, administrators first, or require it for everyone.")},
	"unused_accounts": {WorthDoing, Admin,
		i18n.F("Accounts nobody uses"), i18n.F("No account has been unused for 90 days"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d account has not been used for 90 days", "%d accounts have not been used for 90 days")
		},
		i18n.F("Nobody notices when someone else gets into an account that is not used. It may also cost money."),
		i18n.F("Ask whether each one is still needed, and turn off those that are not.")},
	"storage_full": {WorthDoing, Admin,
		i18n.F("Storage"), i18n.F("There is storage left"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d storage space is nearly full", "%d storage spaces are nearly full")
		},
		i18n.F("When it is full, new files and mail may be refused."),
		i18n.F("Delete what is not needed, or get more storage.")},
	"unused_licences": {WorthDoing, Admin,
		i18n.F("Licences nobody uses"), i18n.F("No paid licence is unused"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d paid licence or seat is not used", "%d paid licences or seats are not used")
		},
		i18n.F("You pay for them every month or year."),
		i18n.F("Give them up before the next renewal.")},
	"stale_changes": {WorthDoing, You,
		i18n.F("Changes that wait"), i18n.F("No change has been waiting for long"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d change has been waiting for long", "%d changes have been waiting for long")
		},
		i18n.F("Work that is done does not reach anyone."),
		i18n.F("Finish or close each one.")},
	"warranty_ending": {WorthDoing, You,
		i18n.F("Warranties"), i18n.F("No warranty is about to end"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d warranty is about to end", "%d warranties are about to end")
		},
		i18n.F("After that you pay for repairs."),
		i18n.F("Report what is broken now, and decide whether to extend it.")},
	"audit_due": {WorthDoing, You,
		i18n.F("Equipment to look over"), i18n.F("No equipment is due to be looked over"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d thing is due to be looked over", "%d things are due to be looked over")
		},
		i18n.F("The list may not match what you have any more."),
		i18n.F("Check that each one is where the list says.")},
	"runs_failing": {WorthDoing, You,
		i18n.F("Automatic runs"), i18n.F("No automatic run is failing"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d automatic run is failing", "%d automatic runs are failing")
		},
		i18n.F("What they do every time is not being done."),
		i18n.F("Open the latest failed run, and read its last lines.")},
	"tickets_waiting": {WorthDoing, You,
		i18n.F("Waiting tickets"), i18n.F("No ticket has waited over a day"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d ticket has waited over a day", "%d tickets have waited over a day")
		},
		i18n.F("Someone is waiting for an answer."),
		i18n.F("Answer the oldest first, even if only to say when you will look at it.")},
	"orders_not_shipped": {WorthDoing, You,
		i18n.F("Orders that have not shipped"), i18n.F("No paid order is waiting to ship"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d paid order has not shipped", "%d paid orders have not shipped")
		},
		i18n.F("Customers who paid are waiting."),
		i18n.F("Ship them, or tell the customers when you will.")},
	"low_stock": {WorthDoing, You,
		i18n.F("Stock"), i18n.F("No product is running low"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d product is running low", "%d products are running low")
		},
		i18n.F("You may have to turn orders away."),
		i18n.F("Order more, or mark the product as not available.")},
	"unhappy_customers": {WorthDoing, You,
		i18n.F("Bad ratings"), i18n.F("No customer gave a bad rating lately"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d customer gave a bad rating", "%d customers gave a bad rating")
		},
		i18n.F("An answer now can still change their mind."),
		i18n.F("Read what they wrote, and get back to them.")},
	"incidents_open": {WorthDoing, You,
		i18n.F("Open incidents"), i18n.F("No incident is open"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d incident is open", "%d incidents are open")
		},
		i18n.F("Something may still not work, or nobody closed it."),
		i18n.F("Check whether each one is over, and close it if it is.")},
	"alerts_firing": {WorthDoing, You,
		i18n.F("Monitoring alerts"), i18n.F("No monitoring alert is firing"),
		func(n int) i18n.Msg {
			return i18n.P(n, "%d monitoring alert is firing", "%d monitoring alerts are firing")
		},
		i18n.F("Something is outside the limits you set."),
		i18n.F("Look at the oldest alert first, or change its limit if it is not a problem.")},
}

// HasTopic says a check-up tells about the watch topic.
func HasTopic(key string) bool { _, ok := topics[key]; return ok }

// events are the topics that report that something happened.
var events = map[string]bool{"new_admin": true, "paid_order": true, "person_joining": true, "person_leaving": true,
	"dns_changed": true, "site_down": true, "site_expiring": true, "broken_links": true}

// Reports says a watch topic is no part of a check-up: it reports an event, or is about a
// website, which has checks of its own.
func Reports(key string) bool { return events[key] }

// Topic is the finding about a watch topic: its items, or that there are none.
func Topic(key string, items []Item, count int) Finding {
	t := topics[key]
	f := Finding{Key: key, Group: Fine}
	if count == 0 {
		return f
	}
	f.Set(items)
	f.Group, f.Who, f.Count = t.group, t.who, count
	return f
}

func topicWords(f Finding) (title, means, do i18n.Msg) {
	t, ok := topics[f.Key]
	switch {
	case !ok:
		return i18n.V(f.Key), none, none
	case f.Group == Fine:
		return t.fine, none, none
	}
	return t.title(f.Count), t.means, t.do
}
