// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/InCentru/incentru/internal/client"
)

// window is the app's one window, which shows the Client. Closing it hides it.
type window interface {
	// show shows the window and brings it to the front, first loading link when it is not "".
	// origin is the Client's address, the only one the window shows. It is false where this
	// computer cannot show a window.
	show(link, origin string) bool
	// eval runs js in the page the window shows.
	eval(js string)
	// quit closes the window for good.
	quit()
}

// pageScript runs in every page the window loads, before the page's own. It sends what the
// window does not show itself to the app, through post: pages of other sites, which open in
// the browser, and files the page saves, which go to the Downloads folder.
const pageScript = `(function () {
  if (window.incentruApp) return;
  var post = function (m) { %s(JSON.stringify(m)); };
  var outside = function (u) { post({ open: u }); };
  window.incentruApp = {
    open: function (u) { outside(String(new URL(u, location.href))); },
    signIn: function () { post({ signIn: true }); },
    front: function () { post({ front: true }); },
    again: function () { post({ again: true }); }
  };
  // The page's content policy lets it fetch no blob: address, so the files it makes are kept
  // here until it lets go of them.
  var blobs = {}, make = URL.createObjectURL, drop = URL.revokeObjectURL;
  URL.createObjectURL = function (b) {
    var u = make.call(URL, b);
    if (b instanceof Blob) blobs[u] = b;
    return u;
  };
  URL.revokeObjectURL = function (u) { delete blobs[u]; drop.call(URL, u); };
  var handled = function (a) {
    var url;
    try { url = new URL(a.href, location.href); } catch (e) { return false; }
    if (a.hasAttribute("download") && blobs[url.href]) {
      var name = a.getAttribute("download") || "incentru.txt";
      var reader = new FileReader();
      reader.onload = function () {
        var d = String(reader.result);
        post({ save: { name: name, data: d.slice(d.indexOf(",") + 1) } });
      };
      reader.readAsDataURL(blobs[url.href]);
      return true;
    }
    if (url.protocol === "blob:" || url.protocol === "javascript:") return false;
    if (url.origin !== location.origin) { outside(url.href); return true; }
    if (a.target === "_blank") { location.href = url.href; return true; }
    return false;
  };
  document.addEventListener("click", function (e) {
    var a = e.target && e.target.closest ? e.target.closest("a[href]") : null;
    if (a && handled(a)) e.preventDefault();
  }, true);
  var click = HTMLAnchorElement.prototype.click;
  HTMLAnchorElement.prototype.click = function () { if (!handled(this)) click.call(this); };
  window.open = function (u) {
    if (!u) return null;
    var url = new URL(u, location.href);
    if (url.origin === location.origin) location.href = url.href;
    else if (url.protocol === "http:" || url.protocol === "https:") outside(url.href);
    return null;
  };
})();`

// pageMessage is what the page script sends.
type pageMessage struct {
	Open   string `json:"open"`
	SignIn bool   `json:"signIn"`
	// Front asks for the window, once the person is done with a page in the browser.
	Front bool `json:"front"`
	// Again asks for another try at starting the Client, from the page that says it did not start.
	Again bool `json:"again"`
	Save  *struct {
		Name string `json:"name"`
		// Data is the file's bytes as base64.
		Data string `json:"data"`
	} `json:"save"`
}

// maxPageMessage is the largest message read from the page: a whole file it saves, as base64.
const maxPageMessage = 32 << 20

// fromPage carries out what the page script sent.
func (a *app) fromPage(raw string) {
	var m pageMessage
	if len(raw) > maxPageMessage || json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	switch {
	case m.Open != "":
		openOutside(m.Open)
	case m.SignIn:
		a.signIn()
	case m.Front:
		a.showWindow("", "")
	case m.Again:
		a.tryAgain()
	case m.Save != nil:
		data, err := base64.StdEncoding.DecodeString(m.Save.Data)
		if err != nil {
			log.Printf("the file could not be read: %v", err)
			return
		}
		path, err := saveDownload(downloadsDir(), m.Save.Name, data)
		if err != nil {
			log.Printf("the file could not be saved: %v", err)
			return
		}
		reveal(path)
	}
}

// openOutside opens a page of another site in the browser.
func openOutside(raw string) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "mailto") {
		return
	}
	if err := client.OpenBrowser(u.String(), os.Getenv); err != nil {
		log.Printf("the browser could not be opened: %v", err)
	}
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._ -]+`)

// saveDownload writes data to a new file in dir named as the page asked, made safe.
func saveDownload(dir, name string, data []byte) (string, error) {
	name = strings.Trim(unsafeName.ReplaceAllString(filepath.Base(name), "-"), ". ")
	if len(name) > 100 {
		name = name[len(name)-100:]
	}
	if name == "" {
		name = "incentru.txt"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		path := filepath.Join(dir, name)
		if i > 1 {
			path = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return path, err
	}
	return "", errors.New("the Downloads folder has too many files of that name")
}

// downloadsDir is this user's Downloads folder.
func downloadsDir() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "linux" {
		// It answers the home folder itself where no Downloads folder is set.
		if out, err := exec.Command("xdg-user-dir", "DOWNLOAD").Output(); err == nil {
			if d := strings.TrimSpace(string(out)); filepath.IsAbs(d) && d != filepath.Clean(home) {
				return d
			}
		}
	}
	return filepath.Join(home, "Downloads")
}

// reveal shows the saved file in the system's file manager.
func reveal(path string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "-R", path)
	case "windows":
		cmd = exec.Command("explorer", "/select,"+path)
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(path))
	}
	if err := cmd.Start(); err == nil {
		go cmd.Wait()
	}
}
