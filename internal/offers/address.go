// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package offers

import (
	"errors"
	"net/url"
	"strings"
)

// Repository is where offers go, and EnvRepository names another one: a trial, or an
// organisation's own.
const (
	Repository    = "https://github.com/InCentru/integrations"
	EnvRepository = "INCENTRU_OFFERS_URL"
)

// maxAddress is the most characters of an address GitHub still opens, with room to spare.
const maxAddress = 6000

// RepositoryFrom is the repository offers go to.
func RepositoryFrom(getenv func(string) string) (string, error) {
	s := strings.TrimRight(strings.TrimSpace(getenv(EnvRepository)), "/")
	if s == "" {
		return Repository, nil
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New(EnvRepository + " is not the https address of a repository")
	}
	return s, nil
}

// Address is the page of the repository where a new file with the offer is filled in. paste says
// the text is too long for an address, so the person pastes it. An offer that is not ready has no
// address.
func (o *Offer) Address(repository string) (address string, paste bool) {
	if !o.Ready() {
		return "", false
	}
	base := repository + "/new/main?filename=" + url.QueryEscape(o.Path) + "&message=" + url.QueryEscape("Add "+o.Title)
	if full := base + "&value=" + url.QueryEscape(string(o.File)); len(full) < maxAddress {
		return full, false
	}
	return base, true
}
