// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package checkup

import "context"

type progressKey struct{}

// WithProgress has a check-up made under the context it returns give f what it found so far, each
// time a part of it ends.
func WithProgress(ctx context.Context, f func(Result)) context.Context {
	return context.WithValue(ctx, progressKey{}, f)
}

// Progress is the function WithProgress set, or nil.
func Progress(ctx context.Context) func(Result) {
	f, _ := ctx.Value(progressKey{}).(func(Result))
	return f
}
