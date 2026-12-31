// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The Client's answers, as internal/client and internal/health write them: only the fields the
// app reads.

import type { BrakeOver, BrakeRun } from "./approvals";

export interface Me {
  scope: string;
  language: string;
  /** There are rules about who may do what here; without them the rest is not set. */
  rules?: boolean;
  /** The rules name the person this session belongs to, and person is their name. */
  named?: boolean;
  person?: string;
  /** They may change what this machine has: its systems, locks and settings. */
  manages?: boolean;
  /** It is their own computer. */
  here?: boolean;
}

/** An incentru server found on the local network: GET /api/servers/nearby. */
export interface NearbyServer {
  name: string;
  address: string;
  /** This app is already paired with it. */
  paired: boolean;
}

export interface Overview {
  connections: number;
  masking_chosen: boolean;
  /** The AI gets no values but where a system's own settings say so. */
  hides_all?: boolean;
  approve_changes: boolean;
  approvals_pending: number;
  /** Everything that waits for the person. An older incentru does not say. */
  waiting?: number;
  /** What the AI gets to see: nothing, only these fields, or more when neither says so. */
  ai_sees?: { none: boolean; fields?: string[] };
  ai_used: boolean;
  /** An AI tool uses incentru, or is set up to. */
  ai_connected?: boolean;
  ai_tool?: string;
  first_run_closed: boolean;
  paused: boolean;
}

export interface Connection {
  demo?: boolean;
  name: string;
  connector: string;
  logo?: string;
  /** The host of a website's first address. */
  host?: string;
  /** The id of the client it is under. */
  client?: string;
}

/** Customer is a client: somebody the person looks after systems for. */
export interface Customer {
  id: string;
  name: string;
  /** Where the client's reports go. */
  emails: string[];
  /** The names of the client's systems. */
  systems: string[];
}

/** SiteRow is one website of a list to add. */
export interface SiteRow {
  n: number;
  address: string;
  name: string;
  /** The name of the client it goes under, or "". */
  client: string;
  email?: string;
  state: "ready" | "exists" | "twice" | "wrong";
  why?: string;
}

export interface SitesDraft {
  sheets: string[];
  sheet: string;
  rows: SiteRow[];
}

export interface SitesAdded {
  added: string[];
  clients: string[];
  left: SiteRow[];
}

/** Task is a request a connector offers to copy into an AI tool; {system} is the system's name. */
export interface Task {
  key: string;
  title: string;
  request: string;
  changes?: boolean;
}

export interface Connector {
  key: string;
  name: string;
  logo?: string;
  description?: string;
  category?: string;
  /** The words on the sign-in button, when the system signs in through its own page. */
  sign_in?: string;
  sign_in_fields?: string[];
  sign_in_type?: string;
  /** One sentence to show by the button, such as what the sign-in it gives cannot do. */
  sign_in_note?: string;
  /** The button also works where the page is not open on incentru's own computer. */
  sign_in_anywhere?: boolean;
  tasks?: Task[];
}

export interface Change {
  id: string;
  ai_tool: string;
  ai_tool_name?: string;
  /** The routine that asks, when a routine does. */
  routine?: string;
  tool?: string;
  connection?: string;
  state: string;
  summary?: string;
  /** Up to three of the real values the change names. */
  names?: string[];
}

export interface Approvals {
  on: boolean;
  changes: Change[] | null;
}

export interface Fix {
  label: string;
  action?: string;
  link?: string;
}

export interface HealthItem {
  id: string;
  subject?: string;
  problem: boolean;
  text: string;
  fix?: Fix;
  more?: Fix;
  /** A routine tells of this problem, so Waiting for you leaves it out. */
  watched?: boolean;
}

export interface Health {
  message?: string;
  areas: { id: string; items: HealthItem[] | null }[] | null;
}

/** KindCount is how many things of one kind a system's list holds. */
export interface KindCount {
  kind: string;
  label: string;
  count: number;
  /** The search that lists them. */
  query?: string;
}

export interface IndexSystem {
  system: string;
  connector?: string;
  state: string;
  words?: string;
  people: number;
  groups?: number;
  things: number;
  limit?: number;
  /** The system itself gave only a part of a list and has more. */
  short?: boolean;
  last?: string;
  error?: string;
  kinds?: KindCount[];
  /** What the last refresh could not read, in plain words. */
  notes?: string[];
  lists?: IndexList[];
}

/** IndexList is when one of a system's lists was last read. */
export interface IndexList {
  kind: string;
  label: string;
  last?: string;
  /** How often the list is read at most, when it is read less often than the others may be. */
  every_minutes?: number;
}

export interface IndexView {
  systems: IndexSystem[] | null;
}

export interface Activity {
  today: { tools: { tool: string; requests: number; changes: number }[] | null };
}

/** FindItem is a person, whose page opens by id, or a group or thing, whose page opens by ref. */
export interface FindItem {
  kind: string;
  id: string;
  ref?: string;
  title: string;
  detail?: string;
  state?: string;
  open?: boolean;
  system?: string;
  systems?: string[];
  updated?: string;
  /** The label of the system's list it is in, when known. */
  label?: string;
  /** The accounts of a person that are meant, where they have several in one system. */
  accounts?: string[];
  /** What says where a person belongs, the systems where their account is off, and the last sign-in. */
  about?: Fact[];
  off?: string[];
  seen?: string;
  /** The systems it was just found in and whose lists don't have it yet. */
  new?: { system: string; made?: string }[];
}

export interface FindGroup {
  key: string;
  kind: string;
  label: string;
  items: FindItem[];
  more?: number;
  systems?: string[];
  /** The search for this kind only. */
  query?: string;
}

export interface FindMeaning {
  what: string;
  label: string;
  value: string;
  key?: string;
}

/** FindCondition is one thing a search asks for. without is the search with it taken out. */
export interface FindCondition extends FindMeaning {
  from: string;
  without: string;
  others?: FindMeaning[];
}

/** FindResult is what was found. An older incentru on a server gives only the groups. */
export interface FindResult {
  groups: FindGroup[] | null;
  filling: boolean;
  /** A change of a list is still being taken in: ask again soon. */
  behind?: boolean;
  conditions?: FindCondition[];
  total?: number;
  /** The best of every kind. */
  rows?: FindItem[];
  narrow?: (FindMeaning & { count: number; query: string })[];
  tasks?: { id: string; title: string; from: string; input?: string; for?: FindItem[]; more?: number }[];
  /** Nothing fits, and the rows are the closest names. */
  closest?: boolean;
  /** When nothing fits: the lists looked through. */
  lists?: { system: string; read?: string }[];
}

export interface FindStart {
  systems: { system: string; read?: string; connector: string; kinds: KindCount[] | null }[];
  looks: { system: string; keys: string[]; label: string; count: number; query: string }[];
  opened: FindItem[];
  filling: boolean;
  /** A change of a list is still being taken in: ask again soon. */
  behind?: boolean;
  requests: string[];
}

