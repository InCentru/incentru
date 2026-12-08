// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import "context"

// RotationFunc keeps a credential a target replaced. The connection gave one of replaced, and the
// target answered with next, which later requests must send instead: a target that rotates its
// refresh tokens refuses a token once it has been used. The run goes on whatever the function
// does, with next kept in memory while incentru runs.
type RotationFunc func(replaced []string, next string)

type rotationKey struct{}

// WithRotation returns ctx carrying f, which the connector calls when a target replaces a
// credential of the connection it runs against.
func WithRotation(ctx context.Context, f RotationFunc) context.Context {
	return context.WithValue(ctx, rotationKey{}, f)
}

// rotation returns the RotationFunc ctx carries, or nil.
func rotation(ctx context.Context) RotationFunc {
	f, _ := ctx.Value(rotationKey{}).(RotationFunc)
	return f
}
