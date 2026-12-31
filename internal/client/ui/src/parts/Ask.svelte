<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /**
   * One change that an AI tool or a routine asked for: who asked, what changes, what the AI sees of
   * it, the answers, and what came of it. With bare it stands in a row of a group, which has the
   * answers.
   */
  import { onDestroy, onMount, tick, untrack } from "svelte";
  import { ApiError, get } from "../lib/api";
  import { kept, yours } from "../lib/own";
  import { decide, forWhom, minutesLeft, sentence, timeLeft, who, type Approval, type ApprovalDetail, type Part } from "../lib/approvals";
  import { locale, t, tn } from "../lib/i18n";
  import { stoppedWords } from "../lib/brake";
  import { to } from "../lib/router";
  import { approvalsOnly } from "../lib/target.svelte";
  import { names, when } from "../lib/when";
  import { changesOf, differs, isStep } from "../places/askSteps";
  import { hour } from "../places/entries";
  import { toolName } from "../places/waiting";
  import AskChanges from "./AskChanges.svelte";
  import AskField from "./AskField.svelte";
  import AskStopped from "./AskStopped.svelte";
  import AskStory from "./AskStory.svelte";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Parts from "./Parts.svelte";
  import Seg from "./Seg.svelte";
  import Shown from "./Shown.svelte";
  import TaskLook from "./TaskLook.svelte";
  import Things from "./Things.svelte";
  import UndoRun from "./UndoRun.svelte";
  import Wait from "./Wait.svelte";

  let { id, change, bare = false, onanswer, onloaded }: {
    id: string;
    /** The change as the list has it: when that says something new, the change is read again. */
    change?: Approval;
    bare?: boolean;
    /** The list is worth asking for again. */
    onanswer?: () => Promise<void> | void;
    onloaded?: () => void;
  } = $props();

  const POLL = 3000;
  const POLL_FOR = 120_000;

  let d = $state.raw<ApprovalDetail>();
  let error = $state("");
  let ai = $state(false);
  let busy = $state(false);
  let telling = $state(false);
  let words = $state("");
  // What this person answered here, and why an answer didn't count.
  let said = $state<"" | "yes" | "no" | "tell">("");
  let refused = $state("");
  let undoing = $state(false);
  let now = $state(Date.now());
  let waited = $state(false);
  let sentenceNow = $state<HTMLElement>();
  const field = $props.id();

  async function load() {
    try {
      d = await get<ApprovalDetail>("/api/approvals/" + encodeURIComponent(id));
      error = "";
      onloaded?.();
    } catch (e) {
      // A change that is gone ended. What was read of it stays.
      if (d && (e as ApiError).status === 404) d = d.state === "pending" ? { ...d, state: "expired" } : d;
      else error = (e as Error).message;
    }
  }
  // The list also tells when it was answered somewhere else.
  const told = $derived(change && [change.state, change.decided, change.not_yours, change.ok_by?.length].join("/"));
  let before: string | undefined;
  $effect(() => {
    const is = told;
    untrack(() => {
      if (before !== undefined && is !== undefined && is !== before) void load();
      before = is;
    });
  });

  const left = $derived(d ? minutesLeft(d.expires, now) : 0);
  const open = $derived(d?.state === "pending" && left > 0);
  const may = $derived(open && !d?.not_yours);
  const mayRefuse = $derived(open && (!d?.not_yours || !!d?.may_refuse));
  const tool = $derived(d ? toolName(d.ai_tool_name || d.ai_tool) : "");
  // Without a difference there is nothing to switch between.
  const both = $derived(!!d && !d.routine && d.values_kept && differs(d));
  const overNow = $derived(d?.stopped ? d.runs?.[0]?.stopped : undefined);
  const count = $derived(d?.steps?.length ? changesOf(d).filter(isStep).length : 1);
  // The names in "For Mei Chen, Sales", each to be swapped in its place.
  const whom = $derived.by<Part[]>(() => {
    if (!d || !both || !d.name_parts?.length) return [];
    const [before, after] = t("For {names}", { names: "\n" }).split("\n");
    return [{ text: before }, ...d.name_parts.flatMap((p, i) => (i ? [{ text: ", " }, p] : [p])), { text: after || "" }];
  });

  let clock: ReturnType<typeof setInterval>;
  let poll: ReturnType<typeof setInterval> | undefined;
  onMount(() => {
    void load();
    clock = setInterval(() => {
      const had = open;
      now = Date.now();
      if (had && !open) void Promise.all([load(), onanswer?.()]);
    }, 1000);
  });
  // An approved change is looked at again for a while, to say what came of it. Each look brings a
  // new d, which must not start the while again.
  const approved = $derived(d?.state === "approved");
  $effect(() => {
    if (bare || !approved) return;
    const until = Date.now() + POLL_FOR;
    poll = setInterval(() => {
      if (Date.now() > until) {
        waited = true;
        clearInterval(poll);
      } else if (document.visibilityState === "visible") void load();
    }, POLL);
    return () => clearInterval(poll);
  });
  onDestroy(() => {
    clearInterval(clock);
    clearInterval(poll);
  });

  async function choose(choice: "approve" | "reject", tell = false) {
    busy = true;
    refused = "";
    try {
      const [r] = await decide([id], choice, tell ? words.trim() : "", { quiet: true, tell });
      if (!r || r.error) refused = r?.error || t("Something went wrong. Try again.");
      else {
        said = tell ? "tell" : choice === "approve" ? "yes" : "no";
        telling = false;
      }
      // Its state says more than an error does: answered somewhere else, or out of time.
      await Promise.all([load(), onanswer?.()]);
      if (d && (d.state !== "pending" || d.not_yours)) refused = "";
    } catch (e) {
      refused = (e as Error).message;
    }
    busy = false;
    await tick();
    if (!mayRefuse) sentenceNow?.focus({ preventScroll: true });
  }

  // The answer stands over the rest while its own place is still below the window.
  let end = $state<HTMLElement>();
  let stuck = $state(false);
  $effect(() => {
    if (!end || !window.IntersectionObserver) return;
    const seen = new IntersectionObserver(([e]) => (stuck = !e.isIntersecting && e.boundingClientRect.top > 0), { rootMargin: `0px 0px -${parseInt(getComputedStyle(end).getPropertyValue("--under")) || 0}px` });
    seen.observe(end);
    return () => seen.disconnect();
  });

  const outcome = $derived.by(() => {
    const c = d;
    if (!c) return "";
    switch (c.state) {
      case "pending": {
        const others = c.needs_ok?.length ? names(c.needs_ok) : "";
        if (!left) return c.routine ? t("It ended before an answer.") : t("It ended before you answered. Ask your AI tool to try again.");
        if (!c.not_yours) return "";
        if (said === "yes") return others ? t("You said yes. {names} still have to.", { names: others }) : t("You said yes. Somebody else still has to.");
        return [t("Somebody else decides on this."), others && t("It waits for {names}.", { names: others })].filter(Boolean).join(" ");
      }
      case "expired":
        return c.routine ? t("It ended before an answer.") : t("It ended before you answered. Ask your AI tool to try again.");
      case "rejected":
        if (!said) return [answered(c), c.reason ? t("The answer was no: “{reason}” Nothing was changed.", { reason: c.reason }) : t("The answer was no. Nothing was changed.")].join(" ");
        if (said === "tell") return t("Your AI tool reads your words: “{words}” Nothing was changed, and it may ask again.", { words: c.reason || words });
        return t("You said no. Nothing was changed.");
      case "approved": {
        const first = said ? "" : answered(c);
        if (c.routine) return [first, t("Approved. The routine goes ahead now.")].filter(Boolean).join(" ");
        return [first, waited ? t("It has not gone ahead yet: ask your AI tool to try again.") : t("Your AI tool may go ahead once.")].filter(Boolean).join(" ");
      }
      case "used":
        if (c.result?.ok) return t("Done.");
        if (c.result?.ok === false) return t("It did not work. Your AI tool knows why.");
        if (c.tool === "add_action") return kept();
        return c.routine ? t("Approved, and the routine went ahead.") : t("Approved, and your AI tool went ahead.");
      default:
        return "";
    }
  });
  function answered(c: ApprovalDetail): string {
    const time = hour(c.decided);
    if (!time) return "";
    return c.decided_by ? t("Answered at {time} from {app}.", { time, app: c.decided_by }) : t("Answered at {time}.", { time });
  }

  const line = $derived.by(() => {
    if (!d) return "";
    const s = d.story;
    const parts = [d.routine ? t("The routine {name} asked at {time}", { name: d.routine, time: hour(d.requested) }) : t("{tool} asked at {time}", { tool: who(d), time: hour(d.requested) })];
    if (d.for) parts.push(t("for {name}", { name: d.for }));
    if (s) {
      parts.push(t("its session started at {time}", { time: hour(s.started) }));
      if (s.reads) parts.push(tn(s.reads, "it read {n} time", "it read {n} times"));
      parts.push(s.changes ? tn(s.changes, "it made {n} change", "it made {n} changes") : t("it changed nothing before"));
    }
    const all = parts.join(", ");
    return all.charAt(0).toUpperCase() + all.slice(1);
  });

  const undoUntil = $derived.by(() => {
    const r = d?.result;
    if (!r?.run || !r.undo_until || approvalsOnly() || Date.parse(r.undo_until) < now) return "";
    return new Date(r.undo_until).toLocaleDateString(locale(), { day: "numeric", month: "long" });
  });

  const leftWords = $derived(timeLeft(left));
  const conversation = $derived(d?.session && !approvalsOnly() ? `#sessions/${d.session}/${d.n ?? 0}` : "");

  function indent(text: string): string {
    try {
      return JSON.stringify(JSON.parse(text), null, 2);
    } catch {
      return text;
    }
  }
