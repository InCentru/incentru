// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package integrations

import (
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/update"
)

// Why says why a machine that has two copies of an integration, the one installed on it and the
// one that ships with incentru, uses the copy it does.
type Why string

const (
	// WhyNewer: the copy used is the newer one.
	WhyNewer Why = "newer"
	// WhyChosen: the installed version was asked for by its number, so it stays.
	WhyChosen Why = "chosen"
	// WhyWithdrawn: the installed version was withdrawn, so the copy that ships is used.
	WhyWithdrawn Why = "withdrawn"
	// WhyInstalled: both are the same version, or can't be compared, and the installed copy is used.
	WhyInstalled Why = "installed"
)

// Use reports whether the installed marketplace integration in is used on a machine whose incentru
// ships version bundled of it, and why. The newer of the two is used, except that a version asked
// for by its number stays, and a withdrawn one never takes the place of the copy that ships.
// withdrawn is asked only when the installed one would be used.
func Use(in Installed, bundled string, withdrawn func(key, version string) bool) (bool, Why) {
	switch {
	case !in.Info.Chosen && update.Newer(bundled, in.Version):
		return false, WhyNewer
	case withdrawn != nil && withdrawn(in.Key, in.Version):
		return false, WhyWithdrawn
	case in.Info.Chosen:
		return true, WhyChosen
	case update.Newer(in.Version, bundled):
		return true, WhyNewer
	}
	return true, WhyInstalled
}

// WithdrawnIn returns a lookup of the versions ix marks withdrawn. A nil ix has none.
func WithdrawnIn(ix *marketplace.Index) func(key, version string) bool {
	return func(key, version string) bool { return withdrawnReason(ix, key, version) != "" }
}

// withdrawnReason is why version of key was withdrawn, or "" when ix does not say it was.
func withdrawnReason(ix *marketplace.Index, key, version string) string {
	if ix == nil {
		return ""
	}
	e, ok := Entry(ix, key)
	if !ok {
		return ""
	}
	for _, r := range e.Releases {
		if r.Version == version && r.Withdrawn != nil {
			if r.Withdrawn.Reason == "" {
				return "no reason given"
			}
			return r.Withdrawn.Reason
		}
	}
	return ""
}

// Standing is how an integration stands on this machine.
type Standing struct {
	Key, Name string
	// Current is the version used now, or "" when the machine does not have the integration.
	Current string
	// Installed and Bundled are the versions of the copy installed here and of the one that ships
	// with incentru, "" for one there is not.
	Installed, Bundled string
	// ShipsUsed says the copy that ships with incentru is the one used, and Why says why when both
	// copies are here.
	ShipsUsed bool
	Why       Why
	// Chosen says the version used was asked for by its number, and Dev that it was installed from a
	// folder.
	Chosen, Dev bool
	// Withdrawn is why the version used was withdrawn, and SetAside why the installed one was, when
	// the copy that ships is used for that reason.
	Withdrawn, SetAside string
	// Offered is the newest release this incentru can run, when it is newer than the version used.
	Offered string
	// NeedsNewer is the newest release, when it is newer than the version used and than Offered, and
	// needs a newer incentru.
	NeedsNewer string
}

// Updates reports whether updating everything updates the integration: something newer is on
// offer, and the version used was not asked for by its number.
func (s Standing) Updates() bool { return s.Offered != "" && !s.Chosen }

// Stand works out how the integration key stands: in is the copy installed on this machine, or nil,
// and bundled the version that ships with incentru, or "". ix may be nil.
func Stand(ix *marketplace.Index, key string, in *Installed, bundled string) Standing {
	s := Standing{Key: key, Name: key, Bundled: bundled, Current: bundled, ShipsUsed: bundled != ""}
	if in != nil {
		s.Installed, s.Dev = in.Version, in.Source != connector.SourceMarketplace
		used := bundled == ""
		if !s.Dev {
			var why Why
			used, why = Use(*in, bundled, WithdrawnIn(ix))
			if bundled == "" {
				used = true // there is nothing to fall back on
			} else {
				s.Why = why
			}
			if !used && why == WhyWithdrawn {
				s.SetAside = withdrawnReason(ix, key, in.Version)
			}
		}
		if used {
			s.Current, s.ShipsUsed, s.Chosen = in.Version, false, !s.Dev && in.Info.Chosen
		}
	}
	if ix == nil {
		return s
	}
	e, ok := Entry(ix, key)
	if !ok {
		return s
	}
	if e.Name != "" {
		s.Name = e.Name
	}
	if s.Current == "" || s.Dev && !s.ShipsUsed {
		return s // nothing to offer over a module somebody is writing
	}
	s.Withdrawn = withdrawnReason(ix, key, s.Current)
	for _, rel := range Releases(e) {
		if rel.Withdrawn != nil {
			continue
		}
		if !update.Newer(rel.Version, s.Current) {
			break
		}
		r, _, ok := ix.Find(key, rel.Version)
		switch {
		case !ok:
		case Runnable(r) == nil:
			s.Offered = rel.Version
			return s
		case s.NeedsNewer == "":
			s.NeedsNewer = rel.Version
		}
	}
	return s
}
