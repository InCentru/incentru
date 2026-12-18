// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// cents is an amount of money in euro cents.
type cents int

func money(c cents) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

// parseMoney reads "12.50" or 12.5 as cents.
func parseMoney(v any) (cents, bool) {
	s := strings.TrimSpace(str(v))
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0, false
	}
	return cents(f*100 + 0.5), true
}

type stock struct {
	SKU      string
	Regular  cents
	Sale     cents // 0: not on sale
	Manage   bool
	Quantity int
	Low      int // 0: the shop's threshold
	Out      bool
}

func (s *stock) price() cents {
	if s.Sale > 0 {
		return s.Sale
	}
	return s.Regular
}

func (s *stock) stockStatus() string {
	if (s.Manage && s.Quantity <= 0) || (!s.Manage && s.Out) {
		return "outofstock"
	}
	return "instock"
}

func (s *stock) show(m map[string]any) map[string]any {
	sale := ""
	if s.Sale > 0 {
		sale = money(s.Sale)
	}
	m["sku"], m["price"], m["regular_price"], m["sale_price"] = s.SKU, money(s.price()), money(s.Regular), sale
	m["on_sale"], m["stock_status"], m["manage_stock"] = s.Sale > 0, s.stockStatus(), s.Manage
	m["stock_quantity"], m["low_stock_amount"] = nil, nil
	if s.Manage {
		m["stock_quantity"] = s.Quantity
	}
	if s.Low > 0 {
		m["low_stock_amount"] = s.Low
	}
	return m
}

// change applies the fields of a product or variation update, and says what changed.
func (s *stock) change(body map[string]any) []string {
	var shown []string
	if v, ok := body["manage_stock"]; ok {
		s.Manage = boolOf(v)
	}
	if n, ok := intOf(body["stock_quantity"]); ok {
		s.Manage, s.Quantity = true, n
		shown = append(shown, fmt.Sprintf("stock %d", n))
	}
	if v, ok := body["stock_status"]; ok {
		s.Out = str(v) == "outofstock"
	}
	if c, ok := parseMoney(body["regular_price"]); ok {
		s.Regular = c
		shown = append(shown, "price "+money(c))
	}
	if v, ok := body["sale_price"]; ok {
		c, _ := parseMoney(v)
		s.Sale = c
		if c > 0 {
			shown = append(shown, "sale price "+money(c))
		} else {
			shown = append(shown, "no longer on sale")
		}
	}
	return shown
}

type variation struct {
	stock
	ID     int
	Option string // the size
}

type product struct {
	stock
	ID         int
	Name       string
	Slug       string
	Type       string // simple or variable
	Status     string
	Category   string
	TotalSales int
	Created    time.Time
	Modified   time.Time
	Variations []*variation
}

type address struct {
	First, Last, Company, Address1, City, Postcode, Country, Email, Phone string
}

func (a address) show(email bool) map[string]any {
	m := map[string]any{"first_name": a.First, "last_name": a.Last, "company": a.Company, "address_1": a.Address1,
		"address_2": "", "city": a.City, "state": "", "postcode": a.Postcode, "country": a.Country, "phone": a.Phone}
	if email {
		m["email"] = a.Email
	}
	return m
}

type customer struct {
	ID       int
	Username string
	Address  address
	Created  time.Time
}

type lineItem struct {
	ID, ProductID, VariationID, Quantity int
	Name, SKU                            string
	Total                                cents
}

type refund struct {
	ID     int
	Amount cents
	Reason string
}

type orderNote struct {
	ID       int
	Note     string
	Customer bool
	Author   string
	Date     time.Time
}

type order struct {
	ID           int
	Status       string
	Customer     int
	Address      address
	Created      time.Time
	Paid         time.Time
	Completed    time.Time
	Modified     time.Time
	Items        []lineItem
	Shipping     cents
	Refunds      []refund
	Notes        []orderNote
	CustomerNote string
	Payment      string
}

func (o *order) total() cents {
	t := o.Shipping
	for _, it := range o.Items {
		t += it.Total
	}
	return t
}

func (o *order) refunded() cents {
	var t cents
	for _, r := range o.Refunds {
		t += r.Amount
	}
	return t
}

type coupon struct {
	ID          int
	Code        string
	Type        string
	Amount      cents
	Expires     time.Time
	Created     time.Time
	Modified    time.Time
	Used        int
	Limit       int // 0: no limit
	PerUser     int
	Minimum     cents
	Free        bool
	Individual  bool
	Description string
}

type review struct {
	ID, ProductID, Rating int
	Reviewer, Email, Text string
	Verified              bool
	Status                string
	Date                  time.Time
}

type shopData struct {
	products  []*product
	customers []*customer
	orders    []*order
	coupons   []*coupon
	reviews   []*review
	nextID    int
}

// paidStatuses are the order statuses the sales reports count.
var paidStatuses = []string{"processing", "on-hold", "completed", "refunded"}

var statusNames = []struct{ slug, name string }{
	{"pending", "Pending payment"}, {"processing", "Processing"}, {"on-hold", "On hold"},
	{"completed", "Completed"}, {"cancelled", "Cancelled"}, {"refunded", "Refunded"},
	{"failed", "Failed"}, {"checkout-draft", "Draft"},
}

