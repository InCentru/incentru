// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// The app's pages, for look.mjs. A page is its name, its address, and what to do there before it
// is looked at. The demo of `incentru demo` has the data they show; prepare adds the rest.

import { execFileSync } from "node:child_process";

const button = (page, name) => page.locator("main").getByRole("button", { name }).first();
const person = (uid) => `uid=${uid},ou=people,dc=example,dc=org`;

/** box opens Find over any page. */
const box = (page) => page.keyboard.press("Control+k");

/** dropScript drops an invented script on the window. */
const dropScript = (page) => page.evaluate(() => {
  const text = 'Import-Module ActiveDirectory\n$server = "dc01.example.org"\n$user = "svc-sync"\n$password = "Winter2019!"\nGet-ADUser -Server $server -Filter * | Export-Csv "\\\\files01\\lists\\people.csv"\nSend-MailMessage -SmtpServer mail.example.org -To it-team@example.org -Subject "Accounts"\n';
  const files = new DataTransfer();
  files.items.add(new File([text], "nightly-accounts.ps1"));
  window.dispatchEvent(new DragEvent("drop", { dataTransfer: files, bubbles: true, cancelable: true }));
});

/** ask sends tool calls to `incentru mcp`, as an AI tool does. */
function ask(incentru, ...calls) {
  const lines = [
    { jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "your AI tool", version: "1" } } },
    { jsonrpc: "2.0", method: "notifications/initialized" },
    ...calls.map(([name, args], i) => ({ jsonrpc: "2.0", id: i + 2, method: "tools/call", params: { name, arguments: args } })),
  ];
  execFileSync(incentru, ["mcp"], { input: lines.map((l) => JSON.stringify(l)).join("\n") + "\n", stdio: ["pipe", "pipe", "ignore"] });
}

/**
 * waits puts changes in the app's place for those that wait, answers them in this window only, and
 * opens the page again. It shows what is slow to make with a demo, such as a task that stopped.
 */
async function waits(page, changes) {
  const answer = (route, body) => route.fulfill({ contentType: "application/json", body: JSON.stringify(body) });
  await page.route(/\/api\/approvals(\/|\?|$)/, (route) => {
    const id = new URL(route.request().url()).pathname.split("/")[3];
    if (id !== "decide") return answer(route, id ? changes.find((c) => c.id === id) : { on: true, changes });
    const { ids, decision } = route.request().postDataJSON();
    for (const c of changes) if (ids.includes(c.id)) Object.assign(c, { state: decision === "approve" ? "approved" : "rejected", decided: new Date().toISOString() });
    return answer(route, { results: ids.map((id) => ({ id })) });
  });
  await page.reload();
  await page.waitForSelector("h1");
  await page.waitForTimeout(900);
}
const ago = (minutes) => new Date(Date.now() - minutes * 60_000).toISOString();
const change = (id, more) => ({
  id, ai_tool: "your AI tool", tool: "modify", connection: "staff-directory", action: "modify", title: "Change a person", state: "pending", names: [], routine: "",
  requested: ago(2), expires: ago(-8), summary: "Change Mei Chen in staff-directory", input: "{}", input_ai: "{}", filled: 1, values_kept: true,
  preview: { target: "Mei Chen", undo: "yes", undo_how: "Set the old title again.", rows: [
    { field: "Title", before: "Support engineer", has_before: true, after: "Senior support engineer", change: true },
    { field: "Department", before: "Helpdesk", has_before: true, after: "Platform", change: true }] },
  preview_ai: { target: "[name 1]", rows: [{ before: "Support engineer", after: "Senior support engineer" }, { before_hidden: true, after: "Platform" }] },
  story: { started: ago(9), reads: 2, changes: 0, steps: [
    { at: ago(8), kind: "read", title: "Search people", connection: "staff-directory", times: 2, found: 1 }] },
  field: { connection: "staff-directory", field: "department", moment: "pick", examples: ["Helpdesk"] },
  ...more,
});
const stopped = () => change("stopped", {
  stopped_task: "own:hr", stopped: "It would turn off 212 people, and it stops above 20.", title: "Turn off people who left", routine: "Nightly leavers", routine_id: "r1", requested: ago(400), expires: ago(-1000),
  summary: "", preview: undefined, preview_ai: undefined, story: undefined, field: undefined, input: '{"task":"own:leavers"}',
  runs: [212, 2, 4, 1, 0, 3, 7, 2, 0, 1, 5, 0, 2, 3, 1, 2, 0, 4, 6, 2, 1, 3, 0, 2, 5, 1, 2, 0, 3, 2, 4].map((n, i) => ({
    at: ago(400 + i * 1440), made: 0, changed: 1, turned_off: n, removed: 0, read: i ? 1412 + n : 1204, ...(i ? {} : { stopped: { more_than: 20, of: "turned_off", n } }),
  })),
});

