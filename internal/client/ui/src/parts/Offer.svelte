<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, tick } from "svelte";
  import { post } from "../lib/api";
  import { copyText, saveText } from "../lib/copies";
  import { t, tn } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import type { Offer, OfferText } from "../lib/types";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import TaskLook from "./TaskLook.svelte";
  import Wait from "./Wait.svelte";

  /** All that leaves this computer when an action or a task is offered to everybody, and what still keeps it from leaving. */
  let { kind, id, onclose }: { kind: "action" | "task"; id: string; onclose: () => void } = $props();

  let offer = $state.raw<Offer>();
  let texts = $state<Record<string, string>>({});
  let error = $state("");
  let asking = $state(false);
  let opened = $state(false);
  /** The person says they read it all: incentru cannot know a name that is in none of the systems. */
  let read = $state(false);
  let box = $state<HTMLElement>();
  /** The texts that had something to change or to look at: they stay in front once they are right. */
  let first = $state.raw<string[]>([]);
  let turn = 0;

  async function look() {
    const mine = ++turn;
    asking = true;
    error = "";
    try {
      const o = await post<Offer>("/api/offers", { kind, id, texts: $state.snapshot(texts) });
      if (mine !== turn) return;
      offer = o;
      first = o.texts.filter((x) => first.includes(x.path) || x.problems.length || x.look.length).map((x) => x.path);
    } catch (err) {
      if (mine === turn) error = (err as Error).message;
    } finally {
      if (mine === turn) asking = false;
    }
  }
  onMount(async () => {
    await look();
    await tick();
    box?.focus({ preventScroll: true });
    box?.scrollIntoView({ block: "nearest" });
  });

  const front = $derived((offer?.texts || []).filter((x) => first.includes(x.path)));
  const others = $derived((offer?.texts || []).filter((x) => !first.includes(x.path)));
  const wrong = $derived((offer?.problems.length || 0) + (offer?.texts || []).filter((x) => x.problems.length).length);
  const right = $derived(!!offer?.file && !asking && !error);
  const ready = $derived(right && read);

  function word(x: OfferText, value: string) {
    texts[x.path] = value;
    read = false;
    look();
  }
  function open() {
    if (!offer?.file) return;
    copyText(offer.file);
    opened = true;
  }
  function save() {
    if (!offer?.file) return;
    saveText(offer.name, offer.file, "application/json");
    toast(t("Saved in Downloads: {name}", { name: offer.name }));
  }
</script>