// seedShop fills the shop with invented products, customers and about ten weeks of orders: some
// waiting to ship (one for days), one whose customer asks for a refund, and products running low.
func seedShop(now time.Time) shopData {
	d := shopData{nextID: 5000}
	at := func(daysAgo int, hour, minute int) time.Time {
		t := now.Add(-days(daysAgo))
		t = time.Date(t.Year(), t.Month(), t.Day(), hour, minute, 0, 0, time.UTC)
		if t.After(now) {
			t = now.Add(-time.Duration(1+minute) * time.Minute)
		}
		return t
	}
	simple := func(id int, name, slug, sku, category string, price cents, qty, low int) *product {
		return &product{ID: id, Name: name, Slug: slug, Type: "simple", Status: "publish", Category: category,
			stock:   stock{SKU: sku, Regular: price, Manage: qty >= 0, Quantity: max(qty, 0), Low: low},
			Created: at(300, 10, 0), Modified: at(20+id%7, 10, 0)}
	}
	mug := simple(101, "Example Org Mug", "example-org-mug", "EO-MUG", "Kitchen", 1250, 3, 5)
	calendar := simple(108, "Desk Calendar 2027", "desk-calendar-2027", "EO-CAL27", "Paper", 1500, 30, 0)
	calendar.Sale = 1200
	sticker := simple(107, "Sticker Pack", "sticker-pack", "EO-STICK", "Paper", 400, -1, 0)
	gift := simple(110, "Gift Card", "gift-card", "EO-GIFT", "Gifts", 2500, -1, 0)
	shirt := &product{ID: 106, Name: "Organic T-shirt", Slug: "organic-t-shirt", Type: "variable", Status: "publish",
		Category: "Clothing", stock: stock{SKU: "EO-TEE", Regular: 2200}, Created: at(200, 10, 0), Modified: at(9, 10, 0)}
	for i, size := range []string{"S", "M", "L"} {
		qty := []int{9, 1, 14}[i]
		shirt.Variations = append(shirt.Variations, &variation{ID: 1061 + i, Option: size,
			stock: stock{SKU: "EO-TEE-" + size, Regular: 2200, Manage: true, Quantity: qty, Low: 3}})
	}
	d.products = []*product{
		mug,
		simple(102, "Enamel Camp Mug", "enamel-camp-mug", "EO-ENAMEL", "Kitchen", 1600, 24, 5),
		simple(103, "Dot Grid Notebook A5", "dot-grid-notebook-a5", "EO-NB-A5", "Paper", 990, 2, 5),
		simple(104, "Lined Notebook A6", "lined-notebook-a6", "EO-NB-A6", "Paper", 650, 40, 5),
		simple(105, "Canvas Tote Bag", "canvas-tote-bag", "EO-TOTE", "Bags", 1400, 0, 5),
		shirt, sticker, calendar,
		simple(109, "Fountain Pen", "fountain-pen", "EO-PEN", "Paper", 2900, 12, 3),
		gift,
	}

	people := []address{
		{"Clara", "Weiss", "", "12 Harbour Street", "Northfield", "10115", "DE", "clara.weiss@example.net", "+49 30 5550 0101"},
		{"Martin", "Kovac", "", "4 Mill Lane", "Eastbrook", "81100", "SK", "martin.kovac@example.com", "+421 2 5550 0102"},
		{"Aiko", "Tanaka", "", "7 Cedar Road", "Westmoor", "1011", "NL", "aiko.tanaka@example.net", "+31 20 555 0103"},
		{"Noah", "Fischer", "Fischer & Daughters", "33 Station Square", "Lakeside", "8001", "CH", "noah.fischer@example.com", "+41 44 555 0104"},
		{"Grace", "Owusu", "", "18 Orchard Way", "Southgate", "75001", "FR", "grace.owusu@example.net", "+33 1 5550 0105"},
		{"Lucas", "Moreau", "", "2 Quay Street", "Rivermouth", "1000", "BE", "lucas.moreau@example.com", "+32 2 555 0106"},
		{"Elena", "Rossi", "", "9 Garden Row", "Hillcrest", "20121", "IT", "elena.rossi@example.net", "+39 02 5550 0107"},
		{"Yusuf", "Demir", "", "21 Bridge Road", "Stonebridge", "1010", "AT", "yusuf.demir@example.com", "+43 1 5550 0108"},
	}
	for i, a := range people {
		d.customers = append(d.customers, &customer{ID: 201 + i, Username: strings.ToLower(a.First + "." + a.Last),
			Address: a, Created: at(320-i*35, 15, i)})
	}

	// Each order is (days ago, customer, products by index with quantities, status).
	type want struct {
		ago, who int
		items    []int // product index, quantity, product index, quantity…
		status   string
	}
	var wants []want
	for i := range 38 {
		ago := 69 - i*69/38
		items := []int{(i * 3) % len(d.products), 1 + i%2}
		if i%3 == 0 {
			items = append(items, (i*7+2)%len(d.products), 1)
		}
		wants = append(wants, want{ago, i % len(people), items, "completed"})
	}
	wants = append(wants,
		want{20, 2, []int{0, 2, 3, 1}, "completed"}, // partly refunded below
		want{10, 5, []int{8, 1}, "cancelled"},
		want{3, 0, []int{0, 1, 2, 2}, "completed"}, // the refund request
		want{4, 3, []int{1, 2, 4, 1}, "processing"},
		want{2, 6, []int{5, 1}, "on-hold"},
		want{1, 4, []int{2, 1, 6, 3}, "processing"},
		want{0, 7, []int{7, 1}, "processing"},
		want{0, 1, []int{9, 1}, "pending"},
	)
	noteID := 7000
	for i, wnt := range wants {
		o := &order{ID: 1001 + i, Status: wnt.status, Customer: d.customers[wnt.who].ID, Address: people[wnt.who],
			Shipping: 490, Payment: "Credit card"}
		o.Created = at(wnt.ago, 8+i%10, (i*13)%60)
		for j := 0; j+1 < len(wnt.items); j += 2 {
			p := d.products[wnt.items[j]]
			it := lineItem{ID: 3000 + i*10 + j, ProductID: p.ID, Quantity: wnt.items[j+1], Name: p.Name, SKU: p.SKU}
			price := p.price()
			if p.Type == "variable" {
				v := p.Variations[i%len(p.Variations)]
				it.VariationID, it.SKU, it.Name, price = v.ID, v.SKU, p.Name+" - "+v.Option, v.price()
			}
			it.Total = price * cents(it.Quantity)
			p.TotalSales += it.Quantity
			o.Items = append(o.Items, it)
		}
		if o.total()-o.Shipping >= 5000 {
			o.Shipping = 0
		}
		if o.Status != "pending" && o.Status != "cancelled" {
			o.Paid = o.Created.Add(2 * time.Minute)
		}
		o.Modified = o.Created.Add(5 * time.Minute)
		if o.Status == "completed" {
			o.Completed = o.Created.Add(26 * time.Hour)
			if o.Completed.After(now) {
				o.Completed = now.Add(-time.Hour)
			}
			o.Modified = o.Completed
			noteID++
			o.Notes = append(o.Notes, orderNote{noteID, "Order status changed from Processing to Completed.", false, "system", o.Completed})
		}
		d.orders = append(d.orders, o)
	}
	partly := d.orders[38]
	partly.Refunds = []refund{{6001, 650, "One notebook arrived with a bent cover"}}
	noteID++
	partly.Notes = append(partly.Notes, orderNote{noteID, "Refunded €6.50: One notebook arrived with a bent cover", false, "Priya Nair", partly.Completed.Add(48 * time.Hour)})
	asks := d.orders[40]
	asks.CustomerNote = "If anything is missing, please call me."
	noteID++
	asks.Notes = append(asks.Notes, orderNote{noteID, "Message from the customer: the mug arrived broken, the handle came off in the box. Could I have a refund for the mug (12.50), please? I would like to keep the notebooks.", true, "Clara Weiss", now.Add(-20 * time.Hour)})
	for _, o := range d.orders {
		if o.Status == "processing" {
			noteID++
			o.Notes = append(o.Notes, orderNote{noteID, "Payment received. Order status changed from Pending payment to Processing.", false, "system", o.Paid})
		}
	}

	endOfMonth := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC).Add(-time.Second)
	d.coupons = []*coupon{
		{ID: 301, Code: "welcome10", Type: "percent", Amount: 1000, Expires: endOfMonth, Created: at(60, 9, 0),
			Modified: at(60, 9, 0), Used: 7, Limit: 100, PerUser: 1, Description: "Ten percent off a first order"},
		{ID: 302, Code: "freeship", Type: "fixed_cart", Amount: 490, Created: at(120, 9, 0), Modified: at(30, 9, 0),
			Used: 12, Minimum: 3000, Free: true, Description: "Free delivery over €30"},
	}
	d.reviews = []*review{
		{4001, 102, 5, "Clara Weiss", "clara.weiss@example.net", "Tough and light, perfect for camping.", true, "approved", at(45, 18, 0)},
		{4002, 103, 5, "Aiko Tanaka", "aiko.tanaka@example.net", "Lovely paper, no bleed with my fountain pen.", true, "approved", at(30, 20, 0)},
		{4003, 106, 4, "Lucas Moreau", "lucas.moreau@example.com", "Soft and fits well. Runs a little small.", true, "approved", at(14, 19, 0)},
		{4004, 101, 3, "Martin Kovac", "martin.kovac@example.com", "Nice mug, but mine had a small chip.", true, "approved", at(8, 17, 0)},
		{4005, 105, 5, "Best Deals", "best.deals.4471@example.net", "Best bags!!! Even cheaper at https://deals.example.net", false, "hold", at(1, 4, 0)},
	}
	return d
}

