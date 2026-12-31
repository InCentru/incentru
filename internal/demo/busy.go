// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"fmt"
	"strings"
	"time"
)

// The busy Example Org has everything the normal one has, and enough more to look like a year of
// work: 300 people, 600 tickets (60 of them open), 80 sign-ups on the website in the last 30 days
// (60 of them spam), about 40 orders a week and 60 more products in the shop. It is made by counting,
// not by chance, so it is the same every time.
const (
	busyPeople      = 300
	busyTickets     = 600
	busyOpen        = 60
	busySignUps     = 80
	busySpam        = 60
	busyOrdersDaily = 5
	busyCustomers   = 40
	busyProducts    = 60
)

var busyGiven = []string{"Adam", "Bianca", "Carlos", "Dora", "Emil", "Fatima", "Georg", "Helena", "Ivan", "Julia",
	"Karim", "Laura", "Marta", "Nils", "Olga", "Pavel", "Rosa", "Samir", "Tessa", "Umar", "Vera", "Wanda", "Yara", "Zoltan"}

var busyFamily = []string{"Adler", "Bakker", "Costa", "Dahl", "Eriksen", "Farkas", "Garcia", "Horvat", "Ivanova",
	"Jansen", "Keller", "Lopez", "Meyer", "Nowak", "Olsen", "Petrov", "Quinn", "Romano", "Silva", "Toth", "Urban", "Vogel", "Weber", "Zeman"}

// busyName is the i-th invented name; the first 576 differ.
func busyName(i int) (given, family string) {
	g := i % len(busyGiven)
	return busyGiven[g], busyFamily[(g+i/len(busyGiven))%len(busyFamily)]
}

func busyUID(i int) string {
	given, family := busyName(i)
	return strings.ToLower(given + "." + family)
}

// BusyUID is the uid of one of the people AddBusy adds, the first for 0.
func BusyUID(i int) string { return busyUID(i) }

// personUID is the uid of the i-th person in the busy directory: the normal one's people first.
func personUID(i int) string {
	if i < len(people) {
		return people[i].uid
	}
	return busyUID(i - len(people))
}

// busyPerson is the i-th person the busy size adds. It gives no telephone number or note, and
// only a few have no manager.
func busyPerson(i int) person {
	departments := []struct {
		name, manager string
		titles        []string
	}{
		{"Engineering", "omar.haddad", []string{"Software Engineer", "Test Engineer", "Data Engineer"}},
		{"Sales", "priya.nair", []string{"Account Executive", "Support Specialist", "Sales Assistant"}},
		{"People", "sofia.lindqvist", []string{"Recruiter", "Trainer", "Payroll Specialist"}},
	}
	given, family := busyName(i)
	dep := departments[i%len(departments)]
	p := person{uid: busyUID(i), given: given, family: family, title: dep.titles[i/3%len(dep.titles)], department: dep.name}
	if i%36 != 0 {
		p.manager = dep.manager
	}
	return p
}

// AddBusy adds the busy size's people to the directory and to their departments' groups.
func (d *Directory) AddBusy() {
	for i := range busyPeople - len(people) {
		p := busyPerson(i)
		name := p.given + " " + p.family
		attrs := []string{"objectClass", "top", "objectClass", "person", "objectClass", "organizationalPerson",
			"objectClass", "inetOrgPerson", "uid", p.uid, "cn", name, "givenName", p.given, "sn", p.family,
			"displayName", name, "mail", Email(p.uid), "title", p.title,
			"departmentNumber", p.department, "telephoneNumber", fmt.Sprintf("+1 %d 555 01%02d", 201+i/100, i%100)}
		if p.manager != "" {
			attrs = append(attrs, "manager", personDN(p.manager))
		}
		d.Add(personDN(p.uid), append(attrs, kept(time.Now(), i)...)...)
		d.mu.Lock()
		if g := d.find("cn=" + strings.ToLower(p.department) + ",ou=groups," + BaseDN); g >= 0 {
			m := d.entries[g].get("member")
			m.values = append(m.values, personDN(p.uid))
		}
		d.mu.Unlock()
	}
}

// AddBusy adds the busy size's tickets, most of them closed, and gives the helpdesk, the equipment
// list, the chat and the office suite the busy directory's people.
func (a *API) AddBusy() {
	subjects := []string{"Laptop runs slowly", "Cannot print on the second floor", "Access to the shared calendar",
		"Password does not work after the holiday", "Headset has no sound", "New screen for the desk",
		"VPN asks for a code twice", "Mailbox is almost full", "Meeting room display stays black", "Install the drawing program"}
	notes := []string{"", "Asked for more details", "Waiting for a spare part", ""}
	answers := []string{"Restarted and updated", "Access given", "Replaced", "Explained by phone"}
	a.mu.Lock()
	defer a.mu.Unlock()
	open := 0
	for _, t := range a.tickets {
		if t.Status == "open" {
			open++
		}
	}
	more := busyTickets - len(a.tickets)
	firstOpen := more - (busyOpen - open) // the newest are the ones still open
	start := a.now.Add(-time.Duration(more) * 13 * time.Hour)
	for i := range more {
		t := Ticket{ID: len(a.tickets) + 1, Subject: subjects[i%len(subjects)], Requester: Email(personUID(i * 7 % busyPeople)),
			Assignee: Email("hana.sato"), Note: answers[i%len(answers)], priority: "normal", group: groupSupport}
		created := start.Add(time.Duration(i) * 13 * time.Hour)
		t.Created, t.updated = created.Format(time.RFC3339), created
		switch {
		case i >= firstOpen && i%3 == 0:
			t.setState("new", created)
			t.Assignee, t.Note = "", notes[i%len(notes)]
		case i >= firstOpen:
			t.setState("open", created)
			t.Note = notes[i%len(notes)]
		default:
			t.updated = created.Add(20 * time.Hour)
			t.setState("closed", t.updated)
			if i%20 == 0 {
				a.ratings = append(a.ratings, rating{ID: 8101 + i, Ticket: t.ID, Score: "good", Created: t.updated.Add(time.Hour)})
			}
		}
		t.Contact, t.Site = t.Requester, []string{"Main office", "Warehouse"}[i%2]
		a.tickets = append(a.tickets, t)
	}
	for i := range busyPeople - len(people) {
		given, family := busyName(i)
		a.addUser(given+" "+family, Email(busyUID(i)), "end-user", a.now.Add(-days(100+i)))
	}
	a.Devices.addBusy()
	a.Chat.addBusy()
	a.Suite.addBusy(a.now)
}

