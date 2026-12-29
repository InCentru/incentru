// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The hidden fields an AI tool needed, and showing one to it or keeping it hidden.

import { post } from "./api";
import { t } from "./i18n";

export interface Suggestion {
  connection: string;
  field: string;
  moment: string;
  action?: string;
  examples?: string[];
  why?: string;
}

/** reason says when the AI tool needed the field. */
export function reason(e: Suggestion): string {
  switch (e.moment) {
    case "count": return t("Your AI tried to count by {field}.", { field: e.field });
    case "pick": return t("Your AI tried to pick records by {field}.", { field: e.field });
    case "job": return t("Your AI wrote a job that uses {field}. Only you can start it while this field is hidden.", { field: e.field });
    case "not_found": return t("Your AI tried a value for {field} and found nothing.", { field: e.field });
    case "asked": return t("Your AI asked to see {field}.", { field: e.field });
    default: return t("Your AI works better if it sees {field}. It says nothing about a person.", { field: e.field });
  }
}

/** shown says what the AI sees in the field's place, with a value of it the person knows; "" without one. */
export const shown = (e: Suggestion): string =>
  e.examples?.length ? t("You see {value}. Your AI sees [value 1] until you show it.", { value: e.examples[0] }) : "";

/** answerField shows the field to the AI tools, or keeps it hidden and doesn't ask again. */
export const answerField = (e: Suggestion, answer: "show" | "no"): Promise<unknown> =>
  post("/api/suggestions", { connection: e.connection, field: e.field, answer });