func (p *product) show(base string) any {
	m := map[string]any{"id": p.ID, "name": p.Name, "slug": p.Slug, "type": p.Type, "status": p.Status,
		"permalink": base + "/product/" + p.Slug + "/", "total_sales": p.TotalSales,
		"date_created": wpDate(p.Created), "date_created_gmt": wpDate(p.Created),
		"date_modified": wpDate(p.Modified), "date_modified_gmt": wpDate(p.Modified),
		"categories": []any{map[string]any{"id": len(p.Category), "name": p.Category, "slug": strings.ToLower(p.Category)}},
		"variations": []int{}}
	p.stock.show(m)
	if p.Type == "variable" {
		ids := []int{}
		for _, v := range p.Variations {
			ids = append(ids, v.ID)
		}
		m["variations"] = ids
		m["stock_status"] = "instock"
	}
	return m
}

func (v *variation) show() any {
	return v.stock.show(map[string]any{"id": v.ID, "attributes": []any{map[string]any{"id": 1, "name": "Size", "option": v.Option}}})
}

func (c *customer) show() any {
	return map[string]any{"id": c.ID, "username": c.Username, "email": c.Address.Email, "first_name": c.Address.First,
		"last_name": c.Address.Last, "role": "customer", "date_created": wpDate(c.Created),
		"date_created_gmt": wpDate(c.Created), "is_paying_customer": true,
		"billing": c.Address.show(true), "shipping": c.Address.show(false)}
}

