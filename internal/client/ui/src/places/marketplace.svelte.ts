// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { get } from "../lib/api";
import type { Integrations } from "../lib/systemtypes";

export class Marketplace {
  entries = $state.raw<Integrations["entries"]>([]);
  problem = $state(false);
  loading = $state(false);

  async load() {
    if (this.loading) return;
    this.loading = true;
    try {
      const market = await get<Integrations>("/api/integrations");
      this.entries = market.entries || [];
      this.problem = !!market.problem;
    } catch {
      this.problem = true;
    } finally {
      this.loading = false;
    }
  }
}