</script>

{#if d}
  {@const c = d}
  <article class="ask" class:bare aria-label={bare ? sentence(c) : undefined} aria-labelledby={bare ? undefined : `${field}-title`}>
    <header>
      <p class="sub">{line}</p>
      {#if !bare}<h2 id={`${field}-title`} class="key" tabindex="-1">{overNow && c.runs!.length > 1 ? stoppedWords(overNow, c.runs!.slice(1)) : c.stopped || (!c.summary_parts || !both ? sentence(c) : "")}{#if both && !c.stopped && c.summary_parts}<Parts parts={c.summary_parts} {ai} />{/if}</h2>{/if}
      {#if forWhom(c)}<p class="whom">{#if whom.length}<Parts parts={whom} {ai} />{:else}{forWhom(c)}{/if}</p>{/if}
      {#if c.own}<p class="quiet">{yours()}</p>{/if}
      {#if c.stopped && c.title}<p class="whom">{c.title}</p>{/if}
      {#if c.why}<p class="why"><span class="quiet">{c.routine ? t("Why the routine asked") : t("Why your AI tool asked")}:</span> {#if both && c.why_parts}<Parts parts={c.why_parts} {ai} />{:else}{c.why}{/if}</p>{/if}
    </header>

    {#if c.stopped && mayRefuse && !bare}<AskStopped of={c} {may} {busy} onanswer={choose} onread={() => void onanswer?.()} />{/if}

    {#if c.written}
      <section class="part">
        <h3>{t("What your AI tool wrote")}</h3>
        <p class="quiet">{t("This is the whole job: incentru runs these steps and nothing else.")}</p>
        <TaskLook look={c.written.look} />
        {#if !approvalsOnly()}
          <div class="buttons">
            {#if c.written.saved}<Button href={to("task", "own:" + c.written.saved)}>{t("Open your saved task")}</Button>
            {:else}<Button href={to("own-task", "written:" + c.written.id)}>{t("Save it as your task")}</Button>{/if}
          </div>
        {/if}
      </section>
    {/if}

    {#if c.steps?.length || c.preview}
      <section class="part" aria-label={t("What changes")}>
        {#if both || count > 1}
          <div class="views">
            {#if both}<Seg label={t("Show")} value={ai ? "ai" : "you"} options={[{ value: "you", label: t("What you see") }, { value: "ai", label: t("What {tool} sees", { tool }) }]} onpick={(v) => (ai = v === "ai")} />{/if}
            {#if count > 1}<span class="sub">{c.task ? tn(count, "{n} step", "{n} steps") : tn(count, "{n} change", "{n} changes")}</span>{/if}
          </div>
        {/if}
        <AskChanges of={c} {ai} ticks={c.state === "approved" || (c.state === "used" && c.result?.ok !== false)} />
      </section>
    {/if}

    {#each c.comparisons || [] as shown, i (i)}
      <section class="part">
        <Shown shown={{ ...shown, parts: [] }} />
        {#if !ai && shown.parts?.length}
          <details class="fold"><summary>{t("What it read")}</summary><Shown shown={{ label: shown.label, parts: shown.parts }} named={false} /></details>
        {/if}
      </section>
    {/each}

    {#each c.lists || [] as l (l.id)}
      <section class="part">
        <h3>{l.title}</h3>
        {#if l.undo === "yes"}<p><strong>{t("Can be undone.")}</strong></p>
        {:else if l.undo === "part"}<p>{t("Some of these changes can be undone from here, and the others can't.")}</p>
        {:else if l.undo === "no"}<p class="bad">{t("These changes can't be undone from here.")}</p>{/if}
        {#if c.values_kept}<Things sum={l} label={l.title} approval={c.id} />
        {:else}
          <ul>{#each l.counts as n (n.state)}<li>{n.words}: {n.n.toLocaleString(locale())}</li>{/each}</ul>
        {/if}
      </section>
    {/each}

    {#if c.field && !bare && !approvalsOnly()}<AskField field={c.field} />{/if}

    {#if c.read?.length}
      <section class="outside">
        <h3>{t("Waits because this conversation read text from outside")}</h3>
        <p class="quiet">{t("People outside the conversation can write text in these systems. Check that this is a change you asked for.")}</p>
        <ul>
          {#each c.read as r, i (i)}<li><span>{r.connection}</span><span class="quiet">{when(r.time)}</span></li>{/each}
        </ul>
        {#if c.read_more}<p class="quiet">{tn(c.read_more, "And {n} earlier read.", "And {n} earlier reads.")}</p>{/if}
      </section>
    {/if}

    {#if !bare}
      <div class="answer" class:sticks={mayRefuse && !c.stopped} class:stuck>
        <p class="outcome" tabindex="-1" aria-live="polite" bind:this={sentenceNow}>{outcome}</p>
        {#if refused}<ErrorBox text={refused} />{/if}
        {#if mayRefuse}
          {#if c.stopped}<!-- Its answers are above, beside the chart. -->
          {:else if telling}
            <div class="tell">
              <label for={`${field}-words`}>{t("Tell your AI tool something")}</label>
              <textarea id={`${field}-words`} class="in" rows="3" maxlength="500" placeholder={t("For example: not this person, the other Priya.")} bind:value={words}></textarea>
              <p class="quiet">{t("This request ends without a change. Your AI tool reads your words and may ask again.")} {t("If you name someone it only knows by a stand-in, it reads the stand-in, not the name.")}</p>
              <div class="buttons">
                <Button kind="primary" disabled={busy || !words.trim()} onclick={() => choose("reject", true)}>{t("Send")}</Button>
                <Button kind="quiet" disabled={busy} onclick={() => (telling = false)}>{t("Cancel")}</Button>
              </div>
            </div>
          {:else}
            <div class="buttons">
              {#if may}<Button kind="primary" disabled={busy} onclick={() => choose("approve")}>{count > 1 && !c.task ? tn(count, "Approve {n} change", "Approve {n} changes") : t("Approve")}</Button>{/if}
              <Button disabled={busy} onclick={() => choose("reject")}>{t("Refuse")}</Button>
              {#if may && !c.routine}<Button kind="quiet" disabled={busy} onclick={() => (telling = true)}>{t("Tell it something")}</Button>{/if}
            </div>
          {/if}
          <Wait on={busy} what={t("Sending your answer")} />
          <p class="sub">{leftWords}</p>
        {:else if undoUntil}
          {#if undoing}<UndoRun run={c.result!.run!} onclose={() => ((undoing = false), void load())} />
          {:else}<div class="buttons"><Button onclick={() => (undoing = true)}>{t("Take it back")}</Button><span class="sub">{t("until {day}", { day: undoUntil })}</span></div>{/if}
        {/if}
        {#if error}<ErrorBox text={error} />{/if}
      </div>
      <div class="end" bind:this={end}></div>
      {#if c.story?.steps?.length}<AskStory story={c.story} asked={c.requested} link={conversation} />{/if}
    {/if}

    <details class="fold">
      <summary>{t("Details")}</summary>
      <div class="more">
        <dl>
          <div><dt>{t("Asked by")}</dt><dd>{who(c)}</dd></div>
          {#if c.connection}<div><dt>{t("System")}</dt><dd>{c.connection}</dd></div>{/if}
          {#if c.task}<div><dt>{t("Task")}</dt><dd>{c.task}</dd></div>{/if}
          <div><dt>{t("Asked")}</dt><dd>{when(c.requested)}</dd></div>
          {#if c.ok_by?.length}<div><dt>{t("Said yes")}</dt><dd>{names(c.ok_by)}</dd></div>{/if}
          {#if c.state === "approved" && !c.routine && left}<div><dt>{t("Time left for your AI tool")}</dt><dd>{leftWords}</dd></div>{/if}
          {#if c.decided_by}<div><dt>{t("Decided from")}</dt><dd>{c.decided_by}</dd></div>{/if}
        </dl>
        <h4>{c.routine ? t("What the routine asked for") : t("What your AI tool sent")}</h4>
        <pre>{indent(c.input_ai || "{}")}</pre>
        {#if c.values_kept}
          <h4>{t("With the actual names and details")}</h4>
          <pre>{indent(c.input || "{}")}</pre>
        {/if}
        <p class="quiet">
          {c.values_kept
            ? t("Shown with the actual names and details. Only you see them; your AI tool doesn’t.")
            : t("This computer keeps no names or details for changes, so stand-ins are shown.")}
          {t("Opening a change notes in the activity log that you saw its details (how many, never which).")} {t("An approval holds for this exact change only.")}
        </p>
        {#if conversation && (bare || !c.story?.steps?.length)}<p><a href={conversation}>{t("See the conversation")}</a></p>{/if}
      </div>
    </details>
  </article>
{:else if error}<ErrorBox text={error} />
{:else}<Wait what={t("Opening this change")} />{/if}

<style>
  .ask{display:flex;flex-direction:column;gap:20px;min-width:0}
  .bare{gap:14px}
  header{display:flex;flex-direction:column;gap:6px;max-width:760px}
  .key{font-size:var(--f-k);font-weight:500;line-height:1.35;letter-spacing:-.005em;text-wrap:balance}
  .key:focus,.outcome:focus{outline:none}
  .whom{font-weight:500}
  .why{white-space:pre-wrap;overflow-wrap:anywhere}
  .part{display:flex;flex-direction:column;gap:10px;min-width:0}
  .views{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px 16px}
  h3,h4{color:var(--t2);font-weight:500}
  .bad{color:var(--ba)}
  .outside{display:flex;flex-direction:column;gap:8px;padding:12px 14px;border-radius:8px;background:var(--wa-w)}
  .outside h3{color:var(--t1)}
  .outside li{display:flex;justify-content:space-between;gap:8px}
  .answer{display:flex;flex-direction:column;gap:10px}
  /* While something is left to answer, the answers stay in sight at the bottom edge. */
  @media (min-height:420px){
    .sticks{position:sticky;bottom:var(--under,0px);z-index:5;padding:10px 0 12px;margin:-10px 0 -12px;background:var(--bg)}
    .sticks::before{content:"";position:absolute;top:0;left:0;right:0;height:1px;background:var(--ln2);opacity:0;transition:opacity var(--fast)}
    .stuck.sticks::before{opacity:1}
    .ask:has(.sticks) :global(:is(a,button,summary,input,textarea)){scroll-margin-bottom:120px}
  }
  .end{height:0;margin-top:-20px}
  .outcome{font-weight:500}
  .outcome:empty{display:none}
  .tell{display:flex;flex-direction:column;gap:8px;max-width:560px}
  .more{display:flex;flex-direction:column;gap:10px;padding-top:6px}
  dl{display:flex;flex-wrap:wrap;gap:8px 32px}
  dt{color:var(--t3);font-size:var(--f-2)}
  pre{margin:0;padding:8px 10px;border-radius:var(--r);background:var(--btn);font-family:var(--mono);font-size:var(--f-2);white-space:pre-wrap;overflow-wrap:anywhere}
</style>