/** leaving is a task with n steps, one that cannot be taken back and one whose values now are not known. */
const leaving = (n) => {
  const kinds = [
    ["Turn off ", "'s account", "staff-directory", "Account", "turned on", "turned off", "yes", "Turn the account on again."],
    ["Remove ", " from Platform", "staff-directory", "Platform", "member", "not a member", "yes", "Add them to the group again."],
    ["Sign out ", " everywhere", "device-management", "Sessions", "3 open", "none", "no", "They sign in again on each device."],
    ["Give ", "'s laptop back to stock", "device-management", "Owner", undefined, "nobody", "yes", "Give the laptop to them again."],
    ["Close ", "'s sales account", "sales", "Status", "active", "closed", "yes", "Open the account again."],
    ["Remove ", " from the support rota", "support-desk", "Rota", "Monday to Friday", "none", "", ""],
  ];
  const steps = Array.from({ length: n }, (_, i) => kinds[i % kinds.length]);
  return change("steps-" + n, {
    tool: "run_task", action: "", connection: "", task: "Someone is leaving", title: "Someone is leaving", names: ["Felix Novak"], name_parts: [{ text: "Felix Novak", seen: "[name 2]" }],
    summary: n === 1 ? "Someone is leaving: 1 change in 1 system" : `Someone is leaving: ${n} changes in 4 systems`, preview: undefined, preview_ai: undefined, field: undefined, story: undefined,
    steps: steps.map(([a, b, system, field, before, after, undo, undo_how]) => ({ summary: `${a}Felix Novak${b} (${system})`, does: `${a}Felix Novak${b}`, target: "Felix Novak", system, undo, undo_how, read_failed: before === undefined,
      rows: [{ field: "Person", after: "Felix Novak" }, { field, before, has_before: before !== undefined, after }] })),
    steps_ai: steps.map((k) => ({ target: "[name 2]", rows: [{ after: "[name 2]" }, { before_hidden: k[4] !== undefined, after: k[5] }] })),
    step_parts: steps.map(([a, b]) => [{ text: a }, { text: "Felix Novak", seen: "[name 2]" }, { text: b }]),
  });
};

/** ran are the last runs of a task, the newest last, one a day. */
const ran = (...counts) => counts.map((n, i) => ({ at: ago((counts.length - i) * 1440), n: Math.max(n, 0), ...(n < 0 ? { state: "stopped", n: 212 } : {})}));
/** listed are tasks with one run, fourteen and five hundred, one that never ran, one that stopped, and one with a long name. */
const listed = () => [
  { id: "stopped", task: "own:hr", routine: "hr", name: "Accounts like the HR list", script: "sync-hr.ps1", own: true, steps: 4, starts: "schedule", when: "Every night at 02:00", on: true, approval: "stopped",
    runs: ran(3, 2, 0, 5, 1, 0, 2, 7, 3, 0, 1, 4, 2, -1), last: { at: ago(400), words: "Stopped itself", state: "stopped" }, stopped: { more_than: 20, of: "turned_off", n: 212, most: 7, runs: 30 } },
  { id: "nightly", task: "own:nightly", routine: "nightly", name: "Turn off people who left", script: "nightly-accounts.ps1", own: true, steps: 3, starts: "schedule", when: "Every day at 06:00", on: true, runs: ran(0, 0, 2, 1, 0, 0, 12, 3, 0, 0, 0, 1, 40, 2), last: { at: ago(700), words: "2 turned off" } },
  { id: "one", task: "own:one", name: "Give people a team", own: true, steps: 1, starts: "person", when: "When you run it", on: true, runs: ran(3), last: { at: ago(3000), words: "3 changed" } },
  { id: "never", task: "own:never", routine: "never", name: "Licences nobody uses", own: true, steps: 2, starts: "schedule", when: "Every Monday at 08:00", on: false, runs: [] },
  { id: "long", task: "own:long", routine: "long", name: "Turn off every account that nobody has used for one hundred and eighty days and write each one down for the people in Finance", script: "Disable-Unused-Accounts-And-Report-To-Finance-v2-final.ps1", own: true, steps: 9, starts: "schedule", when: "On the first working day of every month at 07:30", on: true, runs: ran(1, 0, 3, 9), last: { at: ago(9000), words: "9 turned off" } },
  { id: "bad", task: "own:bad", routine: "bad", name: "Match the groups", own: true, steps: 2, starts: "change", when: "When something changes in staff-directory", on: true, runs: ran(1, 1, 0), last: { at: ago(60), words: "Did not work", state: "failed" } },
];
/** halted answers for the pane of the task that stopped. */
const halted = {
  "tasks/own:hr": { id: "own:hr", title: "Accounts like the HR list", inputs: [], report: false, steps_by_system: [
    { system: "shared-files", steps: [{ id: "a", title: "Read the HR list", on: true }] },
    { system: "staff-directory", steps: [
      { id: "b", title: "Compare with staff-directory by employee number", on: true }, { id: "c", title: "Only in the list: make the account", on: true, changes: true },
      { id: "d", title: "Only in the directory: turn it off", on: true, changes: true }] }] },
  "tasks/own:hr/brake": { takes_away: ["turned_off"], rules: [{ more_than: 20, of: "turned_off", words: "" }], suggested: [], runs: [] },
  "routines/hr": { id: "hr", routine: { name: "Accounts like the HR list", when: { schedule: { every: "day", at: "02:00" } }, do: [{ task: { id: "own:hr" }, result: { email: true, to: ["it-team@example.org"] } }] }, runs: [] },
};
async function lists(page, rows) {
  for (const [path, body] of Object.entries(halted))
    await page.route((url) => decodeURIComponent(url.pathname) === "/api/" + path, (route) => route.fulfill({ contentType: "application/json", body: JSON.stringify(body) }));
  await page.route(/\/api\/task-list$/, (route) => route.fulfill({ contentType: "application/json", body: JSON.stringify(rows) }));
  await page.reload();
  await page.waitForSelector("h1");
  await page.waitForTimeout(900);
}

