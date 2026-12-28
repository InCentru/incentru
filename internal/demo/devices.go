// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DevicesDescription says what the equipment list holds, for the demo connection's description.
const DevicesDescription = `Example Org's equipment list, which answers like Snipe-IT: laptops and screens with the person
who has each one, software licences with their seats, and supplies.`

// Devices is Example Org's equipment list: laptops and screens, who has them, software licences and
// supplies. It answers under /devices as Snipe-IT does.
type Devices struct {
	// Key is the API key callers send as a bearer token. Without one nobody gets in.
	Key string
	// Log is told about each change, with the values received.
	Log func(format string, a ...any)

	mu       sync.Mutex
	now      time.Time
	assets   []*asset
	users    []*deviceUser
	lastUser int // the id of the newest person; a deleted person's id is not used again
	moves    []move
}

type asset struct {
	id, model, status           int
	tag, name, serial           string
	holder                      *deviceUser // nil when nobody has it
	bought, warranty, nextAudit time.Time   // warranty and nextAudit may be zero
	updated                     time.Time
}

type deviceUser struct {
	id                   int
	name, username, mail string
	signIn, twoStep      bool
	created, lastLogin   time.Time // lastLogin may be zero
}

// move is a device handed out or returned.
type move struct {
	id     int
	action string // "checkout" or "checkin from"
	asset  *asset
	person *deviceUser
	at     time.Time
}

type deviceModel struct {
	id                       int
	name, number, kind, made string
}

var deviceModels = []deviceModel{
	{1, "Example Laptop 14", "EL-14", "Laptops", "Example Computers"},
	{2, "Example Display 27", "ED-27", "Screens", "Example Displays"},
}

var deviceStatuses = []map[string]any{
	{"id": 1, "name": "Ready to use", "type": "deployable"},
	{"id": 2, "name": "In repair", "type": "pending"},
	{"id": 3, "name": "Retired", "type": "archived"},
}

// NewDevices returns the equipment list as it is at now. Somebody who left still has a laptop, the
// person who started this week has none, and two are spare.
func NewDevices(now time.Time) *Devices {
	d := &Devices{now: now, lastUser: 10}
	for i, p := range people {
		u := d.addUser(p.given+" "+p.family, p.uid, now.Add(-days(400-10*i)))
		u.twoStep = true
		if p.uid != "jonas.berg" {
			d.addLaptop(p.department, u)
		}
	}
	left := d.addUser("Viktor Olsen", FormerUser, now.Add(-days(760)))
	left.lastLogin, left.twoStep = now.Add(-days(210)), true
	d.addLaptop("Sales", left)
	d.addLaptop("Spare", nil)
	d.addLaptop("Spare", nil)
	mei, omar := d.user("mei.chen"), d.user("omar.haddad")
	for i, u := range []*deviceUser{mei, omar} {
		d.assets = append(d.assets, &asset{id: 101 + len(d.assets), model: 2, status: 1, tag: fmt.Sprintf("SCR-%04d", i+1),
			name: fmt.Sprintf("Engineering screen %d", i+1), serial: fmt.Sprintf("ED27-%05d", 7301+i), holder: u,
			bought: now.Add(-days(200)), warranty: now.Add(days(530)), nextAudit: now.Add(days(165)), updated: now.Add(-days(40))})
	}
	d.held("hana.sato").warranty = now.Add(days(18))
	d.held("felix.novak").nextAudit = now.Add(-days(12))

	month := time.Date(now.Year(), now.Month(), 1, 9, 30, 0, 0, time.UTC)
	last, before := month.AddDate(0, -1, 0), month.AddDate(0, -2, 0)
	spare := d.assets[slices.IndexFunc(d.assets, func(a *asset) bool { return a.holder == nil })]
	d.move("checkout", d.held("amara.okafor"), d.user("amara.okafor"), before.Add(days(6)))
	d.move("checkin from", spare, d.user("amara.okafor"), before.Add(days(6)))
	d.move("checkout", d.held("felix.novak"), d.user("felix.novak"), last.Add(days(3)))
	d.move("checkin from", spare, d.user("felix.novak"), last.Add(days(4)))
	d.move("checkout", d.assets[len(d.assets)-2], mei, last.Add(days(11)))
	return d
}

