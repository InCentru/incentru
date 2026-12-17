// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

/**
 * number is a thing's id when people use it to tell things apart, such as 4821 or T-1042, and ""
 * when it is long, or the title says it already.
 */
export const number = (thing: { id: string; title: string }): string =>
  /^([a-z]{1,4}-?)?\d{1,8}$/i.test(thing.id) && !thing.title.includes(thing.id) ? thing.id : "";