/** collected shows the app as when an organisation collects the records of the AI sessions. */
async function collected(page) {
  const json = (body) => ({ contentType: "application/json", body: JSON.stringify(body) });
  await page.route(/\/api\/oversight(\/shown)?$/, (route) => route.fulfill(json({
    on: true, org: "Example Org", since: ago(9000), reason: "We check how AI tools are used with customer data.", look: ["Lena Hartmann", "Tomasz Zielinski"],
    keep_days: 90, longer_because: "Our auditors ask for one quarter.", terms: "a", shown: ago(8000) })));
  await page.route(/\/api\/sessions\/[^/]+$/, async (route) => {
    const res = await route.fetch();
    const d = await res.json();
    const steps = (d.steps || []).map((s) => ({ ...s, approval: undefined, run: undefined, line: undefined, about: s.about.map(({ token }) => ({ token })) }));
    d.org = { name: "Example Org", state: "has", sent: ago(3), steps, purposes: [{ text: "Unlock [name 1]’s account", at: d.started }],
      looks: [{ name: "Lena Hartmann", why: "A customer asked who changed this account.", at: ago(2), values: 4 }] };
    await route.fulfill(json(d));
  });
  await page.reload();
  await page.waitForSelector("h1");
  await page.waitForTimeout(900);
  await page.evaluate(() => document.querySelectorAll("main details.fold").forEach((d) => (d.open = true)));
}

const pause = (ms) => new Promise((ok) => setTimeout(ok, ms));

/**
 * prepare makes what pages with an argument show, and returns their addresses. call(method, path,
 * body) asks the app. What cannot be made is told, and its page is left out.
 */
