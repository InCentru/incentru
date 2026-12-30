<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts" module>
  let forms = 0;
</script>

<script lang="ts">
  import { fullAddress } from "../lib/address";
  import { tick, untrack, type Snippet } from "svelte";
  import { ApiError, get } from "../lib/api";
  import { t, tx } from "../lib/i18n";
  import { addressIn } from "../lib/script";
  import { readBlock } from "../lib/setupblock";
  import { canSignIn, makesPassword, openWindow, signIn, Stopped } from "../lib/signin";
  import type { ConnectionDetail, ConnectorInfo, Field } from "../lib/systemtypes";
  import { names } from "../lib/when";
  import Button from "./Button.svelte";
  import SignInWait from "./SignInWait.svelte";
  import Switch from "./Switch.svelte";

  /** The settings of one system, built from what its integration declares: simple fields first, advanced ones folded away, secrets only ever written, and sign-in through the system's own page where it offers one. Adding and editing use the same form. */
  let { connector, mode, detail, given = {}, lines, disabled = false, name = "", byHand = $bindable(false), signing = $bindable(false), short = $bindable(false), moreOpen = $bindable(false), connect, more, onchange }: {
    connector: ConnectorInfo;
    mode: "new" | "edit";
    detail?: ConnectionDetail;
    /** Settings a new system starts with. */
    given?: Record<string, unknown>;
    lines?: Record<string, number>;
    disabled?: boolean;
    name?: string;
    /** Whether the person types the sign-in details of a system that also has a sign-in button. */
    byHand?: boolean;
    /** Whether the form waits for the person to sign in on the system's page. */
    signing?: boolean;
    /** Whether the form asks only for the user name and the password: a script said where the system is. */
    short?: boolean;
    /** Whether the settings behind "More settings" show. */
    moreOpen?: boolean;
    /** The button beside the short form's two fields. */
    connect?: Snippet;
    /** What else stands behind "More settings". */
    more?: Snippet;
    onchange?: () => void;
  } = $props();

  type Draft = { set: Record<string, unknown>; secrets: Record<string, string>; unset: string[]; sign_in?: string };
  type Row = Field & { undeclared?: boolean };

  const NUMERIC = new Set(["integer", "number"]);
  const MULTILINE = new Set(["text", "json", "list"]);
  const prefix = "sf" + ++forms + "-";

  // The form is built once for the system it opens with.
  const edit = untrack(() => mode === "edit");
  const config: Record<string, unknown> = untrack(() => detail?.config ?? {});
  const isSet = new Map(untrack(() => detail?.fields ?? []).map((f) => [f.name, f.set]));
  const signInFields = new Set(untrack(() => (connector.sign_in ? (connector.sign_in_fields ?? []) : [])));

  // The connector's fields and, when editing, any setting it does not declare, as an advanced text field.
  const rows: Row[] = (() => {
    const list: Row[] = [...connector.fields];
    if (edit) {
      const declared = new Set(list.map((f) => f.name));
      for (const k of Object.keys(config)) {
        if (!declared.has(k)) list.push({ name: k, type: "", group: "advanced", required: false, secret: false, undeclared: true });
      }
    }
    return list;
  })();
  const simple = rows.filter((f) => f.group !== "advanced");
  const advanced = rows.filter((f) => f.group === "advanced");

  const showPlain = (v: unknown): string => (typeof v === "string" ? v : JSON.stringify(v));
  const parsePlain = (text: string): unknown => {
    try {
      const v = JSON.parse(text.trim());
      if (v !== null && typeof v !== "string") return v;
    } catch {
      /* plain text */
    }
    return text;
  };
  const humanize = (n: string): string => {
    const s = n.replace(/[_-]+/g, " ").trim();
    return s.charAt(0).toUpperCase() + s.slice(1);
  };
  const has = (k: string) => Object.prototype.hasOwnProperty.call(config, k);
  const none = (v: unknown) => v === undefined || v === null;

  /** addressProblem says what is wrong with a web address, or "" when it is one. */
  function addressProblem(v: string): string {
    const bad = t("Enter the site’s address, such as www.example.org.");
    if (/\s/.test(v)) return bad;
    try {
      const u = new URL(v);
      if ((u.protocol === "http:" || u.protocol === "https:") && /^(\[[0-9a-f:.]+\]|[^%]+)$/i.test(u.hostname)) return "";
    } catch {
      /* not an address */
    }
    return bad;
  }

  function initial(f: Row): string | boolean {
    const type = f.type || "";
    const cur = has(f.name) ? config[f.name] : undefined;
    if (type === "boolean") return has(f.name) ? cur === true : f.default === true;
    if (MULTILINE.has(type)) {
      if (!has(f.name)) return "";
      if (type === "list" && Array.isArray(cur)) return cur.join("\n");
      return type === "json" ? JSON.stringify(cur, null, 2) : showPlain(cur);
    }
    if (has(f.name)) return type === "select" ? String(cur) : showPlain(cur);
    if (!edit && typeof given[f.name] === "string") return given[f.name] as string;
    // A new system starts with the field's default filled in.
    return !edit && !none(f.default) && type !== "select" ? showPlain(f.default) : "";
  }

  const vals: Record<string, string | boolean> = $state({});
  const secretVals: Record<string, string> = $state({});
  const replacing: Record<string, boolean> = $state({});
  const errs: Record<string, string> = $state({});
  const touched: Record<string, boolean> = {};
  const start: Record<string, string | boolean> = {};
  for (const f of rows) {
    if (f.secret) {
      secretVals[f.name] = untrack(() => !edit && lines?.[f.name] ? String(given[f.name] || "") : "");
      replacing[f.name] = !(edit && isSet.get(f.name));
    } else {
      vals[f.name] = initial(f);
      start[f.name] = initial(f);
    }
  }

  // A script that says where the system is leaves only its sign-in to ask for, and any other
  // setting the system can't do without.
  const LOGINS = ["bind_dn", "username", "user", "login"];
  const pair = untrack(() => {
    const secrets = simple.filter((f) => f.secret);
    const login = simple.find((f) => LOGINS.includes(f.name) && !f.secret);
    return !edit && connect && lines && addressIn(given) && !connector.sign_in && login && secrets.length === 1 ? [login, secrets[0]] : [];
  });
  const missing = pair.length ? rows.filter((f) => !pair.includes(f) && f.required && !hasValue(f)) : [];
  const rest = pair.length ? rows.filter((f) => !pair.includes(f) && !missing.includes(f)) : [];
  untrack(() => (short = pair.length > 0));

  /** unfold shows the settings folded away when f is one of them. */
  function unfold(f: Row) {
    if (rest.includes(f)) moreOpen = true;
    else if (f.group === "advanced") advOpen = true;
  }

  /** origin says where the sign-in came from and where it goes. */
  const origin = (() => {
    const from = pair.map((f) => (given[f.name] ? lines?.[f.name] : 0) || 0);
    if (from[0] && from[0] === from[1]) return t("Both were in the script, on line {line}. incentru locks them away.", { line: from[0] });
    if (from[0] && from[1]) return t("Both were in the script, on lines {a} and {b}. incentru locks them away.", { a: Math.min(...from), b: Math.max(...from) });
    return t("incentru keeps the sign-in encrypted on this computer and never sends it anywhere else.");
  })();

  let advOpen = $state(edit && advanced.some((f) => hasValue(f)));
  let signedIn = $state("");
  let showKey = $state(edit || untrack(() => byHand));
  let busy = $state(false);
  let problem = $state("");
  let problemDetail = $state("");
  let waiting = $state.raw<AbortController | null>(null);

  const panel = $derived(!!connector.sign_in && signInFields.size > 0 && !disabled);
  const local = untrack(() => canSignIn(connector));
  const password = untrack(() => makesPassword(connector));
  const firstSignIn = rows.find((f) => signInFields.has(f.name))?.name;
  const hidden = (f: Row) => panel && local && signInFields.has(f.name) && (!!signedIn || !showKey);

  function hasValue(f: Row): boolean {
    if (f.secret) return !!isSet.get(f.name) || secretVals[f.name] !== "";
    return f.type === "boolean" ? vals[f.name] !== (f.default === true) : String(vals[f.name]).trim() !== "";
  }

  function isDirty(f: Row): boolean {
    return f.secret ? secretVals[f.name] !== "" : vals[f.name] !== start[f.name];
  }

  /** value is the setting as it is saved; undefined when it is empty. */
  function value(f: Row): unknown {
    if (f.secret) return secretVals[f.name] !== "" ? secretVals[f.name] : undefined;
    const type = f.type || "";
    const raw = vals[f.name];
    if (type === "boolean") return raw === true;
    const v = String(raw);
    if (v.trim() === "") return undefined;
    if (NUMERIC.has(type)) return Number(v);
    if (type === "list") return v.split("\n").map((s) => s.trim()).filter(Boolean);
    if (type === "json") return JSON.parse(v);
    if (type === "select") return (f.options ?? []).find((o) => String(o.value) === v)?.value ?? v;
    if (f.undeclared) return parsePlain(v);
    if (type === "url") return fullAddress(v);
    return type === "text" ? v : v.trim();
  }

  /** whatIsWrong says what is wrong with a field's value, or "" when it is fine. */
  function whatIsWrong(f: Row): string {
    const type = f.type || "";
    if (signedIn && signInFields.has(f.name)) return "";
    if (f.secret) {
      return f.required && !isSet.get(f.name) && secretVals[f.name] === "" ? t("Required.") : "";
    }
    if (type === "boolean") return "";
    const v = String(vals[f.name]).trim();
    if (v === "") return f.required ? t("Required.") : "";
    if (NUMERIC.has(type)) {
      const n = Number(v);
      if (!Number.isFinite(n)) return t("Enter a number.");
      if (type === "integer" && !Number.isInteger(n)) return t("Enter a whole number.");
      if (!none(f.min) && n < f.min!) return t("At least {min}.", { min: f.min! });
      if (!none(f.max) && n > f.max!) return t("At most {max}.", { max: f.max! });
    }
    if (type === "json") {
      try {
        JSON.parse(v);
      } catch (e) {
        return t("This is not valid JSON: {reason}", { reason: (e as Error).message });
      }
    }
    if (type === "url") {
      const p = addressProblem(fullAddress(v));
      if (p) return p;
    }
    if (f.pattern && !MULTILINE.has(type)) {
      try {
        if (!new RegExp(f.pattern).test(type === "url" ? fullAddress(v) : v)) {
          return f.placeholder
            ? t("This is not in the expected form, such as {example}.", { example: f.placeholder })
            : t("This is not in the expected form.");
        }
      } catch {
        /* a pattern this browser can't read is not checked here */
      }
    }
    return "";
  }

  // A field not yet filled in is called required only when the form is checked.
  function show(f: Row) {
    let p = edit && !isDirty(f) ? "" : whatIsWrong(f);
    if (p === t("Required.") && !errs[f.name]) p = "";
    errs[f.name] = p;
  }

  function changed() {
    onchange?.();
  }

  /** instead shows the fields the button would fill. */
  function instead() {
    showKey = byHand = true;
  }

  function typed(f: Row, v: string | boolean) {
    vals[f.name] = v;
    // A password a site made for incentru is of no use at another address.
    if (password && f.type === "url") signedIn = "";
    if (touched[f.name] || errs[f.name]) show(f);
    changed();
  }

  function left(f: Row) {
    if (f.type === "url" && !f.secret && String(vals[f.name]).trim() !== "") {
      const full = fullAddress(vals[f.name]);
      if (full !== vals[f.name]) {
        vals[f.name] = full;
        changed();
      }
    }
    touched[f.name] = true;
    show(f);
  }

  // What a pasted block did, shown under the field it was pasted into.
  let pasted = $state.raw<{ at: string; bad?: boolean; lines: string[] } | null>(null);

  /** pasteBlock fills in every field a setup script's block names. Any other text is pasted as usual. */
  async function pasteBlock(e: ClipboardEvent) {
    const block = disabled ? null : readBlock(e.clipboardData?.getData("text/plain") ?? "", rows.map((f) => f.name));
    if (!block) return;
    e.preventDefault();
    const id = (e.target as HTMLElement).id;
    const at = (rows.find((_, i) => prefix + i === id) ?? rows.find((f) => !hidden(f)))?.name ?? "";
    pasted = null;
    if (!block.systems.includes(connector.key)) {
      const system = names(await systemNames(block.systems));
      if (pasted) return; // another block was pasted meanwhile
      pasted = { at, bad: true, lines: [t("This block is for {system}, so nothing was filled in.", { system })] };
      return;
    }
    if (block.cut) {
      pasted = { at, bad: true, lines: [t("The end of this block is missing, so nothing was filled in. Copy it again, from its first line to its last.")] };
      return;
    }
    const filled = rows.filter((f) => block.values.has(f.name));
    if (panel && filled.some((f) => signInFields.has(f.name))) {
      waiting?.abort();
      signedIn = "";
      instead();
    }
    filled.forEach(unfold);
    for (const f of filled) fill(f, block.values.get(f.name)!);
    const lines = [filled.length ? t("Filled in from the block: {fields}.", { fields: names(filled.map(label)) }) : t("This block has nothing for this form.")];
    if (block.unknown.length) lines.push(t("Left out, because this form has no such field: {fields}.", { fields: names(block.unknown) }));
    pasted = { at, bad: !filled.length, lines };
    changed();
  }

  function fill(f: Row, v: string) {
    if (f.secret) {
      secretVals[f.name] = v;
      replacing[f.name] = true;
    } else {
      typed(f, f.type === "boolean" ? v === "true" : v);
    }
    left(f);
  }

  /** systemNames are the names of integrations by key, or the key in words for one this computer doesn't have. */
  async function systemNames(keys: string[]): Promise<string[]> {
    const all = await get<ConnectorInfo[] | null>("/api/connectors").catch(() => null);
    return keys.map((k) => all?.find((c) => c.key === k)?.name || humanize(k));
  }

  /** linkFor is the address of the system's page for a value, once the fields it needs are filled in. */
  function linkFor(f: Row): string {
    if (!f.link?.url) return "";
    let ok = true;
    const href = f.link.url.replace(/\{([^{}]*)\}/g, (_, key: string) => {
      const r = rows.find((x) => x.name === key && !x.secret);
      let v: unknown = r ? value(r) : undefined;
      if (v === undefined && r && edit && has(key)) v = config[key];
      if (none(v) || v === "") {
        ok = false;
        return "";
      }
      let s = String(v);
      if (r?.type === "url") {
        s = fullAddress(s).replace(/\/+$/, "");
        if (addressProblem(s)) ok = false;
      }
      return s;
    });
    return ok && !addressProblem(href) ? href : "";
  }

  function current(): Draft {
    const out: Draft = { set: {}, secrets: {}, unset: [] };
    if (signedIn) out.sign_in = signedIn;
    for (const f of rows) {
      if (signedIn && signInFields.has(f.name)) continue;
      let v: unknown;
      try {
        v = value(f);
      } catch {
        continue;
      }
      if (f.secret) {
        if (v !== undefined) out.secrets[f.name] = v as string;
        continue;
      }
      if (edit && !isDirty(f)) continue;
      if (!edit && f.type === "boolean" && v === (f.default === true)) continue;
      if (!edit && v !== undefined && !none(f.default) && JSON.stringify(v) === JSON.stringify(f.default)) continue;
      if (v === undefined) {
        if (edit && has(f.name)) out.unset.push(f.name);
      } else {
        out.set[f.name] = v;
      }
    }
    return out;
  }

  /** draft is what to save: in a new system every filled setting that is not its default, in an existing one only what changed, with a cleared setting in unset; sign_in is the sign-in finished in this form. */
  export function draft(): Draft {
    return current();
  }

  /** dirty says whether anything changed since the form opened. */
  export function dirty(): boolean {
    return !!signedIn || rows.some((f) => isDirty(f));
  }

  /** validate marks each field with a problem, opens the folds that hide one and focuses the first. Editing checks only the fields that changed. */
  export function validate(): boolean {
    let first = -1;
    rows.forEach((f, i) => {
      const p = edit && !isDirty(f) ? "" : whatIsWrong(f);
      errs[f.name] = p;
      if (p && first < 0) {
        first = i;
        unfold(f);
        if (signInFields.has(f.name)) instead();
      }
    });
    if (first >= 0) {
      const id = prefix + first;
      tick().then(() => document.getElementById(id)?.focus());
    }
    return first < 0;
  }

  /** signInNow signs in through the system's own page with the settings filled in so far. Pass what openWindow returned, called inside the click. It returns false when the sign-in was cancelled or failed. */
  export async function signInNow(win: Window | null): Promise<boolean> {
    busy = signing = true;
    problem = "";
    problemDetail = "";
    const stop = (waiting = new AbortController());
    try {
      signedIn = await signIn(connector.key, edit ? detail?.name || name : "", current().set, win, { signal: stop.signal });
      byHand = false;
      changed();
      return true;
    } catch (e) {
      if (e instanceof Stopped) return false;
      if (e instanceof ApiError && e.byHand) instead();
      problem = e instanceof ApiError ? e.message : String(e);
      problemDetail = e instanceof ApiError ? (e.detail ?? "") : "";
      return false;
    } finally {
      waiting = null;
      busy = signing = false;
    }
  }

  const label = (f: Row) => f.label || humanize(f.name);
  const shown = (f: Row) => (f.type === "boolean" ? undefined : f.placeholder ? String(f.placeholder) : "");
