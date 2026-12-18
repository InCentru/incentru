// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type siteClient struct {
	t    *testing.T
	base string
	http *http.Client
	user string
	pass string
}

func (c siteClient) do(method, path, body string, out any) *http.Response {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.base+path, strings.NewReader(body))
	if c.user != "" {
		req.SetBasicAuth(c.user, c.pass)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			c.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return resp
}

func TestSite(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := NewSite("abcd efgh ijkl mnop qrst uvwx", "ck_key", "cs_secret")
	var logged []string
	s.Log = func(format string, a ...any) { logged = append(logged, format) }
	addr, err := s.ListenAndServe(ctx, "127.0.0.1:0", make(chan error, 1))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(s.CertPEM())) {
		t.Fatal("the certificate is not PEM")
	}
	hc := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	resp, err := hc.Get("https://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	cert := resp.TLS.PeerCertificates[0]
	if left := time.Until(cert.NotAfter); left <= 0 || left > 30*24*time.Hour {
		t.Errorf("the certificate runs out in %v, want within 30 days", left)
	}
	if err := cert.VerifyHostname("127.0.0.1"); err != nil {
		t.Error(err)
	}

	anon := siteClient{t, "https://" + addr + "/wp-json", hc, "", ""}
	if r := anon.do("GET", "/wp/v2/users/me", "", nil); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a password: %d", r.StatusCode)
	}
	wp := siteClient{t, anon.base, hc, SiteUser, "abcd efgh ijkl mnop qrst uvwx"}
	var me struct{ Roles []string }
	wp.do("GET", "/wp/v2/users/me?context=edit", "", &me)
	if len(me.Roles) != 1 || me.Roles[0] != "administrator" {
		t.Errorf("roles %v", me.Roles)
	}
	var held []struct {
		ID      int
		Content struct{ Raw string }
	}
	wp.do("GET", "/wp/v2/comments?context=edit&status=hold&per_page=100", "", &held)
	spam := 0
	for _, c := range held {
		if strings.Contains(c.Content.Raw, "https://") {
			spam++
		}
	}
	if len(held) < 4 || spam == 0 {
		t.Errorf("%d comments held, %d of them spam", len(held), spam)
	}
	var approved struct{ Status string }
	wp.do("POST", "/wp/v2/comments/5?context=edit", `{"status":"approve"}`, &approved)
	if approved.Status != "approved" {
		t.Errorf("approved comment: %q", approved.Status)
	}
	var plugin struct{ Status string }
	wp.do("POST", "/wp/v2/plugins/old-slider/old-slider", `{"status":"active"}`, &plugin)
	if plugin.Status != "active" {
		t.Errorf("plugin: %q", plugin.Status)
	}

	shop := siteClient{t, anon.base, hc, "ck_key", "cs_secret"}
	var orders []struct {
		ID       int
		DatePaid string `json:"date_paid_gmt"`
	}
	r := shop.do("GET", "/wc/v3/orders?status=processing&orderby=date&order=asc&per_page=20", "", &orders)
	if r.Header.Get("X-WP-TotalPages") != "1" || r.Header.Get("Date") == "" {
		t.Errorf("headers %v", r.Header)
	}
	if len(orders) == 0 {
		t.Fatal("no orders to ship")
	}
	paid, _ := time.Parse("2006-01-02T15:04:05", orders[0].DatePaid)
	if time.Since(paid) < 48*time.Hour {
		t.Errorf("the oldest order to ship was paid %v ago", time.Since(paid))
	}
	var refund struct{ Amount string }
	shop.do("POST", "/wc/v3/orders/1041/refunds", `{"amount":"12.50","reason":"Broken mug","api_refund":false}`, &refund)
	var order struct {
		Refunds []struct{ Total string }
	}
	shop.do("GET", "/wc/v3/orders/1041", "", &order)
	if refund.Amount != "12.50" || len(order.Refunds) != 1 || order.Refunds[0].Total != "-12.50" {
		t.Errorf("refund %+v, order refunds %+v", refund, order.Refunds)
	}

	now := time.Now().UTC()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, from := range []time.Time{month, month.AddDate(0, -1, 0)} {
		to := from.AddDate(0, 1, -1)
		var sales []struct {
			TotalSales string `json:"total_sales"`
			Totals     map[string]any
		}
		shop.do("GET", "/wc/v3/reports/sales?date_min="+from.Format("2006-01-02")+"&date_max="+to.Format("2006-01-02"), "", &sales)
		if len(sales) != 1 || sales[0].TotalSales == "0.00" || len(sales[0].Totals) == 0 {
			t.Errorf("sales from %s: %+v", from.Format("2006-01-02"), sales)
		}
	}
	if len(logged) < 3 {
		t.Errorf("logged %v", logged)
	}
}