export async function prepare(call, incentru) {
  const at = {};
  const make = async (name, f) => {
    try {
      const got = await f();
      if (got) at[name] = got;
    } catch (e) {
      console.log(`not prepared: ${name}: ${e.message.split("\n")[0]}`);
    }
  };
  // A demo that has just started is still being listed.
  for (let i = 0; i < 40; i++) {
    const { systems } = await call("GET", "/api/index");
    if (systems?.length >= 6 && systems.every((s) => s.state === "idle" && s.last)) break;
    await pause(500);
  }
  if (incentru) {
    await make("approval", async () => {
      if (!(await call("GET", "/api/approvals")).changes?.length) {
        ask(incentru, ["connections", { purpose: "Unlock an account and correct a job title" }], ["read_staff-directory__search", { input: { filter: "(uid=mei.chen)" } }],
          ["staff-directory__unlock", { input: { dn: person("priya.nair") } }],
          ["staff-directory__modify", { input: { dn: person("mei.chen"), changes: { title: { op: "replace", values: ["Senior support engineer"] } } } }]);
        ask(incentru, ...["felix.novak", "mei.chen"].map((who) => ["staff-directory__unlock", { input: { dn: person(who) } }]));
        ask(incentru, ["run_task", { task: "recipe:someone_leaving", inputs: { person: "felix.novak@example.org" } }]);
      }
      const { changes } = await call("GET", "/api/approvals");
      if (changes[2]) at["approval-task"] = "approvals/" + changes.find((c) => c.task || c.tool === "run_task" || /leaving/i.test(JSON.stringify(c)))?.id;
      return "approvals/" + changes[0].id;
    });
    await make("session", async () => {
      const { sessions } = await call("GET", "/api/sessions");
      return "sessions/" + encodeURIComponent((sessions.find((s) => s.purposes?.length) || sessions[0]).id);
    });
  }
  await make("run", async () => {
    let runs = await call("GET", "/api/runs");
    if (!runs?.length) {
      const plan = await call("POST", `/api/tasks/${encodeURIComponent("task:staff-directory:unlock")}/preview`, { inputs: { person: person("priya.nair") } });
      await call("POST", "/api/tasks/run", { plan: plan.id });
      const report = await call("POST", `/api/tasks/${encodeURIComponent("recipe:administrators")}/preview`, { inputs: {} });
      await call("POST", "/api/tasks/run", { plan: report.id });
      await pause(4000);
      runs = await call("GET", "/api/runs");
    }
    const report = runs.find((r) => /administrator/i.test(r.title || r.task));
    if (report) at["run-report"] = "run/" + report.id;
    return "run/" + (runs.find((r) => r !== report) || runs[0]).id;
  });
  await make("review", async () => {
    const all = await call("GET", "/api/access/reviews");
    return "review/" + (all?.[0] || (await call("POST", "/api/access/reviews", {}))).id;
  });
  await make("checkup", async () => {
    const all = await call("GET", "/api/check-ups");
    if (all?.length) return "checkup/" + all[0].id;
    const site = (await call("GET", "/api/connections")).find((c) => c.connector === "website");
    const { id } = await call("POST", "/api/check-ups", { system: site.name });
    await pause(9000);
    return "checkup/" + id;
  });
  await make("routine", async () => {
    let all = await call("GET", "/api/routines");
    if (!all?.length) {
      await call("POST", "/api/routines", { ready: "morning_check", inputs: {}, ask_first: true });
      all = await call("GET", "/api/routines");
    }
    return all?.length ? "routine/" + encodeURIComponent(all[0].id) : undefined;
  });
  await make("script", async () => "script/" + (await call("POST", "/api/scripts", { Name: "unused-accounts.ps1", Raw: Buffer.from(oldScript).toString("base64") })).ID);
  // A task beside its script: one that waits for the columns, and one of each kind that is done.
  const beside = async (task, start, end) => {
    const { id } = await call("POST", "/api/own-tasks", { id: "", written: "", task });
    const follow = async (b) => {
      for (let i = 0; i < 60 && (b.state === "reading" || b.state === "checking"); i++) {
        await pause(250);
        b = await call("GET", "/api/beside/" + b.id);
      }
      return b;
    };
    const all = `/api/tasks/${encodeURIComponent("own:" + id)}/beside/`;
    const b = await follow(await start(all));
    if (end) await follow(await end(all, b));
    return "beside/" + encodeURIComponent("own:" + id);
  };
  const file = (all) => call("POST", all + "read", { name: "people.csv", text: "user,name\nmei.chen,Chen\nines.duarte,DUARTE\njonas.berg,BERG\nnoor.haddad,Haddad\n" });
  await make("beside-start", async () => "beside/" + encodeURIComponent("own:" + (await call("POST", "/api/own-tasks", { id: "", written: "", task: { ...setTeams, name: "Set teams" } })).id));
  await make("beside-columns", () => beside({ ...exportPeople, name: "Export people" }, file));
  await make("beside-file", () => beside({ ...exportPeople, name: "Export all people" }, file,
    (all, b) => call("POST", all + "file", { id: b.id, by: "Login", columns: { user: "Login", name: "Family name" }, inputs: {} })));
  const before = async (all) => {
    const id = decodeURIComponent(all.split("/")[3]);
    const d = await call("POST", "/api/tables/read", { task: id, table: "people", name: "people.csv", data: Buffer.from("login,team\nmei.chen,Research\nhana.sato,\n").toString("base64") });
    return call("POST", all + "before", { inputs: {}, tables: { people: { draft: d.draft, match: d.match } } });
  };
  await make("beside-wait", () => beside({ ...setTeams, name: "Set the teams of people" }, before));
  await make("beside", () => beside({ ...setTeams, name: "Set what people do" }, before, (all, b) => call("POST", `/api/beside/${b.id}/after`, {})));
  // A task that is given its rows, one that may change less than it would, and one that reads them itself.
  const own = async (task) => "own:" + (await call("POST", "/api/own-tasks", { id: "", written: "", task })).id;
  await make("task-table", async () => task(await own({ ...setTeams, name: "Give people a team" })));
  await make("task-stopped", async () => task(await own({ ...setTeams, name: "Give two people a team", stop_if: [{ more_than: 2 }] })));
  await make("beside-night", async () => {
    const id = encodeURIComponent(await own({ ...readTeams, name: "Set the teams at night" }));
    await call("PUT", `/api/tasks/${id}/beside/night`, { at: "02:00", minutes: 20 });
    return "beside/" + id;
  });
  await make("own-task-steps", async () => "own-task/" + encodeURIComponent((await own(compareTeams)).slice(4)));
  await make("own-task-source", async () => {
    const id = await own({ ...readTeams, name: "Set every team" });
    const { id: routine } = await call("POST", "/api/routines", { routine: {
      name: "Teams every night", when: { schedule: { every: "day", at: "02:00" } }, ask_first: false,
      do: [{ task: { id, stop_if: [{ more_than_percent: 10, of: "changed" }] } }, { result: { save: "teams", email: true, to: ["it@example.org"], format: "xlsx" } }],
    } });
    at["routine-brake"] = "routine/" + encodeURIComponent(routine);
    return "own-task/" + encodeURIComponent(id.slice(4));
  });
  return at;
}

