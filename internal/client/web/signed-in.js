/*
 * Copyright 2026 The InCentru owners
 * SPDX-License-Identifier: Apache-2.0
 */

// The page a system's sign-in sends the browser back to. It hands what came back (the code and
// state, or the error) to the Client's tab that started the sign-in, and closes. It keeps
// nothing and asks the Client for nothing itself.
(function () {
  "use strict";
  const q = new URLSearchParams(location.search);
  history.replaceState(null, "", location.pathname);
  const msg = { state: q.get("state") || "", code: q.get("code") || "", error: q.get("error") || "",
    description: q.get("error_description") || "" };
  const title = document.getElementById("si-title");
  const text = document.getElementById("si-text");
  if (!msg.state) {
    title.textContent = "This page is part of signing in from incentru.";
    text.textContent = "Start the sign-in again from the connection form.";
    return;
  }
  const channel = new BroadcastChannel("incentru-sign-in");
  channel.postMessage(msg);
  channel.close();
  if (msg.error) {
    title.textContent = msg.error === "access_denied" ? "You cancelled the sign-in." : "The sign-in did not finish.";
    text.textContent = "You can close this tab and try again from the connection form.";
  } else {
    title.textContent = "You're signed in.";
    text.textContent = "You can close this tab. The connection form has what it needs.";
  }
  setTimeout(() => window.close(), 1200);
})();