/** FindAsk is a name asked of the systems themselves. */
export interface FindAsk {
  id: string;
  query: string;
  done: boolean;
  revision: string;
  found: number;
  new: number;
  systems: FindAsked[];
}

export interface FindAsked {
  system: string;
  connector: string;
  state: "asking" | "found" | "none" | "failed" | "cannot";
  what?: string;
  says?: string;
  problem?: string;
  found: number;
  new: number;
  took_ms?: number;
  read?: string;
}

export interface Fact {
  label: string;
  value: string;
}

export interface Account {
  system: string;
  connector: string;
  id: string;
  name?: string;
  email?: string;
  login?: string;
  /** On, admin and two_step are null or missing when the system does not say. */
  on: boolean | null;
  admin: boolean | null;
  groups: string[];
  roles: string[];
  two_step?: boolean;
  last_sign_in?: string;
  url?: string;
  facts: Fact[];
}

/** AccessQuery picks people from the table of who has access. */
export interface AccessQuery {
  filter?: string;
  text?: string;
  systems?: string[];
  outside?: boolean;
  offset?: number;
  limit?: number;
}

export interface AccessCell {
  system: string;
  account: string;
  login?: string;
  /** Null when the system does not say, as for admin and two_step. */
  on: boolean | null;
  admin: boolean | null;
  admin_by?: string;
  two_step: boolean | null;
  last_sign_in?: string;
  outside?: boolean;
  left?: boolean;
  fine?: boolean;
  /** The account is why the filter shows the person. */
  found?: boolean;
}

export interface AccessRow {
  id: string;
  name: string;
  email?: string;
  left?: string;
  words?: string;
  cells: AccessCell[];
  maybe?: FindItem[];
}

export interface AccessView {
  main: { system: string; chosen: boolean; whole: boolean } | null;
  /** unsaid is what a system says of none of its accounts: on, admin, two_step or last_sign_in; other_admins when only a group or a role tells who is an administrator. */
  systems: { system: string; connector: string; people: number; own: number; unsaid?: string[] }[];
  filters: { key: string; count: number; ready: boolean; known: boolean }[];
  rows: AccessRow[];
  total: number;
  everyone: number;
  not_said: { system: string; count: number; of: number }[];
  fine: { account: string; system: string; person: string; name: string; words: string }[];
  filling: boolean;
}

/** Pointing is the things of one kind in one system that point at the person or thing shown. */
export interface Pointing {
  system: string;
  kind: string;
  label: string;
  link: string;
  count: number;
  open: number;
  items: FindItem[];
}

export interface Noticed {
  id: string;
  time: string;
  system: string;
  kind: string;
  words: string;
  item_kind: string;
  item_id: string;
  item_title?: string;
  person?: string;
  ref?: string;
  added?: string[];
  removed?: string[];
}

export interface PersonView {
  id: string;
  name: string;
  email?: string;
  accounts: Account[];
  joined?: boolean;
  things: Pointing[];
  maybe: FindItem[];
  noticed: Noticed[];
  about?: Fact[];
  /** How many others have the name. */
  namesakes?: number;
}

export interface ThingView {
  ref: string;
  id: string;
  kind: string;
  label: string;
  system: string;
  title: string;
  detail?: string;
  state?: string;
  open?: boolean;
  created?: string;
  updated?: string;
  url?: string;
  facts: Fact[];
  links: { label: string; items: FindItem[]; more?: number; values: string[] }[];
  things: Pointing[];
  noticed: Noticed[];
}

/** TaskSummary is a task the connected systems offer: a ready-made one, or one system's own. */
export interface TaskSummary {
  id: string;
  title: string;
  description?: string;
  family?: string;
  family_title?: string;
  systems: string[] | null;
  joins?: string;
  changes: boolean;
  report: boolean;
  steps: number;
  /** The kinds the task's inputs pick, such as "person". */
  picks?: string[];
  /** The states of an account the task is for, such as "off". */
  fits?: string[];
  /** The input several people can fill in at once; none when the task is for one at a time. */
  many?: string;
  /** A person made it. file: it is written in a file. problem: why it cannot run here. */
  own?: boolean;
  file?: boolean;
  problem?: string;
  /** An AI tool wrote it, and nobody saved it as their own yet. */
  written?: boolean;
  /** It cannot be a step of a task a person makes. */
  alone?: boolean;
  /** It can run for every row of a spreadsheet. */
  for_list?: boolean;
  /** It runs on several systems of a kind at once. */
  several?: boolean;
  /** For a task of one system: the task that does the same on several, if there is one. */
  every?: string;
  /** Equal for the same task on each system of a kind, and for the tasks that do the same job,
   * which same_title names. */
  same?: string;
  same_title?: string;
  /** The job it does, such as "set_password". */
  job?: string;
  /** The ready-made task that does all this one does, and more. */
  part_of?: string;
}
/** One of the several people a task runs for. */
export interface TaskPerson {
  n: number;
  id?: string;
  name: string;
}

export interface TaskOption {
  value: string;
  label: string;
}

/** TaskInput is one thing a task asks for. pick is the kind it picks from Find, when it picks one. */
export interface TaskInput {
  key: string;
  label: string;
  help?: string;
  type: string;
  required: boolean;
  default?: unknown;
  options?: TaskOption[];
  pick?: string;
  /** All the kinds an action's input picks from, and the label of the system's list to pick from. */
  kinds?: string[];
  list?: string;
  /** Takes several picked things. */
  many?: boolean;
  /** The input that holds what the picked thing is inside, from /api/tasks/<id>/within. */
  within?: string;
  /** The one system to pick from; any will do when left out. */
  system?: string;
  /** The steps of a person's own task the answer goes to: with all of them left out, it is not needed. */
  stages?: string[];
  /** The grammar of a detail that has one of its own, such as an LDAP filter. */
  query?: string;
  /** Belongs under "More options". */
  more?: boolean;
}

/** ActionSummary is one thing a system can do, as a person sees it. */
export interface ActionSummary {
  /** The id of the action's form, for #task/<id>. */
  id: string;
  key: string;
  title: string;
  description?: string;
  system: string;
  connector: string;
  /** What it is about: a kind of thing the system lists, or empty when nothing says. */
  about: { key: string; kind?: string; label: string };
  changes: boolean;
  /** Asks for something only a specialist knows, such as a query. */
  expert?: boolean;
  always_approve?: boolean;
  /** The user added it. */
  own?: boolean;
  /** It changes something, and this computer may only look. */
  blocked?: boolean;
  /** The inputs that take a person or a thing. */
  picks?: { key: string; kinds: string[]; list?: string }[];
}

