// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Markdown: the text of an AI message as headings, paragraphs, lists, quotes, tables, code and
// links, read into a tree of blocks and inline parts. A component draws the tree, so nothing in a
// message can run in the page.

export type Inline =
  | { k: "text"; text: string }
  | { k: "code"; text: string }
  | { k: "strong" | "em" | "del"; kids: Inline[] }
  | { k: "link"; href: string; kids: Inline[] };

export interface Item {
  /** Set on a task list item: whether it is ticked. */
  checked?: boolean;
  /** A simple item is a run of inline parts; a longer one holds blocks. */
  inline?: Inline[];
  blocks?: Block[];
}

export type Block =
  | { k: "p"; kids: Inline[] }
  | { k: "h"; level: number; kids: Inline[] }
  | { k: "hr" }
  | { k: "quote"; kids: Block[] }
  | { k: "code"; lang: string; text: string }
  | { k: "table"; align: string[]; head: Inline[][]; rows: Inline[][][] }
  | { k: "list"; ordered: boolean; start: number | null; items: Item[] };

const FENCE = /^ {0,3}(`{3,}|~{3,})\s*([\w+#.-]*)\s*$/;
const HEADING = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
const RULE = /^ {0,3}(?:(?:\*\s*){3,}|(?:-\s*){3,}|(?:_\s*){3,})$/;
const QUOTE = /^ {0,3}>\s?(.*)$/;
const ITEM = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
const DELIM = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;
const LINK_OK = /^(?:https?:|mailto:)/i;

const INLINE = new RegExp(
  [
    "`([^`]+)`", // 1 code
    "\\*\\*(?=\\S)([\\s\\S]+?)\\*\\*", // 2 bold
    "__(?=\\S)([\\s\\S]+?)__", // 3 bold
    "~~(?=\\S)([\\s\\S]+?)~~", // 4 struck
    '\\[([^\\]\\n]+)\\]\\(([^)\\s]+)(?:\\s+"[^"]*")?\\)', // 5, 6 link
    "(?<![\\w*])\\*(?=[^\\s*])([^*\\n]+?)\\*(?![\\w*])", // 7 italic
    "(?<![\\w_])_(?=[^\\s_])([^_\\n]+?)_(?![\\w_])", // 8 italic
    "<(https?:\\/\\/[^>\\s]+)>", // 9 autolink
    "(https?:\\/\\/[^\\s<]*[^\\s<.,:;\"')\\]])", // 10 bare address
  ].join("|"),
);

const unescape = (s: string) => s.replace(/\\([\\`*_{}()#+\-.!~|>])/g, "$1");

/** link keeps only addresses that open a page or a mail; anything else stays as its words. */
function link(href: string, kids: Inline[]): Inline[] {
  return LINK_OK.test(href) ? [{ k: "link", href, kids }] : kids;
}

/** inline turns one run of text into parts: code, links, bold, italic and struck text. */
export function inline(text: string): Inline[] {
  const out: Inline[] = [];
  let rest = String(text);
  while (rest) {
    const m = INLINE.exec(rest);
    if (!m) {
      out.push({ k: "text", text: unescape(rest) });
      break;
    }
    if (m.index) out.push({ k: "text", text: unescape(rest.slice(0, m.index)) });
    if (m[1] !== undefined) out.push({ k: "code", text: m[1] });
    else if (m[2] !== undefined || m[3] !== undefined) out.push({ k: "strong", kids: inline((m[2] ?? m[3])!) });
    else if (m[4] !== undefined) out.push({ k: "del", kids: inline(m[4]) });
    else if (m[5] !== undefined) out.push(...link(m[6]!, inline(m[5])));
    else if (m[7] !== undefined || m[8] !== undefined) out.push({ k: "em", kids: inline((m[7] ?? m[8])!) });
    else if (m[9] !== undefined) out.push(...link(m[9], [{ k: "text", text: m[9] }]));
    else if (m[10] !== undefined) out.push(...link(m[10], [{ k: "text", text: m[10] }]));
    rest = rest.slice(m.index + m[0].length);
  }
  return out;
}

function cells(line: string): string[] {
  let s = line.trim();
  if (s.startsWith("|")) s = s.slice(1);
  if (s.endsWith("|") && !s.endsWith("\\|")) s = s.slice(0, -1);
  return s.split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
}

const startsBlock = (line: string, next?: string) =>
  FENCE.test(line) || HEADING.test(line) || RULE.test(line) || QUOTE.test(line) || ITEM.test(line) || (line.includes("|") && next !== undefined && DELIM.test(next));

/** list reads the items of the list that starts at line i, nested lists included. */
function list(lines: string[], start: number): { node: Block; i: number } {
  let i = start;
  const first = ITEM.exec(lines[i]!)!;
  const indent = first[1]!.length;
  const ordered = /\d/.test(first[2]!);
  const items: string[][] = [];
  let loose = false;
  while (i < lines.length) {
    const m = ITEM.exec(lines[i]!);
    if (!m || m[1]!.length !== indent || /\d/.test(m[2]!) !== ordered) break;
    const body = [m[3]!];
    const inner = indent + m[2]!.length + 1;
    i++;
    while (i < lines.length) {
      const l = lines[i]!;
      if (!l.trim()) {
        const n = lines.slice(i + 1).find((x) => x.trim());
        if (n === undefined) {
          i = lines.length;
          break;
        }
        const nm = ITEM.exec(n);
        const lead = n.length - n.trimStart().length;
        if (lead >= inner || (nm && nm[1]!.length === indent)) {
          if (lead < inner) loose = true;
          body.push("");
          i++;
          continue;
        }
        break;
      }
      const lead = l.length - l.trimStart().length;
      const im = ITEM.exec(l);
      if (im && im[1]!.length <= indent) break;
      if (lead < inner && startsBlock(l) && !im) break;
      body.push(lead >= inner ? l.slice(inner) : l.trimStart());
      i++;
    }
    while (body.length && !body[body.length - 1]!.trim()) body.pop();
    items.push(body);
  }
  const n = ordered ? parseInt(first[2]!, 10) : null;
  const out: Item[] = items.map((body) => {
    const item: Item = {};
    const task = /^\[([ xX])\]\s+/.exec(body[0]!);
    if (task) {
      item.checked = task[1] !== " ";
      body[0] = body[0]!.slice(task[0].length);
    }
    const simple = !loose && !body.some((x, k) => k > 0 && (ITEM.test(x) || !x.trim() || startsBlock(x)));
    if (simple) item.inline = inline(body.join("\n"));
    else item.blocks = blocks(body);
    return item;
  });
  return { node: { k: "list", ordered, start: n, items: out }, i };
}

function blocks(lines: string[]): Block[] {
  const out: Block[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i]!;
    if (!line.trim()) {
      i++;
      continue;
    }
    let m = FENCE.exec(line);
    if (m) {
      const close = new RegExp("^ {0,3}" + m[1]![0] + "{" + m[1]!.length + ",}\\s*$");
      const body: string[] = [];
      i++;
      while (i < lines.length && !close.test(lines[i]!)) body.push(lines[i++]!);
      i++;
      out.push({ k: "code", lang: m[2] || "", text: body.join("\n") });
      continue;
    }
    m = HEADING.exec(line);
    if (m) {
      out.push({ k: "h", level: m[1]!.length, kids: inline(m[2]!) });
      i++;
      continue;
    }
    if (RULE.test(line)) {
      out.push({ k: "hr" });
      i++;
      continue;
    }
    if (QUOTE.test(line)) {
      const body: string[] = [];
      while (i < lines.length && lines[i]!.trim() && QUOTE.test(lines[i]!)) body.push(QUOTE.exec(lines[i++]!)![1]!);
      out.push({ k: "quote", kids: blocks(body) });
      continue;
    }
    if (line.includes("|") && i + 1 < lines.length && DELIM.test(lines[i + 1]!)) {
      const head = cells(line);
      const align = cells(lines[i + 1]!).map((c) => (c.startsWith(":") && c.endsWith(":") ? "center" : c.endsWith(":") ? "right" : ""));
      const rows: Inline[][][] = [];
      i += 2;
      while (i < lines.length && lines[i]!.trim() && lines[i]!.includes("|")) {
        const cs = cells(lines[i++]!);
        rows.push(head.map((_, c) => inline(cs[c] || "")));
      }
      out.push({ k: "table", align, head: head.map(inline), rows });
      continue;
    }
    if (ITEM.test(line)) {
      const r = list(lines, i);
      out.push(r.node);
      i = r.i;
      continue;
    }
    const para = [line];
    i++;
    while (i < lines.length && lines[i]!.trim() && !startsBlock(lines[i]!, lines[i + 1])) para.push(lines[i++]!);
    out.push({ k: "p", kids: inline(para.map((l) => l.replace(/^ {1,3}/, "")).join("\n")) });
  }
  return out;
}

/** markdown reads a Markdown text into blocks. */
export const markdown = (text: string | undefined): Block[] => blocks(String(text || "").replace(/\r\n?/g, "\n").split("\n"));
