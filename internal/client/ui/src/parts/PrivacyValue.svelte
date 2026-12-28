<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { N_, t, tn } from "../lib/i18n";

  /** What the AI gets of one value: a stand-in, a text held back, a summary or the value itself. */
  let { out }: { out: unknown } = $props();

  const DOMAIN_WORDS: Record<string, string> = {
    public: N_("public mail: {domain}"), disposable: N_("throwaway mail: {domain}"), own: N_("own domain (.{tld})"),
  };
  const LOOKS_WORDS: Record<string, string> = {
    random: N_("looks random"), word: N_("looks like a word"), "word and number": N_("word and number"), number: N_("only digits"),
  };
  const SIGNS = [
    N_("promotional word"), N_("display name is the login"), N_("no display name"), N_("made within minutes of others"),
  ];
  const stand = (v: unknown) => typeof v === "string" && /^\[[^\]]*\]$/.test(v);
  const o = $derived(out && typeof out === "object" ? (out as Record<string, any>) : null);
  const facts = $derived.by(() => {
    if (!o) return "";
    if (stand(o.value)) {
      const signs = Array.isArray(o.signs) ? SIGNS.filter((sign) => o.signs.includes(sign)).map((sign) => t(sign)).join(", ") : "";
      return [
        DOMAIN_WORDS[o.domain_type] && (o.domain || o.top_level) ? t(DOMAIN_WORDS[o.domain_type], { domain: o.domain, tld: o.top_level }) : null,
        LOOKS_WORDS[o.looks] ? t(LOOKS_WORDS[o.looks]) : null,
        typeof o.characters === "number" ? tn(o.characters, "{n} character", "{n} characters") : null,
        signs ? t("Possible signs of spam (not proof) — {signs}", { signs }) : null,
      ].filter(Boolean).join(", ");
    }
    if (typeof o.text === "string") return [tn(o.characters, "{n} character", "{n} characters"), o.language].filter(Boolean).join(", ");
    return "";
  });
  const plain = (v: unknown) => (typeof v === "string" ? v : JSON.stringify(v));
</script>

{#if out === undefined || out === null}
  <span class="quiet italic">{t("left out")}</span>
{:else if stand(out)}
  <span class="ph">{out}</span>
{:else if o && typeof o.untrusted_text === "string"}
  <span class="mono">{o.untrusted_text}</span> <span class="quiet">{t("marked as data")}</span>
{:else if o && stand(o.value)}
  <span class="ph">{o.value}</span> <span class="quiet">{facts}</span>
{:else if o && typeof o.text === "string"}
  <span class="stack">
    <span><span class="ph">{o.text}</span> <span class="quiet">{facts}</span></span>
    {#if o.summary}
      <span class="stack">
        {#if o.summary.intent}<span>{o.summary.intent}</span>{/if}
        {#if (o.summary.facts || []).length}<ul>{#each o.summary.facts as f}<li>{f}</li>{/each}</ul>{/if}
        {#if (o.summary.concerns || []).length}<span class="quiet">{t("About: {topics}", { topics: o.summary.concerns.join(", ") })}</span>{/if}
      </span>
    {/if}
  </span>
{:else}
  <span class="mono">{plain(out)}</span>
{/if}

<style>
  .quiet{color:var(--text-2);font-size:14px}
  .italic{font-style:italic}
  .mono,.ph{font-family:var(--mono);overflow-wrap:anywhere}
  .ph{padding:1px 6px;border-radius:6px;background:var(--surface-2)}
  .stack{display:flex;flex-direction:column;gap:4px}
  ul{padding-left:20px;list-style:disc}
</style>