export interface TaskFormStep {
  id: string;
  title: string;
  /** The user added its action. */
  own?: boolean;
  optional: boolean;
  on: boolean;
  changes: boolean;
  /** It gives administrator rights, which is chosen each time the task runs. */
  admin?: boolean;
  undo?: string;
  wait_days?: number;
  /** The optional inputs that pick what the step is about: without them it does not run. */
  needs?: string[];
}

export interface TaskFormSystem {
  system: string;
  steps: TaskFormStep[];
  /** The step of a person's own task these are part of, turned on or off as "@<stage>". */
  stage?: string;
  stage_title?: string;
  stage_optional?: boolean;
  stage_on?: boolean;
}

/** TaskOutput is a value an action gives, for a later step to use. many: there can be several. */
export interface TaskOutput {
  path: string;
  label: string;
  many?: boolean;
  /** Where the list it is in stands, what that list is called, and the value's name in it. */
  list?: string;
  list_label?: string;
  field?: string;
  yes_no?: boolean;
  /** The input of the action that has to ask for the value, by the last name in its path. */
  fact?: string;
}

export interface TaskForm extends TaskSummary {
  inputs: TaskInput[];
  steps_by_system: TaskFormSystem[];
  routines?: ReadyRoutine[];
  can_schedule: boolean;
  /** A login and an address can be suggested, from /api/tasks/<id>/suggest. */
  suggests?: boolean;
  /** The key of the date input that says which day the task runs. */
  starts?: string;
  /** What a single action gives. */
  outputs?: TaskOutput[];
  /** It runs only on the systems the person ticks, and none is ticked for them. */
  choose?: boolean;
  /** The tasks of single systems that do the same for every row of a spreadsheet. */
  lists?: { id: string; system: string }[];
  /** All a task an AI tool wrote does, in words. */
  look?: OwnTaskLook;
  /** The tables the task reads before its first step. */
  tables?: TaskTable[];
  /** It goes through a list, so it can take only some of it. */
  through?: boolean;
  /** One row can be chosen by the value that names it. */
  pick_one?: boolean;
  /** How many things of its lists did not work the last time. */
  failed_last?: number;
}

/** TaskTable is a table of a task. The person gives its rows each time when it is given. */
export interface TaskTable {
  key: string;
  label: string;
  given: boolean;
  from?: string;
  columns: { key: string; label: string; type: string; required?: boolean }[];
}

/** TableDraft is what was read for a table. Its match says which of the table's columns each column is. */
export interface TableDraft extends Omit<ListDraft, "names"> {
  /** The key of the only column, when the rows have no names. */
  alone?: string;
  /** The lists in what a system gave, when the rows were read from one. */
  lists?: TableSource[];
}

/** TableSource is a list in what an action of a system gives, with its first rows. */
export interface TableSource {
  /** Where the list is: names with dots between them. */
  list: string;
  columns: string[];
  first: string[][];
  count: number;
  /** The system has more than were read. */
  more?: boolean;
}

/** Beside is a comparison of a task with the script it replaces. */
export interface Beside extends BesideCounts {
  id: string;
  task: string;
  /** "file" for a file the script wrote, "change" for what it changed. */
  kind: "file" | "change";
  state: "reading" | "waiting" | "checking" | "done" | "failed";
  problem?: string;
  checked?: number;
  count?: number;
  file?: string;
  sheet?: string;
  sheets?: string[];
  by?: string;
  /** The task's column for each of the script's. */
  columns?: Record<string, string>;
  script_columns?: string[];
  task_columns?: string[];
  script_only?: string[];
  task_only?: string[];
  script_at?: string;
  started: string;
  before_done?: string;
  after_start?: string;
  finished?: string;
  /** When what was read is deleted. */
  kept: string;
  verdict?: BesideVerdict;
  why?: string[];
  notes?: string[];
  by_script: BesideKinds;
  by_task: BesideKinds;
  groups: BesideGroup[];
  marks?: string;
  /** The task is still as it was compared. */
  current: boolean;
}
export type BesideVerdict = "same" | "different" | "unsure" | "nothing";

export interface BesideCounts {
  of: number;
  same: number;
  different: number;
  only_script: number;
  only_task: number;
  unseen: number;
  /** Without a name of their own, or with one that another has too. */
  apart: number;
  /** Changed by neither. */
  idle: number;
  /** Those among the same that differ only in ways the person said are fine. */
  fine: number;
  unseen_values: number;
}

export interface BesideKinds {
  made: number;
  changed: number;
  turned_off: number;
  removed: number;
  any: number;
  open?: string[];
}

export interface BesideRow {
  key: string;
  system?: string;
  field?: string;
  what?: string;
  start?: string;
  script?: string;
  task?: string;
}

/** BesideGroup are the differences that look alike. */
export interface BesideGroup {
  n: number;
  system?: string;
  field?: string;
  what?: string;
  state: "different" | "only_script" | "only_task" | "unseen";
  /** What all of them have in common, when something was found. */
  say?: string;
  choice?: "fine" | "fix";
  count: number;
  first: BesideRow[];
}

export interface BesidePast extends BesideCounts {
  id: string;
  kind: Beside["kind"];
  at: string;
  script_at?: string;
  missed?: string;
  verdict: BesideVerdict;
  kept?: boolean;
}

/** Besides is what there is about a task and the script it replaces. */
export interface Besides {
  task: string;
  title: string;
  script?: string;
  /** The task changes something, so what the script changes can be compared. */
  changes: boolean;
  night?: { at: string; minutes: number };
  night_problem?: string;
  now?: Beside;
  past: BesidePast[];
  /** How many of the latest agreed with the task as it is now. */
  in_a_row: number;
  by?: string;
  columns?: Record<string, string>;
  routines: { id: string; name: string; on: boolean }[];
  /** A newer version of the task that an AI tool wrote and nobody saved. */
  rewritten?: string;
  rewritten_by?: string;
}

/** BesideGiven is what the person gives the task for a comparison, as for a run of it. */
export interface BesideGiven {
  inputs: Record<string, unknown>;
  tables?: Record<string, { draft: string; match: Record<string, string> }>;
  list?: { draft: string; match: Record<string, string> };
}

/** TaskSuggestion is a login and an address nobody has yet, and where the typed ones are in use. */
export interface TaskSuggestion {
  login: string;
  email: string;
  taken?: { input: string; system: string }[];
  /** The systems where the colleague has no account. */
  missing?: string[];
}

/** TaskPassword is a first password a run made, shown once. */
export interface TaskPassword {
  system: string;
  login: string;
  password: string;
  /** The system asks for another at the first sign-in. */
  change: boolean;
}

/** TaskWelcome is a text for a new person: their accounts, never a password. */
export interface TaskWelcome {
  subject: string;
  text: string;
  /** The task that sends an email, when a system here can. */
  send?: string;
}

export interface PreviewRow {
  field: string;
  before?: string;
  after?: string;
  has_before?: boolean;
}

