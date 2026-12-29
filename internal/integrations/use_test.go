// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package integrations

import (
	"context"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/integrations/testmarket"
	"github.com/InCentru/incentru/internal/marketplace"
)

func TestTheNewerCopyIsUsed(t *testing.T) {
	withdrawn := func(_, version string) bool { return version == "1.3.0" }
	for _, c := range []struct {
		installed, bundled string
		chosen, used       bool
		why                Why
	}{
		{"1.15.0", "1.16.0", false, false, WhyNewer},
		{"1.17.0", "1.16.0", false, true, WhyNewer},
		{"1.16.0", "1.16.0", false, true, WhyInstalled},
		{"1.15.0", "1.16.0", true, true, WhyChosen},
		{"1.3.0", "1.2.0", false, false, WhyWithdrawn},
		{"1.3.0", "1.2.0", true, false, WhyWithdrawn},
		{"1.3.0", "1.4.0", true, false, WhyWithdrawn},
	} {
		in := Installed{Key: "example", Version: c.installed, Source: connector.SourceMarketplace, Info: Installation{Chosen: c.chosen}}
		if used, why := Use(in, c.bundled, withdrawn); used != c.used || why != c.why {
			t.Errorf("%+v: used %v, %s", c, used, why)
		}
	}
}

func TestStand(t *testing.T) {
	m := testmarket.New(t)
	next := m.PublishWith(t, testmarket.Module(t, helpdesk, "1.3.0"), func(r *marketplace.Release) { r.Language = contract.LanguageVersion + 1 })
	v2 := m.Publish(t, testmarket.Module(t, helpdesk, "1.2.0"))
	v1 := m.Publish(t, testmarket.Module(t, helpdesk, "1.1.0"))
	m.PublishIndex(1, map[string]string{"1.1.0": "It lost notes."}, next, v2, v1)
	ix, _, err := source(t, m).Index(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	in := func(version, src string, chosen bool) *Installed {
		return &Installed{Key: "example_helpdesk", Version: version, Source: src, Info: Installation{Chosen: chosen}}
	}
	const market = connector.SourceMarketplace
	for name, c := range map[string]struct {
		in      *Installed
		bundled string
		updates bool
		check   func(Standing) bool
	}{
		"not here":           {nil, "", false, func(s Standing) bool { return s.Current == "" && s.Offered == "" }},
		"ships":              {nil, "1.0.0", true, func(s Standing) bool { return s.Offered == "1.2.0" && s.NeedsNewer == "1.3.0" && s.ShipsUsed }},
		"installed":          {in("1.0.0", market, false), "", true, func(s Standing) bool { return s.Current == "1.0.0" && s.Why == "" }},
		"chosen":             {in("1.0.0", market, true), "", false, func(s Standing) bool { return s.Offered == "1.2.0" && s.Chosen }},
		"newest it can":      {in("1.2.0", market, false), "", false, func(s Standing) bool { return s.Offered == "" && s.NeedsNewer == "1.3.0" }},
		"withdrawn":          {in("1.1.0", market, false), "", true, func(s Standing) bool { return s.Withdrawn == "It lost notes." }},
		"withdrawn, ships":   {in("1.1.0", market, true), "1.0.0", true, func(s Standing) bool { return s.Current == "1.0.0" && s.SetAside != "" && !s.Chosen }},
		"a folder":           {in("1.0.0", connector.SourceDev, false), "", false, func(s Standing) bool { return s.Dev && s.Offered == "" && s.NeedsNewer == "" }},
		"ships what is last": {in("1.2.0", market, false), "1.3.0", false, func(s Standing) bool { return s.Current == "1.3.0" && s.NeedsNewer == "" }},
	} {
		if s := Stand(ix, "example_helpdesk", c.in, c.bundled); s.Updates() != c.updates || !c.check(s) {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

func TestAVersionAskedForByItsNumberIsRemembered(t *testing.T) {
	m := testmarket.New(t)
	v1, v2 := m.Publish(t, testmarket.Module(t, helpdesk, "1.0.0")), m.Publish(t, testmarket.Module(t, helpdesk, "1.1.0"))
	m.PublishIndex(1, nil, v2, v1)
	dir := t.TempDir()
	for _, c := range []struct {
		version string
		chosen  bool
	}{{"1.1.0", true}, {"", false}, {"1.1.0", true}, {"1.0.0", true}, {"", false}} {
		res, err := Install(context.Background(), source(t, m), dir, "example_helpdesk", c.version)
		if err != nil {
			t.Fatal(err)
		}
		got, errs := Load(dir, m.Keys)
		if len(errs) != 0 || len(got) != 1 || got[0].Info.Chosen != c.chosen || res.Chosen != c.chosen {
			t.Fatalf("after %q: %+v %+v %v", c.version, res, got, errs)
		}
	}
}
