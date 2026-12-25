# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
"""Has the incentru app make a copied text safe on macOS and Windows, and put the names back.

    python3 -I copy_command.py <dir with incentru and incentru-tray>

It asks with `incentru-tray --copy`, and with the shortcut's own keys on Windows. On macOS, where
a script may not press keys, it checks that macOS gave the shortcuts.
"""

import json
import os
import re
import subprocess
import sys
import tempfile
import time
import urllib.request

WINDOWS = os.name == "nt"
TRAY = os.path.join(os.path.abspath(sys.argv[1]), "incentru-tray" + (".exe" if WINDOWS else ""))
STATE = os.path.join(tempfile.mkdtemp(), "state")
os.mkdir(STATE, 0o700)
os.environ["INCENTRU_STATE_DIR"] = STATE
LETTER = "Blue Heron: write to mei.chen@example.org, says Ștefan"
SAFE = "[name 1]: write to [email 1], says [name 2]"


def powershell(script, **env):
    return subprocess.run(["powershell", "-NoProfile", "-STA", "-Command", "[Console]::OutputEncoding = [Text.Encoding]::UTF8; " + script],
                          env={**os.environ, **env}, check=True, capture_output=True, timeout=60).stdout.decode()


def copy(text):
    if WINDOWS:
        # With a web page's formatting too, as a browser copies.
        powershell("Add-Type -AssemblyName System.Windows.Forms; $d = New-Object System.Windows.Forms.DataObject; "
                   "$d.SetText($env:TEXT); $d.SetData('HTML Format', $env:TEXT); [System.Windows.Forms.Clipboard]::SetDataObject($d, $true)", TEXT=text)
    else:
        subprocess.run(["pbcopy"], input=text.encode(), env={**os.environ, "LC_CTYPE": "UTF-8"}, check=True)


def pasted():
    if WINDOWS:
        return powershell("[Console]::Out.Write((Get-Clipboard -Raw))")
    return subprocess.run(["pbpaste"], env={**os.environ, "LC_CTYPE": "UTF-8"}, check=True, capture_output=True).stdout.decode()


def fail(why):
    log = os.path.join(STATE, "tray.log")
    if os.path.exists(log):
        print(open(log, encoding="utf-8").read(), file=sys.stderr)
    sys.exit(f"copy_command.py: {why}")


def until(what, seconds, ready):
    end = time.time() + seconds
    while time.time() < end:
        got = ready()
        if got:
            return got
        time.sleep(0.5)
    fail(f"timed out: {what}")


def becomes(want):
    got = ""
    end = time.time() + 30
    while time.time() < end:
        got = pasted()
        if got == want:
            return
        time.sleep(0.5)
    fail(f"the clipboard holds {got!r}, want {want!r}")


def ask(method, path, body=None, token=""):
    with open(os.path.join(STATE, "client.json"), encoding="utf-8") as f:
        c = json.load(f)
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


def main():
    sys.stdout.reconfigure(encoding="utf-8")
    tray = subprocess.Popen([TRAY, "--background"])
    try:
        until("the Client answers", 90, client_runs)
        token = re.search(r"[#&?]t(?:oken)?=([^&]+)", ask("POST", "/api/link", {})["url"])
        session = ask("POST", "/api/session", {"token": token[1]})["session"]
        ask("PUT", "/api/copies/words", {"words": ["Blue Heron", "Ștefan"]}, session)

        copy(LETTER)
        subprocess.run([TRAY, "--copy", "safe"], check=True, timeout=30)
        becomes(SAFE)
        if WINDOWS and "HTML Format" in powershell("Add-Type -AssemblyName System.Windows.Forms; "
                                                   "[System.Windows.Forms.Clipboard]::GetDataObject().GetFormats()"):
            fail("the clipboard still has a formatted copy")
        copy("[email 1] thanks [Name 2]")
        subprocess.run([TRAY, "--copy", "back"], check=True, timeout=30)
        becomes("mei.chen@example.org thanks Ștefan")
        print("ok: --copy did both")

        ask("PUT", "/api/machine/shortcuts", {"on": True}, session)
        until("the shortcuts are on", 30, lambda: ask("GET", "/api/app")["shortcuts"]["state"] == "on")
        print("ok: the shortcuts are on")
        if WINDOWS:
            copy(LETTER)
            powershell("Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.SendKeys]::SendWait('^%+c')")
            becomes(SAFE)
            print("ok: the shortcut made it safe")
        log = os.path.join(STATE, "tray.log")
        if os.path.exists(log):
            with open(log, encoding="utf-8") as f:
                words = f.read()
            for word in ("Heron", "example.org", "name 1"):
                if word in words:
                    fail(f"tray.log holds {word!r}")
    finally:
        subprocess.run([TRAY, "--quit"], check=False, timeout=30)
        try:
            tray.wait(20)
        except subprocess.TimeoutExpired:
            tray.kill()


main()