/** Preview is what one change does: what it touches, each value now and after, and its undo. */
export interface Preview {
  summary?: string;
  /** The summary without the system. */
  does?: string;
  target?: string;
  /** The connection a step of a task works in. */
  system?: string;
  rows?: PreviewRow[];
  read_failed?: boolean;
  undo?: string;
  undo_how?: string;
  /** The user added the action. */
  own?: boolean;
  /** What to know before it is approved. */
  warnings?: { value?: string }[];
}

/** TaskShown is what a step found: one value, or a table with how many rows were left out. */
export interface TaskShown {
  says?: string[];
  label: string;
  value?: string;
  columns?: string[];
  rows?: string[][];
  more?: number;
  /** Rows are the first of a longer list that nobody counted. */
  cut?: boolean;
  /** Each row's person or thing: "person/<id>", "thing/<ref>" or "". */
  links?: string[];
  /** The lists a thing holds, each a table of its own. */
  parts?: TaskShown[];
}

export interface TaskItemView {
  id: string;
  state?: string;
  preview?: Preview;
  problems?: string[];
  message?: string;
  /** The technical text behind it, when there is one. */
  detail?: string;
  shown?: TaskShown;
  due?: string;
  can_undo: boolean;
  /** It already is so: the change is not counted and not made. */
  same?: boolean;
  /** It was already so, and nothing changed. */
  unchanged?: boolean;
}

export interface TaskStepView {
  id: string;
  title: string;
  /** The user added its action. */
  own?: boolean;
  state?: string;
  changes: boolean;
  optional: boolean;
  on: boolean;
  later?: boolean;
  /** What a later step goes through, such as the groups it adds someone to. */
  names?: string[];
  /** The changes a later step is known to make, one sentence each. */
  does?: string[];
  /** The administrator rights this step would give, left out because it is off. */
  left?: string[];
  skipped?: boolean;
  blocked?: string;
  undo?: string;
  wait_days?: number;
  items: TaskItemView[] | null;
  can_undo: boolean;
}

export interface TaskSystemView {
  for?: TaskPerson;
  system: string;
  left_out?: string;
  off?: boolean;
  steps: TaskStepView[] | null;
  /** The step of a person's own task these are part of. */
  stage?: string;
  stage_title?: string;
  stage_optional?: boolean;
  /** What a step that is worked out when it runs is given, and where that comes from. */
  details?: string[];
  /** The list the step goes through, with several steps for each thing. Its things are read from /api/run-things. */
  things?: ThingsSum;
}

/** ThingsSum is a list a task goes through: how many things it has, and how many are in each state. */
export interface ThingsSum {
  id: string;
  of: number;
  counts: { state: string; words: string; n: number }[];
  /** The systems with a change. */
  systems?: string[];
  /** Whether its changes can be undone; missing when there are none. */
  undo?: "yes" | "part" | "no";
  /** How many of the things with a change the person left out. */
  left_out?: number;
}

/** Thing is one thing of a list a task goes through. */
export interface Thing {
  n: number;
  name: string;
  state: string;
  words: string;
  problem?: string;
  /** The technical text behind it, when there is one. */
  detail?: string;
  can_undo?: boolean;
  /** The person left it out. */
  out?: boolean;
}

/** ThingsView is a page of the things of a list, of all that were found. */
export interface ThingsView {
  things: Thing[];
  found: number;
  page: number;
  size: number;
}

/** ThingDetail is a thing with the steps that run for it. */
export interface ThingDetail {
  systems: TaskSystemView[] | null;
  cut?: string[];
}

/** UndoThings is what to undo of a run with a list: "all", or the step with the list, and there one outcome or some things. */
export interface UndoThings {
  of: string;
  outcome?: string;
  things?: number[];
}

/** OwnTaskFile is a task a person made, as its file has it. */
export interface OwnTaskFile {
  script?: { name: string; id?: string };
  left_out?: { lines?: string; what: string; why?: string }[];
  /** 2 for a task with conditions, texts, formulas or steps on lists. */
  version?: number;
  name: string;
  description?: string;
  systems?: Record<string, { integration: string; id?: string; name?: string }>;
  inputs?: { key: string; label: string; type: string; required?: boolean; default?: unknown; lines?: string }[];
  /** What the task reads before its first step: version 2. */
  tables?: OwnTable[];
  steps: OwnTaskFileStep[];
  /** When the task would change too much: version 2. */
  stop_if?: StopRule[];
  /** The most questions to a model in one check: version 2. */
  most_questions?: number;
  /** The columns of the table of what the task did: version 2. */
  result?: { of?: string[]; columns: { name: string; value: OwnTaskValue }[] };
}

/** OwnTable is a table a task reads before its first step. The person gives its rows when it has no from. */
export interface OwnTable {
  key: string;
  label: string;
  /** The column that names a row. */
  id?: string;
  /** name is the column's name in what is read, when it is not the key or the label. */
  columns: { key: string; label: string; name?: string; type?: string; required?: boolean }[];
  from?: OwnSource;
  may_be_empty?: boolean;
}

/** OwnSource is where a table's rows come from: a list that an action of a system gives, or what a task did. */
export interface OwnSource {
  system?: string;
  action?: string;
  input?: Record<string, OwnTaskValue>;
  list?: string;
  result?: { task: string; step?: string; ended?: string[] };
}

/** StopRule stops a task that would change more than a number of things, or than a part of its list. */
export interface StopRule {
  more_than?: number;
  more_than_percent?: number;
  /** Every change without it. */
  of?: "made" | "changed" | "turned_off" | "removed";
}

/** ListedRun is one of a task's last runs, and n is how much it changed or found. */
export interface ListedRun {
  at: string;
  n: number;
  state?: "stopped" | "failed";
}

/** ListedTask is a line of the list of tasks: a routine, or a task that no routine starts. */
export interface ListedTask {
  id: string;
  task?: string;
  routine?: string;
  name: string;
  /** The file name of the script the task was made from. */
  script?: string;
  own?: boolean;
  steps: number;
  starts: "schedule" | "change" | "found" | "person";
  when: string;
  next?: string;
  on: boolean;
  problem?: string;
  /** The oldest first. */
  runs: ListedRun[] | null;
  last?: { at: string; words: string; state?: "stopped" | "failed" | "waiting" | "running"; run?: string; routine_run?: string };
  /** The change that waits for a person's OK. */
  approval?: string;
  stopped?: StopRule & { n: number; most: number; runs: number };
}

/** TaskBrake is when a task stops before it changes anything, and how much its last runs were to change. */
export interface TaskBrake {
  /** The kinds of changes it makes that take something away. */
  takes_away: ("made" | "changed" | "turned_off" | "removed")[];
  /** The task's own rules. */
  rules: (StopRule & { words: string })[];
  /** What its last runs suggest. */
  suggested: StopRule[];
  runs: BrakeRun[];
  /** What it changes depends on what a model answers. */
  asks_model?: boolean;
}

