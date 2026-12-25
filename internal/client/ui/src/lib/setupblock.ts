// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A setup script ends with one block of text that holds the settings of a system:
//
//   ----- incentru: example_desk, example_chat -----
//   client_id: 1234
//   client_secret: example
//   ----- end -----
//
// The first line names the integrations the block is for, and each further line is one field. No
// value holds whitespace, so a line a terminal broke in two when it was copied can be joined again.

const START = /-{5}\s+incentru:([a-z0-9_,\s]+)-{5}/;
const END = /-{5}\s+end\s+-{5}/;
const SETTING = /^([A-Za-z][\w-]*):\s+(.*)$/;

export interface Block {
  /** The keys of the integrations the block is for. */
  systems: string[];
  /** Whether the end of the block is missing, so its last value may be too. */
  cut: boolean;
  /** The fields the form has, with their values. */
  values: Map<string, string>;
  /** The keys the form has no field for. */
  unknown: string[];
}

/** readBlock reads the block in a pasted text, for a form with these fields; null when there is none. */
export function readBlock(text: string, fields: string[]): Block | null {
  const start = START.exec(text);
  if (!start) return null;
  const rest = text.slice(start.index + start[0].length);
  const end = END.exec(rest);
  const known = new Set(fields);
  const values = new Map<string, string>();
  const unknown = new Set<string>();
  let key = "";
  for (const raw of rest.slice(0, end?.index).split(/\r\n|\r|\n/)) {
    const line = raw.trim();
    const m = SETTING.exec(line);
    // A long value may have moved to the line after its key as a whole.
    const alone = !m && line.endsWith(":") && known.has(line.slice(0, -1));
    if (m || alone) {
      key = m ? m[1]! : line.slice(0, -1);
      if (known.has(key)) values.set(key, m ? m[2]! : "");
      else unknown.add(key);
    } else if (values.has(key)) {
      values.set(key, values.get(key) + line);
    }
  }
  for (const [k, v] of values) if (!v) values.delete(k);
  return {
    systems: start[1]!.replace(/\s+/g, "").split(",").filter(Boolean),
    cut: !end,
    values,
    unknown: [...unknown],
  };
}
