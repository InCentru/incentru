<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** How an AI tool came to a request: what it read and did before, oldest first. */
  import type { Story, StoryStep } from "../lib/approvals";
  import { t, tn } from "../lib/i18n";
  import { hour } from "../places/entries";
  import Slab from "./Slab.svelte";

  let { story, asked, link }: { story: Story; asked: string; link?: string } = $props();

  const title = (s: StoryStep): string => s.title || (s.kind === "read" ? t("It read something") : t("A change"));
  const line = (s: StoryStep): string => [
    s.connection,
    s.times > 1 ? tn(s.times, "{n} time", "{n} times") : "",
    s.found ? tn(s.found, "{n} found", "{n} found") : "",
    s.kind === "failed" ? t("it failed") : s.kind === "refused" ? t("it was refused") : s.kind === "asked" ? t("it asked for this too") : s.kind === "change" ? t("a change") : "",
  ].filter(Boolean).join(" · ");
</script>

<section class="story">
  <h3>{t("How it got here")}</h3>
  {#if story.earlier}<p class="quiet">{tn(story.earlier, "{n} earlier step isn't shown.", "{n} earlier steps aren't shown.")}</p>{/if}
  <ol class="steplist">
    {#each story.steps as s, i (i)}
      <li>
        <Slab state={s.kind === "asked" ? "ask" : s.kind === "failed" || s.kind === "refused" ? "dim" : "done"} />
        <span class="what"><span class="name">{title(s)}</span>{#if line(s)}<span class="sub">{line(s)}</span>{/if}</span>
        <time class="sub" datetime={s.at}>{hour(s.at)}</time>
      </li>
    {/each}
    <li>
      <Slab state="ask" />
      <span class="what"><span class="name">{t("It asked for this change")}</span></span>
      <time class="sub" datetime={asked}>{hour(asked)}</time>
    </li>
  </ol>
  {#if link}<p><a href={link}>{t("See the conversation")}</a></p>{/if}
</section>

<style>
  .story{display:flex;flex-direction:column;gap:12px;max-width:560px;padding-top:18px;border-top:1px solid var(--ln)}
  h3{color:var(--t2);font-weight:500}
  .what{display:flex;flex-direction:column;min-width:0;overflow-wrap:anywhere}
  .name{font-weight:500}
</style>
