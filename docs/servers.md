# Servers and Cloud

How to run incentru on a server, so routines run day and night and a team shares one incentru, and how to use it from the app on your computer.

A server is a machine that stays on: a small Linux box, a Mac that never sleeps, a Windows server. incentru runs there as the machine's own service. It does the routines you set up, it keeps the systems and their sign-ins, and the people on your team use it from the incentru app on their computers. Nothing needs an account.

## Install the service

Run these as an administrator:

```sh
curl -fsSL https://get.incentru.com | sudo sh
sudo incentru server install
```

On Arch Linux, you can replace the first line with `sudo pacman -U ./incentru_linux_amd64.pkg.tar.zst` after downloading the [package](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.pkg.tar.zst). Use `arm64` instead of `amd64` on Arm servers.

The first line installs incentru for the whole machine. Leave it out when a package installed it. The second one installs incentru as a service, starts it and starts it again after a restart. On Windows, install InCentru with its setup, then run the second one from a terminal opened as administrator, without `sudo`.

If `sudo` answers `incentru: command not found`, as on Red Hat Enterprise Linux, type `sudo /usr/local/bin/incentru` instead of `sudo incentru`.
The service only starts from a program that root installed for the whole machine. From a copy in your own folder, `server install` stops and shows the two lines above.

| | Linux | macOS | Windows |
|---|---|---|---|
| Service | systemd | LaunchDaemon | Windows service |
| Runs as | the `incentru` system user | a named user: `--user NAME`, or the user who ran `sudo` | LocalService |
| Systems and settings | `/var/lib/incentru` | `/Library/Application Support/incentru` | `%ProgramData%\incentru` |
| Service settings | `/etc/incentru/incentru.env` | `incentru.env` in the state folder | `incentru.env` in the state folder |
| Lock file (`--locks-file`) | `/etc/incentru/locks.json` | `/etc/incentru/locks.json` | `%ProgramFiles%\incentru\locks.json` |
| Messages | the journal | `/Library/Logs/incentru/server.log` | `%ProgramData%\incentru\logs\server.log` |

Options:

- `--name NAME`: what to call the server. The default is the machine's name.
- `--listen ADDRESS`: the address and port apps connect on. The default is `:7438`. It is saved as `INCENTRU_PAIR_LISTEN`.
- `--no-discovery`: don't let apps on the local network find the server; they type its address instead. It is saved as `INCENTRU_PAIR_DISCOVERY=off`.
- `--user NAME`: macOS only, the user the service runs as.
- `--locks-file FILE`: a [lock file](locks.md) for the service.
- `--setup-key KEY` or `--setup-key-file FILE`: join InCentru Cloud, as described [below](#join-incentru-cloud-instead).

## In a container

On a NAS, or any machine with Docker, run the container image instead: see [Run incentru on a NAS or a small server](home-server.md). It shows its pairing code in the container's log.

## See that it runs

```sh
incentru server status    # whether it runs, and what it looks after
incentru server logs      # its latest messages; -f keeps showing new ones
```

## Connect the app

On the server:

```sh
sudo incentru server pair
```

It prints a code of 16 characters, the addresses the server can be reached on, and a link. The code works once, for 10 minutes. `--qr` also shows the link as a QR code. It also prints the server's key.

In the app on your computer, open **Settings**, **Server and team**, **Connect to a server**. The app lists the servers it finds on the local network under **On this network**: choose yours and type the code. If it isn't listed, type the server's address and the code, or paste the link into the address box. Check that the key under **Details** is the one the server printed.

A server found on the network only fills in the address. The code still proves which server answers, so another machine that claims the server's name can't pair in its place. A server listening only on a loopback address is never listed.

The app then has a switch at the top of the rail. Switch to the server to see its Tasks, Waiting for you, Activity and Systems. What you do there runs on the server. The real values appear only in the app, never on the server's terminal, and the AI never sees them. When a routine on the server waits for approval, the app tells you. The server itself can tell you by email, in a chat or on your phone: see [How to reach you](routines.md#how-to-reach-you).

To see and remove paired apps:

```sh
sudo incentru server apps
sudo incentru server unpair "Priya's laptop"
```

You can also choose **Disconnect** in the app. Either way, the app can no longer reach the server from its next request.

A paired app can't do everything on the server. Do these on the server itself, or with `incentru apply`: [update it](#update-it), change its addresses, set up AI tools or a local model on it, join or leave InCentru Cloud, and export or delete all its data. An app with full rights can bring a setup in: **Copy my setup** in **Server and team** copies your systems, tasks and routines to the server, which only adds what it doesn't have. See [Move your setup there](home-server.md#move-your-setup-there).

### Apps that only approve

Several people can pair their apps with one server. Someone who only needs to decide the changes waiting for approval can have an app that does just that:

```sh
sudo incentru server pair --approve-only
```

An app paired with that code sees only the changes waiting for approval on the server, and approves or rejects them. It can't see the server's systems, tasks, routines or activity, and the server refuses anything else it asks. To change what an app may do later:

```sh
sudo incentru server rights "Front desk" approve
sudo incentru server rights "Front desk" full
```

The new rights apply from the app's next request. `server apps` lists each app's rights. Apps paired without `--approve-only` have full rights.

The server records which app approved or rejected each change: Activity says "approved from Front desk", and the change shows **Decided from**. A change decided on the server itself names no app. The activity log keeps the app's name and its key's fingerprint (`app`, `app_key`), so two apps paired under the same name are told apart; [SIEM export](siem.md) sends them too.

Signing in to a system with one button works from a paired app too. The system's page opens in the browser on the app's computer, and the server finishes the sign-in and keeps the keys. Only a one-time code passes through the app's computer, and it is useless without a secret that never leaves the server. The app must be opened on its own computer (`127.0.0.1`), and the system's sign-in page must be reachable from there; otherwise paste a key instead.

A WordPress site sends a password instead of a code, so that password passes through the app's computer on its way to the server. The app hands it on once, only to the server that started the sign-in, and keeps nothing. A Nextcloud gives its password to the server directly, and the app may be open on any computer. See [Signing in with one button](security-model.md#signing-in-with-one-button).

### Apps of different people

In an organisation with [rules about who may do what](rules.md), each paired app belongs to a person. It shows only the
systems, tasks, runs and routines that person may use, and the server refuses anything else it asks. Only an administrator's
app can add systems or change the server's settings. An app the rules don't name shows one page that says so. An app
paired with `--approve-only` stays as narrow as it is: it decides only on changes its person may give the OK for.

### Links from an AI tool on the server

An AI tool that runs `incentru mcp` on the server's own folder gives links to the paired app, because an address on the
server would open nothing on your computer:

```
incentru://on/abcdefgh234567ab/approvals/k3m9p2xq (in the InCentru app: switch to the server office-server, then Waiting for you)
```

The link opens the app on your computer, which shows that server at that page. It names the server by the start of its
key's fingerprint, and the page. It holds no key and nothing about people, and it approves nothing. Where a link can't be
clicked, as in many terminals, the words after it lead to the same page.

- **The app isn't paired with that server.** It says so, and offers to connect to one. Nothing else changes.
- **No app is paired yet.** The answer says so and names `sudo incentru server pair`.
- **The paired apps may only approve.** Links to a change work. For the other pages, the answer says how to let an app
  do everything: `sudo incentru server rights NAME full`.

An app older than this kind of link doesn't follow it. Update the app, or go by the words.

## An address for AI tools

Give the server a dedicated name, such as `incentru.example.org`, and put a reverse proxy with a trusted
certificate in front of it. **An AI tool on a person's computer needs the office network or a VPN. An AI
that runs on the internet needs the address on the internet.** The app's relay carries no MCP traffic.

The address is off by default. On the machine running the service, run

```sh
sudo incentru settings ai-address --url https://incentru.example.org/mcp
sudo incentru doctor
```

The service reads the setting every two seconds. It listens for HTTP on `127.0.0.1:7439`, or on `:7439`
in a container. Use `--listen` to change this. Only the proxy should reach that port. In Docker, publish
`127.0.0.1:7439:7439` for a proxy on the host. Keep the public Host header and forward the whole origin,
including `/.well-known/` and the sign-in pages. Let event streams through as they arrive. Keep
authorization headers, request bodies and sign-in query strings out of proxy logs.

With Caddy, put this in the Caddyfile.

```caddyfile
incentru.example.org {
    reverse_proxy 127.0.0.1:7439 {
        flush_interval -1
    }
}
```

With nginx, use a dedicated HTTPS server block and the paths of your certificate and key.

```nginx
server {
    listen 443 ssl;
    server_name incentru.example.org;
    ssl_certificate /etc/nginx/incentru/fullchain.pem;
    ssl_certificate_key /etc/nginx/incentru/key.pem;
    access_log off;
    location / {
        proxy_pass http://127.0.0.1:7439;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header Connection "";
        proxy_buffering off;
        proxy_read_timeout 1h;
        proxy_send_timeout 1h;
    }
}
```

In the AI tool choose a remote MCP server with Streamable HTTP and enter the exact URL above. The
server rejects other host names and requests from pages on other sites.

- **On its own**, the server signs you in as its owner. In the paired app, open **Server and team**,
  find the server and choose **Show a code**. Only an app with full rights can do this. Check the name
  and return address of the tool in your browser. Enter the code only on your own server's page. It
  works once within ten minutes. To end access, choose **Disconnect** beside the tool. Unpairing the
  app or limiting it to approvals ends the sign-ins it gave.
- **In an organisation**, InCentru Cloud signs you in. The server needs the organisation's sign-in
  keys and [rules](rules.md) naming you. It refuses access without either. Pair your app and have its
  key assigned to you in the rules so links open your own activity and approvals.

`incentru doctor` checks the certificate, the configured address, its sign-in challenge and the sign-in
server's metadata from this machine. It cannot test the AI tool's route to the server or complete a
person's sign-in. Run `sudo incentru settings ai-address` to see the setting, or add `--off` to stop serving.

## Describe systems and routines in a file

To set up a server from a file, for example with a configuration tool, write the systems and routines down and apply them:

```yaml
systems:
  - name: website
    type: http
    settings: {base_url: https://www.example.org}
    secrets: {api_key: {env: WEBSITE_TOKEN}}   # or {file: /etc/incentru/secrets/website}
routines:
  - id: nightly-website-check
    name: Nightly website check
    when: {schedule: {every: day, at: "02:00"}}
    do: [{check: {watches: [site_down]}}, {tell: {summary: true}}]
```

```sh
sudo incentru apply --dry-run -f servers.yaml   # say what would change
sudo incentru apply -f servers.yaml
```

- `-f` takes a file, a folder (every `.yaml`, `.yml` and `.json` file in it) or `-` for standard input.
- A system has a `name`, its connector as `type`, `settings` and `secrets`, and can name the [client](clients.md) it is under as `client`, which is added when there is none (`""` takes it out). A routine is written as in [Routines](routines.md#routines-in-files), with an `id`.
- Secrets come only from an environment variable (`env`) or a file (`file`). They are never written in the file itself.
- Anything already as the file describes it is left alone. Run it again and nothing changes.
- `--dry-run` changes and tests nothing and only says what would happen.
- `--prune` also removes the systems and routines an earlier apply added that the file no longer lists. Anything you added another way stays.
- `--state-dir DIR` applies to another folder. Run as an administrator on a machine with the service installed, `apply` works in the service's folder.

## Reach a server from anywhere

By default, apps reach a server only on its local network. A relay lets paired apps reach it from other networks too.

You need a relay key, which starts with `inr_`. It comes from InCentru Cloud, or from whoever runs your own relay: see [Run your own relay](relay.md). A relay key is not a setup key (`inc_`), which makes the machine a node of InCentru Cloud. Treat a relay key like a password.

On the server, run this as an administrator (on Windows, in a terminal opened as administrator, without `sudo`):

```sh
sudo incentru server relay inr_...
```

It checks the key with the relay, saves it and prints: "Apps paired with this server can now reach it from anywhere, through relay.example.org. The relay passes on encrypted traffic it can't read." The service keeps connected to the relay and reconnects by itself. The key is kept in `server/relay.json` in the state folder, readable only by the service.

```sh
sudo incentru server relay       # whether the relay is on, and whether it is connected
sudo incentru server relay off   # apps reach this server only on the same network again
```

`incentru server status` also shows a `Relay:` line.

Apps need nothing. The server tells each paired app which relay it uses, on pairing and on every answer. The app tries the server's address on the local network first, for 3 seconds, then the relay. After the direct address fails, it tries the relay first for five minutes. In the app, the server's row reads "Connected over the internet" when it is reached through the relay. Under **Details**, **Reachable** reads "From anywhere, through relay.example.org" or "Only on the same network as the server".

Pairing still needs the same network: the server refuses pairing through a relay. Only apps already paired with the server get through the relay, and `server unpair NAME` stops an app at once, there and through the relay.

The app and the server run the same mutual TLS 1.3 over the relay as on the local network, so the relay can't read or change what passes. It sees who connects and when, not what is said. See [A relay](security-model.md#a-relay).

## Firewalls

Apps connect to the server on TCP port 7438, or the port you gave with `--listen`. Open it for the computers your team uses. Without a setup key, the server connects out only to the systems it looks after; with one, it also connects to InCentru Cloud. Apps reach a server directly, on the local network. A server that uses a relay also connects out to it over HTTPS (port 443), and needs no open port for that.

To be found, the server answers multicast DNS queries on UDP port 5353 (the same service printers and file shares use). Apps on another network, over a VPN, or a server in a container on a bridge network can't find it this way: type its address there.

## How pairing protects the connection

Each side has its own key. When the app pairs, the code is bound to the encrypted connection itself (TLS 1.3), so someone who sits between the app and the server can't pair in your place. Then each side pins the other's key. Every later connection is mutual TLS 1.3: the server accepts only a paired app, and the app only that server. An app that isn't paired can reach the pairing step and nothing else, and that step allows at most 10 tries a minute. See the [security model](security-model.md#the-pairing-channel).

## Update it

On Linux and macOS:

```sh
sudo incentru update
```

It downloads the latest release, checks its signature, puts it in the state folder and starts the service again. Your systems and settings stay as they are, and so does the installed program. A new version that doesn't start properly in 3 tries is left aside, and the service goes back to the one before. Commands you type with `sudo` run the new version too.

`sudo incentru server status` says which version the service runs. Without `sudo` it can only show the version of the installed program, which may be older. The command exits with code 0 when the service runs, 3 when it is stopped or not installed, and 4 when systemd can't be asked, as may happen without `sudo` on a machine without D-Bus.

On Linux, a newer deb, rpm or Arch Linux package, or the [install script](install.md#with-a-terminal) run as root, replaces the installed program instead, and starts a running service again. The script installs `/usr/local/bin/incentru`; when the service runs another program, such as the package's `/usr/bin/incentru`, the script leaves the service alone and says how to update it. In a container, get the newest image: see [Run incentru on a NAS or a small server](home-server.md).

## Your own incentru on the same machine

The service has its own systems and settings. You can also use incentru as yourself on that machine: yours are in `~/.config/incentru`, or in `~/Library/Application Support/incentru` on a Mac. Commands without `sudo` are about your own. On Linux and macOS they say so when the service runs, and how to ask for the service's.

Commands with `sudo` are about the service's systems. On Linux and macOS they run as the service's user, not as root:

- **What they write belongs to the service,** so it can always open it.
- **A system reads what the service may read.** A folder or a spreadsheet that only root can open says "permission denied", also when you test it with `sudo`. Give the service's user access to it.
- **Files you name are opened with your rights.** `sudo incentru apply -f`, `data export`, `data import`, `--secret-file`, `--openapi`, `--save`, `--pdf` and the like work with files only root can open, such as those in root's home. A file incentru makes there is root's.
- **Secrets from files** in the file you apply are read with your rights too, when only root can change that file. From standard input, or from a file the service's user can change, they are read with the service's rights.

`server install`, `server uninstall`, `service`, `relay` and `setup` stay root's, and on Linux `server logs` too. For `update`, root only starts the service again.

An AI tool that root runs on the server works with the service's systems too. `incentru mcp` then runs as the service's user, and the paired app shows what it asks for. The links it gives [open that app](#links-from-an-ai-tool-on-the-server).

On a Mac, `sudo incentru server install` gives what is in the service's folder to the service's user. It follows no link there. It leaves a file that has a second name as it is and names it, because the other name can be outside the folder. When the folder itself or `incentru.env` in it is a link, it stops and says so.

With `--state-dir`, a command that root types runs as the user who owns that folder, in the same way. If it says "permission denied" for a file that root made in the folder before, give the folder back: `sudo chown -R USER FOLDER`.

## Remove it

```sh
sudo incentru server uninstall           # stops and removes the service, keeps its systems and settings
sudo incentru server uninstall --purge   # also deletes the systems, settings and identity
```

## Join InCentru Cloud instead

Without a setup key the server runs on its own. With one, it is a node of InCentru Cloud, managed from the console:

```sh
sudo incentru server install --setup-key inc_...
```

An enrolled server sends local system names, integration versions, actions and field names
to the organisation by default. It includes the names and key fingerprints of any paired apps.
Names can identify people or customers. To stop sharing, run
`sudo incentru settings organisation-systems off` on the server. In a container, run the
command there without `sudo`. See [Sharing local system names](cloud.md#sharing-local-system-names).

See [InCentru Cloud](cloud.md) for the key and what the Cloud adds.