const setTeams = {
  version: 2,
  script: { name: "set-teams.ps1" },
  systems: { dir: { integration: "ldap" } },
  tables: [{ key: "people", label: "People", id: "login", columns: [{ key: "login", label: "Login", required: true }, { key: "team", label: "Team" }] }],
  steps: [{ key: "each", each: { table: "people", steps: [{ key: "set", system: "dir", action: "modify", input: {
    dn: { text: "uid={item.login},ou=people,dc=example,dc=org" },
    changes: { formula: "{'description': {'op': 'replace', 'values': ['Works in ' + (item.team == null ? '' : item.team)]}}" },
  } }] } }],
};
const readTeams = {
  ...setTeams,
  tables: [{ key: "people", label: "People", id: "login",
    columns: [{ key: "login", label: "Login", name: "uid", required: true }, { key: "team", label: "Team", name: "departmentNumber" }],
    from: { system: "dir", action: "search", list: "rows", input: { filter: { always: "(objectClass=inetOrgPerson)" }, attributes: { always: ["uid", "departmentNumber"] } } } }],
};
const compareTeams = {
  ...readTeams,
  name: "Bring the teams up to date",
  steps: [
    { key: "accounts", system: "dir", action: "search", input: { filter: { always: "(objectClass=inetOrgPerson)" }, attributes: { always: ["uid", "departmentNumber"] } } },
    { key: "differ", list: { do: "compare", first: { table: "people", by: "login" }, second: { step: "accounts", list: "rows", by: "uid" }, fields: [{ first: "team", second: "departmentNumber" }] } },
    { key: "change", each: { step: "differ", list: "different", steps: [
      { key: "told", system: "dir", action: "modify", if: [{ item: "first.team", is: "not_empty" }], input: { dn: { item: "second.dn" }, changes: { formula: "{'departmentNumber': {'op': 'replace', 'values': [upper(item.first.team)]}}" } } }] } },
  ],
  stop_if: [{ more_than_percent: 20 }],
};
const exportPeople = {
  version: 2,
  script: { name: "export-people.ps1" },
  systems: { dir: { integration: "ldap" } },
  steps: [
    { key: "people", system: "dir", action: "search", input: { filter: { always: "(objectClass=inetOrgPerson)" }, attributes: { always: ["uid", "sn", "departmentNumber"] } } },
    { key: "each", each: { step: "people", list: "rows", steps: [{ key: "one", system: "dir", action: "search", input: { filter: { text: "(uid={item.uid})" }, attributes: { always: ["uid"] } } }] } },
  ],
  result: { columns: [{ name: "Login", value: { item: "uid" } }, { name: "Family name", value: { formula: "item.sn" } }] },
};

