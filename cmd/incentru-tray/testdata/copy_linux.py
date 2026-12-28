# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
"""Copies text in a browser, has the incentru app make it safe, and pastes it back.

    python3 -I copy_linux.py <dir with incentru and incentru-tray> <folder for screenshots>

It needs an X display, a session bus, xdotool, gdbus and Chrome (CHROME names another one).
The text is copied and pasted with real key presses. It goes through the shortcuts, the tray
menu and `incentru-tray --copy`, and fails when a real value stays in what is pasted.
"""

import http.server
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request

APP, SHOTS = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2])
STATE = tempfile.mkdtemp()
os.environ["INCENTRU_STATE_DIR"] = STATE
SECRET = "ghp_" + "a1B2c3D4e5" * 4
LETTER = f"Blue Heron: call Mei Chen on +40 722 000 111 or write to mei.chen@example.org. Key {SECRET}"
REAL = ["Blue", "Heron", "Mei", "Chen", "722", "example.org", "ghp_"]
SAFE = "[name 1]: call [name 2] on [phone 1] or write to [email 1]. Key [left out]"

PAGE = """<!doctype html><title>Chat</title><div id=box contenteditable></div><script>
const box = document.getElementById("box");
box.addEventListener("paste", (e) => {
  e.preventDefault();
  fetch("/pasted", {method: "POST", body: JSON.stringify({
    text: e.clipboardData.getData("text/plain"), html: e.clipboardData.getData("text/html")})});
});
document.addEventListener("copy", () => fetch("/copied", {method: "POST", body: String(window.turn)}));
async function next() {
  const {text, turn} = await (await fetch("/text")).json();
  if (turn !== window.turn) {
    window.turn = turn;
    box.innerHTML = "<b></b>";
    box.firstChild.textContent = text;
    box.focus();
    await fetch("/ready", {method: "POST", body: String(turn)});
  }
  box.focus();
}
setInterval(next, 200);
</script>"""

chat = {"text": "", "turn": 0, "ready": 0, "copied": 0, "pasted": None}


class Chat(http.server.BaseHTTPRequestHandler):
    def answer(self, body, kind="application/json"):
        self.send_response(200)
        self.send_header("Content-Type", kind + "; charset=utf-8")
        self.end_headers()
        self.wfile.write(body.encode())

    def do_GET(self):
        if self.path == "/text":
            self.answer(json.dumps({"text": chat["text"], "turn": chat["turn"]}))
        else:
            self.answer(PAGE, "text/html")

    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"])).decode()
        if self.path in ("/ready", "/copied"):
            chat[self.path[1:]] = int(body)
        else:
            chat["pasted"] = json.loads(body)
        self.answer("{}")

    def log_message(self, *args):
        pass


def fail(why):
    subprocess.run(["import", "-window", "root", f"{SHOTS}/copy-failed.png"], check=False)
    log = os.path.join(STATE, "tray.log")
    if os.path.exists(log):
        print(open(log).read(), file=sys.stderr)
    sys.exit(f"copy_linux.py: {why}")


def until(what, seconds, ready):
    end = time.time() + seconds
    while time.time() < end:
        got = ready()
        if got:
            return got
        time.sleep(0.2)
    fail(f"timed out: {what}")