export interface OwnTaskFileStep {
  lines?: string;
  key: string;
  system?: string;
  systems?: string[];
  action?: string;
  task?: string;
  recipe?: string;
  /** A word: the step runs the task for it on every system that has one, of the kinds of work alone when there are any. */
  every?: string;
  work?: string[];
  optional?: boolean;
  off?: boolean;
  choices?: Record<string, boolean>;
  /** The topics of the watches it checks. */
  watch?: string[];
  /** The question it puts to a model: version 2. */
  ask_model?: OwnTaskAsk;
  /** The conditions it runs under. */
  if?: OwnTaskIf[];
  /** What it does with a list, without a system. */
  list?: OwnTaskListStep;
  /** The step runs once for each thing in a list, or for those that meet every condition. With steps, those run in order for each. */
  each?: { step?: string; table?: string; list?: string; only?: string; where?: OwnTaskWhere[]; steps?: OwnTaskFileStep[] };
  input?: Record<string, OwnTaskValue>;
}

/** OwnTaskAsk is a question to a model about some values, with one kind of answer: choose, fields or write. */
export interface OwnTaskAsk {
  question: string;
  look_at: { name: string; value: OwnTaskValue }[];
  choose?: OwnTaskChoice[];
  fields?: { key: string; label: string; kind: "text" | "number" | "date" | "yes_no" | "choice"; choose?: OwnTaskChoice[] }[];
  write?: { most?: number };
}

/** OwnTaskChoice is an answer a model can choose, and what it means to it. */
export interface OwnTaskChoice {
  value: string;
  means?: string;
}

/** OwnTaskAnswers are what the model of a step answers about the first things. */
export interface OwnTaskAnswers {
  rows: { name?: string; shown?: TaskShown; not_sure?: string; why?: string }[];
  of: number;
  note?: string;
  /** How many questions went to which model. */
  questions?: string;
}

/** OwnTaskListAt is a list an earlier step gave, or a table of the task. */
export interface OwnTaskListAt {
  step?: string;
  table?: string;
  list?: string;
}

/** OwnTaskSide is one of two lists that are compared, and what names a row of it. */
export interface OwnTaskSide extends OwnTaskListAt {
  by?: string;
  formula?: string;
}

/** OwnTaskListStep is what a step does with a list. */
export interface OwnTaskListStep extends OwnTaskListAt {
  do: string;
  where?: OwnTaskWhere[];
  by?: string;
  down?: boolean;
  fields?: (string | { first: string; second: string })[];
  add?: string[];
  in?: OwnTaskListAt & { by: string };
  as?: string;
  first?: OwnTaskSide;
  second?: OwnTaskSide;
}

/** OwnTaskIf is a condition of a step on a value. */
export interface OwnTaskIf extends Pick<OwnTaskValue, "ask" | "from" | "item"> {
  is: string;
  value?: unknown;
}

/** OwnTaskWhere is a condition on a field of a thing in the list. */
export interface OwnTaskWhere {
  field: string;
  is: string;
  value?: unknown;
}

/** OwnTaskValue is where a detail comes from: one of them. text and formula are for version 2. */
export interface OwnTaskValue {
  always?: unknown;
  ask?: string;
  from?: { step: string; value: string; take?: string };
  item?: string;
  days_ago?: number;
  text?: string;
  formula?: string;
}

/** OwnTask is a task a person made, with the id of the form of what each step runs. */
export interface OwnTask {
  id: string;
  task: OwnTaskFile;
  forms: string[];
  /** What a task of version 2 does, in words. */
  look?: OwnTaskLook;
  file?: boolean;
  problem?: string;
  /** The person's own task that this one, which an AI tool wrote, is a newer version of. */
  over?: { id: string; name: string };
}

/** OwnTaskDraft is what is wrong with a task on its way, and what each of its steps and tables gives. */
export interface OwnTaskDraft {
  problems: OwnTaskProblem[] | null;
  /** What is probably not meant. The task can run with it. */
  warnings?: OwnTaskProblem[];
  steps: Record<string, OwnTaskPlace>;
  tables: Record<string, OwnTaskPlace>;
  /** The parts AI tools do not get as they are, such as "result.0". */
  hidden?: string[];
}

/** OwnTaskProblem is one thing to put right: of the step or table, or of the task itself without step. */
export interface OwnTaskProblem {
  step?: string;
  part?: string;
  says: string;
  /** What is only not there yet: a value of the part, or a step. */
  missing?: "value" | "step";
  /** Rules that would put it right. */
  stops?: StopRule[];
}

export interface OwnTaskPlace {
  form?: string;
  title?: string;
  /** What a step that checks watches looks for, in words. */
  watch?: string[];
  /** What the model a step asks gets to see, in words. */
  model?: string;
  system?: string;
  changes?: boolean;
  gives?: OwnTaskShape;
  /** What each thing it goes through has. */
  item?: OwnTaskShape;
  /** The parts that hold something AI tools do not get as it is. */
  hidden?: string[];
}

export interface OwnTaskShape {
  fields: OwnTaskField[];
  lists: { path: string; label: string; item: OwnTaskShape }[];
  /** There can be more than what is known. */
  open?: boolean;
}

export interface OwnTaskField {
  path: string;
  label: string;
  in?: string;
  number?: boolean;
  yes_no?: boolean;
  /** A whole thing looked up in another list: a condition can say it was found. */
  whole?: boolean;
  hidden?: boolean;
}

/** OwnTaskExamples is what a value comes to for the first things of the person's own list. */
export interface OwnTaskExamples {
  reads: string[] | null;
  rows: { name?: string; read: string[] | null; value: string; why?: string }[] | null;
  of: number;
  note?: string;
  /** How many things each list has, by step or table and list. */
  counts?: Record<string, Record<string, number>>;
  comparison?: TaskShown;
  /** Why there is no number, by step or table. */
  unread?: Record<string, string>;
}

/** OwnTaskWords is a task handed to an AI tool with what to change, and the task once it is back. */
export interface OwnTaskWords {
  id: string;
  request: string;
  written?: string;
  task?: OwnTaskFile;
}

/** WrittenTask is a task an AI tool wrote, which the person can save as their own. */
export interface WrittenTask extends TaskSummary {
  ai_tool?: string;
  time: string;
}

/** OwnTaskShared is a task ready to save as a file for somebody else. */
export interface OwnTaskShared {
  name: string;
  text: string;
  look: OwnTaskLook;
  /** What is asked for instead of being in the file. */
  asked: string[];
  reworded?: boolean;
}

/** Offer is what would leave the computer when something is offered to everybody. */
export interface Offer {
  title: string;
  action?: { title: string; description?: string; changes?: boolean; calls: string[] };
  look?: OwnTaskLook;
  texts: OfferText[];
  /** Fixed values in it that only the person can tell about. */
  values: { path: string; value: string; look?: boolean }[];
  left_out: string[];
  asked: string[];
  tested: string[];
  untested: string[];
  problems: string[];
  path: string;
  name: string;
  /** The file, and the page to send it from: empty while anything keeps it from leaving. */
  file?: string;
  address?: string;
  /** The address does not hold the file. */
  paste?: boolean;
}

