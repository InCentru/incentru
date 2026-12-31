<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tn } from "../lib/i18n";
  import Masked from "./PrivacyValue.svelte";
  import Value from "./Value.svelte";

  /** The fields of a record, each as it is on this computer or as the AI gets it. */
  let { example, masked, ai }: { example: Record<string, unknown>; masked: Record<string, unknown>; ai: boolean } = $props();

  const FEW = 3;
  const more = (shown: string, n: number) => (n > 0 ? tn(n, "{names} and {n} more", "{names} and {n} more", { names: shown }) : shown);
  const object = (v: unknown) => (v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, any>) : null);
  /** What a value is when it is not text, such as "a photo, 6 KB", and "" for any other. */
  const notText = (v: unknown): string =>
    Array.isArray(v) ? (v.length && v.every(notText) ? words(v) : "") : typeof object(v)?.not_text === "string" ? object(v)!.not_text : "";
  /** A value in words. A long list is its first few; the AI gets one as its length and its first items. */
  function words(v: unknown): string {
    if (typeof v === "string") return v;
    if (typeof v === "boolean") return v ? t("Yes") : t("No");
    if (v === null || v === undefined || v === "") return "–";
    if (Array.isArray(v)) return v.length ? more(v.slice(0, FEW).map(words).join(", "), v.length - FEW) : "–";
    const o = object(v);
    if (o && typeof o.not_text === "string") return o.not_text;
    if (o && typeof o.count === "number" && Array.isArray(o.rows) && Object.keys(o).length === 2 && !o.rows.some(object)) return more(o.rows.map(words).join(", "), o.count - o.rows.length);
    return JSON.stringify(v);
  }
  /** The one text that stands for the value where the AI looks, or undefined when it takes more than that to show. */
  function instead(field: string): string | undefined {
    if (notText(example[field])) return t("not sent");
    const v = masked[field];
    if (v === undefined || v === null) return example[field] === null ? words(null) : t("left out");
    const o = object(v);
    return !o || words(v) !== JSON.stringify(v) ? words(v) : undefined;
  }
</script>

<dl aria-label={ai ? t("Your AI gets") : t("Stays on this computer")}>
  {#each Object.entries(example) as [field, real], i (field)}
    {@const other = instead(field)}
    <div class="row">
      <dt class="mono">{field}</dt>
      <dd>
        {#if other === words(real)}{other}
        {:else if other !== undefined}<Value real={words(real)} standin={other} {ai} at={i} />
        {:else if ai}<Masked out={masked[field]} />
        {:else}{words(real)}{/if}
      </dd>
    </div>
  {/each}
</dl>

<style>
  .row{display:grid;grid-template-columns:minmax(120px,1fr) minmax(0,2fr);gap:10px;align-items:center;min-height:34px;padding:6px 0;border-top:1px solid var(--ln);overflow-wrap:anywhere}
  dt{color:var(--t2)}
  dd{margin:0;min-width:0}
  dd :global(.v){align-items:center}
</style>
