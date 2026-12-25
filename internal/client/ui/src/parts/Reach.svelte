<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // How the person hears from incentru: each way, for what can't wait and for the rest. A change is
  // saved as it is made.
  import { onMount } from "svelte";
  import { get, post, put } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import type { ReachCandidate, ReachSettings, ReachView, ReachWay, ReadyRoutine } from "../lib/types";
  import { when } from "../lib/when";
  import Button from "./Button.svelte";
  import EmailSetup from "./EmailSetup.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import ReadySwitch from "./ReadySwitch.svelte";

  interface Phone { view: ReachView; id: string; server: string; public?: boolean; topic: string; link: string; qr: string }

  let view = $state<ReachView>();
  let ready = $state.raw<ReadyRoutine[]>([]);
  let phone = $state.raw<Phone>();
  let error = $state("");
  let problem = $state("");
  let busy = $state("");
  let adding = $state(false);
  let mailing = $state(false);
  let via = $state("");
  let channel = $state("");
  let to = $state("");
  let quietFrom = $state("");
  let quietTo = $state("");

  const chosen = $derived(view?.candidates.find((c) => c.connection === via));
  const away = $derived((view?.ways || []).some((w) => w.urgent));
  const hasEmail = $derived((view?.ways || []).some((w) => w.kind === "email"));
  const hasPhone = $derived((view?.ways || []).some((w) => w.kind === "phone"));

  function shown(v: ReachView) {
    view = v;
    quietFrom = v.quiet_from;
    quietTo = v.quiet_to;
  }

  onMount(async () => {
    get<ReadyRoutine[] | null>("/api/routines/ready").then((r) => (ready = r || []), () => {});
    try {
      shown(await get<ReachView>("/api/settings/reach"));
    } catch (e) {
      error = (e as Error).message;
    }
  });

  async function reload() {
    try {
      shown(await get<ReachView>("/api/settings/reach"));
    } catch (e) {
      problem = (e as Error).message;
    }
  }

  async function run(name: string, fn: () => Promise<void>) {
    busy = name;
    problem = "";
    try {
      await fn();
    } catch (e) {
      problem = (e as Error).message;
    }
    busy = "";
  }

  const save = (change: (r: ReachSettings) => void) => run("save", async () => {
    const { here, ways, quiet_from, quiet_to, summary_at } = $state.snapshot(view!) as ReachView;
    const next: ReachSettings = { here, ways, quiet_from, quiet_to, summary_at };
    const before = $state.snapshot(view!) as ReachView;
    change(next);
    try {
      shown(await put<ReachView>("/api/settings/reach", next));
    } catch (e) {
      shown(before);
      throw e;
    }
  });

  const tick = (i: number, which: "urgent" | "rest", on: boolean) =>
    save((r) => ((i < 0 ? r.here : r.ways[i])[which] = on));

  const remove = (i: number) => save((r) => {
    if (r.ways[i].id === phone?.id) phone = undefined;
    r.ways.splice(i, 1);
  });

  const test = (w: ReachWay) => run("test-" + w.id, async () => {
    await post("/api/settings/reach/test", w);
    toast(t("Sent. Look for “A test from incentru”."));
  });

  async function add() {
    const c = chosen;
    if (!c) return;
    await save((r) => r.ways.push({ kind: c.kind, connection: c.connection, channel: channel.trim(), to: to.split(/[,;\s]+/).filter(Boolean), urgent: true, rest: c.kind === "email" }));
    if (!problem) {
      adding = false;
      via = channel = to = "";
    }
  }

  const setUpPhone = () => run("phone", async () => {
    phone = await post<Phone>("/api/settings/reach/phone");
    shown(phone.view);
  });

  function quiet(on: boolean) {
    quietFrom = on ? "22:00" : "";
    quietTo = on ? "07:00" : "";
    saveQuiet();
  }
  function saveQuiet() {
    // One of the two is empty while the person types.
    if (!quietFrom === !quietTo) save((r) => ([r.quiet_from, r.quiet_to] = [quietFrom, quietTo]));
  }

  const title = (w: ReachWay) => (w.kind === "email" ? t("Email") : w.kind === "phone" ? t("Phone") : w.name || t("A system you removed"));
  const detail = (w: ReachWay) => (w.kind === "email" ? (w.to || []).join(", ") : w.kind === "phone" ? t("The ntfy app") : w.channel || "");
  const candidateName = (c: ReachCandidate) => (c.kind === "email" ? t("{name} (email)", { name: c.name }) : c.name);
  const readyOf = (key: string) => ready.find((r) => r.key === key);

  async function copy(text: string) {
    toast((await copyText(text)) ? t("Copied") : t("Couldn't copy"), false);
  }
</script>

