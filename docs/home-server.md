# Run incentru on a NAS or a small server

How to run incentru day and night in a container on a NAS, a small computer or a rented server, connect the app to it, and move your setup there.

incentru has no web page. It runs on the server, and you use it from the incentru app on your computer. The container's log shows a pairing code, so you don't need a terminal on the server. Nothing needs an account.

In the app, **Settings**, **Server and team** asks where incentru will run and shows the steps for your machine.

| Where | How | Checked |
|---|---|---|
| Docker with Compose, amd64 and arm64 | [Any machine with Docker](#any-machine-with-docker) | Tried; arm64 in an emulator |
| Synology | [Synology](#synology) | Written from its documentation, not tried on a real machine |
| Unraid | [Unraid](#unraid) | The container's settings were tried with plain Docker; the template was not tried on Unraid |
| Umbrel | [Umbrel](#umbrel) | Written from its documentation and source, not tried on a real machine |
| CasaOS | [CasaOS](#casaos) | Written from its source, not tried on a real machine |
| Home Assistant OS | [Home Assistant](#home-assistant) | The image was tried with plain Docker; it was not tried in Home Assistant |
| Linux, macOS or Windows, without a container | [Servers](servers.md) | |

## Any machine with Docker

1. Make a folder for incentru and save [compose.yaml](../deploy/compose/compose.yaml) in it. Set `TZ` to your time zone, such as `Europe/Paris`: routines run on that time.
2. In that folder, run:

   ```sh
   docker compose up -d
   docker compose logs
   ```

3. The log shows a pairing code. In the app on your computer, open **Settings**, **Server and team**, **Connect to a server**. Type the machine's address and the code.
4. [Copy your setup](#move-your-setup-there) to it, if you have one.

Everything incentru keeps is in the `data` folder next to the compose file.

## Synology

Needs DSM 7.2 or later.

1. In **Package Center**, install **Container Manager**.
2. In **File Station**, make a folder for incentru, such as `docker/incentru`, and in it a folder called `data`.
3. In **Container Manager**, open **Project** and choose **Create**. Name it `incentru`, pick the folder as its path and create the compose file there: paste [compose.yaml](../deploy/compose/compose.yaml).
4. Finish the steps and start the project.
5. Open **Container**, choose `incentru`, **Details**, then **Log**. The pairing code is there.

To update, open **Image**, and update `ghcr.io/incentru/incentru` when it says there is an update.

## Unraid

1. In Unraid's terminal, save [the template](../deploy/unraid/incentru.xml) among your own:

   ```sh
   curl -fsSL -o /boot/config/plugins/dockerMan/templates-user/my-incentru.xml \
     https://raw.githubusercontent.com/InCentru/incentru/main/deploy/unraid/incentru.xml
   ```

2. Open **Docker**, choose **Add Container** and pick `incentru` under **User templates**. Choose **Apply**.
3. Open the container's **Logs**. The pairing code is there.

Unraid gives the container its own time zone. The files belong to `nobody:users` (99:100), as `PUID` and `PGID` say.

## Umbrel

Open the terminal in Umbrel's settings, and follow the steps for [any machine with Docker](#any-machine-with-docker), with `sudo` before `docker`.

[deploy/umbrel](../deploy/umbrel) is also a community app store with an app for incentru. Umbrel reads a store at the root of a repository, so to use it, put the contents of that folder in a repository of your own. Then, in the **App Store**, open the menu (**⋯**), **Community App Stores**, and add its address.

## CasaOS

1. Next to **Apps**, choose **+**, **Install a customized app**, then **Import** and **Docker Compose**.
2. Paste [the CasaOS compose file](../deploy/casaos/compose.yaml), choose **Submit** and install it.
3. Open the app's settings, then **Terminal & Logs**. The pairing code is there.

The files are in `/DATA/AppData/incentru`.

## Home Assistant

Needs Home Assistant OS, which runs apps (once called add-ons).

1. Copy the folder [deploy/home-assistant/incentru](../deploy/home-assistant/incentru) into Home Assistant's `addons` folder, such as over Samba.
2. Open **Settings**, **Apps**, **Install app**. In the menu (**⋮**), check for updates, then install `incentru` from the local apps.
3. Start it and open **Log**. The pairing code is there.

You can also put the contents of `deploy/home-assistant` in a repository and add its address under **⋮**, **Repositories**.

## Move your setup there

In the app, after connecting, or later in **Settings**, **Server and team**, choose **Copy my setup**. Your systems go with their passwords, and your tasks, routines and, on a server with no systems yet, your settings and own safety rules. What the server already has stays as it is. The routines that are on here run there from now on. They are turned off on this computer, unless you untick that, so they don't run twice.

The setup goes straight from the app to the server over their encrypted connection, encrypted once more under a passphrase made for that one copy.

- **How to reach you** is not copied: choose it on the server, or a routine that finds something can't tell you.
- Some systems replace a sign-in each time it is used. If both computers use such a system, one of them may be signed out: sign in again where you use it.

Without the connection, a [setup file](client.md#move-to-another-computer) does the same.

## The pairing code

`INCENTRU_PAIR_CODE` says when the log shows a code:

| Value | |
|---|---|
| `first-start` | While no app is paired. This is the image's default. |
| `every-start` | At every start, to pair another app. |
| `off` | Never. |

A code works once, for 10 minutes. When it expires or someone uses it up, the log shows a new one, for an hour after the start. After that, restart the container. The codes stop as soon as an app pairs.

Whoever can read the log during that hour and reach port 7438 can pair and use every system on the server. If that is not only you, pair right away, or set `off` and make codes with the command below.

`INCENTRU_PAIR_ADDRESS`, such as `nas.example.org`, adds the address and a link to paste to the log.

**A second person, or a computer you lost:** set `INCENTRU_PAIR_CODE` to `every-start` and restart, then set it back. In a terminal, the [server commands](servers.md) work without `sudo`:

```sh
docker exec -it incentru incentru server pair                  # --approve-only for someone who only approves
docker exec incentru incentru server apps
docker exec incentru incentru server unpair "Priya's laptop"   # a lost computer can't connect any more
```

For [remote AI tools](servers.md#an-address-for-ai-tools), the optional HTTP listener uses port 7439.
Publish it only to your reverse proxy. The pairing port serves the app separately.

## Settings

| Variable | |
|---|---|
| `INCENTRU_NAME` | What the app calls the server. |
| `TZ` | The time zone routines run on, such as `Europe/Paris`. |
| `PUID`, `PGID` | The user and group incentru runs as when the container starts as root. The default is 65532. Root (0) is refused. |
| `INCENTRU_PAIR_CODE`, `INCENTRU_PAIR_ADDRESS` | See [The pairing code](#the-pairing-code). |
| `INCENTRU_PAIR_LISTEN` | The address and port apps connect on inside the container. The default is `:7438`. |

**The folder and its owner.** The files keep the keys to your systems, so only the user incentru runs as may open them. The compose file starts the container as root with four rights. incentru uses them to make the folder its own, then becomes an ordinary user without any rights, before it does anything else. It refuses a folder that already holds something else, so a mistyped path changes nobody's files. Started as another user (`user: "1000:1000"`), it needs a folder that user owns. If others can open the folder and it can't change that, as on some network shares, it stops and says so.

**Finding the server by itself.** Containers have a network of their own, so the app can't list the server under **On this network**: type its address. With `network_mode: host` instead of `ports`, it can.

## Update

```sh
docker compose pull && docker compose up -d
```

On a NAS, update the image where you set the container up. The systems, routines and paired apps stay.

## Back up

Stop the container and copy its folder. The copy holds the keys that open your systems' passwords: keep it as safe as the passwords themselves. To restore, put the folder back and start the container; paired apps connect as before.

## From the internet

On a rented server, open TCP port 7438 in the hosting company's firewall and type the server's public address in the app. Only paired apps get past the pairing step. At home, don't open the port on your router: a [relay](servers.md#reach-a-server-from-anywhere) or a VPN lets you in from outside.
