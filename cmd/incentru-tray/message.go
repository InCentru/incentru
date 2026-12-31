// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
)

// downloadURL is where the whole of InCentru is.
const downloadURL = "https://incentru.com/download"

// message is a page of the app's own, which the window shows when there is no Client to show.
type message struct {
	// title and text are the page's words in lang.
	title func(lang string) string
	text  func(lang string) string
	// detail is what the program itself said, as it said it.
	detail string
	// get offers the download, again another try and log the app's log.
	get, again, log bool
}

// messages serves the message the window shows. The page is on this computer only, at an address
// other programs cannot guess, and holds no sign-in: what its buttons ask reaches the app through
// the window, as from the Client's pages.
type messages struct {
	logPath string
	// owner is the language the owner chose, or "" to follow the computer.
	owner func() string

	mu     sync.Mutex
	now    message
	origin string
	key    string
	shown  int
}

// put makes m the message to show and returns its address and the address of its site.
func (s *messages) put(m message) (link, origin string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.origin == "" {
		key := make([]byte, 16)
		if _, err := rand.Read(key); err != nil {
			return "", "", err
		}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", "", err
		}
		s.key, s.origin = hex.EncodeToString(key), "http://"+ln.Addr().String()
		go http.Serve(ln, s.handler())
	}
	s.now = m
	s.shown++ // a new address each time, so the window loads it anew
	return fmt.Sprintf("%s/%s/?n=%d", s.origin, s.key, s.shown), s.origin, nil
}

func (s *messages) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /"+s.key+"/{$}", s.page)
	mux.HandleFunc("GET /"+s.key+"/icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(iconLarge)
	})
	mux.HandleFunc("GET /"+s.key+"/log", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(tail(s.logPath, 0, 64<<10)))
	})
	return mux
}

func (s *messages) page(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	m := s.now
	s.mu.Unlock()
	lang := s.owner()
	if lang == "" {
		// The window knows the computer's language also where the environment does not say it.
		if lang = i18n.System(); lang == i18n.English {
			lang = cmp.Or(i18n.Pick(r.Header.Get("Accept-Language")), lang)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; connect-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	_ = messagePage.Execute(w, map[string]any{
		"Lang": lang, "Title": m.title(lang), "Text": m.text(lang), "Detail": m.detail,
		"Get": m.get, "Again": m.again, "Log": m.log, "URL": downloadURL, "Path": s.logPath,
		"GetLabel": i18n.T(lang, "Get InCentru"), "AgainLabel": i18n.T(lang, "Try again"),
		"LogLabel": i18n.T(lang, "Show the log"), "Starting": i18n.T(lang, "incentru is starting…"),
		"NoLog": i18n.T(lang, "The log is empty."),
	})
}

var messagePage = template.Must(template.New("message").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<title>{{.Title}}</title>
<style>
:root{--bg:#111215;--t1:#eceef1;--t2:#a5aab3;--ln:rgba(255,255,255,.16);--btn:rgba(255,255,255,.08);--btnh:rgba(255,255,255,.13);--ac:#4c8dff;--ach:#6a9fff;--acx:#06101f;color-scheme:dark}
@media (prefers-color-scheme:light){:root{--bg:#fff;--t1:#17181c;--t2:#545963;--ln:rgba(15,18,25,.2);--btn:rgba(15,18,25,.06);--btnh:rgba(15,18,25,.1);--ac:#2f66d6;--ach:#2857bd;--acx:#fff;color-scheme:light}}
*{box-sizing:border-box}
[hidden]{display:none!important}
body{margin:0;min-height:100vh;display:grid;place-items:center;padding:24px;background:var(--bg);color:var(--t1);font:14px/1.5 "IBM Plex Sans",ui-sans-serif,system-ui,sans-serif}
main{width:100%;max-width:440px}
main.wide{max-width:860px}
img{display:block;width:40px;height:40px;margin-bottom:16px}
h1{margin:0 0 6px;font-size:18px;line-height:1.35;font-weight:600}
p{margin:0;color:var(--t2);overflow-wrap:anywhere}
pre{margin:12px 0 0;padding:10px 12px;border:1px solid var(--ln);border-radius:6px;font:12px/1.5 "IBM Plex Mono",ui-monospace,monospace;white-space:pre-wrap;overflow-wrap:anywhere}
#log pre{max-height:50vh;overflow:auto}
#log p{margin-top:16px;font-size:12px}
.do{display:flex;flex-wrap:wrap;gap:8px;margin-top:20px}
button,.do a{font:inherit;min-height:34px;padding:6px 14px;border:0;border-radius:6px;background:var(--btn);color:var(--t1);text-decoration:none;cursor:pointer}
button:hover,.do a:hover{background:var(--btnh)}
.first,.do a.first{background:var(--ac);color:var(--acx)}
.first:hover,.do a.first:hover{background:var(--ach)}
button:disabled{opacity:.6;cursor:default}
:focus-visible{outline:2px solid var(--ac);outline-offset:2px}
</style>
</head>
<body>
<main>
<img src="icon.png" alt="">
<h1>{{.Title}}</h1>
{{if .Text}}<p>{{.Text}}</p>{{end}}
{{if .Detail}}<pre>{{.Detail}}</pre>{{end}}
<div class="do">
{{if .Get}}<a class="first" href="{{.URL}}">{{.GetLabel}}</a>{{end}}
{{if .Again}}<button class="first" id="again">{{.AgainLabel}}</button>{{end}}
{{if .Log}}<button id="show" aria-expanded="false" aria-controls="log">{{.LogLabel}}</button>{{end}}
</div>
<section id="log" hidden aria-live="polite"><p>{{.Path}}</p><pre tabindex="0"></pre></section>
</main>
<script>
(function () {
  var again = document.getElementById("again"), show = document.getElementById("show");
  if (again) again.onclick = function () {
    again.disabled = true;
    again.textContent = {{.Starting}};
    window.incentruApp.again();
  };
  if (show) show.onclick = function () {
    var box = document.getElementById("log"), text = box.querySelector("pre");
    box.hidden = !box.hidden;
    show.setAttribute("aria-expanded", String(!box.hidden));
    document.querySelector("main").className = box.hidden ? "" : "wide";
    if (!box.hidden) fetch("log").then(function (r) { return r.text(); }).then(function (t) {
      text.textContent = t || {{.NoLog}};
      text.scrollTop = text.scrollHeight;
    });
  };
})();
</script>
</body>
</html>
`))

// ownerLang is the language chosen in Settings for stateDir, or "" when none was. It makes no
// folder where there is none.
func ownerLang(stateDir string) string {
	if _, err := os.Stat(filepath.Join(stateDir, local.DataFile)); err != nil {
		return ""
	}
	store, err := local.Open(stateDir)
	if err != nil {
		return ""
	}
	data, err := store.Load()
	if err != nil || !i18n.IsSupported(data.Settings.Language) {
		return ""
	}
	return data.Settings.Language
}
