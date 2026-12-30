// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { globSync, readFileSync } from "node:fs";
import { afterEach, expect, test, vi } from "vitest";
import { useLanguage } from "../src/lib/i18n";
import { local } from "../src/lib/palette";
import { pickable, picks, type Offer } from "../src/places/systems";
import marketplace from "./marketplace.json";

// marketplace.json holds the search fields of additional connector.json files
// from InCentru/integrations at 17ffa1d. Read bundled integrations directly.
const bundled = globSync("../../connector/modules/*/connector.json")
  .map((path): Offer => JSON.parse(readFileSync(path, "utf8")));
const offers = marketplace.map((m) => ({ ...m, latest: "1" }));

afterEach(async () => {
  vi.unstubAllGlobals();
  await useLanguage("en");
});

const helpdesks = ["freshdesk", "glpi", "servicenow", "zammad", "zendesk"];
const directories = ["google_workspace", "microsoft_365", "entra_id", "keycloak", "ldap", "okta", "scim"];
const chats = ["discord", "matrix", "mattermost", "microsoft_teams", "slack", "telegram"];
const websites = ["website", "wordpress", "cloudflare", "moodle", "plausible"];

test.each(["en", "ro"])("system search puts names and categories first in %s", async (language) => {
  vi.stubGlobal("fetch", async () => new Response(readFileSync("../../i18n/ro.json", "utf8")));
  await useLanguage(language);
  const all = picks(bundled, offers, [], () => false);
  function check(en: string, ro: string, first: string[], absent: string[]) {
    const query = language === "ro" ? ro : en;
    const keys = pickable(all, query, "").map((p) => p.key);
    expect(keys.slice(0, first.length), query).toEqual(first);
    expect(keys.slice(0, 8).filter((key) => absent.includes(key)), query).toEqual([]);
  }

  check("helpdesk", "asistență", helpdesks, chats);
  check("tickets", "tichete", helpdesks, chats);
  check("support", "suport", helpdesks, chats);
  check("shop", "magazin", language === "ro" ? ["woocommerce", "prestashop", "shopify"] : ["shopify", "prestashop", "woocommerce"], chats);
  check("directory", "director", ["ldap", ...directories.filter((key) => key !== "ldap")], chats);
  check("people", "persoane", directories, ["github", "slack"]);
  check("accounts", "conturi", directories, ["discord"]);
  check("chat", "chat", chats, helpdesks);
  check("website", "site", websites, ["woocommerce", "shopify"]);
  check("backup", "backup", ["files"], ["nextcloud", "dropbox"]);
  check("ZENDESK", "ZENDESK", ["zendesk"], ["freshdesk", "glpi"]);
});

test("a category fits from the first letters of its words", () => {
  const all = picks(bundled, offers, [], () => false);
  const keys = (q: string) => pickable(all, q, "").map((p) => p.key);
  for (const q of ["helpd", "ticke", "suppo"]) expect(keys(q).slice(0, helpdesks.length), q).toEqual(helpdesks);
  expect(keys("director").slice(0, directories.length).sort()).toEqual([...directories].sort());
  expect(keys("repository").slice(0, 3)).toEqual(["gitea", "github", "gitlab"]);
});

test("family matches fill a short list and disappear at five stronger matches", () => {
  const all = picks(bundled, offers, [], () => false);
  const short = all.filter((p) => p.key !== "glpi");
  expect(pickable(short, "helpdesk", "").slice(4).map((p) => p.key)).toEqual(chats);
  expect(pickable(all, "helpdesk", "").map((p) => p.key)).toEqual(helpdesks);
});

test("Find or do searches configured names, products and categories together", () => {
  const connectors = [
    { key: "slack", name: "Slack", category: "chat" },
    { key: "desk", name: "ServiceNow", category: "helpdesk" },
  ];
  const connections = [{ name: "Chat", connector: "slack" }, { name: "IT", connector: "desk" }];
  const systems = (q: string) => local({ connectors, connections }, q)
    .find((group) => group.key === "systems")?.hits.map((h) => h.title);
  expect(systems("helpdesk")).toEqual(["IT", "Chat"]);
  expect(systems("IT service")).toEqual(["IT"]);
});