export interface OfferText {
  path: string;
  label: string;
  /** The action it is of, when that is not the one offered. */
  of?: string;
  value: string;
  most: number;
  problems: string[];
  look: string[];
}

/** OwnTaskLook is all a task's file says, in words. */
export interface OwnTaskLook {
  reads?: string;
  task: OwnTaskFile;
  systems: { key: string; integration: string; name: string; chosen: string; choices: string[] }[];
  questions: { lines?: string; label: string; help?: string; type: string; required?: boolean; preset?: string }[];
  /** What it reads before its first step. Without from, the person gives the rows. */
  tables?: { label: string; from?: string; details?: OwnTaskLookStep["details"]; columns: string[] }[];
  steps: OwnTaskLookStep[];
  /** When it stops, and what the table of its result has. */
  stops?: string[];
  result?: string[];
  /** The routines it suggests, which nobody turned on. The expressions are as the file has them. */
  whens?: { name: string; description?: string; when: string; if?: string; systems?: string[]; details: OwnTaskLookStep["details"]; asks?: string[] }[];
  problem?: string;
  /** What is probably not meant. The task can run with it. */
  warnings?: string[];
}

export interface OwnTaskLookStep {
  lines?: string;
  title: string;
  known: boolean;
  /** Where a step for every system that has a task for something runs, in words. */
  every?: string;
  systems: string[];
  changes: boolean;
  optional?: boolean;
  off?: boolean;
  /** The conditions it runs under. */
  if?: string[];
  /** What a step that works on a list does. */
  list?: string[];
  /** What a step that checks watches looks for. */
  watch?: string[];
  /** What a step that asks a model asks, how it answers and what the model sees. */
  asks?: string[];
  /** What it goes through, one after another, then each condition. */
  each?: string[];
  details: { label: string; kind: "always" | "ask" | "from" | "text" | "formula"; says: string }[];
  parts?: TaskFormSystem[];
  /** The steps that run in order for each thing it goes through. */
  steps?: OwnTaskLookStep[];
}

/** OwnTaskSample is what the texts, formulas and lists of a task come to now, step by step. */
export interface OwnTaskSample {
  steps: OwnTaskSampleStep[];
}

export interface OwnTaskSampleStep {
  values: { label: string; value: string }[];
  shown?: TaskShown;
  note?: string;
  /** For a step that goes through a list: its steps, for the first thing. */
  steps?: OwnTaskSampleStep[];
}

/** TaskPlan is a checked task, ready to run until expires. */
export interface TaskPlan {
  id: string;
  task: string;
  title: string;
  summary: string;
  changes: number;
  report: boolean;
  expires: string;
  systems: TaskSystemView[] | null;
  blocked?: string[];
  /** Which steps go through only the first items of a longer list. */
  cut?: string[];
  /** How many things were left out because a fact about them is not known. */
  not_known?: string[];
  /** How many questions it asked which model while it was checked. */
  questions?: string;
  /** Why the plan changes more than the task's rules allow: it runs only with over_brake. */
  brake?: string;
  over?: BrakeOver;
  results?: TaskShown[];
  /** page is a report's page: figures compared with the period before. */
  page?: ReportPage;
  /** When it runs, when an input names a day still to come. */
  at?: string;
  /** Set while a long check goes on, and the rest is then empty: /api/checks/<key> gives the plan. */
  checking?: { key: string; checked: number; of: number };
}

/** ReportPage is the page a report makes, per system: figures and short lists. */
export interface ReportPage {
  plan?: string;
  title: string;
  /** The client whose systems alone it is about. */
  client?: string;
  made: string;
  /** period and before are in words, such as "1–30 November 2026". */
  period: string;
  before?: string;
  from: string;
  to: string;
  sections: ReportSection[];
}

/** ReportSection is what one system adds to a report. */
export interface ReportSection {
  says?: string[];
  title: string;
  connector?: string;
  family?: string;
  figures: ReportFigure[];
  lists: ReportList[];
  problem?: string;
  note?: string;
}

/** ReportFigure is one number, with the period before and the change, such as "+3 (+25%)". */
export interface ReportFigure {
  group?: string;
  label: string;
  value: string;
  was?: string;
  change?: string;
}

/** ReportList is a short list of a report. */
export interface ReportList {
  label: string;
  columns: string[];
  rows: string[][];
  more?: number;
  /** Rows are the first of a longer list that nobody counted. */
  cut?: boolean;
}

/** TaskRun is a task that runs, ran, or waits for its time. */
export interface TaskRun {
  id: string;
  task: string;
  title: string;
  state: string;
  /** A step failed, also while the state is still "waiting" for other steps. */
  failed?: boolean;
  summary: string;
  /** Who has to give their OK before it starts, while the state is "asked". */
  waits_for?: string;
  by: string;
  /** Who started it in one word: you, an AI tool or a routine. */
  by_kind: "you" | "ai" | "routine";
  /** The AI session that started it. */
  session?: string;
  at?: string;
  started?: string;
  finished?: string;
  late?: boolean;
  systems: TaskSystemView[] | null;
  /** Which steps went through only the first items of a longer list. */
  cut?: string[];
  /** How many things were left out because a fact about them is not known. */
  not_known?: string[];
  /** How many questions it asked which model while it was checked. */
  questions?: string;
  results?: TaskShown[];
  can_undo: boolean;
  /** The people and things the run was given. */
  about?: TaskAbout[];
  /** What became of the first passwords the run made; missing when it made none. */
  passwords?: "ready" | "shown" | "gone";
  welcome?: TaskWelcome;
  /** It ran for every row of a spreadsheet: how that went. Its page is #list/<id>. */
  list?: ListCounts;
  /** Why it is paused, when nobody stopped it. */
  why?: string;
  /** It can stop between two things of a list. */
  can_stop?: boolean;
}

/** ListDraft is a spreadsheet as it was read for a task, before its rows are checked. */
export interface ListDraft {
  draft: string;
  sheets: string[];
  sheet: string;
  columns: string[];
  first: string[][];
  count: number;
  /** For each column, the input it fills in; "@name" or "@name_turns" for a whole name; or "". */
  match: Record<string, string>;
  /** The task takes a whole name. */
  names?: boolean;
}

export interface ListCounts {
  count: number;
  checked: number;
  ready: number;
  wrong: number;
  nothing: number;
  /** How many rows run, how many did, and how those went. */
  total: number;
  ran: number;
  done: number;
  failed: number;
  undone: number;
}

