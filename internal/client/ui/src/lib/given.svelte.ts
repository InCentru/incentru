// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The files AI tools on this computer can work with.

import { api, getHere } from "./api";
import { readFile } from "./copies";
import { t } from "./i18n";

export interface GivenColumn {
  name: string;
  kind: string;
  empty: number;
  different: number;
  shown: boolean;
}
export interface GivenSheet {
  name: string;
  rows: number;
  no_header?: boolean;
  columns: GivenColumn[];
}
export interface GivenFile {
  id: string;
  name: string;
  rows: number;
  expires: string;
  by_ai?: boolean;
  placed?: boolean;
  sheets: GivenSheet[];
  systems: string[];
}
interface View {
  files: GivenFile[];
  systems: string[];
}

export const LARGEST = 20 << 20;
export const FORMATS = ".csv,.tsv,.xlsx,.xlsm,.json,.jsonl,.txt";

/** isList says a file dropped on the app is a list AI tools can work with, by its name. */
export const isList = (name: string): boolean => /\.(csv|tsv|xlsx|xlsm|json|jsonl|txt)$/i.test(name);

export const given = $state<{ now: View | null; open: string }>({ now: null, open: "" });

// The files given while the window is open, by id: how their first row counts can still be changed.
const chosen = new Map<string, File>();
/** canReread says the file was given in this window, so it can be read again. */
export const canReread = (id: string): boolean => chosen.has(id);

export async function loadFiles(): Promise<void> {
  given.now = await getHere<View>("/api/files");
}

/** giveFile lets AI tools work with a file. again is the id of the same file, to read it another way. */
export async function giveFile(file: File, noHeader = false, again = ""): Promise<GivenFile> {
  if (file.size > LARGEST) throw new Error(t("Choose a file no larger than 20 MB."));
  const f = await api<GivenFile>("POST", "/api/files", { name: file.name, data: await readFile(file), no_header: noHeader, again }, true);
  chosen.delete(again);
  chosen.set(f.id, file);
  given.open = f.id;
  await loadFiles();
  return f;
}

export async function reread(id: string, noHeader: boolean): Promise<void> {
  const file = chosen.get(id);
  if (file) await giveFile(file, noHeader, id);
}

/** change asks for a change of a file and shows the file as it is then. */
export async function change(id: string, what: "column" | "flow", ask: object): Promise<GivenFile> {
  const f = await api<GivenFile>("POST", `/api/files/${encodeURIComponent(id)}/${what}`, ask, true);
  const at = given.now?.files.findIndex((x) => x.id === id) ?? -1;
  if (at >= 0) given.now!.files[at] = f;
  return f;
}

export async function removeFile(id: string): Promise<void> {
  await api("DELETE", "/api/files/" + encodeURIComponent(id), {}, true);
  chosen.delete(id);
  await loadFiles();
}