// AddBusy adds the busy size's sign-ups, customers, orders and products to the website and its shop.
func (s *Site) AddBusy() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addBusySignUps()
	s.addBusyOrders()
	s.addBusyProducts()
}

// addBusyProducts adds products nobody has ordered yet, each with plenty in stock.
func (s *Site) addBusyProducts() {
	things := []string{"Pencil", "Notebook", "Bottle", "Lamp", "Cushion", "Scarf", "Apron", "Bowl", "Candle", "Basket"}
	colours := []string{"Blue", "Green", "Red", "Yellow", "Grey", "White"}
	for i := range busyProducts {
		name := colours[i/len(things)] + " " + things[i%len(things)]
		created := s.now.Add(-days(120 + i))
		s.shop.products = append(s.shop.products, &product{ID: 201 + i, Name: name, Slug: strings.ToLower(strings.ReplaceAll(name, " ", "-")),
			Type: "simple", Status: "publish", Category: "Home",
			stock:   stock{SKU: fmt.Sprintf("EO-H%03d", 1+i), Regular: cents(450 + 50*(i%23)), Manage: true, Quantity: 40 + i},
			Created: created, Modified: created.Add(days(30))})
	}
}

func (s *Site) addBusySignUps() {
	spam, genuine := busySpam, busySignUps-busySpam
	for _, u := range s.wp.users {
		if s.now.Sub(u.Registered) < days(30) {
			spam-- // the normal size's recent sign-ups are all spam
		}
	}
	bait := []string{"cheap-watches", "seo-boost", "crypto-gift", "casino-bonus", "best-pills", "fast-loans", "promo-click"}
	total := spam + genuine
	spamMade, genuineMade := 0, 0
	for i := range total {
		// Spread the genuine ones evenly among the spam, oldest first.
		u := &wpUser{ID: 1001 + i, Roles: []string{"subscriber"},
			Registered: s.now.Add(-days(28)).Add(days(27) / time.Duration(total) * time.Duration(i))}
		if genuineMade*total < genuine*(i+1) && genuineMade < genuine {
			given, family := busyName(300 + genuineMade)
			u.Username, u.Name = strings.ToLower(given+"."+family), given+" "+family
			u.Email = u.Username + "@example.net"
			genuineMade++
		} else {
			u.Username = fmt.Sprintf("%s-%d", bait[spamMade%len(bait)], 1000+spamMade*137)
			u.Name = u.Username
			u.Email = strings.ReplaceAll(u.Username, "-", ".") + "@example.com"
			spamMade++
		}
		s.wp.users = append(s.wp.users, u)
	}
	s.wp.nextID = 2000
}

func (s *Site) addBusyOrders() {
	d := &s.shop
	cities := []string{"Northfield", "Eastbrook", "Westmoor", "Southgate", "Lakeside"}
	first := len(d.customers)
	for i := range busyCustomers {
		given, family := busyName(400 + i)
		username := strings.ToLower(given + "." + family)
		d.customers = append(d.customers, &customer{ID: 1001 + i, Username: username, Created: s.now.Add(-days(100 + i)),
			Address: address{given, family, "", fmt.Sprintf("%d Station Road", 1+i), cities[i%len(cities)],
				fmt.Sprintf("%05d", 10100+i), "DE", username + "@example.net", fmt.Sprintf("+49 30 5550 1%03d", i)}})
	}
	const history = 70 // days
	for i := range history * busyOrdersDaily {
		// Two hours apart, the last one three hours ago on the newest day.
		ago := history - 1 - i/busyOrdersDaily
		created := s.now.Add(-days(ago)).Add(-time.Duration(3+2*(busyOrdersDaily-1-i%busyOrdersDaily)) * time.Hour)
		c := d.customers[first+i*11%busyCustomers]
		p := d.products[i*3%len(d.products)]
		it := lineItem{ID: 100001 + i, ProductID: p.ID, Quantity: 1 + i%3, Name: p.Name, SKU: p.SKU}
		price := p.price()
		if p.Type == "variable" {
			v := p.Variations[i%len(p.Variations)]
			it.VariationID, it.SKU, it.Name, price = v.ID, v.SKU, p.Name+" - "+v.Option, v.price()
		}
		it.Total = price * cents(it.Quantity)
		p.TotalSales += it.Quantity
		o := &order{ID: 10001 + i, Status: "completed", Customer: c.ID, Address: c.Address, Created: created,
			Paid: created.Add(2 * time.Minute), Modified: created.Add(5 * time.Minute), Items: []lineItem{it},
			Shipping: 490, Payment: "Credit card"}
		if it.Total >= 5000 {
			o.Shipping = 0
		}
		switch {
		case ago < 2:
			o.Status = "processing" // paid, not sent yet
		case i%40 == 0:
			o.Status, o.Paid = "cancelled", time.Time{}
		default:
			o.Completed = created.Add(26 * time.Hour)
			o.Modified = o.Completed
		}
		d.orders = append(d.orders, o)
	}
}