export interface ListView extends ListCounts {
  id: string;
  task: string;
  title: string;
  state: "checking" | "checked" | "running" | "done" | "stopped" | "undoing" | "undone";
  expires?: string;
  started?: string;
  finished?: string;
  /** Why it stopped by itself. */
  problem?: string;
  /** The spreadsheet's kind; missing once it is no longer in memory. */
  format?: "csv" | "xlsx";
  can_undo: number;
  cannot_undo: number;
  /** The next result has the passwords incentru made. */
  passwords?: boolean;
  /** Missing when only the progress was asked for. */
  rows?: ListRow[] | null;
}

export interface ListRow {
  n: number;
  name: string;
  state: string;
  problem?: string;
  /** The technical text behind it, when there is one. */
  detail?: string;
  can_undo?: boolean;
  changes?: ListChange[];
}

export interface ListChange {
  system: string;
  title: string;
  values?: PreviewRow[];
  names?: string[];
  undo?: string;
}

/** TaskAbout is a person (by id) or a thing (by id and system) a run was given. */
export interface TaskAbout {
  kind: string;
  id: string;
  system?: string;
  title?: string;
}

export interface TaskUndoStep {
  for?: TaskPerson;
  id: string;
  system: string;
  title: string;
  preview?: Preview;
  ok: boolean;
  message?: string;
  /** The technical text behind it, when there is one. */
  detail?: string;
}

export interface TaskUndo {
  steps: TaskUndoStep[] | null;
  /** The changes the undo leaves in place, because nothing undoes them. */
  stays?: TaskUndoStep[];
  run: TaskRun;
}

export interface Schedule {
  every: string;
  at?: string;
  days?: string[];
  day?: number;
  hours?: number;
}

export interface WhenChange {
  systems?: string[];
  kinds?: string[];
  changes?: string[];
  watch?: string;
}

export interface WhenFound {
  watches: string[];
  every?: string;
  /** Also tells the person when what was found is over. */
  back?: boolean;
}

export interface Do {
  check?: { watches: string[] };
  tell?: { here?: boolean; summary?: boolean; email?: boolean; to?: string[]; level?: "" | "urgent" | "rest"; via?: string[] };
  task?: { id: string; input?: Record<string, string>; systems?: string[]; steps?: Record<string, boolean>; stop_if?: StopRule[]; trust_answers?: boolean };
  /** Saves or emails the table of what the task before it did. */
  result?: { save?: string; email?: boolean; to?: string[]; format?: "csv" | "xlsx"; as_they_are?: boolean };
  list?: { name: string; from: string; kinds?: string[]; systems?: string[]; text?: string };
  review?: { filter?: string; systems?: string[] };
  check_up?: { systems?: string[] };
  reports?: { report?: string; clients?: string[]; to?: string[] };
}

/** Routine is a routine as it is saved: when it starts, only if what, what it does. */
export interface Routine {
  id?: string;
  name: string;
  ready?: string;
  inputs?: Record<string, unknown>;
  when: { schedule?: Schedule; change?: WhenChange; found?: WhenFound };
  if?: string;
  do: Do[];
  ask_first?: boolean;
}

export interface RoutineSummary {
  id: string;
  name: string;
  ready?: string;
  on: boolean;
  ask: boolean;
  starts: string;
  when: string;
  last: string;
  last_state?: string;
  next?: string;
  next_words?: string;
  file?: string;
  problem?: string;
  /** unseen is the run whose findings the person was told of here and hasn't marked as seen. */
  unseen?: string;
}

/** ImportedRoutine is a routine a setup file brought in. */
export interface ImportedRoutine {
  id: string;
  name: string;
  /** It was on where the file was made. */
  was_on: boolean;
  on: boolean;
}

/** ServerSetUp is what the steps to put incentru on a server give to copy or open. */
export interface ServerSetUp {
  guide: string;
  compose: string;
  install: string;
  unraid: string;
}

/** MySetup is what of this computer's setup a server could take over. */
export interface MySetup {
  systems: number;
  routines: number;
  routines_on: number;
}

/** CopiedSetup is what copying this computer's setup to a server did. */
export interface CopiedSetup {
  systems_added: string[] | null;
  systems_kept: string[] | null;
  actions_added?: string[] | null;
  actions_left?: string[] | null;
  tasks_added: string[] | null;
  routines_added: ImportedRoutine[] | null;
  routines_kept: string[] | null;
  integrations_missing: string[] | null;
  settings: boolean;
  /** The routines turned off on this computer, and those that could not be. */
  stopped: string[] | null;
  not_stopped: string[] | null;
}

export interface RoutineFinding {
  system: string;
  topic?: string;
  says: string;
  count: number;
  items?: string[];
  fix?: string;
  /** The access review that is ready. */
  review?: string;
  /** The check-up that found something changed. */
  check_up?: string;
}

export interface RoutineRun {
  id: string;
  routine: string;
  name: string;
  trigger: string;
  started: string;
  finished?: string;
  late?: boolean;
  note?: string;
  headline: string;
  state: string;
  state_words: string;
  found?: RoutineFinding[];
  /** What each check looked at without finding anything, when the headline doesn't say it. */
  quiet?: string[];
  did?: string[];
  task_run?: string;
  approval_id?: string;
  list?: string;
  /** list_copy saves the list again, in other formats, and puts the names back. */
  list_copy?: string;
  /** page is the report the run made, people's details replaced; report_copy its copy. */
  page?: ReportPage;
  report_copy?: string;
  /** reports are the reports the run made, one for each client. */
  reports?: RoutineReport[];
}

/** RoutineReport is one client's report in a run. */
export interface RoutineReport {
  client: string;
  name: string;
  page?: ReportPage;
  copy?: string;
  to: string[];
  sent?: string;
  problem?: string;
}

export interface RoutineDetail extends RoutineSummary {
  routine: Routine;
  /** answers are what the person filled in when they turned a ready-made routine on. */
  answers?: { label: string; value: string }[];
  runs: RoutineRun[] | null;
}

export interface RoutineInput {
  key: string;
  label: string;
  help?: string;
  type: string;
  family?: string;
  required?: boolean;
  default?: unknown;
}

/** JobOffer is a job AI tools did several times that a task or a routine does without AI. */
export interface JobOffer {
  key: string;
  /** How many times it was done in the last 30 days. */
  times: number;
  title: string;
  systems: string[];
  task?: string;
  /** The task an AI tool wrote for it each time. */
  written?: string;
  /** What it did, as the ids of forms, when no task does it; and what to ask an AI tool to write one. */
  steps?: string[];
  request?: string;
  /** A routine that does the job at its usual time, for the editor: it is off until the person turns it on. */
  routine?: Routine;
}

/** ReachWay is a way to reach the person away from this computer, for what can't wait, the rest or both. */
export interface ReachWay {
  id?: string;
  kind: "email" | "chat" | "phone";
  connection: string;
  channel?: string;
  to?: string[];
  urgent: boolean;
  rest: boolean;
  name?: string;
  last?: string;
  problem?: string;
  /** The technical text behind it, when there is one. */
  detail?: string;
}