{#if error}
  <ErrorBox text={error} />
{:else if !view}
  <p>{t("Loading…")}</p>
{:else}
  {#if problem}<ErrorBox text={problem} />{/if}

  <section class="panel" aria-labelledby="ways">
    <h2 id="ways">{t("Where you hear from incentru")}</h2>
    <div class="scroll">
      <table>
        <thead>
          <tr><th scope="col">{t("Way")}</th><th scope="col">{t("What can't wait")}</th><th scope="col">{t("The rest")}</th><td></td></tr>
        </thead>
        <tbody>
          <tr>
            <th scope="row">{t("This computer")}<span class="quiet">{view.available ? t("As it happens") : t("This computer can't show notifications.")}</span></th>
            {@render boxes(-1, t("This computer"), view.here)}
            <td></td>
          </tr>
          {#each view.ways as w, i (w.id)}
            <tr>
              <th scope="row">{title(w)}
                <span class="quiet">{detail(w)}</span>
                {#if w.problem}<span class="bad">{t("Not sent: {why}", { why: w.problem })}</span>
                {:else if w.last}<span class="quiet">{t("Last message {when}", { when: when(w.last) })}</span>{/if}
              </th>
              {@render boxes(i, title(w), w)}
              <td class="acts">
                <Button disabled={!!busy} label={t("Send a test by {way}", { way: title(w) })} onclick={() => test(w)}>{busy === "test-" + w.id ? t("Sending…") : t("Send a test")}</Button>
                <Button kind="quiet" disabled={!!busy} label={t("Remove {way}", { way: title(w) })} onclick={() => remove(i)}>{t("Remove")}</Button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <p class="quiet">{t("Away from this computer, the rest comes once a day, in the morning summary. People's names and addresses are replaced with stand-ins.")}</p>

    {#if adding}
      <form class="add" onsubmit={(e) => { e.preventDefault(); void add(); }}>
        <label class="field"><span>{t("Send it through")}</span>
          <select class="in" bind:value={via} required>
            <option value="" disabled>{t("Choose a system")}</option>
            {#each view.candidates as c (c.connection)}<option value={c.connection}>{candidateName(c)}</option>{/each}
          </select>
        </label>
        {#if chosen?.kind === "email"}
          <label class="field"><span>{t("Send it to")}</span>
            <input class="in" type="text" bind:value={to} placeholder={"you@example.org"} required spellcheck="false" autocomplete="off" />
          </label>
        {:else if chosen?.needs_channel}
          <label class="field"><span>{t("Channel, room or topic")}</span>
            <input class="in" type="text" bind:value={channel} placeholder={chosen.placeholder} required spellcheck="false" autocomplete="off" />
            <span class="quiet">{t("Choose one only the people who should know can read. It can differ from the one for announcements.")}</span>
          </label>
        {/if}
        <div class="buttons">
          <Button kind="primary" type="submit" disabled={!!busy || !chosen}>{t("Add")}</Button>
          <Button kind="quiet" onclick={() => (adding = false)}>{t("Cancel")}</Button>
        </div>
      </form>
    {:else}
      <div class="buttons">
        {#if !hasEmail && !mailing}<Button onclick={() => (mailing = true)} disabled={!!busy}>{t("Use my email address")}</Button>{/if}
        {#if view.candidates.length}<Button onclick={() => (adding = true)} disabled={!!busy}>{t("Add email or a chat")}</Button>{/if}
        <Button onclick={setUpPhone} disabled={!!busy}>{hasPhone ? t("Show the code for my phone") : t("Set up my phone")}</Button>
      </div>
      {#if !view.candidates.length}
        <p class="quiet">{t("To use a chat such as Slack, Teams or Matrix, add it as a system first.")} <a href="#connect">{t("Add a system")}</a></p>
      {/if}
    {/if}

    {#if mailing}
      <div class="mail">
        <EmailSetup bare ondone={reload} />
        <Button kind="quiet" onclick={() => (mailing = false)}>{t("Close")}</Button>
      </div>
    {/if}

    {#if phone}
      <div class="phone" role="status">
        <h3>{t("Get the messages on your phone")}</h3>
        <ol>
          <li>{t("Install the free ntfy app from your phone's app store.")}</li>
          <li>{t("On Android, scan this code with the phone's camera.")}
            {#if phone.qr}<img src={phone.qr} alt={t("A code to scan with your phone's camera")} width="220" height="220" />{/if}
          </li>
          <li>{t("On an iPhone, press + in the ntfy app and type this topic:")}
            <span class="url"><code>{phone.topic}</code><Button onclick={() => copy(phone!.topic)}>{t("Copy")}</Button></span>
            {#if !phone.public}<span class="quiet">{t("Use another server: {server}", { server: phone.server })}</span>{/if}
          </li>
          <li>{t("Come back here and press Send a test.")}</li>
        </ol>
        <p class="quiet">
          {#if phone.public}{t("Messages go through ntfy.sh, a public service. Anyone who knows the topic can read them; people's details are replaced.")}
          {:else}{t("Messages go through {server}. Anyone who knows the topic may be able to read them; people's details are replaced.", { server: phone.server })}{/if}
        </p>
      </div>
    {/if}
  </section>

  <section class="panel" aria-labelledby="urgent">
    <h2 id="urgent">{t("What can't wait")}</h2>
    <div class="switches">
      {#if readyOf("site_down")?.available}
        <ReadySwitch ready="site_down" what={t("A website is down")} note={t("Once when it stops answering, and once when it is back.")} />
      {/if}
      {#if readyOf("new_admin")?.available}
        <ReadySwitch ready="new_admin" what={t("Someone became an administrator")} note={t("On any of the systems you connected.")} />
      {/if}
    </div>
    <p>{t("A change waiting for your OK can't wait either.")} {#if away}{t("Away from this computer, once it has waited 2 minutes.")}{/if}</p>
    <p class="note">{t("Nothing is watched while this computer is off or asleep. A server watches day and night.")} <a href="#server">{t("Run on a server")}</a></p>
  </section>

  <section class="panel" aria-labelledby="times">
    <h2 id="times">{t("When")}</h2>
    <label class="field"><span>{t("The morning summary goes out at")}</span>
      <input class="in time" type="time" value={view.summary_at} disabled={!!busy} onchange={(e) => { const at = e.currentTarget.value; if (at) save((r) => (r.summary_at = at)); }} />
    </label>
    <label class="line">
      <input type="checkbox" checked={!!view.quiet_from} disabled={!!busy} onchange={(e) => quiet(e.currentTarget.checked)} />
      <span>{t("Quiet hours")}</span>
    </label>
    {#if view.quiet_from}
      <div class="line">
        <input class="in time" type="time" aria-label={t("Quiet from")} bind:value={quietFrom} onchange={saveQuiet} />
        <span>{t("to")}</span>
        <input class="in time" type="time" aria-label={t("Quiet until")} bind:value={quietTo} onchange={saveQuiet} />
      </div>
    {/if}
    <p class="quiet">{t("In quiet hours nothing is sent, not even what can't wait. What happened comes as one message when they end.")}</p>
  </section>
{/if}

{#snippet boxes(i: number, way: string, on: { urgent: boolean; rest: boolean })}
  <td><label class="box"><input type="checkbox" checked={on.urgent} disabled={!!busy} aria-label={t("{way}: what can't wait", { way })} onchange={(e) => tick(i, "urgent", e.currentTarget.checked)} /><span>{t("What can't wait")}</span></label></td>
  <td><label class="box"><input type="checkbox" checked={on.rest} disabled={!!busy} aria-label={t("{way}: the rest", { way })} onchange={(e) => tick(i, "rest", e.currentTarget.checked)} /><span>{t("The rest")}</span></label></td>
{/snippet}

<style>
  .panel{display:flex;flex-direction:column;align-items:flex-start;gap:16px;max-width:760px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .panel p{max-width:65ch;margin:0}
  h2{font-size:20px;font-weight:600}
  h3{font-size:17px;font-weight:600}
  .quiet{color:var(--text-2);font-size:15px}
  .scroll{width:100%;overflow-x:auto}
  table{width:100%;border-collapse:collapse}
  thead th{padding:0 12px 8px 0;font-size:14px;font-weight:500;color:var(--text-2);text-align:left}
  tbody tr{border-top:1px solid var(--border)}
  tbody th{padding:14px 12px 14px 0;font-size:16px;font-weight:500;text-align:left;overflow-wrap:anywhere}
  tbody th span{display:block;margin-top:2px;font-weight:400}
  td{padding:8px 12px 8px 0}
  input[type="checkbox"]{width:22px;height:22px}
  .box{display:inline-flex;align-items:center;gap:10px;min-height:44px}
  .box span{display:none}
  .bad{color:var(--bad);font-size:15px}
  .acts{padding-right:0;text-align:right;white-space:nowrap}
  .buttons{display:flex;flex-wrap:wrap;gap:12px}
  .add{display:flex;flex-direction:column;gap:16px;width:100%}
  .field{display:flex;flex-direction:column;gap:6px;width:100%;max-width:480px}
  .line{display:flex;align-items:center;gap:12px;min-height:44px}
  .in.time{width:auto;max-width:160px}
  .switches{display:flex;flex-direction:column;gap:12px;width:100%}
  .switches:empty{display:none}
  .mail{display:flex;flex-direction:column;align-items:flex-start;gap:16px;width:100%;padding-top:16px;border-top:1px solid var(--border)}
  .phone{display:flex;flex-direction:column;gap:12px;width:100%;padding-top:16px;border-top:1px solid var(--border)}
  ol{list-style:decimal;display:flex;flex-direction:column;gap:14px;margin:0;padding-left:22px}
  img{display:block;margin-top:10px}
  .url{display:flex;flex-wrap:wrap;align-items:center;gap:12px;margin-top:8px}
  code{font-family:var(--mono);font-size:15px;overflow-wrap:anywhere}
  @media (max-width:640px){
    thead{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
    tbody tr{display:flex;flex-wrap:wrap;align-items:center;gap:0 20px;padding:8px 0}
    tbody th{flex:1 0 100%;padding-bottom:4px}
    .box span{display:inline}
    .acts{flex:1 0 100%}
    .acts{display:flex;flex-wrap:wrap;gap:8px;white-space:normal}
  }
</style>
