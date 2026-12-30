// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The hidden fields an AI tool needed, and showing one to it or keeping it hidden.

import { post } from "./api";
import { t } from "./i18n";

/** A hidden field the person may show to their AI, with the values it holds on this computer. */
export interface Suggestion {
  connection: string;
  field: string;
  moment: string;
  action?: string;
  examples?: string[];
  why?: string;
  label?: string;
  values?: string[];
  total?: number;
  /** Nothing is known of the field but its values, which the person has to judge. */
  check?: boolean;
}

/** reason says when the AI tool needed the field. */
export function reason(e: Suggestion): string {
  const field = e.label || e.field;
  switch (e.moment) {
    case "count": return t("Your AI tried to count by {field}.", { field });
    case "pick": return t("Your AI tried to pick records by {field}.", { field });
    case "job": return t("Your AI wrote a job that uses {field}. Only you can start it while this field is hidden.", { field });
    case "not_found": return t("Your AI tried a value for {field} and found nothing.", { field });
    case "asked": return t("Your AI asked to see {field}.", { field });
    default: return e.check
      ? t("Your AI works better if it sees {field}. Check that its values say nothing about a person.", { field })
      : t("Your AI works better if it sees {field}. It says nothing about a person.", { field });
  }
}

/** shown says what the AI would get, or what it sees in place of a value the person knows; "" without either. */
export function shown(e: Suggestion): string {
  if (e.values?.length) return t("It would get: {values} ({total} in all)", { values: e.values.join(", "), total: String(e.total) });
  return e.examples?.length ? t("You see {value}. Your AI sees [value 1] until you show it.", { value: e.examples[0] }) : "";
}

/** answerField shows the field to the AI tools, or keeps it hidden and doesn't ask again. */
export const answerField = (e: Suggestion, answer: "show" | "no"): Promise<unknown> =>
  post("/api/suggestions", { connection: e.connection, field: e.field, answer });
