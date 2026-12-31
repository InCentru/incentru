// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { get } from "../lib/api";
import type { Integrations } from "../lib/systemtypes";

/** Marketplace is the list of systems the marketplace has, read again when load is called. */
export class Marketplace {
  entries = $state.raw<Integrations["entries"]>([]);
  /** The list could not be read and none is kept on this computer. */
  problem = $state(false);
  loading = $state(false);

  async load() {
    if (this.loading) return;
    this.loading = true;
    try {
      const market = await get<Integrations>("/api/integrations");
      this.entries = market.entries || [];
      // A kept list has its serial: with one, everything the marketplace had then is listed.
      this.problem = !!market.problem && !market.serial;
    } catch {
      this.problem = true;
    } finally {
      this.loading = false;
    }
  }
}
