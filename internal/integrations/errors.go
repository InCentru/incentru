// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package integrations

import "errors"

// The kinds of install failure, for errors.Is. An install error carries at most one of them,
// next to its own message.
var (
	// ErrUnreachable: the marketplace, or a file it lists, could not be fetched.
	ErrUnreachable = errors.New("the marketplace cannot be reached")
	// ErrNotVerified: what was fetched failed a check (signature, digest, size or the module's
	// own checks), so nothing was installed.
	ErrNotVerified = errors.New("the download did not pass the checks")
	// ErrNeedsNewer: the release needs a newer incentru than this one.
	ErrNeedsNewer = errors.New("a newer incentru is needed")
)

// kindError is err, marked with one of the kinds above. Its message is err's own.
type kindError struct {
	kind, err error
}

func (e *kindError) Error() string   { return e.err.Error() }
func (e *kindError) Unwrap() []error { return []error{e.kind, e.err} }

func mark(kind, err error) error {
	if err == nil {
		return nil
	}
	return &kindError{kind: kind, err: err}
}
