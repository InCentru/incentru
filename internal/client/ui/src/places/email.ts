// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Setting up email from an address: what the address allows, and what is sent to set it up. Kept
// apart from the screen so it can be tested.

import type { ReachCandidate } from "../lib/types";

export interface MailServer { host: string; port: number; security: string; user: string }

/** EmailFound is what POST /api/email/find knows of an address. */
export interface EmailFound {
  address: string;
  way: "password" | "app_password" | "connection" | "none" | "unknown";
  provider?: string;
  send?: MailServer;
  read?: MailServer;
  /** The servers are on another domain than the address, so the person confirms them first. */
  elsewhere?: boolean;
  page?: string;
  steps?: string[];
  note?: string;
  /** The connection there is that sends this address's mail, or the system to add for it. */
  through?: ReachCandidate;
  connect?: { key: string; name: string; here?: boolean };
  /** The systems that already send and read this address. */
  have?: string;
  have_read?: string;
  /** Messages reach the person by email already. */
  told?: boolean;
}

export interface EmailProblem { title: string; fix?: string; page?: string; detail?: string }

/** EmailAdded is what POST /api/email/add set up; nothing when there is a problem. */
export interface EmailAdded {
  send?: string;
  read?: string;
  sent_to?: string;
  told?: boolean;
  problem?: EmailProblem;
  read_problem?: EmailProblem;
}

/** looksLikeEmail says whether what was typed is an email address. */
export const looksLikeEmail = (typed: string): boolean => /^[^\s@<>"]+@([\p{L}\p{N}]([\p{L}\p{N}-]*[\p{L}\p{N}])?\.)+\p{L}[\p{L}\p{N}-]+$/u.test(typed.trim());

/** canSend and canRead say what a password would set up that is not there yet. */
export const canSend = (f: EmailFound): boolean => !!f.send && !f.have;
export const canRead = (f: EmailFound): boolean => !!f.read && !f.have_read;

/** asksPassword says whether a password is all that is left to give. */
export const asksPassword = (f: EmailFound): boolean => (f.way === "password" || f.way === "app_password") && (canSend(f) || canRead(f));

/** edit is what is sent to set the address up. Reading is not left out where there is nothing else to set up. */
export function edit(f: EmailFound, password: string, read: boolean, tell: boolean) {
  const send = canSend(f);
  return {
    address: f.address,
    password,
    send: send ? f.send : null,
    read: canRead(f) && (read || !send) ? f.read : null,
    tell: send && tell,
  };
}
