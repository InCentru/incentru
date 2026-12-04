/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// Markdown: the text of an AI message as headings, paragraphs, lists, quotes, tables, code and
// links, built as DOM nodes (never as HTML text), so nothing in a message can run in the page.
// The caller decides how plain text reads (to fill in placeholders) and how code reads.
(function () {
  "use strict";
  const { el, copyButton } = window.App;

  const FENCE = /^ {0,3}(`{3,}|~{3,})\s*([\w+#.-]*)\s*$/;
  const HEADING = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
  const RULE = /^ {0,3}(?:(?:\*\s*){3,}|(?:-\s*){3,}|(?:_\s*){3,})$/;
  const QUOTE = /^ {0,3}>\s?(.*)$/;
  const ITEM = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
  const DELIM = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;
  const LINK_OK = /^(?:https?:|mailto:)/i;

  // inline turns one run of text into nodes: code, links, bold, italic and struck text.
  const INLINE = new RegExp([
    "`([^`]+)`",                                        // 1 code
    "\\*\\*(?=\\S)([\\s\\S]+?)\\*\\*",                  // 2 bold
    "__(?=\\S)([\\s\\S]+?)__",                          // 3 bold
    "~~(?=\\S)([\\s\\S]+?)~~",                          // 4 struck
    "\\[([^\\]\\n]+)\\]\\(([^)\\s]+)(?:\\s+\"[^\"]*\")?\\)", // 5, 6 link
    "(?<![\\w*])\\*(?=[^\\s*])([^*\\n]+?)\\*(?![\\w*])", // 7 italic
    "(?<![\\w_])_(?=[^\\s_])([^_\\n]+?)_(?![\\w_])",     // 8 italic
    "<(https?:\\/\\/[^>\\s]+)>",                        // 9 autolink
    "(https?:\\/\\/[^\\s<]*[^\\s<.,:;\"')\\]])",        // 10 bare address
  ].join("|"));

  function link(href, kids) {
    if (!LINK_OK.test(href)) return kids;
    return el("a", { class: "md-a", href, target: "_blank", rel: "noopener noreferrer" }, kids);
  }

  function inline(o, text) {
    const out = [];
    let rest = String(text);
    while (rest) {
      const m = INLINE.exec(rest);
      if (!m) { out.push(o.text(unescape(rest))); break; }
      if (m.index) out.push(o.text(unescape(rest.slice(0, m.index))));
      if (m[1] !== undefined) out.push(el("code", { class: "md-code" }, o.code(m[1])));
      else if (m[2] !== undefined || m[3] !== undefined) out.push(el("strong", {}, inline(o, m[2] !== undefined ? m[2] : m[3])));
      else if (m[4] !== undefined) out.push(el("s", {}, inline(o, m[4])));
      else if (m[5] !== undefined) out.push(link(o.code(m[6]), inline(o, m[5])));
      else if (m[7] !== undefined || m[8] !== undefined) out.push(el("em", {}, inline(o, m[7] !== undefined ? m[7] : m[8])));
      else if (m[9] !== undefined) out.push(link(m[9], m[9]));
      else if (m[10] !== undefined) out.push(link(m[10], m[10]));
      rest = rest.slice(m.index + m[0].length);
    }
    return out;
  }

  function unescape(s) {
    return s.replace(/\\([\\`*_{}()#+\-.!~|>])/g, "$1");
  }

  function cells(line) {
    let t = line.trim();
    if (t.startsWith("|")) t = t.slice(1);
    if (t.endsWith("|") && !t.endsWith("\\|")) t = t.slice(0, -1);
    return t.split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
  }

  function table(o, head, delim, rows) {
    const align = cells(delim).map((c) => (c.startsWith(":") && c.endsWith(":") ? "md-c" : c.endsWith(":") ? "md-r" : ""));
    const th = cells(head);
    return el("div", { class: "md-table" }, el("table", {},
      el("thead", {}, el("tr", {}, th.map((c, i) => el("th", { class: align[i] || null }, inline(o, c))))),
      el("tbody", {}, rows.map((r) => {
        const cs = cells(r);
        return el("tr", {}, th.map((_, i) => el("td", { class: align[i] || null }, inline(o, cs[i] || ""))));
      }))));
  }

  function codeBlock(o, lang, lines) {
    const text = o.code(lines.join("\n"));
    const pre = el("pre", {}, el("code", {}, text));
    return el("div", { class: "md-pre" },
      el("div", { class: "md-pre-top" }, el("span", {}, lang || "text"), copyButton(text, { cls: "sm quiet", node: pre })),
      pre);
  }

  const startsBlock = (line, next) => FENCE.test(line) || HEADING.test(line) || RULE.test(line) || QUOTE.test(line) ||
    ITEM.test(line) || (line.includes("|") && next !== undefined && DELIM.test(next));

  // list reads the items of one list starting at line i, nested lists included.
  function list(o, lines, i) {
    const first = ITEM.exec(lines[i]);
    const indent = first[1].length;
    const ordered = /\d/.test(first[2]);
    const items = [];
    let loose = false;
    while (i < lines.length) {
      const m = ITEM.exec(lines[i]);
      if (!m || m[1].length !== indent || /\d/.test(m[2]) !== ordered) break;
      const body = [m[3]];
      const inner = indent + m[2].length + 1;
      i++;
      while (i < lines.length) {
        const l = lines[i];
        if (!l.trim()) {
          const n = lines.slice(i + 1).find((x) => x.trim());
          if (n === undefined) { i = lines.length; break; }
          const nm = ITEM.exec(n);
          const lead = n.length - n.trimStart().length;
          if (lead >= inner || (nm && nm[1].length === indent)) {
            if (lead < inner) loose = true;
            body.push("");
            i++;
            continue;
          }
          break;
        }
        const lead = l.length - l.trimStart().length;
        const im = ITEM.exec(l);
        if (im && im[1].length <= indent) break;
        if (lead < inner && (startsBlock(l) && !im)) break;
        body.push(lead >= inner ? l.slice(inner) : l.trimStart());
        i++;
      }
      while (body.length && !body[body.length - 1].trim()) body.pop();
      items.push(body);
    }
    const start = ordered ? parseInt(first[2], 10) : null;
    const node = el(ordered ? "ol" : "ul", { class: "md-list", start: ordered && start !== 1 ? String(start) : null },
      items.map((body) => {
        let task = null;
        const t = /^\[([ xX])\]\s+/.exec(body[0]);
        if (t) {
          task = el("input", { type: "checkbox", checked: t[1] !== " ", disabled: true, class: "md-task" });
          body[0] = body[0].slice(t[0].length);
        }
        const simple = !loose && !body.some((x, k) => k > 0 && (ITEM.test(x) || !x.trim() || startsBlock(x)));
        return el("li", { class: task ? "md-li-task" : null }, task,
          simple ? inline(o, body.join("\n")) : blocks(o, body));
      }));
    return { node, i };
  }

  // blocks reads lines into block nodes.
  function blocks(o, lines) {
    const out = [];
    let i = 0;
    while (i < lines.length) {
      const line = lines[i];
      if (!line.trim()) { i++; continue; }
      let m = FENCE.exec(line);
      if (m) {
        const close = new RegExp("^ {0,3}" + m[1][0] + "{" + m[1].length + ",}\\s*$");
        const body = [];
        i++;
        while (i < lines.length && !close.test(lines[i])) body.push(lines[i++]);
        i++;
        out.push(codeBlock(o, m[2], body));
        continue;
      }
      m = HEADING.exec(line);
      if (m) {
        const level = m[1].length;
        out.push(el("h" + Math.min(level + 2, 6), { class: "md-h md-h" + level }, inline(o, m[2])));
        i++;
        continue;
      }
      if (RULE.test(line)) { out.push(el("hr", { class: "md-hr" })); i++; continue; }
      if (QUOTE.test(line)) {
        const body = [];
        while (i < lines.length && lines[i].trim() && QUOTE.test(lines[i])) body.push(QUOTE.exec(lines[i++])[1]);
        out.push(el("blockquote", { class: "md-quote" }, blocks(o, body)));
        continue;
      }
      if (line.includes("|") && i + 1 < lines.length && DELIM.test(lines[i + 1])) {
        const head = line, delim = lines[i + 1];
        const rows = [];
        i += 2;
        while (i < lines.length && lines[i].trim() && lines[i].includes("|")) rows.push(lines[i++]);
        out.push(table(o, head, delim, rows));
        continue;
      }
      if (ITEM.test(line)) {
        const r = list(o, lines, i);
        out.push(r.node);
        i = r.i;
        continue;
      }
      const para = [line];
      i++;
      while (i < lines.length && lines[i].trim() && !startsBlock(lines[i], lines[i + 1])) para.push(lines[i++]);
      out.push(el("p", { class: "md-p" }, inline(o, para.map((l) => l.replace(/^ {1,3}/, "")).join("\n"))));
    }
    return out;
  }

  // render returns the nodes of a Markdown text. opts.text(str) makes nodes of plain text (by
  // default the text itself); opts.code(str) is how code reads (by default as written).
  function render(text, opts) {
    const o = Object.assign({ text: (s) => s, code: (s) => s }, opts || {});
    return el("div", { class: "md" }, blocks(o, String(text || "").replace(/\r\n?/g, "\n").split("\n")));
  }

  window.Markdown = { render };
})();