const oldScript = `# Turns off accounts nobody used for half a year
Import-Module ActiveDirectory
$password = ConvertTo-SecureString 'Winter2019!' -AsPlainText -Force
$admin = New-Object System.Management.Automation.PSCredential('EXAMPLE\\svc-accounts', $password)
$cutoff = (Get-Date).AddDays(-180)
# $cutoff = (Get-Date).AddDays(-90)
$unused = Get-ADUser -Server dc01.example.org -Credential $admin -SearchBase 'ou=people,dc=example,dc=org' -Filter 'Enabled -eq $true' -Properties LastLogonDate |
    Where-Object { $_.LastLogonDate -and $_.LastLogonDate -lt $cutoff }
$unused | Export-Csv 'C:\\Reports\\unused.csv'
$unused | Disable-ADAccount -Server dc01.example.org -Credential $admin
Invoke-RestMethod 'https://chat.example.org/api/messages' -Method Post -Headers @{ Authorization = 'Bearer EXAMPLE-DEMO-ONLY' }
`;

const task = (id) => "task/" + encodeURIComponent(id);

/** differs opens a person whose systems disagree, with the form that brings them up to date. */
async function differs(p) {
  await p.locator("#find").fill("Felix Novak");
  await p.waitForTimeout(900);
  await p.keyboard.press("Enter");
  await p.getByRole("button", { name: /^(Bring it up to date|Adu la zi)$/ }).click();
  await p.waitForTimeout(900);
}