func (o *order) show() map[string]any {
	items := []any{}
	for _, it := range o.Items {
		items = append(items, map[string]any{"id": it.ID, "name": it.Name, "product_id": it.ProductID,
			"variation_id": it.VariationID, "quantity": it.Quantity, "sku": it.SKU, "subtotal": money(it.Total),
			"total": money(it.Total), "total_tax": "0.00", "price": float64(it.Total) / 100 / float64(it.Quantity)})
	}
	refunds := []any{}
	for _, r := range o.Refunds {
		refunds = append(refunds, map[string]any{"id": r.ID, "reason": r.Reason, "total": money(-r.Amount), "total_tax": "0.00"})
	}
	shipping := []any{map[string]any{"id": o.ID*10 + 9, "method_title": "Standard delivery", "method_id": "flat_rate", "total": money(o.Shipping)}}
	if o.Shipping == 0 {
		shipping = []any{map[string]any{"id": o.ID*10 + 9, "method_title": "Free delivery", "method_id": "free_shipping", "total": "0.00"}}
	}
	return map[string]any{"id": o.ID, "number": strconv.Itoa(o.ID), "status": o.Status, "currency": "EUR",
		"currency_symbol": "€", "date_created": wpDate(o.Created), "date_created_gmt": wpDate(o.Created),
		"date_modified": wpDate(o.Modified), "date_modified_gmt": wpDate(o.Modified),
		"date_paid": wpDateOrNil(o.Paid), "date_paid_gmt": wpDateOrNil(o.Paid),
		"date_completed": wpDateOrNil(o.Completed), "date_completed_gmt": wpDateOrNil(o.Completed),
		"discount_total": "0.00", "shipping_total": money(o.Shipping), "total": money(o.total()), "total_tax": "0.00",
		"customer_id": o.Customer, "customer_note": o.CustomerNote, "payment_method": "card",
		"payment_method_title": o.Payment, "billing": o.Address.show(true), "shipping": o.Address.show(false),
		"line_items": items, "shipping_lines": shipping, "refunds": refunds}
}

func (c *coupon) show() any {
	var expires, limit, perUser any
	if !c.Expires.IsZero() {
		expires = wpDate(c.Expires)
	}
	if c.Limit > 0 {
		limit = c.Limit
	}
	if c.PerUser > 0 {
		perUser = c.PerUser
	}
	return map[string]any{"id": c.ID, "code": c.Code, "discount_type": c.Type, "amount": money(c.Amount),
		"date_expires": expires, "date_expires_gmt": expires, "date_created": wpDate(c.Created),
		"date_created_gmt": wpDate(c.Created), "date_modified": wpDate(c.Modified),
		"date_modified_gmt": wpDate(c.Modified), "usage_count": c.Used, "usage_limit": limit,
		"usage_limit_per_user": perUser, "minimum_amount": money(c.Minimum), "free_shipping": c.Free,
		"individual_use": c.Individual, "description": c.Description}
}

func (s *Site) productName(id int) string {
	for _, p := range s.shop.products {
		if p.ID == id {
			return p.Name
		}
	}
	return ""
}

func (s *Site) showReview(r *review) any {
	return map[string]any{"id": r.ID, "product_id": r.ProductID, "product_name": s.productName(r.ProductID),
		"reviewer": r.Reviewer, "reviewer_email": r.Email, "review": "<p>" + r.Text + "</p>", "rating": r.Rating,
		"verified": r.Verified, "status": r.Status, "date_created": wpDate(r.Date), "date_created_gmt": wpDate(r.Date)}
}

// serveShop answers the WooCommerce REST API, path being what follows /wp-json/wc/v3.
func (s *Site) serveShop(w http.ResponseWriter, r *http.Request, path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := siteURL(r)
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/settings/general/woocommerce_currency" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"id": "woocommerce_currency", "label": "Currency", "type": "select",
			"default": "USD", "value": "EUR"})
	case path == "/settings/products/woocommerce_notify_low_stock_amount" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"id": "woocommerce_notify_low_stock_amount",
			"label": "Low stock threshold", "type": "number", "default": "2", "value": "2"})
	case parts[0] == "orders":
		s.shopOrders(w, r, parts[1:])
	case parts[0] == "customers":
		s.shopCustomers(w, r, parts[1:])
	case parts[0] == "products" && len(parts) > 1 && parts[1] == "reviews":
		s.shopReviews(w, r, parts[2:])
	case parts[0] == "products":
		s.shopProducts(w, r, base, parts[1:])
	case parts[0] == "coupons":
		s.shopCoupons(w, r, parts[1:])
	case parts[0] == "reports":
		s.shopReports(w, r, strings.Join(parts[1:], "/"))
	default:
		noRoute(w)
	}
}