def ask(method, path, body=None, token=""):
    c = json.load(open(os.path.join(STATE, "client.json")))
    req = urllib.request.Request(f"http://127.0.0.1:{c['port']}{path}", method=method,
                                 data=None if body is None else json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json", "Authorization": "Bearer " + (token or c["key"])})
    with urllib.request.urlopen(req, timeout=10) as res:
        return json.load(res)


def client_runs():
    try:
        return ask("GET", "/api/app")
    except (OSError, ValueError, KeyError):
        return None


def press(*keys):
    subprocess.run(["xdotool", "key", "--clearmodifiers", *keys], check=True)


def copy(text):
    """Shows text in the page and copies it with Ctrl+C, bold and all."""
    chat["text"], chat["turn"] = text, chat["turn"] + 1
    until("the page shows the text", 20, lambda: chat["ready"] == chat["turn"])

    def copied():
        # A window that just opened can miss the first keys.
        press("ctrl+a")
        press("ctrl+c")
        time.sleep(0.3)
        return chat["copied"] == chat["turn"]
    until("the browser copies the text", 10, copied)


def paste():
    chat["pasted"] = None
    press("ctrl+v")
    return until("the page gets the paste", 10, lambda: chat["pasted"])


def pasted_becomes(want):
    got = {}

    def same():
        got.update(paste())
        return got["text"] == want
    end = time.time() + 20
    while time.time() < end:
        if same():
            if got["html"]:
                fail(f"the clipboard still has a formatted copy: {got['html']}")
            return
        time.sleep(0.5)
    fail(f"pasted {got.get('text')!r}, want {want!r}")


def menu_item(label):
    """Clicks an item of the app's tray menu, as a desktop's panel does."""
    names = subprocess.check_output(["gdbus", "call", "--session", "--dest", "org.freedesktop.DBus", "--object-path",
                                     "/org/freedesktop/DBus", "--method", "org.freedesktop.DBus.ListNames"], text=True)
    name = re.search(r"org\.kde\.StatusNotifierItem-\d+-\d+", names)
    if not name:
        fail("the tray menu is not on the session bus")
    call = ["gdbus", "call", "--session", "--dest", name[0], "--object-path", "/StatusNotifierItem/menu", "--method"]
    layout = subprocess.check_output([*call, "com.canonical.dbusmenu.GetLayout", "--", "0", "-1", "[]"], text=True)
    for item in re.finditer(r"\((?:int32 )?(\d+), \{([^{}]*)\}", layout):
        if f"'label': <'{label}'>" in item[2]:
            if "'enabled': <false>" in item[2]:
                fail(f"{label!r} is greyed out")
            subprocess.run([*call, "com.canonical.dbusmenu.Event", "--", item[1], "clicked", "<''>", "0"], check=True,
                           stdout=subprocess.DEVNULL)
            return
    fail(f"the menu has no {label!r}: {layout}")


def main():
    os.makedirs(SHOTS, exist_ok=True)
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Chat)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    tray = subprocess.Popen([f"{APP}/incentru-tray", "--background"])
    profile = tempfile.mkdtemp()
    chrome = os.environ.get("CHROME") or shutil.which("google-chrome") or shutil.which("chromium") or fail("no Chrome")
    browser = subprocess.Popen([chrome, "--no-sandbox", "--no-first-run", "--no-default-browser-check", "--disable-gpu",
                                f"--user-data-dir={profile}", "--window-size=900,600", f"--app=http://127.0.0.1:{server.server_port}/"],
                               stderr=subprocess.DEVNULL)
    try:
        until("the Client answers", 60, client_runs)
        token = re.search(r"[#&?]t(?:oken)?=([^&]+)", ask("POST", "/api/link", {})["url"])
        session = ask("POST", "/api/session", {"token": token[1]})["session"]
        ask("PUT", "/api/copies/words", {"words": ["Blue Heron", "Mei Chen"]}, session)
        ask("PUT", "/api/machine/shortcuts", {"on": True}, session)
        until("the shortcuts are on", 20, lambda: ask("GET", "/api/app")["shortcuts"]["state"] == "on")
        window = until("the browser opens", 30, lambda: subprocess.run(
            ["xdotool", "search", "--onlyvisible", "--name", "Chat"], capture_output=True, text=True).stdout.split())
        subprocess.run(["xdotool", "windowfocus", "--sync", window[-1]], check=True)

        for _ in range(5):
            copy(LETTER)
            if paste()["text"] == LETTER:
                break
            time.sleep(0.5)  # the clipboard can be a moment behind the browser
        if chat["pasted"]["text"] != LETTER or not chat["pasted"]["html"]:
            fail(f"the browser did not copy the letter: {chat['pasted']}")
        press("ctrl+alt+shift+c")
        pasted_becomes(SAFE)
        print("ok: the shortcut made it safe")

        copy("Dear [name 2], [Name 1] is ready. We wrote to [email 1].")
        press("ctrl+alt+shift+v")
        pasted_becomes("Dear Mei Chen, Blue Heron is ready. We wrote to mei.chen@example.org.")
        print("ok: the shortcut put the names back")

        copy("Is Mei Chen in? Ask jonas@example.org")
        menu_item("Make what I copied safe")
        pasted_becomes("Is [name 2] in? Ask [email 2]")
        copy("[email 2] says yes")
        menu_item("Put the names back in what I copied")
        pasted_becomes("jonas@example.org says yes")
        print("ok: the menu did both")

        copy("Blue Heron again")
        subprocess.run([f"{APP}/incentru-tray", "--copy", "safe"], check=True)
        pasted_becomes("[name 1] again")
        copy("[name 1] again")
        subprocess.run([f"{APP}/incentru-tray", "--copy", "back"], check=True)
        pasted_becomes("Blue Heron again")
        print("ok: --copy did both")

        # Off again: the keys do nothing.
        ask("PUT", "/api/machine/shortcuts", {"on": False}, session)
        time.sleep(5)
        copy("Blue Heron stays")
        press("ctrl+alt+shift+c")
        time.sleep(2)
        still = paste()["text"]
        if still != "Blue Heron stays":
            fail(f"the shortcut is off and still replaced the text: {still!r}")
        print("ok: the shortcut is off when turned off")

        subprocess.run(["import", "-window", "root", f"{SHOTS}/copy.png"], check=False)
        log = open(os.path.join(STATE, "tray.log")).read() if os.path.exists(os.path.join(STATE, "tray.log")) else ""
        for word in REAL + ["name 1"]:
            if word in log:
                fail(f"tray.log holds {word!r}")
    finally:
        browser.kill()
        subprocess.run([f"{APP}/incentru-tray", "--quit"], check=False)
        try:
            tray.wait(20)
        except subprocess.TimeoutExpired:
            tray.kill()


main()
