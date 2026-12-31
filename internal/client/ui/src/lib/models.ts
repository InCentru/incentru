// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import type { ActionSummary } from "./types";

/** modelsOf are the connections a step can ask as a model, one action for each. */
export const modelsOf = (actions: ActionSummary[] | undefined): ActionSummary[] => (actions || []).filter((a) => a.key === "chat" && !a.changes && !a.blocked);