func (s *Site) findOrder(id string) *order {
	n, err := strconv.Atoi(id)
	if err != nil {
		return nil
	}
	for _, o := range s.shop.orders {
		if o.ID == n {
			return o
		}
	}
	return nil
}

// setOrderStatus changes an order's status, as WooCommerce does, with a note saying so.
func (s *Site) setOrderStatus(o *order, status string) {
	if status == "" || status == o.Status {
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	from := o.Status
	o.Status, o.Modified = status, now
	if status == "completed" {
		o.Completed = now
	}
	if (status == "processing" || status == "completed") && o.Paid.IsZero() {
		o.Paid = now
	}
	s.shop.nextID++
	o.Notes = append(o.Notes, orderNote{s.shop.nextID, fmt.Sprintf("Order status changed from %s to %s.", statusName(from), statusName(status)), false, "system", now})
	s.log("shop: order %d is now %s", o.ID, status)
}

// knownStatus says whether slug is an order status the shop has; empty means no change.
func knownStatus(slug string) bool {
	if slug == "" {
		return true
	}
	for _, st := range statusNames {
		if st.slug == slug {
			return true
		}
	}
	return false
}

func statusName(slug string) string {
	for _, st := range statusNames {
		if st.slug == slug {
			return st.name
		}
	}
	return slug
}

func (s *Site) shopOrders(w http.ResponseWriter, r *http.Request, rest []string) {
	q := r.URL.Query()
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			noRoute(w)
			return
		}
		statuses := statusList(q.Get("status"))
		include := idList(q.Get("include"))
		customer, _ := strconv.Atoi(q.Get("customer"))
		after, hasAfter := parseWPDate(q.Get("after"))
		before, hasBefore := parseWPDate(q.Get("before"))
		modified, hasModified := parseWPDate(q.Get("modified_after"))
		var list []*order
		for _, o := range s.shop.orders {
			if !allowed(statuses, o.Status) || (statuses == nil && o.Status == "checkout-draft") ||
				(len(include) > 0 && !slices.Contains(include, o.ID)) || (customer > 0 && o.Customer != customer) ||
				(hasAfter && !o.Created.After(after)) || (hasBefore && !o.Created.Before(before)) ||
				(hasModified && !o.Modified.After(modified)) {
				continue
			}
			if sq := q.Get("search"); sq != "" && !contains(strconv.Itoa(o.ID)+" "+o.Address.First+" "+o.Address.Last+" "+o.Address.Email, sq) {
				continue
			}
			list = append(list, o)
		}
		slices.SortStableFunc(list, func(a, b *order) int { return b.Created.Compare(a.Created) })
		if q.Get("order") == "asc" {
			slices.Reverse(list)
		}
		writePage(w, r, list, func(o *order) any { return o.show() })
		return
	}
	if rest[0] == "batch" && len(rest) == 1 && r.Method == http.MethodPost {
		body, err := readBody(r)
		if err != nil {
			wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
			return
		}
		updates, _ := body["update"].([]any)
		out := []any{}
		for _, u := range updates {
			m, _ := u.(map[string]any)
			id, _ := intOf(m["id"])
			o := s.findOrder(strconv.Itoa(id))
			if o == nil {
				out = append(out, map[string]any{"id": id, "error": map[string]any{"code": "woocommerce_rest_shop_order_invalid_id",
					"message": "Invalid ID.", "data": map[string]any{"status": 400}}})
				continue
			}
			if !knownStatus(str(m["status"])) {
				out = append(out, map[string]any{"id": id, "error": map[string]any{"code": "rest_invalid_param",
					"message": "Invalid parameter(s): status", "data": map[string]any{"status": 400}}})
				continue
			}
			s.setOrderStatus(o, str(m["status"]))
			out = append(out, o.show())
		}
		writeJSON(w, http.StatusOK, map[string]any{"update": out})
		return
	}
	o := s.findOrder(rest[0])
	if o == nil {
		wpError(w, http.StatusNotFound, "woocommerce_rest_shop_order_invalid_id", "Invalid ID.")
		return
	}
	switch {
	case len(rest) == 1 && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, o.show())
	case len(rest) == 1 && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		body, err := readBody(r)
		if err != nil {
			wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
			return
		}
		if !knownStatus(str(body["status"])) {
			wpError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): status")
			return
		}
		s.setOrderStatus(o, str(body["status"]))
		writeJSON(w, http.StatusOK, o.show())
	case len(rest) == 2 && rest[1] == "notes" && r.Method == http.MethodGet:
		out := []any{}
		for i := len(o.Notes) - 1; i >= 0; i-- {
			n := o.Notes[i]
			out = append(out, map[string]any{"id": n.ID, "author": n.Author, "date_created": wpDate(n.Date),
				"date_created_gmt": wpDate(n.Date), "note": n.Note, "customer_note": n.Customer})
		}
		writeJSON(w, http.StatusOK, out)
	case len(rest) == 2 && rest[1] == "notes" && r.Method == http.MethodPost:
		body, err := readBody(r)
		if err != nil || str(body["note"]) == "" {
			wpError(w, http.StatusBadRequest, "woocommerce_rest_missing_note", "The order note is missing.")
			return
		}
		s.shop.nextID++
		n := orderNote{s.shop.nextID, str(body["note"]), boolOf(body["customer_note"]), "Example Org", time.Now().UTC().Truncate(time.Second)}
		o.Notes = append(o.Notes, n)
		o.Modified = n.Date
		s.log("shop: added a note to order %d: %s", o.ID, n.Note)
		writeJSON(w, http.StatusCreated, map[string]any{"id": n.ID, "author": n.Author, "date_created": wpDate(n.Date),
			"date_created_gmt": wpDate(n.Date), "note": n.Note, "customer_note": n.Customer})
	case len(rest) == 2 && rest[1] == "refunds" && r.Method == http.MethodPost:
		body, err := readBody(r)
		if err != nil {
			wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
			return
		}
		amount, ok := parseMoney(body["amount"])
		if !ok || amount <= 0 || amount > o.total()-o.refunded() {
			wpError(w, http.StatusBadRequest, "woocommerce_rest_cannot_create_order_refund", "Invalid refund amount.")
			return
		}
		if slices.Contains([]string{"pending", "failed", "checkout-draft", "cancelled"}, o.Status) {
			wpError(w, http.StatusBadRequest, "woocommerce_rest_cannot_create_order_refund", "This order has not been paid.")
			return
		}
		s.shop.nextID++
		rf := refund{s.shop.nextID, amount, str(body["reason"])}
		o.Refunds = append(o.Refunds, rf)
		now := time.Now().UTC().Truncate(time.Second)
		s.shop.nextID++
		o.Notes = append(o.Notes, orderNote{s.shop.nextID, fmt.Sprintf("Refunded €%s: %s", money(amount), rf.Reason), false, "system", now})
		o.Modified = now
		if o.refunded() >= o.total() {
			o.Status = "refunded"
		}
		s.log("shop: refunded €%s on order %d (%s)", money(amount), o.ID, rf.Reason)
		writeJSON(w, http.StatusCreated, map[string]any{"id": rf.ID, "amount": money(amount), "reason": rf.Reason,
			"date_created": wpDate(now), "refunded_payment": boolOf(body["api_refund"])})
	default:
		noRoute(w)
	}
}

