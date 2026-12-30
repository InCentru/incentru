// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import type { BesideGroup } from "../src/lib/types";
import { chosenColumns, countWords, differing, forAITool, groupTitle, groupWords, kindWords, toFix, verdictWords, working } from "../src/places/beside";

const none = { of: 0, same: 0, different: 0, only_script: 0, only_task: 0, unseen: 0, apart: 0, idle: 0, fine: 0, unseen_values: 0 };
const group = (g: Partial<BesideGroup>) => ({ n: 1, state: "different", count: 1, first: [], ...g }) as BesideGroup;

describe("a comparison of a task with its script", () => {
  it("names only the sorts there are some of", () => {
    expect(countWords({ ...none, of: 5, same: 4, only_script: 1 }, "file")).toEqual(["4 the same", "1 only in the script's file"]);
    expect(countWords({ ...none, of: 3, only_task: 2, unseen: 1 }, "change")).toEqual(["2 only the task would change", "1 that incentru can't see"]);
    expect(countWords({ ...none, of: 3, same: 3, fine: 2 }, "file")).toEqual(["1 the same", "2 different, and that's fine"]);
    expect(kindWords({ made: 0, changed: 2, turned_off: 1, removed: 0, any: 3 })).toBe("2 changed, 1 turned off");
    expect(kindWords({ made: 0, changed: 0, turned_off: 0, removed: 0, any: 0 })).toBe("nothing");
  });

  it("says it is unsure when it is", () => {
    expect(verdictWords("same")).toBe("The script and the task agree");
    expect(verdictWords(undefined)).toContain("can't say");
  });

  it("asks for a correction only when a difference is not fine", () => {
    expect(toFix({ groups: [group({ choice: "fine" }), group({ state: "unseen" })] })).toBe(false);
    expect(toFix({ groups: [group({ choice: "fine" }), group({ choice: "fix" })] })).toBe(true);
    expect(toFix({ groups: [group({})] })).toBe(true);
  });

  it("does not blame the script for what somebody else may have changed", () => {
    expect(groupWords(group({ state: "only_script" }), "change")).toContain("somebody else");
    expect(groupTitle(group({ system: "Directory", field: "Phone" }))).toBe("Directory · Phone");
    expect(groupTitle(group({}))).toBe("");
  });

  it("follows a comparison only while it goes on", () => {
    expect([working({ state: "reading" }), working({ state: "waiting" }), working({ state: "checking" }), working({ state: "done" })]).toEqual([true, false, true, false]);
  });

  it("says which columns the person took away, and not which were never matched", () => {
    const b = { script_columns: ["login", "note", "mark"], columns: { login: "Login", note: "Note" } };
    expect(chosenColumns(b, { Login: "login", Note: "" })).toEqual({ login: "Login", note: "" });
    expect(chosenColumns(b, { Login: "login", Note: "mark" })).toEqual({ login: "Login", note: "", mark: "Note" });
    expect(chosenColumns({ script_columns: ["login", "mark"], columns: { login: "Login" } }, { Login: "login", Note: "" })).toEqual({ login: "Login" });
  });

  it("names the script to the AI tool", () => {
    expect(forAITool("set-teams.ps1")).toContain("set-teams.ps1");
    expect(forAITool("")).not.toContain("{script}");
  });
});

it("marks where two results differ in a row of any length", () => {
  expect(differing("s2ds7")).toEqual([{ left: 20, width: 10 }]);
  expect(differing("s40000")).toEqual([]);
  expect(differing("ds".repeat(20000))).toHaveLength(1);
});
