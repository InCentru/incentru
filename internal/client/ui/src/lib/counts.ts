// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { locale, t } from "./i18n";
import type { Count } from "./systemtypes";

/** countText is a count as people write it. One that stopped early says there are more. */
export function countText(c: Count): string {
  const n = c.n.toLocaleString(locale());
  return c.more ? t("more than {n}", { n }) : n;
}