</script>

{#snippet field(f: Row)}
  {@const i = rows.indexOf(f)}
  {@const id = prefix + i}
  {@const type = f.type || ""}
  {@const href = linkFor(f)}
  {#if panel && f.name === firstSignIn}
    <div class="signin">
      {#if !local}
        <p class="note">{password ? t("Sign-in with a button only works on this computer. Type the sign-in details instead.") : t("Sign-in with a button only works on this computer. Paste an access key instead.")}</p>
      {:else if signedIn}
        <p class="kept" role="status">{t("Signed in · stored encrypted on this computer")}</p>
        <div><Button kind="quiet" disabled={busy} onclick={() => signInNow(openWindow())}>{t("Sign in again")}</Button></div>
      {:else}
        <div class="actions">
          <Button kind="primary" disabled={busy} onclick={() => signInNow(openWindow())}>{connector.sign_in}</Button>
          {#if !showKey && !waiting}
            <Button kind="quiet" disabled={busy} onclick={instead}>{password ? t("or make the password yourself") : t("or paste an access key instead")}</Button>
          {/if}
        </div>
        {#if connector.sign_in_note}<p class="note">{connector.sign_in_note}</p>{/if}
        {#if waiting}
          <SignInWait system={connector} onstop={() => { instead(); waiting?.abort(); }}
            byHand={connector.sign_in_type === "wordpress" ? t("WordPress shows an error? Make the password yourself") : t("Make the password yourself")} />
        {/if}
        {#if problem}
          <p class="err" role="alert">{problem}</p>
          {#if problemDetail}
            <details class="fold"><summary>{t("Show details")}</summary><p class="mono">{problemDetail}</p></details>
          {/if}
        {/if}
      {/if}
    </div>
  {/if}
  {#if !hidden(f)}
    <div class="field">
      <span class="head">
        <label for={id}>{label(f)}</label>
        {#if lines?.[f.name]}<span class="tag">{t("From line {n} of your script", { n: lines[f.name] })}</span>{/if}
        <span class="tag">{f.required ? t("Required") : t("optional")}</span>
      </span>

      {#if f.secret}
        {#if replacing[f.name]}
          <input
            class="in" {id} type="password" autocomplete="new-password" {disabled}
            placeholder={isSet.get(f.name) ? t("New value") : ""}
            aria-describedby={id + "-err"} aria-invalid={errs[f.name] ? "true" : undefined}
            value={secretVals[f.name]}
            oninput={(e) => { secretVals[f.name] = e.currentTarget.value; if (errs[f.name]) show(f); changed(); }}
            onblur={() => left(f)} />
          <span class="note">{t("Stored encrypted on this computer. It can’t be shown again, here or to any AI.")}</span>
          {#if isSet.get(f.name)}
            <div><Button kind="quiet" onclick={() => { secretVals[f.name] = ""; replacing[f.name] = false; errs[f.name] = ""; changed(); }}>{t("Keep the current one")}</Button></div>
          {/if}
        {:else}
          <div class="kept" id={id}>
            <span>{t("Kept encrypted on this computer")}</span>
            <Button {disabled} onclick={() => { replacing[f.name] = true; tick().then(() => document.getElementById(id)?.focus()); changed(); }}>{t("Replace")}</Button>
          </div>
          <span class="note">{t("It can’t be shown again, here or to any AI.")}</span>
        {/if}
      {:else if type === "boolean"}
        <div class="switch">
          <Switch label={label(f)} on={vals[f.name] === true} {disabled} onchange={(v) => typed(f, v)} />
          <span class="note">{f.default === true ? t("On unless turned off") : t("Off unless turned on")}</span>
        </div>
      {:else if type === "select"}
        <select class="in" {id} {disabled} value={String(vals[f.name])} aria-describedby={id + "-err"}
          aria-invalid={errs[f.name] ? "true" : undefined}
          onchange={(e) => { typed(f, e.currentTarget.value); left(f); }}>
          <option value="">{!none(f.default) ? t("Default ({value})", { value: showPlain(f.default) }) : t("Choose…")}</option>
          {#each f.options ?? [] as o}
            <option value={String(o.value)}>{o.label || String(o.value)}</option>
          {/each}
          {#if start[f.name] !== "" && !(f.options ?? []).some((o) => String(o.value) === start[f.name])}
            <!-- A saved value the integration no longer offers stays visible and selected. -->
            <option value={String(start[f.name])}>{String(start[f.name])}</option>
          {/if}
        </select>
      {:else if MULTILINE.has(type)}
        <textarea class="in area" {id} {disabled} spellcheck="false" aria-describedby={id + "-err"}
          aria-invalid={errs[f.name] ? "true" : undefined}
          placeholder={type === "list" ? t("One per line") : (f.placeholder ?? "")}
          value={String(vals[f.name])}
          oninput={(e) => typed(f, e.currentTarget.value)} onblur={() => left(f)}></textarea>
      {:else}
        <input class="in" {id} {disabled} autocomplete="off" autocapitalize="off" spellcheck="false"
          type={NUMERIC.has(type) ? "number" : "text"} inputmode={type === "url" ? "url" : undefined}
          min={NUMERIC.has(type) && !none(f.min) ? f.min : undefined}
          max={NUMERIC.has(type) && !none(f.max) ? f.max : undefined}
          step={type === "integer" ? 1 : undefined}
          placeholder={shown(f)} aria-describedby={id + "-err"}
          aria-invalid={errs[f.name] ? "true" : undefined}
          value={String(vals[f.name])}
          oninput={(e) => typed(f, e.currentTarget.value)} onblur={() => left(f)} />
      {/if}

      {#if f.help}<span class="help">{f.help}</span>{/if}
      {#if f.where}
        <details class="fold"><summary>{t("Where do I find this?")}</summary><p class="where">{f.where}</p></details>
      {/if}
      {#if href && f.link}
        <a class="link" {href} target="_blank" rel="noopener noreferrer">{f.link.label} ↗</a>
      {/if}
      {#if f.placeholder && !f.secret && type !== "boolean"}
        <span class="help">{@render example(String(f.placeholder))}</span>
      {/if}
      {#if edit && !none(f.default) && f.default !== "" && type !== "boolean" && !f.secret}
        <span class="help">{@render fallback(showPlain(f.default))}</span>
      {/if}
      <span class="bad" id={id + "-err"} hidden={!errs[f.name]}>{errs[f.name]}</span>
      {#if pasted?.at === f.name}
        <div class={pasted.bad ? "bad" : "note"} role="status">{#each pasted.lines as line}<div>{line}</div>{/each}</div>
      {/if}
    </div>
  {/if}
{/snippet}

{#snippet example(v: string)}{#each tx("Example: {value}", { value: v }) as part}{#if part === v}<span class="mono">{part}</span>{:else}{part}{/if}{/each}{/snippet}
{#snippet fallback(v: string)}{#each tx("Left empty, it is {value}.", { value: v }) as part}{#if part === v}<span class="mono">{part}</span>{:else}{part}{/if}{/each}{/snippet}

{#snippet brief(f: Row, name: string)}
  {@const id = prefix + rows.indexOf(f)}
  <div class="field">
    <label for={id}>{name}</label>
    <input class="in" {id} {disabled} type={f.secret ? "password" : "text"} autocomplete={f.secret ? "new-password" : "off"} autocapitalize="off" spellcheck="false"
      aria-describedby={id + "-err"} aria-invalid={errs[f.name] ? "true" : undefined}
      value={f.secret ? secretVals[f.name] : String(vals[f.name])}
      oninput={(e) => { if (f.secret) { secretVals[f.name] = e.currentTarget.value; if (errs[f.name]) show(f); changed(); } else typed(f, e.currentTarget.value); }}
      onblur={() => left(f)} />
    <span class="bad" id={id + "-err"} hidden={!errs[f.name]}>{errs[f.name]}</span>
    {#if pasted?.at === f.name}
      <div class={pasted.bad ? "bad" : "note"} role="status">{#each pasted.lines as line}<div>{line}</div>{/each}</div>
    {/if}
  </div>
{/snippet}

<div class="form" onpaste={pasteBlock}>
  {#if short}
    {#each missing as f (f.name)}
      {@render field(f)}
    {/each}
    <div class="pair">
      {@render brief(pair[0], t("User name"))}
      {@render brief(pair[1], t("Password"))}
      <div class="go">{@render connect?.()}</div>
    </div>
    <p class="note">{origin}</p>
    <details class="fold" bind:open={moreOpen}>
      <summary>{t("More settings")}</summary>
      <div class="inner">
        {#each rest as f (f.name)}
          {@render field(f)}
        {/each}
        {@render more?.()}
      </div>
    </details>
  {:else}
    {#each simple as f (f.name)}
      {@render field(f)}
    {/each}
  {/if}
  {#if advanced.length && !short}
    <details class="fold advanced" bind:open={advOpen}>
      <summary>{t("Advanced settings")} · {advanced.length}</summary>
      <div class="inner">
        {#each advanced as f (f.name)}
          {@render field(f)}
        {/each}
      </div>
    </details>
  {/if}
  {#if rows.length === 0}
    <p class="note">{t("This system needs no settings.")}</p>
  {/if}
</div>

<style>
  .link:hover{text-decoration:underline}
  .form,.inner{display:grid;gap:14px}
  .field{display:grid;gap:4px;justify-items:start}
  .pair{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr) auto;align-items:start;gap:10px}
  .pair .in{width:100%}
  .go{padding-top:calc(1lh + 4px)}
  @media (max-width:640px){.pair{grid-template-columns:minmax(0,1fr)}.go{padding-top:0}}
  .head{display:flex;align-items:baseline;gap:8px}
  label{font-weight:500}
  .tag{font-size:var(--f-2);color:var(--t2)}
  .in[aria-invalid="true"]{border-color:var(--ba)}
  .area{min-height:96px;font-family:var(--mono);font-size:var(--f-2)}
  .help,.note{font-size:var(--f-2);color:var(--t2)}
  .bad,.err{font-size:var(--f-2);color:var(--ba)}
  .switch{display:flex;align-items:center;gap:9px}
  .kept{display:flex;align-items:center;gap:9px;flex-wrap:wrap}
  .signin{display:grid;gap:8px;justify-items:start}
  .actions{display:flex;flex-wrap:wrap;align-items:center;gap:6px}
  details{font-size:var(--f-2)}
  .where{margin-top:4px;font-size:var(--f-2)}
  .link{font-size:var(--f-2);color:var(--acl);text-decoration:none}
  .advanced{font-size:var(--f)}
  .advanced .inner{margin-top:8px}
  details .mono{margin-top:4px;overflow-wrap:anywhere}
</style>
