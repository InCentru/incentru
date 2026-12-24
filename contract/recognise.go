// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Recognise says how a system shows itself at an address a person typed, so incentru can say what
// is there ("This is a WordPress site with a shop.") and fill in its form. Home, If and the
// values of Set are CEL over one page: status, headers (names in lower case), text, body (the
// page as JSON, or null), host and address (what the person's site answers at, without a slash at
// the end). None of them sees a connection or another system.
type Recognise struct {
	// Is names the system in a sentence, with its article: "a WordPress site".
	Is string `json:"is"`
	// With names it as a part of the system On names: "a shop".
	With string `json:"with,omitempty"`
	// On is the key of the connector whose system this one is a part of. It is looked for only
	// where that one was found.
	On string `json:"on,omitempty"`
	// Home is true when the page at the address shows the system.
	Home string `json:"home,omitempty"`
	// Path is one more page of the site, read when Home does not say so, and If is true when that
	// page shows the system.
	Path string `json:"path,omitempty"`
	If   string `json:"if,omitempty"`
	// Set fills fields of the form that are not secret. Without it, base_url takes address.
	Set map[string]string `json:"set,omitempty"`
}

// Settings are the fields the address fills in, each with its CEL.
func (r Recognise) Settings() map[string]string {
	if len(r.Set) == 0 {
		return map[string]string{"base_url": "address"}
	}
	return r.Set
}

// Check refuses a rule that cannot work. It does not read the CEL.
func (r Recognise) Check() error {
	switch {
	case strings.TrimSpace(r.Is) == "":
		return errors.New(`say what it is in a sentence (is), such as "a WordPress site"`)
	case r.Home == "" && r.Path == "":
		return errors.New("say how the system shows itself: home, or path and if")
	case (r.Path == "") != (r.If == ""):
		return errors.New("path and if go together")
	case (r.On == "") != (r.With == ""):
		return errors.New("on and with go together")
	}
	if r.Path == "" {
		return nil
	}
	u, err := url.Parse(r.Path)
	if err != nil || u.IsAbs() || u.Host != "" || u.Fragment != "" || !strings.HasPrefix(r.Path, "/") || strings.HasPrefix(r.Path, "//") ||
		strings.Contains(u.Path, "..") || strings.ContainsAny(r.Path, "\\ ") {
		return fmt.Errorf("the path %q is not a page of the site: start it with /, with no host and no ..", r.Path)
	}
	return nil
}