func (s *Site) shopCustomers(w http.ResponseWriter, r *http.Request, rest []string) {
	q := r.URL.Query()
	if r.Method != http.MethodGet {
		noRoute(w)
		return
	}
	if len(rest) == 0 {
		var list []*customer
		for _, c := range s.shop.customers {
			a := c.Address
			if sq := q.Get("search"); sq != "" && !contains(c.Username+" "+a.First+" "+a.Last+" "+a.Email, sq) {
				continue
			}
			if e := q.Get("email"); e != "" && !strings.EqualFold(e, a.Email) {
				continue
			}
			list = append(list, c)
		}
		slices.SortStableFunc(list, func(a, b *customer) int { return b.Created.Compare(a.Created) })
		writePage(w, r, list, func(c *customer) any { return c.show() })
		return
	}
	id, _ := strconv.Atoi(rest[0])
	for _, c := range s.shop.customers {
		if c.ID == id && len(rest) == 1 {
			writeJSON(w, http.StatusOK, c.show())
			return
		}
	}
	wpError(w, http.StatusNotFound, "woocommerce_rest_invalid_id", "Invalid resource ID.")
}

func (s *Site) shopProducts(w http.ResponseWriter, r *http.Request, base string, rest []string) {
	q := r.URL.Query()
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			noRoute(w)
			return
		}
		statuses := statusList(q.Get("status"))
		modified, hasModified := parseWPDate(q.Get("modified_after"))
		var list []*product
		for _, p := range s.shop.products {
			if !allowed(statuses, p.Status) || (q.Get("sku") != "" && !strings.EqualFold(q.Get("sku"), p.SKU)) ||
				(q.Get("stock_status") != "" && q.Get("stock_status") != p.stockStatus()) ||
				(q.Get("search") != "" && !contains(p.Name, q.Get("search"))) ||
				(hasModified && !p.Modified.After(modified)) {
				continue
			}
			list = append(list, p)
		}
		switch q.Get("orderby") {
		case "title":
			slices.SortStableFunc(list, func(a, b *product) int { return strings.Compare(a.Name, b.Name) })
			if q.Get("order") == "desc" {
				slices.Reverse(list)
			}
		default:
			slices.SortStableFunc(list, func(a, b *product) int { return b.Created.Compare(a.Created) })
		}
		writePage(w, r, list, func(p *product) any { return p.show(base) })
		return
	}
	var p *product
	id, _ := strconv.Atoi(rest[0])
	for _, x := range s.shop.products {
		if x.ID == id {
			p = x
		}
	}
	if p == nil {
		wpError(w, http.StatusNotFound, "woocommerce_rest_product_invalid_id", "Invalid ID.")
		return
	}
	if len(rest) >= 2 && rest[1] == "variations" {
		if len(rest) == 2 && r.Method == http.MethodGet {
			writePage(w, r, p.Variations, func(v *variation) any { return v.show() })
			return
		}
		var v *variation
		if len(rest) == 3 {
			vid, _ := strconv.Atoi(rest[2])
			for _, x := range p.Variations {
				if x.ID == vid {
					v = x
				}
			}
		}
		if v == nil {
			wpError(w, http.StatusNotFound, "woocommerce_rest_product_variation_invalid_id", "Invalid ID.")
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, v.show())
		case http.MethodPut, http.MethodPost:
			body, err := readBody(r)
			if err != nil {
				wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
				return
			}
			if shown := v.change(body); len(shown) > 0 {
				p.Modified = time.Now().UTC().Truncate(time.Second)
				s.log("shop: %s, size %s: %s", p.Name, v.Option, strings.Join(shown, ", "))
			}
			writeJSON(w, http.StatusOK, v.show())
		default:
			noRoute(w)
		}
		return
	}
	if len(rest) != 1 {
		noRoute(w)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, p.show(base))
	case http.MethodPut, http.MethodPost:
		body, err := readBody(r)
		if err != nil {
			wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
			return
		}
		shown := p.change(body)
		if st := str(body["status"]); st != "" && st != p.Status {
			p.Status = st
			shown = append(shown, "status "+st)
		}
		if v, ok := body["name"]; ok && str(v) != "" {
			p.Name = str(v)
			shown = append(shown, "name "+p.Name)
		}
		if len(shown) > 0 {
			p.Modified = time.Now().UTC().Truncate(time.Second)
			s.log("shop: %s: %s", p.Name, strings.Join(shown, ", "))
		}
		writeJSON(w, http.StatusOK, p.show(base))
	default:
		noRoute(w)
	}
}

