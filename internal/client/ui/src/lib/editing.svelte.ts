// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A task that is being changed: the file, what incentru says about it, and what is chosen on the page.

import { get, post } from "./api";
import { askFacts, atKey, formOf, History, open, stepOf, tidy, walk, type Forms, type Where } from "./edit";
import type { OwnTaskDraft, OwnTaskExamples, OwnTaskFile, OwnTaskFileStep, OwnTaskListAt, OwnTaskPlace, OwnTaskProblem, TaskForm } from "./types";

/** Chosen is the part of the task that is open in the pane: of a step or table, or of the task with step "". */
export interface Chosen {
  step: string;
  part: string;
}

/** The pane's id. */
export const PANE = "edit-pane";

export class Editing {
  task = $state.raw<OwnTaskFile>() as OwnTaskFile;
  draft = $state.raw<OwnTaskDraft>();
  forms = $state.raw<Forms>({});
  counts = $state.raw<Record<string, Record<string, number>>>({});
  unread = $state.raw<Record<string, string>>({});
  countError = $state("");
  chosen = $state.raw<Chosen>();
  /** Where a step is being added. */
  adding = $state.raw<Where>();
  /** What was chosen last, to go back to when the pane closes. */
  last = $state.raw<Chosen>({ step: "", part: "name" });
  /** The steps an AI tool changed, until the person keeps or discards them. */
  marked = $state.raw<string[]>([]);
  canUndo = $state(false);
  canRedo = $state(false);
  /** The check stands for the task as it is now. */
  checked = $state(false);
  failed = $state("");

  private history: History;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private counting: ReturnType<typeof setTimeout> | undefined;
  private counted = "";
  private round = 0;

  constructor(file: OwnTaskFile, readonly readOnly = false, private wait = 250) {
    this.history = new History(open(file));
    this.task = this.history.task;
  }

  private show(task: OwnTaskFile): void {
    this.task = task;
    this.canUndo = this.history.canUndo;
    this.canRedo = this.history.canRedo;
    this.later();
  }
  /** change makes a change that undo takes back. Changes with the same what, one after another, are one. */
  change(edit: (task: OwnTaskFile) => void, what = ""): void {
    if (this.readOnly) return;
    this.show(this.history.change((task) => {
      edit(task);
      askFacts(task, this.forms, this.draft);
    }, what));
  }
  settle(): void {
    this.history.settle();
  }
  undo(): void {
    this.show(this.history.undo());
    this.drop();
  }
  redo(): void {
    this.show(this.history.redo());
    this.drop();
  }
  /** drop closes the pane when what it is about is gone. */
  private drop(): void {
    if (this.chosen?.step && !this.has(this.chosen.step)) this.chosen = undefined;
  }
  has(key: string): boolean {
    let found = !!this.task.tables?.some((x) => x.key === key);
    walk(this.task, (s) => (found ||= s.key === key));
    return found;
  }

  choose(step: string, part = ""): void {
    this.settle();
    this.adding = undefined;
    this.chosen = this.last = { step, part };
  }
  add(where: Where): void {
    this.settle();
    this.chosen = undefined;
    this.adding = where;
  }
  close(): void {
    this.chosen = this.adding = undefined;
  }

  private later(): void {
    this.checked = false;
    this.round++;
    clearTimeout(this.counting);
    clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.check(), this.wait);
  }
  /** check asks incentru what is wrong with the task, and what its steps give. */
  async check(): Promise<void> {
    clearTimeout(this.timer);
    const round = ++this.round;
    const task = this.task;
    try {
      const draft = await post<OwnTaskDraft>("/api/own-tasks/draft", { task: tidy(task) });
      if (round !== this.round) return;
      this.draft = draft;
      this.failed = "";
      await this.load();
      if (round !== this.round) return;
      // What a step can be asked for is known only now.
      const asked = structuredClone(task);
      askFacts(asked, this.forms, draft);
      if (!this.readOnly && JSON.stringify(asked) !== JSON.stringify(task)) {
        this.history.task = this.task = asked;
        return await this.check();
      }
      this.checked = true;
      this.count();
    } catch (e) {
      if (round === this.round) this.failed = (e as Error).message;
    }
  }
  /** load gets the forms of what the steps run. */
  async load(): Promise<void> {
    const wanted = new Set<string>();
    walk(this.task, (s) => wanted.add(formOf(this.task, s, this.draft)));
    await Promise.all([...wanted].filter((id) => id && !(id in this.forms)).map((id) => this.form(id)));
  }
  async form(id: string): Promise<TaskForm | undefined> {
    if (this.forms[id]) return this.forms[id];
    const form = await get<TaskForm>(`/api/tasks/${encodeURIComponent(id)}`).catch(() => undefined);
    this.forms = { ...this.forms, [id]: form };
    return form;
  }
  /** count asks how many things the lists have. It reads them, so only when what is read is another. */
  private count(): void {
    const { tables, steps, systems, inputs } = this.task;
    let reads = !!tables?.length;
    walk(this.task, (s) => {
      reads ||= !!s.list || (!s.each && !this.draft?.steps[s.key]?.changes);
    });
    const now = JSON.stringify([tables, steps, systems, inputs]);
    if (now === this.counted) return;
    this.counts = {};
    this.unread = {};
    this.countError = "";
    this.counted = "";
    if (!reads || this.draft?.problems?.some((p) => p.step)) return;
    clearTimeout(this.counting);
    const task = this.task;
    const round = this.round;
    this.counting = setTimeout(async () => {
      try {
        const got = await post<OwnTaskExamples>("/api/own-tasks/examples", { task: tidy(task) });
        if (round !== this.round) return;
        this.counted = now;
        this.counts = got.counts || {};
        this.unread = got.unread || {};
        this.countError = got.note || "";
        // What was read says what the things in it are called, where the system alone knows that.
        await this.check();
      } catch (e) {
        if (round === this.round) this.countError = (e as Error).message;
      }
    }, this.wait * 4);
  }
  unreadAt(at: OwnTaskListAt | undefined): string {
    if (!at?.step && !at?.table) return "";
    return this.unread[at.table || at.step || ""] || (this.countOf(at) === undefined ? this.countError : "");
  }

  stop(): void {
    this.round++;
    clearTimeout(this.timer);
    clearTimeout(this.counting);
  }

  stepOf(key: string, task = this.task): OwnTaskFileStep | undefined {
    return stepOf(task, key);
  }
  /** formOf is the id of the form of what a step runs. */
  formOf(s: OwnTaskFileStep): string {
    return formOf(this.task, s, this.draft);
  }
  get problems(): OwnTaskProblem[] {
    return this.draft?.problems || [];
  }
  /** problemsOf are what is wrong with a part, or with any part of the step. */
  problemsOf(step: string, part?: string): OwnTaskProblem[] {
    return this.problems.filter((p) => (p.step || "") === step && (part === undefined || (p.part || "") === part || (p.part === "list" && part.startsWith("list.")) || (p.part || "").startsWith(part + ".")));
  }
  place(key: string): OwnTaskPlace | undefined {
    return this.draft?.steps[key] || this.draft?.tables[key];
  }
  hidden(step: string, part: string): boolean {
    return !!(step ? this.place(step)?.hidden : this.draft?.hidden)?.includes(part);
  }
  countOf(at: OwnTaskListAt | undefined): number | undefined {
    if (!atKey(at)) return undefined;
    return this.counts[at!.table || at!.step || ""]?.[at!.list || ""];
  }
}