export interface ReachSettings {
  here: { urgent: boolean; rest: boolean };
  ways: ReachWay[];
  quiet_from: string;
  quiet_to: string;
  summary_at: string;
}

export interface ReachCandidate {
  connection: string;
  name: string;
  kind: "email" | "chat";
  needs_channel?: boolean;
  label?: string;
  help?: string;
  placeholder?: string;
}

export interface ReachView extends ReachSettings {
  available: boolean;
  candidates: ReachCandidate[];
}

export interface ReadyRoutine {
  coverage?: number;
  suggested?: Routine;
  details?: OwnTaskLookStep["details"];
  checks?: string[];
  key: string;
  name: string;
  description: string;
  /** When it starts, such as "every day at 08:00". */
  when: string;
  inputs?: RoutineInput[];
  available: boolean;
  needs?: string;
  on: boolean;
  id?: string;
  task?: string;
}

export interface WatchInfo {
  ref: string;
  system?: string;
  title: string;
  topic?: string;
  change?: boolean;
  /** A routine can also tell when what it finds is over. */
  lasts?: boolean;
}

/** CopySource names what a copy without names is made of. */
export interface CopySource {
  person?: string;
  thing?: string;
  find?: { q: string; kinds?: string[]; systems?: string[]; people?: string[] };
  list?: string;
  /** report is the plan a report's page was made from. */
  report?: string;
  /** review is an access review, and access the table of who has access. */
  review?: string;
  access?: { filter?: string; text?: string; systems?: string[]; outside?: boolean };
  check_up?: string;
}

/** CheckUpSummary is a check-up in a list: of a system, or of a website by its address. */
export interface CheckUpSummary {
  id: string;
  system?: string;
  address?: string;
  website: boolean;
  made: string;
  routine?: boolean;
  fix_now: number;
  worth_doing: number;
  fine: number;
  words: string;
  /** What changed since the check-up before, such as "2 fixed, 1 new". */
  change?: string;
}

export interface CheckUpStarted {
  id: string;
}

export interface CheckUpItem {
  title: string;
  url?: string;
  found_on?: string;
  status?: number;
}

export interface CheckUpFinding {
  key: string;
  site?: string;
  title: string;
  means?: string;
  do?: string;
  who?: string;
  items: CheckUpItem[];
  /** How many items there are; items holds the first ones. */
  count: number;
  new?: boolean;
}

export interface CheckUpGroup {
  key: "fix_now" | "worth_doing" | "fine";
  title: string;
  findings: CheckUpFinding[];
}

export interface CheckUpView extends CheckUpSummary {
  state: "running" | "done" | "failed";
  problem?: string;
  /** The technical text behind it, when there is one. */
  detail?: string;
  groups: CheckUpGroup[];
  fixed: string[];
  skipped: string[];
  pages?: number;
  earlier: CheckUpSummary[];
}

/** ReviewSummary is an access review in the list. */
export interface ReviewSummary {
  id: string;
  made: string;
  filter?: string;
  systems: string[];
  main?: string;
  routine?: boolean;
  people: number;
  accounts: number;
  keep: number;
  remove: number;
  finished?: string;
  by?: string;
}
export type Mark = "keep" | "remove";
export interface ReviewRow {
  id: string;
  name: string;
  email?: string;
  words?: string;
  cells: (AccessCell & { mark?: Mark })[];
}
export interface ReviewPerson {
  id: string;
  name: string;
  email?: string;
  systems: string[];
  /** The accounts to take away, one in each system. Someone with two in one system is there twice. */
  accounts: string[];
}
/** ReviewView is a page of a review; rounds, by_hand and taken say what is left once it is finished. */
export interface ReviewView extends ReviewSummary {
  whole: boolean;
  not_said: { system: string; count: number; of: number }[];
  rows: ReviewRow[];
  total: number;
  /** The first rounds of rounds_total, and a page of the hand_total accounts to remove by hand. */
  rounds: ReviewPerson[][];
  rounds_total: number;
  hand_total: number;
  hand_left: number;
  by_hand: { account: string; system: string; name: string; login?: string; done: boolean }[];
  taken: number;
}

/** CopyCount is how many details of one kind a copy replaces, in words. */
export interface CopyCount {
  kind: string;
  count: number;
  words: string;
}

export interface CopyTable {
  title?: string;
  columns: string[];
  rows: string[][];
}

export interface CopyPreview {
  title: string;
  replaced: CopyCount[];
  left_out: string[];
  kept: string[];
  sample: CopyTable;
}

/** CopyFile is a file to save, its bytes as base64. */
export interface CopyFile {
  copy?: string;
  name: string;
  type: string;
  data: string;
}

export interface CopySummary {
  id: string;
  title: string;
  kind: "page" | "list" | "text";
  format?: string;
  made: string;
  replaced: CopyCount[];
}

export interface SafeText {
  copy: string;
  text: string;
  replaced: CopyCount[];
}

/** The owner's own words, which every copy replaces. */
export interface OwnWords {
  words: string[];
  clients: number;
}

/** The shortcuts that copy safely from any app, and what came of asking the computer for them. */
export interface ShortcutsView {
  on: boolean;
  safe: string;
  back: string;
  state: "" | "on" | "taken" | "refused" | "unsupported";
  /** The keys as the desktop says them, where it chooses them itself. */
  shown_safe?: string;
  shown_back?: string;
}

export interface NamesBack {
  copy: string;
  text: string;
  filled: number;
  unknown: string[];
}

export interface CopyOpened {
  copy: string;
  title: string;
  sections: CopyTable[];
  filled: number;
  unknown: string[];
  file?: CopyFile;
}

/** AIUsage is the jobs incentru did without AI, and an estimate of the tokens an AI tool would have used for them. */
export interface AIUsage {
  days: number;
  /** Task runs a person started. */
  tasks: number;
  /** Routines' runs, each routine at most once a day. */
  routines: number;
  tokens: number;
  per_job: number;
}

/** Doing is what incentru is doing on the machine shown, what it did lately and what comes next. */
export interface Doing {
  revision: string;
  now: Work[] | null;
  just: Ended[] | null;
  next: Due[] | null;
  /** When the list read longest ago was read, once all of them have been. */
  read?: string;
}

/** Work is one thing under way. what and step are finished sentences. */
export interface Work {
  id: string;
  kind: string;
  system?: string;
  what: string;
  step?: string;
  who: string;
  asked_by: "you" | "task" | "tool" | "incentru";
  since: string;
  count: number;
  /** Of how many, when that is known. */
  total?: number;
  /** What count is of, when that has a name. */
  of?: "person" | "group" | "thing" | "row" | "step";
  stoppable: boolean;
}

export interface Ended {
  what: string;
  when: string;
  state: "finished" | "refused" | "waiting" | "failed";
  outcome: string;
  took_ms?: number;
}

export interface Due {
  what: string;
  when?: string;
}
