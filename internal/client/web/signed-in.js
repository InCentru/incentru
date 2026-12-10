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
  // TEXT is the page's own translations: it does not load the Client's script.
  const TEXT = {
    ro: {
      'This page is part of signing in from incentru.': 'Această pagină face parte din conectarea din incentru.',
      'Start the sign-in again from the connection form.': 'Pornește conectarea din nou din formularul sistemului.',
      'You cancelled the sign-in.': 'Ai anulat conectarea.',
      'The sign-in did not finish.': 'Conectarea nu s-a terminat.',
      'You can close this tab and try again from the connection form.': 'Poți închide această filă și încerca din nou din formularul sistemului.',
      'You\'re signed in.': 'Te-ai conectat.',
      'You can close this tab. The connection form has what it needs.': 'Poți închide această filă. Formularul sistemului are tot ce îi trebuie.',
      'Finishing the sign-in…': 'Se termină conectarea…',
      'Signing in · incentru': 'Conectare · incentru',
    },
  };
  let lang = "en";
  try {
    const saved = localStorage.getItem("incentru.language") || "";
    const prefs = saved ? [saved] : (navigator.languages || [navigator.language || "en"]);
    for (const l of prefs) {
      const base = String(l).toLowerCase().split("-")[0];
      if (base === "en" || TEXT[base]) { lang = base; break; }
    }
  } catch (e) { /* storage unavailable: English */ }
  document.documentElement.lang = lang;
  const tr = (s) => (TEXT[lang] && TEXT[lang][s]) || s;
  const title = document.getElementById("si-title");
  title.textContent = tr('Finishing the sign-in…');
  document.title = tr('Signing in · incentru');
  const text = document.getElementById("si-text");
  if (!msg.state) {
    title.textContent = tr('This page is part of signing in from incentru.');
    text.textContent = tr('Start the sign-in again from the connection form.');
    return;
  }
  const channel = new BroadcastChannel("incentru-sign-in");
  channel.postMessage(msg);
  channel.close();
  if (msg.error) {
    title.textContent = msg.error === "access_denied" ? tr('You cancelled the sign-in.') : tr('The sign-in did not finish.');
    text.textContent = tr('You can close this tab and try again from the connection form.');
  } else {
    title.textContent = tr('You\'re signed in.');
    text.textContent = tr('You can close this tab. The connection form has what it needs.');
  }
  setTimeout(() => window.close(), 1200);
})();