func (s *Site) shopCoupons(w http.ResponseWriter, r *http.Request, rest []string) {
	q := r.URL.Query()
	if len(rest) == 0 {
		switch r.Method {
		case http.MethodGet:
			modified, hasModified := parseWPDate(q.Get("modified_after"))
			var list []*coupon
			for _, c := range s.shop.coupons {
				if (q.Get("search") != "" && !contains(c.Code, q.Get("search"))) || (hasModified && !c.Modified.After(modified)) {
					continue
				}
				list = append(list, c)
			}
			writePage(w, r, list, func(c *coupon) any { return c.show() })
		case http.MethodPost:
			body, err := readBody(r)
			if err != nil {
				wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
				return
			}
			code := strings.ToLower(str(body["code"]))
			if code == "" || slices.ContainsFunc(s.shop.coupons, func(c *coupon) bool { return c.Code == code }) {
				wpError(w, http.StatusBadRequest, "woocommerce_rest_coupon_code_already_exists", "The coupon code already exists")
				return
			}
			now := time.Now().UTC().Truncate(time.Second)
			s.shop.nextID++
			c := &coupon{ID: s.shop.nextID, Code: code, Type: "fixed_cart", Created: now, Modified: now}
			s.changeCoupon(c, body)
			s.shop.coupons = append(s.shop.coupons, c)
			s.log("shop: added the coupon %s", c.Code)
			writeJSON(w, http.StatusCreated, c.show())
		default:
			noRoute(w)
		}
		return
	}
	var c *coupon
	id, _ := strconv.Atoi(rest[0])
	for _, x := range s.shop.coupons {
		if x.ID == id && len(rest) == 1 {
			c = x
		}
	}
	if c == nil {
		wpError(w, http.StatusNotFound, "woocommerce_rest_shop_coupon_invalid_id", "Invalid ID.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, c.show())
	case http.MethodPut, http.MethodPost:
		body, err := readBody(r)
		if err != nil {
			wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
			return
		}
		s.changeCoupon(c, body)
		c.Modified = time.Now().UTC().Truncate(time.Second)
		s.log("shop: changed the coupon %s", c.Code)
		writeJSON(w, http.StatusOK, c.show())
	case http.MethodDelete:
		out := c.show()
		s.shop.coupons = slices.DeleteFunc(s.shop.coupons, func(x *coupon) bool { return x == c })
		s.log("shop: deleted the coupon %s", c.Code)
		writeJSON(w, http.StatusOK, out)
	default:
		noRoute(w)
	}
}

func (s *Site) changeCoupon(c *coupon, body map[string]any) {
	if v := str(body["discount_type"]); v != "" {
		c.Type = v
	}
	if a, ok := parseMoney(body["amount"]); ok {
		c.Amount = a
	}
	if v, ok := body["date_expires"]; ok {
		t, _ := parseWPDate(str(v))
		c.Expires = t
	}
	if v, ok := body["usage_limit"]; ok {
		c.Limit, _ = intOf(v)
	}
	if n, ok := intOf(body["usage_limit_per_user"]); ok {
		c.PerUser = n
	}
	if a, ok := parseMoney(body["minimum_amount"]); ok {
		c.Minimum = a
	}
	if v, ok := body["free_shipping"]; ok {
		c.Free = boolOf(v)
	}
	if v, ok := body["individual_use"]; ok {
		c.Individual = boolOf(v)
	}
	if v, ok := body["description"]; ok {
		c.Description = str(v)
	}
}

func (s *Site) shopReviews(w http.ResponseWriter, r *http.Request, rest []string) {
	q := r.URL.Query()
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			noRoute(w)
			return
		}
		product, _ := strconv.Atoi(q.Get("product"))
		var list []*review
		for _, rv := range s.shop.reviews {
			if st := q.Get("status"); st != "" && st != "all" && st != rv.Status && !(st == "approve" && rv.Status == "approved") {
				continue
			}
			if product > 0 && rv.ProductID != product {
				continue
			}
			list = append(list, rv)
		}
		slices.SortStableFunc(list, func(a, b *review) int { return b.Date.Compare(a.Date) })
		writePage(w, r, list, s.showReview)
		return
	}
	var rv *review
	id, _ := strconv.Atoi(rest[0])
	for _, x := range s.shop.reviews {
		if x.ID == id && len(rest) == 1 {
			rv = x
		}
	}
	if rv == nil {
		wpError(w, http.StatusNotFound, "woocommerce_rest_review_invalid_id", "Invalid review ID.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.showReview(rv))
	case http.MethodPut, http.MethodPost:
		body, err := readBody(r)
		if err != nil {
			wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
			return
		}
		switch st := str(body["status"]); st {
		case "approve", "approved":
			rv.Status = "approved"
		case "hold", "spam", "trash":
			rv.Status = st
		}
		s.log("shop: the review by %s is now %s", rv.Reviewer, rv.Status)
		writeJSON(w, http.StatusOK, s.showReview(rv))
	default:
		noRoute(w)
	}
}