{#snippet field(x: OfferText)}
  {@const at = "offer-" + x.path}
  <div class="field">
    <label for={at}>{x.label}{#if x.of}<span class="tag">{" · "}{x.of}</span>{/if}</label>
    <textarea class="in" id={at} rows={x.value.length > 70 ? 3 : 1} value={x.value} aria-invalid={x.problems.length ? "true" : undefined}
      aria-describedby={x.problems.length || x.look.length ? at + "-says" : undefined} oninput={() => { asking = true; read = false; }} onchange={(e) => word(x, e.currentTarget.value)} onblur={(e) => { if (e.currentTarget.value === x.value) asking = false; }}></textarea>
    {#if x.problems.length || x.look.length}
      <div id={at + "-says"}>
        {#each x.problems as p, i (i)}<p class="problem"><Dot state="bad" />{p}</p>{/each}
        {#each x.look as w, i (i)}<p class="quiet">{t("Look at “{word}”: it is also the name of somebody or something here.", { word: w })}</p>{/each}
      </div>
    {/if}
  </div>
{/snippet}

<section class="confirm" tabindex="-1" bind:this={box} aria-labelledby="offer">
  <h2 id="offer">{t("Offer it to everybody")}</h2>
  {#if offer}
    <p>{t("Below is all that would leave this computer. incentru sends nothing itself: GitHub opens with it filled in, and there you decide. Once you send it there, everybody can see it, with your GitHub name.")}</p>
    {#if kind === "action"}<p>{t("Somebody checks it, and then everybody with this integration gets the action with an update.")}</p>
    {:else}<p>{t("Somebody checks it, and then everybody can add the task.")}</p>{/if}
    {#each offer.problems as p, i (i)}<p class="problem"><Dot state="bad" />{p}</p>{/each}

    {#if front.length}
      <h3>{t("Read these again")}</h3>
      {#each front as x (x.path)}{@render field(x)}{/each}
    {/if}

    {#if offer.look}<TaskLook look={offer.look} />
    {:else if offer.action}
      <dl>
        <div><dt>{t("Name")}</dt><dd>{offer.title}</dd></div>
        <div><dt>{t("Asks the system for")}</dt><dd><ul>{#each offer.action.calls as c, i (i)}<li><code>{c}</code></li>{/each}</ul></dd></div>
      </dl>
    {/if}
    {#if offer.asked.length}<p>{t("These hold something of yours, so whoever adds the task is asked for them: {details}.", { details: offer.asked.join(", ") })}</p>{/if}
    {#if offer.left_out.length}<p>{t("Suggested values that held a detail are left out.")}</p>{/if}
    {#if offer.tested.length}<p>{t("It comes with a test, made from what a run looked like. The values in it are invented.")}</p>{/if}
    {#if offer.untested.length}<p>{t("Without a test, which whoever checks it has to write: {names}.", { names: offer.untested.join(", ") })}</p>{/if}

    {#if others.length}
      <details class="fold more" open>
        <summary>{tn(others.length, "The other text in it", "The {n} other texts in it")}</summary>
        <div class="inner">{#each others as x (x.path)}{@render field(x)}{/each}</div>
      </details>
    {/if}
    {#if offer.values.length}
      <details class="fold more" open>
        <summary>{tn(offer.values.length, "The fixed value in it", "The {n} fixed values in it")}</summary>
        <div class="inner">
          <p class="quiet">{t("Only you can tell whether one of these says something about you or your systems.")}</p>
          <ul class="values">
            {#each offer.values as v, i (i)}<li><code>{v.value}</code>{#if v.look}<span class="quiet">{" "}{t("also the name of somebody or something here")}</span>{/if}</li>{/each}
          </ul>
        </div>
      </details>
    {/if}
    {#if offer.file}
      <details class="fold more">
        <summary>{t("The whole file")}</summary>
        <div class="inner"><p class="quiet">{offer.path}</p><pre>{offer.file}</pre></div>
      </details>
    {/if}
  {:else if !error}<Wait what={t("Looking for details in it…")} />{/if}
  {#if error}<ErrorBox text={error} />{/if}

  {#if opened && offer?.address}
    <div class="next" role="status">
      <h3>{t("On the page that opened")}</h3>
      <ol>
        <li>{t("If GitHub asks you to fork the repository first, say yes: it makes a copy under your name to send it from.")}</li>
        <li>{offer.paste ? t("Paste the text into the large box: it is too long to be filled in, so it is copied.") : t("If the large box is empty, paste the text: it is copied.")}</li>
        <li>{t("Press “Propose changes”, then “Create pull request”.")}</li>
      </ol>
    </div>
  {/if}
  {#if offer}
    <p class="quiet" role="status">{asking ? t("checking…") : wrong ? tn(wrong, "{n} thing to put right before it can leave.", "{n} things to put right before it can leave.") : offer.file ? t("GitHub gets this text as soon as its page opens. Without a GitHub account, save the file and give it to somebody who has one.") : ""}</p>
  {/if}
  {#if right}<label class="read"><input type="checkbox" bind:checked={read} />{t("I read all of it, and nothing in it says who I am or where I work.")}</label>{/if}
  <div class="buttons">
    <Button onclick={onclose}>{opened ? t("Done") : t("Cancel")}</Button>
    {#if offer}
      <Button disabled={!ready} onclick={save}>{t("Save the file")}</Button>
      {#if ready && offer.address}<Button kind="primary" href={offer.address} away onclick={open}>{t("Open GitHub")} ↗</Button>
      {:else}<Button kind="primary" disabled>{t("Open GitHub")} ↗</Button>{/if}
    {/if}
  </div>
</section>

<style>
  .confirm{min-width:0}
  .confirm:focus{outline:none}
  textarea{width:100%;min-height:var(--ctl);resize:vertical;field-sizing:content}
  dl{display:flex;flex-direction:column;gap:8px;margin:0}
  dt{color:var(--t2);font-size:var(--f-2)}
  dd{margin:0}
  code{overflow-wrap:anywhere}
  .inner{display:flex;flex-direction:column;gap:12px;padding-top:8px}
  .read{display:flex;align-items:flex-start;gap:8px;cursor:pointer}
  .values{display:flex;flex-direction:column;gap:4px;max-height:260px;overflow-y:auto}
  pre{max-height:360px;margin:0;overflow:auto}
  .next ol{display:flex;flex-direction:column;gap:4px;margin:6px 0 0;padding-left:20px;list-style:decimal}
</style>
