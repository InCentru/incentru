// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Where incentru can run day and night, and the steps on each kind of machine.

import { N_ } from "./i18n";
import type { ServerSetUp } from "./types";

export type Place = "nas" | "small" | "rented";

export const PLACE_KEYS: Place[] = ["nas", "small", "rented"];

export const isPlace = (arg: string | null | undefined): arg is Place => PLACE_KEYS.includes(arg as Place);

export const PLACES: Record<Place, { name: string; line: string; title: string; ask: string }> = {
  nas: { name: N_("A NAS"), line: N_("Synology, Unraid, Umbrel and others"), title: N_("Run incentru on a NAS"), ask: N_("Which one do you have?") },
  small: { name: N_("A small computer"), line: N_("One at home or in the office that stays on"), title: N_("Run incentru on a small computer"), ask: N_("What does it run?") },
  rented: { name: N_("A rented server"), line: N_("One in a data centre, from a hosting company"), title: N_("Run incentru on a rented server"), ask: "" },
};

/** Step is one thing to do; copy is a text to copy for it, or the key of one
 * the app is given (copyFor). */
export interface Step {
  text: string;
  copy?: string;
}

export interface Machine {
  id: string;
  place: Place;
  /** A product's own name, or a text to translate. */
  name: string;
  steps: Step[];
  /** The steps were written from the product's documentation alone. */
  untried?: boolean;
}

// The preceding installer puts the command here, even when sudo skips /usr/local/bin.
const SERVICE = "sudo /usr/local/bin/incentru server install\nsudo /usr/local/bin/incentru server pair";
const TYPE_IT = N_("Come back here, choose Connect to it, and type this machine's address and the code.");

export const MACHINES: Machine[] = [
  {
    id: "synology", place: "nas", name: "Synology", untried: true,
    steps: [
      { text: N_("In Package Center, install Container Manager. It needs DSM 7.2 or later.") },
      { text: N_("In File Station, make a folder for incentru, such as docker/incentru, and in it a folder called data.") },
      { text: N_("In Container Manager, open Project and choose Create. Call it incentru, pick the folder you made as its path, choose to create the compose file there, and paste this:"), copy: "compose" },
      { text: N_("Finish the steps and start the project. Then open Container, choose incentru, Details and Log. It shows a pairing code, which works once, for 10 minutes.") },
      { text: TYPE_IT },
    ],
  },
  {
    id: "unraid", place: "nas", name: "Unraid", untried: true,
    steps: [
      { text: N_("In Unraid's terminal, run this. It saves the incentru template among your own:"), copy: "unraid" },
      { text: N_("Open Docker, choose Add Container, pick incentru under User templates and choose Apply.") },
      { text: N_("Click the incentru icon and open Logs. They show a pairing code, which works once, for 10 minutes.") },
      { text: TYPE_IT },
    ],
  },
  {
    id: "umbrel", place: "nas", name: "Umbrel", untried: true,
    steps: [
      { text: N_("Open the terminal in Umbrel's settings and make a folder for incentru:"), copy: "mkdir -p ~/incentru && cd ~/incentru && nano compose.yaml" },
      { text: N_("Paste this, save it with Ctrl-O and leave with Ctrl-X:"), copy: "compose" },
      { text: N_("Start it and show its log, which has a pairing code that works once, for 10 minutes:"), copy: "sudo docker compose up -d\nsudo docker logs incentru" },
      { text: TYPE_IT },
    ],
  },
  {
    id: "casaos", place: "nas", name: "CasaOS", untried: true,
    steps: [
      { text: N_("Next to Apps, choose the plus sign and Install a customized app. Choose Import, then Docker Compose, and paste this:"), copy: "compose" },
      { text: N_("Change ./data to /DATA/AppData/incentru, choose Submit and install it.") },
      { text: N_("Open the app's settings, then Terminal & Logs. The log shows a pairing code, which works once, for 10 minutes. Restart the app for a new one.") },
      { text: TYPE_IT },
    ],
  },
  {
    id: "home-assistant", place: "nas", name: "Home Assistant", untried: true,
    steps: [
      { text: N_("This needs Home Assistant OS. Copy the folder deploy/home-assistant/incentru from incentru's source into the addons folder of Home Assistant, such as over Samba.") },
      { text: N_("In Home Assistant, open Settings, Apps, Install app. Check for updates in the menu at the top, and install incentru from the local apps.") },
      { text: N_("Start it and open its Log. It shows a pairing code, which works once, for 10 minutes.") },
      { text: TYPE_IT },
    ],
  },
  {
    id: "docker", place: "nas", name: N_("Another with Docker"),
    steps: [
      { text: N_("Make a folder for incentru, and save this in it as compose.yaml:"), copy: "compose" },
      { text: N_("In that folder, start it and show its log:"), copy: "docker compose up -d\ndocker compose logs" },
      { text: N_("The log shows a pairing code, which works once, for 10 minutes. Restart the container for a new one.") },
      { text: TYPE_IT },
    ],
  },
  {
    id: "linux", place: "small", name: "Linux",
    steps: [
      { text: N_("In a terminal on that computer, install incentru:"), copy: "install" },
      { text: N_("Make it a service, which starts with the computer, and get a pairing code:"), copy: SERVICE },
      { text: TYPE_IT },
    ],
  },
  {
    id: "macos", place: "small", name: "macOS",
    steps: [
      { text: N_("In System Settings, under Energy, keep the Mac from sleeping by itself.") },
      { text: N_("In a terminal on that Mac, install incentru:"), copy: "install" },
      { text: N_("Make it a service, which starts with the computer, and get a pairing code:"), copy: SERVICE },
      { text: TYPE_IT },
    ],
  },
  {
    id: "windows", place: "small", name: "Windows",
    steps: [
      { text: N_("Install incentru on that computer with the Windows setup, and keep the computer from sleeping in its power settings.") },
      { text: N_("Open Terminal as an administrator, make incentru a service and get a pairing code:"), copy: "incentru server install\nincentru server pair" },
      { text: TYPE_IT },
    ],
  },
  {
    id: "rented", place: "rented", name: "Linux",
    steps: [
      { text: N_("Choose a small server with Ubuntu or Debian; the smallest is enough. Connect to it with the ssh command your hosting company shows.") },
      { text: N_("Install incentru:"), copy: "install" },
      { text: N_("Make it a service, which starts with the server, and get a pairing code:"), copy: SERVICE },
      { text: N_("If the hosting company has a firewall in front of the server, open TCP port 7438 there.") },
      { text: N_("Come back here, choose Connect to it, and type the server's public address and the code.") },
    ],
  },
];

/** copyFor is the text a step gives to copy, the compose file with routines on the time of this computer. */
export function copyFor(copy: string, given: ServerSetUp, zone: string | undefined): string {
  if (copy === "install" || copy === "unraid") return given[copy];
  if (copy !== "compose") return copy;
  return zone && /^[A-Za-z0-9_+/-]+$/.test(zone) ? given.compose.replace(/^(\s+TZ: ).*$/m, `$1"${zone}"`) : given.compose;
}