func (d *Devices) addUser(name, username string, created time.Time) *deviceUser {
	d.lastUser++
	u := &deviceUser{id: d.lastUser, name: name, username: username, mail: Email(username), signIn: true, created: created,
		lastLogin: d.now.Add(-days(1 + len(d.users)%20))}
	d.users = append(d.users, u)
	return u
}

// addLaptop adds a laptop, named after the department it is for.
func (d *Devices) addLaptop(department string, holder *deviceUser) {
	n := 1
	for _, a := range d.assets {
		if strings.HasPrefix(a.name, department+" laptop") {
			n++
		}
	}
	i := len(d.assets)
	d.assets = append(d.assets, &asset{id: 101 + i, model: 1, status: 1, tag: fmt.Sprintf("LAP-%04d", i+1),
		name: fmt.Sprintf("%s laptop %d", department, n), serial: fmt.Sprintf("EL14-%05d", 4201+7*i), holder: holder,
		bought: d.now.Add(-days(300 + i%60)), warranty: d.now.Add(days(430 - i%60)), nextAudit: d.now.Add(days(65 + i%60)),
		updated: d.now.Add(-days(60))})
}

// addBusy adds the busy directory's people, each with a laptop.
func (d *Devices) addBusy() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range busyPeople - len(people) {
		given, family := busyName(i)
		u := d.addUser(given+" "+family, busyUID(i), d.now.Add(-days(100+i)))
		u.twoStep = true
		d.addLaptop("Office", u)
	}
}

func (d *Devices) user(username string) *deviceUser {
	for _, u := range d.users {
		if u.username == username {
			return u
		}
	}
	return nil
}

// held is the first device the person has.
func (d *Devices) held(username string) *asset {
	for _, a := range d.assets {
		if a.holder != nil && a.holder.username == username {
			return a
		}
	}
	return nil
}

func (d *Devices) move(action string, a *asset, u *deviceUser, at time.Time) {
	d.moves = append(d.moves, move{901 + len(d.moves), action, a, u, at})
}

func (d *Devices) log(format string, v ...any) {
	if d.Log != nil {
		d.Log(format, v...)
	}
}

// snipeDate and snipeTime are a day and a moment as Snipe-IT writes them; null when there is none.
func snipeDate(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return map[string]string{"date": t.Format(time.DateOnly), "formatted": t.Format(time.DateOnly)}
}

func snipeTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return map[string]string{"datetime": t.Format(time.DateTime), "formatted": t.Format(time.DateTime)}
}

func modelByID(id int) *deviceModel {
	for i := range deviceModels {
		if deviceModels[i].id == id {
			return &deviceModels[i]
		}
	}
	return nil
}

func (a *asset) show() map[string]any {
	m := modelByID(a.model)
	out := map[string]any{"id": a.id, "asset_tag": a.tag, "name": a.name, "serial": a.serial,
		"model": map[string]any{"id": m.id, "name": m.name}, "category": map[string]any{"name": m.kind},
		"status_label": map[string]any{"id": a.status, "name": deviceStatuses[a.status-1]["name"], "status_type": deviceStatuses[a.status-1]["type"]},
		"assigned_to":  nil, "location": map[string]any{"id": 1, "name": "Main office"}, "purchase_date": snipeDate(a.bought),
		"warranty_expires": snipeDate(a.warranty), "next_audit_date": snipeDate(a.nextAudit), "last_audit_date": nil,
		"created_at": snipeTime(a.bought), "updated_at": snipeTime(a.updated)}
	if a.holder != nil {
		out["assigned_to"] = map[string]any{"id": a.holder.id, "name": a.holder.name, "username": a.holder.username, "type": "user"}
	}
	return out
}

