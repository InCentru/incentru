# Sending the activity log to a SIEM

`incentru activity export` writes the activity log for a SIEM or a log collector: as JSON lines or
as CEF (Common Event Format), to standard output, to a file a collector reads, or straight to a
syslog server. With `--follow` it keeps running and sends each new entry as it is written.

The log holds names and counts only, never values: which AI tool called which connection and
action, whether it was a change, how many values were hidden, which hosts the connection reaches.
An export holds the same and nothing more.

A copy kept elsewhere also guards the log itself. Each entry carries the SHA-256 of the entry before
it (see [Checking the records](client.md#checking-the-records)), and the export checks every entry
against the one before it as it goes. Once an entry has left the machine, changing it here no longer
changes the copy.

## Quick start

```sh
incentru activity export                                  # JSON lines on standard output
incentru activity export --format cef --output /var/log/incentru/activity.cef
incentru activity export --after 5234                     # only the entries after 5234

# keep sending to a syslog server over TLS, resuming where it stopped after a restart
incentru activity export --follow --format cef \
  --syslog tls://siem.example.org:6514 --syslog-ca /etc/incentru/siem-ca.pem \
  --cursor /var/lib/incentru/siem.cursor
```

Run it as the user `incentru` runs as, or one that can read its state directory (`/var/lib/incentru`,
or `--state-dir`). Run `incentru activity export --help` for every option.

| Option | Meaning |
|---|---|
| `--format jsonl\|cef` | JSON lines (the default) or CEF. |
| `--output FILE` | Append to `FILE`, created readable by its owner only, instead of writing to standard output. |
| `--syslog URL` | Send to a syslog server: `tls://HOST[:PORT]` (port 6514), `tcp://HOST[:PORT]` (601) or `udp://HOST[:PORT]` (514). |
| `--syslog-ca FILE` | PEM certificates that may sign the server's certificate. Without it the system's are used. |
| `--syslog-cert FILE`, `--syslog-key FILE` | This machine's certificate and key, for a server that asks for one. |
| `--syslog-server-name NAME` | The name the server's certificate must hold, when it is not the host in the URL. |
| `--after SEQ` | Start after entry `SEQ`, the last one already exported. |
| `--follow` | Keep running and send new entries as they are written, until stopped. |
| `--cursor FILE` | With `--follow`: keep the last entry sent in `FILE`, and start after it. |
| `--interval DUR` | With `--follow`: how often to look for new entries (default `2s`). |

## Alerts

Before it sends an entry, the export checks that the entry follows on from the one sent before it:
the next number, and the hash of the line before. When it does not, it sends an alert first, prints
the problem, and carries on from that entry. A one-off export then ends with exit status 1. Alerts
are raised when:

- an entry does not follow the one before it, because one of the two was changed;
- entries are missing: removed, or rotated out of the log before `--follow` could send them (the log
  keeps its current file and one older file, about 1 MiB each);
- the last entry sent changed after it was sent;
- the log ends before the last entry sent, because it was cut or replaced. The export then sends the
  log as it is now, from its start;
- a line has no entry number after numbering began, or an unreadable line is followed by an
  entry whose number or hash does not fit.

A write cut short by power loss or a full disk can leave a fragment. The follower waits for the
next whole entry. If it follows the last one sent, the fragment is skipped without an alert.
`incentru activity check --json` lists such writes in `cut`.

A break alone cannot identify its cause. The file may have been edited, a line removed, or a
very old incentru may have written to it. A person can [start a new log](client.md#checking-the-records)
only after a break. The dated files stay beside the new log. Its first entry continues the number
and hash and carries a `restart` object with the system account (`user`), old file name (`file`),
reason (`kind`) and entry count (`entries`). A follower behind that entry reads the older files
first. The original break can raise an alert, but starting the new log creates no gap. Keep the
files in place until the follower catches up, before the note rotates out.

An alert is a JSON object with an `alert` field in JSON lines, and the CEF event `chain-broken`
(severity 9) in CEF. Each alert is sent once.

## JSON lines

Each event is the log's line exactly as the log holds it, so the chain can be checked again from the
copy. The fields:

| Field | Meaning |
|---|---|
| `seq` | The entry's number, counted from the log's first entry. |
| `prev` | SHA-256 (hex) of the previous line's exact bytes, without its newline. Entry 1 has none. |
| `time` | When the call was made (RFC 3339). |
| `tool` | The AI tool's name, as it reported it. `incentru Client` for actions taken in the app. |
| `connection`, `action` | The connection and action called. |
| `file` | The name of the file you gave that the call read. |
| `change` | Set when the action changes something. |
| `dry_run` | Set when a change was only checked, not sent. |
| `ok` | Whether the call succeeded. |
| `refused` | Set when incentru did not run the call: because it would have carried values to a connection they did not come from, or for the reason in `refused_by`. |
| `refused_by` | `rules` when the rules about who may do what refused the call. |
| `hidden` | How many values were hidden behind placeholders. |
| `texts`, `summaries` | How many of those were free texts held back whole, and how many of those went with a summary a local model wrote. |
| `reveal` | Set when a person was shown values: `session`, `chat`, `text` or `approval`. `organisation` when somebody of the organisation opened the names of an AI session: `tool` is then their name. |
| `revealed` | How many distinct values were shown. |
| `reach` | Set when the entry records `hosts` and `carried`. |
| `hosts` | The hosts the connection reaches. |
| `hosts_unknown` | Set when the connector cannot tell which hosts it reaches. |
| `carried` | Groups of placeholders filled in with values from other connections: `from` (connection names), `kind`, `n`, and `stopped` when incentru refused to fill them in. |
| `approval` | On a change that waits for approval: `requested`, `approved`, `rejected` or `expired`. |
| `approval_id` | The held change's id. |
| `approval_by` | `organisation` for an approval in InCentru Cloud; empty for the person in the app. |
| `person` | The id of the person whose call it was, as the rules about who may do what name them. Left out without such rules. |
| `app` | The name of the app paired with the server that asked for the call or made the decision; empty for what was done on the server itself. |
| `session` | The id of the AI session the call was made in, or that asked for the change decided on. |
| `app_key` | That app's key fingerprint, which tells apart two apps paired under the same name. |

Fields that are empty or zero are left out. An alert has instead `alert` (`"chain"`), `time`,
`host`, `seq` and `after` when they apply, and `problem`.

To check the chain from the copy, compare each line's `prev` with the SHA-256 of the line before it,
leaving out alerts:

```python
import hashlib, json, sys

before = None
for raw in open(sys.argv[1], "rb"):
    line = raw.rstrip(b"\n")
    entry = json.loads(line)
    if "alert" in entry:
        continue
    if before is not None and entry.get("prev") != hashlib.sha256(before).hexdigest():
        print("entry", entry.get("seq"), "does not follow the line before it")
    before = line
```

## CEF

Each event is one line:
`CEF:0|InCentru|incentru|<version>|<signature id>|<name>|<severity>|<extension>`.

| Signature ID | Name | Severity | When |
|---|---|---|---|
| `log-start` | New activity log | 4 | A person set the old log aside. `act` describes who, which file and why. |
| `refused` | Call refused | 7 | `refused` is set. |
| `reveal` | Values shown to a person | 6 | `reveal` is set. |
| `approval-<state>` | Change approval `<state>` | 4 | `approval` is set. |
| `change` | Change | 5 | A change that was sent (`change` set, `dry_run` not). |
| `call` | Call | 2 | Any other call, dry runs included. |
| `unreadable` | Line cannot be read | 5 | A log line that is not a readable entry. |
| `chain-broken` | Activity log does not follow on | 9 | An alert. |

An entry gets the first signature in the table that fits it. The extension's keys:

| Key | Holds |
|---|---|
| `rt` | The entry's time, in milliseconds since 1970. |
| `dvchost` | This machine's host name. |
| `cs1` (`tool`) | The AI tool. |
| `cs2` (`connection`) | The connection. |
| `act` | The action. |
| `outcome` | `success`, `failure` or `refused`. |
| `cat` | `dry-run` for a change that was only checked. |
| `cn1` (`seq`) | The entry's number. |
| `cs3` (`prev`) | The `prev` hash. |
| `cs4` (`hash`) | SHA-256 of the entry's line, which the next entry's `prev` names. |
| `cn2` (`hidden`) | Values hidden. On an alert: the last entry before it (`after`). |
| `cn3` (`revealed`) | Values shown. |
| `cs5` (`hosts`) | The hosts the connection reaches, comma-separated. |
| `cs6` (`approval`) | The approval's state. |
| `externalId` | The held change's id. |
| `suser` | The name of the app paired with the server that asked for the call or made the decision. |
| `suid` | That app's key fingerprint. |
| `requestContext` | The id of the AI session (`session`). |
| `flexString1` (`carried_from`) | The connections that values filled in on the call came from, comma-separated. |
| `flexString2` (`reveal`) | What values were shown for. |
| `msg` | On an alert: the problem, in words. |

Each custom key comes with its label (`cs1Label=tool`). Keys with no value are left out. JSON lines
hold every field; CEF holds the ones a SIEM usually searches on.

## Syslog

Events are sent as RFC 5424 messages with facility 13 (log audit), the app name `incentru`, MSGID
`activity` for an entry or `chain` for an alert, and the event as the message. The syslog severity
follows the CEF one: 0–3 informational, 4–6 notice, 7–8 warning, 9–10 critical.

- `tls://` sends over TLS 1.2 or later (RFC 5425), checking the server's certificate.
- `tcp://` sends over plain TCP with octet counting (RFC 6587). Use it only on a network you trust.
- `udp://` sends one message per datagram (RFC 5426). Datagrams can be lost without notice.

## Running it all the time

With `--follow`, a send that fails is tried again, waiting longer each time up to a minute, and no
entry is skipped. With `--cursor`, the last entry sent is saved after each round, so a restart sends
only what is new. An entry can be sent twice when the export stops between sending it and saving
the cursor, or when a connection drops in the middle of a write; the `seq` field tells the copies
apart. Syslog does not acknowledge messages, so an entry written just before a TCP or TLS
connection breaks can also be lost; a gap in `seq` on the receiving side shows it, and the log on
this machine still holds the entry.

A systemd unit for a node run as a system service:

```ini
# /etc/systemd/system/incentru-siem.service
[Unit]
Description=Send the incentru activity log to the SIEM
After=network-online.target
Wants=network-online.target

[Service]
User=incentru
ExecStart=/usr/local/bin/incentru activity export --follow --format cef \
  --syslog tls://siem.example.org:6514 --syslog-ca /etc/incentru/siem-ca.pem \
  --cursor /var/lib/incentru/siem.cursor
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl enable --now incentru-siem
```

## Example: Elastic

Have the export write JSON lines to a file, and let Filebeat read it:

```sh
incentru activity export --follow --output /var/log/incentru/activity.jsonl \
  --cursor /var/lib/incentru/siem.cursor
```

```yaml
# filebeat.yml
filebeat.inputs:
  - type: filestream
    id: incentru-activity
    paths:
      - /var/log/incentru/activity.jsonl
    parsers:
      - ndjson:
          target: incentru
          add_error_key: true
```

Each event lands with its fields under `incentru.` (`incentru.tool`, `incentru.connection`,
`incentru.seq`), and alerts under `incentru.alert`. Give Filebeat's user read access to the file,
which the export creates readable by its owner only. To send to Logstash or a syslog receiver
instead, use `--syslog tls://...` with a TLS input on the receiving side.