/** pages lists every page: [name, address, what to do there]. */
export function pages(at) {
  const unlock = async (p) => {
    await p.locator("main form input").first().fill("Priya Nair");
    await p.locator("main button", { hasText: "Priya Nair" }).first().click();
  };
  const checkScript = async (p) => {
    await p.locator("main textarea").first().fill(oldScript);
    await p.locator("main button.primary").first().click();
    await p.locator("main button.mark").first().waitFor();
    await p.waitForTimeout(900);
  };
  // The app keeps only a few given tables in memory, so the pages that give one take turns.
  let turn = Promise.resolve();
  const inTurn = (f) => (p) => {
    const mine = turn.then(() => f(p));
    turn = mine.catch(() => {});
    return mine;
  };
  const paste = async (p) => {
    await p.locator("main button", { hasText: /Paste rows|Lipește rânduri/ }).click();
    await p.locator("main textarea").fill("Account\tteam\nmei.chen\tResearch\nhana.sato\tSales\nnoor.haddad\tSupport\n");
    await p.locator("main button", { hasText: /Use these rows|Folosește aceste rânduri/ }).click();
    await p.locator("main table, main select").first().waitFor();
    await p.waitForTimeout(400);
  };
  const checkRows = async (p) => {
    await paste(p);
    await p.locator("main select").first().selectOption("Account");
    await p.locator("main button.primary").last().click();
    await p.locator("main input[type=checkbox]").first().waitFor();
    await p.waitForTimeout(600);
  };
  const all = [
    ["waiting", "approvals"],
    ["doing", "tasks", async (p) => {
      const at = new Date(Date.now() - 90_000).toISOString();
      const work = (w) => ({ since: at, count: 0, asked_by: "you", who: "Priya Nair", stoppable: true, ...w });
      await p.route("**/api/doing*", (route) => route.request().url().includes("after=") ? undefined : route.fulfill({ contentType: "application/json", body: JSON.stringify({
        revision: "1",
        now: [work({ id: "a", kind: "task", what: "Doing “Turn off people who left”", step: "Turn the account off", system: "staff-directory", count: 12, total: 240, of: "row", stoppable: false }),
          work({ id: "b", kind: "call", what: "Looking for people in helpdesk", asked_by: "tool", who: "your AI tool", stoppable: false }),
          work({ id: "c", kind: "list", what: "Reading the people of staff-directory", system: "staff-directory", count: 1211366, of: "person" })],
        just: [{ what: "Read the list from helpdesk", when: at, state: "finished", outcome: "Finished", took_ms: 7400 }, { what: "Accounts like the HR list", when: at, state: "waiting", outcome: "Waits for you" }],
        next: [{ what: "Read the list from shared-files", when: new Date(Date.now() + 600_000).toISOString() }, { what: "Check for integration updates" }],
      }) }));
      await p.reload();
      await p.locator("button.doing").click();
      await p.locator("#doing-next").waitFor();
    }],
    ["box", "tasks", async (p) => { await box(p); await p.waitForTimeout(300); }],
    ["box-names", "tasks", async (p) => {
      await box(p);
      await p.evaluate(() => {
        const names = new DataTransfer();
        names.setData("text/plain", "Priya Nair\nMei Chen\nNobody Atall");
        document.activeElement.dispatchEvent(new ClipboardEvent("paste", { clipboardData: names, bubbles: true, cancelable: true }));
      });
      // "Let go" can be pressed from the start, the main button only once every name was looked for.
      await p.locator("section[aria-labelledby=find-names] .primary:enabled").waitFor();
      await p.waitForTimeout(300);
    }],
    ["find", "find"],
    ["find-chosen", "find", async (p) => {
      await p.locator("#find").fill("people in chat");
      await p.waitForTimeout(700);
      for (const key of ["Control+Enter", "ArrowDown", "Control+Enter"]) await p.keyboard.press(key);
      await p.waitForTimeout(500);
    }],
    ["find-do", "find", async (p) => { await p.locator("#find").fill("new password for mei"); await p.waitForTimeout(900); }],
    ["find-results", "find", async (p) => { await p.locator("#find").fill("Priya Nair"); await p.waitForTimeout(900); }],
    ["find-nothing", "find", async (p) => { await p.locator("#find").fill("Zzyzx"); await p.waitForTimeout(6000); }],
    ["person", "find", async (p) => {
      await p.locator("#find").fill("Priya Nair");
      await p.waitForTimeout(900);
      await p.keyboard.press("Enter");
      await p.waitForTimeout(900);
    }],
    ["person-differs", "find", (p) => differs(p)],
    ["thing", "find", async (p) => {
      await p.locator("#find").fill("laptop");
      await p.waitForTimeout(900);
      await p.keyboard.press("Enter");
      await p.waitForTimeout(900);
    }],
    ["people", "people"],
    ["people-left", "people/left"],
    ["reviews", "reviews"],
    ["review", at.review],
    ["copy", "copy"],
    ["copy-done", "copy", async (p) => {
      await p.locator("textarea").first().fill("Hi, Mei Chen (mei.chen@example.org, +40 721 555 014) can't open the shared calendar. Any idea what to check?");
      await p.locator("main button.primary").first().click();
      await p.waitForTimeout(900);
    }],
    ["tasks", "tasks"],
    ["tasks-rows", "tasks", (p) => lists(p, listed())],
    ["tasks-by-hand", "by-hand"],
    ["tasks-stopped", "tasks", async (p) => { await lists(p, listed()); await p.locator("#task-rows button").first().click(); await p.waitForTimeout(700); }],
    ["tasks-pane", "tasks", async (p) => { await p.locator("#task-rows button", { hasText: "Teams every night" }).click(); await p.waitForTimeout(700); }],
    ["tasks-checked", "tasks", async (p) => {
      await p.locator("#task-rows button", { hasText: "Teams every night" }).click();
      await p.locator("#task-pane button.primary").click();
      await p.locator("#task-pane .said").waitFor();
      await p.waitForTimeout(500);
    }],
    ["task", task("task:staff-directory:unlock")],
    ["task-big", task("recipe:someone_leaving")],
    ["task-check", task("task:staff-directory:unlock"), async (p) => { await unlock(p); await p.locator("main button.primary").first().click(); await p.waitForTimeout(1200); }],
    ["task-list", "task-list/" + encodeURIComponent("task:staff-directory:unlock")],
    ["run", at.run],
    ["run-report", at["run-report"]],
    ["own-task", "own-task/new"],
    ["own-task-steps", at["own-task-steps"], async (p) => {
      await p.locator('main [data-step="told"] [data-part="run"]').click();
      await p.locator("dd .hole").last().click();
      await p.waitForTimeout(1500);
    }],
    ["own-task-offer", at["own-task-steps"], async (p) => {
      await p.locator("main button", { hasText: /Offer it to everybody|Oferă tuturor/ }).click();
      await p.locator("#offer").waitFor();
      await p.waitForTimeout(900);
    }],
    ["own-task-source", at["own-task-source"], async (p) => {
      await p.locator('main .es button').filter({ hasText: /People/ }).first().click();
      await p.locator("main button", { hasText: /Choose where it is read|Alege de unde se citește/ }).first().click();
      await p.waitForTimeout(900);
    }],
    ["task-table", at["task-table"], inTurn(paste)],
    ["task-ticks", at["task-table"], inTurn(async (p) => { await checkRows(p); await p.locator("main input[type=checkbox]").first().click(); await p.waitForTimeout(900); })],
    ["task-stopped", at["task-stopped"], inTurn(checkRows)],
    ["beside", at.beside],
    ["beside-wait", at["beside-wait"]],
    ["beside-start", at["beside-start"]],
    ["beside-night", at["beside-night"]],
    ["beside-file", at["beside-file"]],
    ["beside-columns", at["beside-columns"]],
    ["open-task", "open-task"],
    ["script", "script"],
    ["script-copy", "script", checkScript],
    ["script-stand-in", "script", async (p) => { await checkScript(p); await p.locator("main button.mark").first().click(); await p.waitForTimeout(400); }],
    ["script-handed", at.script],
    ["checkups", "checkups"],
    ["checkup", at.checkup],
    ["routines", "routines"],
    ["routine-new", "routine/new"],
    ["routine", at.routine],
    ["routine-brake", at["routine-brake"]],
    ["activity", "activity"],
    ["activity-sessions", "sessions"],
    ["approval", at.approval],
    ["approval-task", at["approval-task"]],
    ...[1, 6, 20].map((n) => [`approval-steps-${n}`, "approvals/steps-" + n, (page) => waits(page, [leaving(n)])]),
    ["waiting-group", "approvals", async (p) => { await p.locator("nav a", { hasText: /requests|cereri/ }).first().click(); await p.waitForTimeout(600); }],
    ["waiting-ai", "approvals/a", async (p) => { await waits(p, [change("a"), stopped()]); await p.locator(".views button").nth(1).click(); }],
    ["waiting-stopped", "approvals/stopped", (p) => waits(p, [change("a"), stopped()])],
    ["waiting-after", "approvals/a", async (p) => { await waits(p, [change("a")]); await p.locator(".answer button.primary").click(); await p.waitForTimeout(600); }],
    ["waiting-phone", "approvals", async (p) => {
      await p.addInitScript(() => Object.defineProperty(window, "incentruScope", { get: () => "approvals", set() {} }));
      await waits(p, [change("a"), change("b", { state: "used", decided: ago(60), requested: ago(65), summary: "Unlock Priya Nair’s account" })]);
    }],
    ["waiting-empty", "approvals", (p) => waits(p, [])],
    ["session", at.session],
    ["activity-collected", "sessions", collected],
    ["session-collected", at.session, collected],
    ["session-detail", at.session && at.session + "/1"],
    ["systems", "systems"],
    ["system", "connections/staff-directory"],
    ["system-shop", "connections/shop"],
    ["system-add-action", "connections/shop", async (page) => {
      const own = page.locator(".own");
      await own.locator("> .buttons button").last().click();
      await own.locator(".card > .buttons button").nth(1).click();
      await own.locator(".seg button").last().click();
      await page.locator("#own-address").fill("/orders/{order}");
      await own.locator("fieldset .buttons button").first().click();
      await own.locator(".card > .buttons button").first().click();
      await page.waitForTimeout(500);
    }],
    ["connect", "connect"],
    ["connect-one", "connect/zendesk"],
    ["connect-website", "connect/website"],
    ["add-sites", "add-sites"],
    ["clients", "clients"],
    ["settings", "settings"],
    ["privacy", "privacy"],
    ["privacy-system", "privacy/staff-directory"],
    ["ai-tools", "ai-tools"],
    ["safety", "safety"],
    ["notifications", "notifications"],
    ["data", "data"],
    ["server", "server"],
    ["cloud", "cloud"],
    ["help", "health"],
    ["start", "start"],
    ["start-word", "start/quick", async (p) => {
      await p.locator(".kinds button").nth(2).click();
      await p.waitForTimeout(300);
    }],
    ["start-script", "start/quick", async (p) => { await dropScript(p); await p.waitForTimeout(700); }],
    ["start-task", "start/quick", async (p) => {
      await dropScript(p);
      await p.waitForTimeout(700);
      await p.locator(".buttons .primary").click();
      await p.waitForTimeout(600);
    }],
    ["start-ai", "start/quick", async (p) => {
      await dropScript(p);
      for (let i = 0; i < 2; i++) {
        await p.waitForTimeout(700);
        await p.locator(".buttons .primary").click();
      }
      await p.waitForTimeout(400);
    }],
  ];
  return all.filter(([, address]) => address).map(([name, address, press]) => ({ name, address, press }));
}