func (d *Devices) showUser(u *deviceUser) map[string]any {
	n := 0
	for _, a := range d.assets {
		if a.holder == u {
			n++
		}
	}
	superuser := "0"
	if u.username == devicesAdmin {
		superuser = "1"
	}
	return map[string]any{"id": u.id, "name": u.name, "username": u.username, "email": u.mail, "activated": u.signIn,
		"two_factor_enrolled": u.twoStep, "permissions": map[string]any{"superuser": superuser}, "groups": nil,
		"assets_count": n, "created_at": snipeTime(u.created), "last_login": snipeTime(u.lastLogin)}
}

// snipeRows is the part of a list that limit and offset ask for.
func snipeRows[T any](q url.Values, all []T, show func(T) map[string]any) map[string]any {
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit < 1 || limit > 500 {
		limit = 500
	}
	from, _ := strconv.Atoi(q.Get("offset"))
	from = min(max(from, 0), len(all))
	rows := []map[string]any{}
	for _, v := range all[from:min(from+limit, len(all))] {
		rows = append(rows, show(v))
	}
	return map[string]any{"total": len(all), "rows": rows}
}

// snipeResult is the answer to a change. Snipe-IT answers 200 to a change it refuses, too.
func snipeResult(refused, done string, payload any) map[string]any {
	if refused != "" {
		return map[string]any{"status": "error", "messages": refused, "payload": nil}
	}
	return map[string]any{"status": "success", "messages": done, "payload": payload}
}

