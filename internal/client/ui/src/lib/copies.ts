// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Copies without names: files to save, files to read, and the stand-ins in a text.

import type { CopyFile } from "./types";

/** fromBase64 is the bytes base64 writes. */
export function fromBase64(data: string): Uint8Array<ArrayBuffer> {
  const bin = atob(data);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

/** toBase64 writes bytes as base64. */
export function toBase64(bytes: Uint8Array): string {
  let bin = "";
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
}

/** saveFile saves a file the Client made: the browser, or the app window, puts it in Downloads. */
export function saveFile(f: CopyFile): void {
  saveText(f.name, fromBase64(f.data), f.type);
}

/** saveText saves a file with the content. */
export function saveText(name: string, content: BlobPart, type: string): void {
  const url = URL.createObjectURL(new Blob([content], { type }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60000);
}

/** readFile reads a file the person chose, as base64. */
export async function readFile(file: File): Promise<string> {
  return toBase64(new Uint8Array(await file.arrayBuffer()));
}

/** Part is a piece of a text: a stand-in such as "[name 1]", or the words between them. */
export interface Part {
  text: string;
  standIn: boolean;
}

const STAND_IN = /\\?\[\s*(?:email|phone|name|group|id|value|text)\s*\d+(?:\s*part\s*\d+)?\s*\\?\]|\[left out\]/gi;

/** splitStandIns splits a text at its stand-ins, to show them apart. */
export function splitStandIns(text: string): Part[] {
  const out: Part[] = [];
  let last = 0;
  for (const m of text.matchAll(STAND_IN)) {
    if (m.index > last) out.push({ text: text.slice(last, m.index), standIn: false });
    out.push({ text: m[0], standIn: true });
    last = m.index + m[0].length;
  }
  if (last < text.length) out.push({ text: text.slice(last), standIn: false });
  return out;
}

/** copyText puts text on the clipboard, also where the clipboard API is refused. */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const area = document.createElement("textarea");
    area.value = text;
    area.setAttribute("readonly", "");
    area.style.position = "fixed";
    area.style.opacity = "0";
    document.body.appendChild(area);
    area.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } catch {
      ok = false;
    }
    area.remove();
    return ok;
  }
}