// salesRange reads date_min and date_max (whole days, both included); without them it is the
// current month so far.
func (s *Site) salesRange(r *http.Request) (time.Time, time.Time) {
	now := time.Now().UTC()
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	to := now
	if t, ok := parseWPDate(r.URL.Query().Get("date_min")); ok {
		from = t
	}
	if t, ok := parseWPDate(r.URL.Query().Get("date_max")); ok {
		to = t
	}
	// The report has a row per day, so a range is kept to a few years.
	if earliest := to.AddDate(-3, 0, 0); from.Before(earliest) {
		from = earliest
	}
	return from, time.Date(to.Year(), to.Month(), to.Day(), 23, 59, 59, 0, time.UTC)
}

func (s *Site) shopReports(w http.ResponseWriter, r *http.Request, which string) {
	if r.Method != http.MethodGet {
		noRoute(w)
		return
	}
	switch which {
	case "orders/totals":
		out := []any{}
		for _, st := range statusNames {
			n := 0
			for _, o := range s.shop.orders {
				if o.Status == st.slug {
					n++
				}
			}
			out = append(out, map[string]any{"slug": st.slug, "name": st.name, "total": n})
		}
		writeJSON(w, http.StatusOK, out)
	case "sales":
		from, to := s.salesRange(r)
		var sales, refunds, shipping cents
		orders, items := 0, 0
		totals := map[string]any{}
		for d := from; !d.After(to); d = d.Add(24 * time.Hour) {
			totals[d.Format("2006-01-02")] = map[string]any{"sales": "0.00", "orders": 0, "items": 0, "tax": "0.00",
				"shipping": "0.00", "discount": "0.00", "customers": 0}
		}
		day := map[string]cents{}
		dayOrders, dayItems := map[string]int{}, map[string]int{}
		for _, o := range s.shop.orders {
			if !slices.Contains(paidStatuses, o.Status) || o.Created.Before(from) || o.Created.After(to) {
				continue
			}
			k := o.Created.Format("2006-01-02")
			n := 0
			for _, it := range o.Items {
				n += it.Quantity
			}
			sales += o.total()
			refunds += o.refunded()
			shipping += o.Shipping
			orders++
			items += n
			day[k] += o.total()
			dayOrders[k]++
			dayItems[k] += n
		}
		for k, v := range day {
			totals[k] = map[string]any{"sales": money(v), "orders": dayOrders[k], "items": dayItems[k], "tax": "0.00",
				"shipping": "0.00", "discount": "0.00", "customers": 0}
		}
		writeJSON(w, http.StatusOK, []any{map[string]any{"total_sales": money(sales), "net_sales": money(sales - refunds - shipping),
			"average_sales": money(sales / cents(max(1, int(to.Sub(from).Hours()/24)+1))), "total_orders": orders,
			"total_items": items, "total_tax": "0.00", "total_shipping": money(shipping), "total_refunds": money(refunds),
			"total_discount": "0.00", "totals_grouped_by": "day", "totals": totals, "total_customers": 0}})
	case "top_sellers":
		from, to := s.salesRange(r)
		qty := map[int]int{}
		for _, o := range s.shop.orders {
			if !slices.Contains(paidStatuses, o.Status) || o.Created.Before(from) || o.Created.After(to) {
				continue
			}
			for _, it := range o.Items {
				qty[it.ProductID] += it.Quantity
			}
		}
		var ids []int
		for id := range qty {
			ids = append(ids, id)
		}
		slices.SortFunc(ids, func(a, b int) int {
			if qty[a] != qty[b] {
				return qty[b] - qty[a]
			}
			return a - b
		})
		out := []any{}
		for _, id := range ids {
			out = append(out, map[string]any{"name": s.productName(id), "product_id": id, "quantity": qty[id]})
		}
		writeJSON(w, http.StatusOK, out)
	default:
		noRoute(w)
	}
}