func (d *Devices) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if d.Key == "" || subtle.ConstantTimeCompare([]byte(token), []byte(d.Key)) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized or unauthenticated."})
		return
	}
	var in map[string]any
	if r.Method == http.MethodPost || r.Method == http.MethodPatch {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, snipeResult("Send a JSON object", "", nil))
			return
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	out := d.answer(r, in)
	if out == nil {
		writeJSON(w, http.StatusNotFound, snipeResult("Not found", "", nil))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// answer is the answer to one request, nil for something that is not there. The caller holds the
// lock.
func (d *Devices) answer(r *http.Request, in map[string]any) map[string]any {
	q := r.URL.Query()
	path := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/devices/api/v1"), "/"), "/")
	search := strings.ToLower(q.Get("search"))
	matches := func(values ...string) bool {
		return search == "" || strings.Contains(strings.ToLower(strings.Join(values, "\n")), search)
	}
	switch key := r.Method + " " + strings.Join(path, "/"); key {
	case "GET users/me":
		return d.showUser(d.user("hana.sato"))
	case "GET hardware":
		var found []*asset
		for _, a := range d.assets {
			holder := ""
			if a.holder != nil {
				holder = a.holder.name + "\n" + a.holder.username
			}
			if matches(a.tag, a.name, a.serial, modelByID(a.model).name, holder) {
				found = append(found, a)
			}
		}
		d.log("devices: listed %d devices", len(found))
		return snipeRows(q, found, (*asset).show)
	case "POST hardware":
		return d.addAsset(in)
	case "GET hardware/audit/overdue", "GET hardware/audit/due":
		today := time.Now().UTC().Truncate(24 * time.Hour)
		var found []*asset
		for _, a := range d.assets {
			overdue := a.nextAudit.Before(today)
			if !a.nextAudit.IsZero() && (path[2] == "overdue" && overdue || path[2] == "due" && !overdue && a.nextAudit.Before(today.Add(days(30)))) {
				found = append(found, a)
			}
		}
		return snipeRows(q, found, (*asset).show)
	case "GET users":
		var found []*deviceUser
		for _, u := range d.users {
			if matches(u.name, u.username, u.mail) {
				found = append(found, u)
			}
		}
		d.log("devices: listed %d people", len(found))
		return snipeRows(q, found, d.showUser)
	case "POST users":
		username, name := str(in["username"]), strings.TrimSpace(str(in["first_name"])+" "+str(in["last_name"]))
		if username == "" || name == "" || d.user(username) != nil {
			return snipeResult("The username must be given and not be in use.", "", nil)
		}
		u := d.addUser(name, username, time.Now().UTC())
		u.mail, u.signIn, u.lastLogin = str(in["email"]), in["activated"] == true, time.Time{}
		d.log("devices: added %s", name)
		return snipeResult("", "User was successfully created.", d.showUser(u))
	case "GET licenses":
		found := []map[string]any{}
		for i, l := range []struct {
			name           string
			seats, free    int
			expires        time.Time
			category, made string
		}{
			{"Example Office", 15, 3, d.now.Add(days(200)), "Office software", "Example Software"},
			{"Example Design", 5, 0, d.now.Add(days(21)), "Design software", "Example Software"},
			{"Example Notes", 12, 0, time.Time{}, "Office software", "Example Apps"},
		} {
			if matches(l.name) {
				found = append(found, map[string]any{"id": i + 1, "name": l.name, "seats": l.seats, "free_seats_count": l.free,
					"expiration_date": snipeDate(l.expires), "termination_date": nil, "category": map[string]any{"name": l.category},
					"manufacturer": map[string]any{"name": l.made}, "supplier": nil, "min_amt": nil})
			}
		}
		return snipeRows(q, found, func(m map[string]any) map[string]any { return m })
	case "GET consumables":
		supply := func(id int, name string, qty, least, left int) map[string]any {
			return map[string]any{"id": id, "name": name, "qty": qty, "min_amt": least, "remaining": left,
				"category": map[string]any{"name": "Supplies"}, "location": map[string]any{"name": "Main office"}}
		}
		return snipeRows(q, []map[string]any{supply(1, "Laptop charger", 20, 5, 3), supply(2, "USB-C cable", 60, 10, 41)},
			func(m map[string]any) map[string]any { return m })
	case "GET models":
		var found []deviceModel
		for _, m := range deviceModels {
			if matches(m.name, m.number, m.kind) {
				found = append(found, m)
			}
		}
		return snipeRows(q, found, func(m deviceModel) map[string]any {
			n := 0
			for _, a := range d.assets {
				if a.model == m.id {
					n++
				}
			}
			return map[string]any{"id": m.id, "name": m.name, "model_number": m.number, "assets_count": n,
				"category": map[string]any{"name": m.kind}, "manufacturer": map[string]any{"name": m.made}}
		})
	case "GET statuslabels":
		return snipeRows(q, deviceStatuses, func(m map[string]any) map[string]any { return m })
	case "GET reports/activity":
		var found []move
		for _, m := range d.moves {
			if want := q.Get("action_type"); want == "" || m.action == want {
				found = append(found, m)
			}
		}
		slices.SortStableFunc(found, func(x, y move) int { return y.at.Compare(x.at) })
		return snipeRows(q, found, func(m move) map[string]any {
			return map[string]any{"id": m.id, "action_type": m.action, "created_at": snipeTime(m.at),
				"item":   map[string]any{"id": m.asset.id, "name": m.asset.tag + " (" + modelByID(m.asset.model).name + ")", "type": "asset"},
				"target": map[string]any{"id": m.person.id, "name": m.person.name, "type": "user"}}
		})
	}
	switch {
	case len(path) == 3 && path[0] == "hardware" && path[1] == "bytag" && r.Method == http.MethodGet:
		for _, a := range d.assets {
			if strings.EqualFold(a.tag, path[2]) {
				return a.show()
			}
		}
	case len(path) == 2 && path[0] == "hardware" && r.Method == http.MethodGet:
		for _, a := range d.assets {
			if strconv.Itoa(a.id) == path[1] {
				return a.show()
			}
		}
	case len(path) == 3 && path[0] == "hardware" && r.Method == http.MethodPost:
		for _, a := range d.assets {
			if strconv.Itoa(a.id) == path[1] {
				return d.hand(a, path[2], in)
			}
		}
	case len(path) >= 2 && path[0] == "users":
		for _, u := range d.users {
			if strconv.Itoa(u.id) == path[1] {
				return d.userRequest(r, u, path[2:], in)
			}
		}
	}
	return nil
}

// userRequest answers the requests about one person.
func (d *Devices) userRequest(r *http.Request, u *deviceUser, rest []string, in map[string]any) map[string]any {
	var has []*asset
	for _, a := range d.assets {
		if a.holder == u {
			has = append(has, a)
		}
	}
	switch {
	case r.Method == http.MethodGet && len(rest) == 1 && rest[0] == "assets":
		return snipeRows(url.Values{}, has, (*asset).show)
	case r.Method == http.MethodGet && len(rest) == 0:
		return d.showUser(u)
	case r.Method == http.MethodPatch && len(rest) == 0:
		if on, ok := in["activated"].(bool); ok {
			u.signIn = on
			d.log("devices: %s may %ssign in", u.username, map[bool]string{false: "no longer "}[on])
		}
		return snipeResult("", "User was successfully updated.", d.showUser(u))
	case r.Method == http.MethodDelete && len(rest) == 0:
		if u.username == "hana.sato" {
			return snipeResult("You cannot delete yourself.", "", nil)
		}
		if len(has) > 0 {
			return snipeResult(fmt.Sprintf("This user still has %d assets assigned.", len(has)), "", nil)
		}
		d.users = slices.DeleteFunc(d.users, func(x *deviceUser) bool { return x == u })
		d.log("devices: deleted %s", u.username)
		return snipeResult("", "User was deleted successfully.", nil)
	}
	return nil
}

// hand checks a device out to a person or back in.
func (d *Devices) hand(a *asset, what string, in map[string]any) map[string]any {
	now := time.Now().UTC()
	switch what {
	case "checkout":
		if t := str(in["checkout_to_type"]); t != "" && t != "user" {
			return snipeResult("This device list only hands devices out to people.", "", nil)
		}
		i := slices.IndexFunc(d.users, func(u *deviceUser) bool { return u.id == number(in["assigned_user"]) })
		if i < 0 {
			return snipeResult("The person was not found.", "", nil)
		}
		if a.holder != nil || a.status != 1 {
			return snipeResult("That asset is not available for checkout!", "", nil)
		}
		a.holder, a.updated = d.users[i], now
		d.move("checkout", a, a.holder, now)
		d.log("devices: handed out %s to %s", a.tag, a.holder.username)
		return snipeResult("", "Asset checked out successfully.", map[string]any{"asset": a.tag})
	case "checkin":
		if a.holder == nil {
			return snipeResult("That asset is already checked in.", "", nil)
		}
		d.move("checkin from", a, a.holder, now)
		d.log("devices: took back %s from %s", a.tag, a.holder.username)
		a.holder, a.updated = nil, now
		return snipeResult("", "Asset checked in successfully.", map[string]any{"asset": a.tag})
	}
	return nil
}

// addAsset adds a device nobody has yet.
func (d *Devices) addAsset(in map[string]any) map[string]any {
	now := time.Now().UTC()
	a := &asset{id: 101 + len(d.assets), model: number(in["model_id"]), status: number(in["status_id"]), tag: str(in["asset_tag"]),
		name: str(in["name"]), serial: str(in["serial"]), bought: now, updated: now}
	if a.tag == "" {
		a.tag = fmt.Sprintf("NEW-%04d", a.id)
	}
	if modelByID(a.model) == nil || a.status < 1 || a.status > len(deviceStatuses) {
		return snipeResult("The model or status label is not known.", "", nil)
	}
	if slices.ContainsFunc(d.assets, func(x *asset) bool { return strings.EqualFold(x.tag, a.tag) }) {
		return snipeResult("The asset tag has already been taken.", "", nil)
	}
	if t, err := time.Parse(time.DateOnly, str(in["purchase_date"])); err == nil {
		a.bought = t
	}
	if n := number(in["warranty_months"]); n > 0 {
		a.warranty = a.bought.AddDate(0, n, 0)
	}
	d.assets = append(d.assets, a)
	d.log("devices: added %s", a.tag)
	return snipeResult("", "Asset created successfully.", a.show())
}
