# File storage

incentru can look at the files in a file server, in web storage such as Nextcloud, in S3 storage
or in a folder on your computer. It tells you what is there, how much space it takes, which files
are old or large, and whether your newest backup is there and recent. It can upload reports. It
never deletes or changes the files that are there.

## Add your file storage

In the incentru app, choose **Add a system**, then **File storage**. In **Where the files are**,
give one of these:

| Your files are in | Address | Sign in with |
| --- | --- | --- |
| A file server (SFTP) | `sftp://files.example.org/srv/backups` | a user name and a password or a private key |
| Web storage (WebDAV, such as Nextcloud) | `https://cloud.example.org/remote.php/dav/files/alex/` | a user name and an app password |
| S3 storage (Amazon S3 or another provider) | `s3://example-backups/daily` | an access key ID and a secret access key |
| A folder on this computer | `/srv/backups`, `~/Backups` or `D:\Backups` | nothing |

On a server, the same works from the command line:

```sh
incentru connection add files --name backups --set address=sftp://files.example.org/srv/backups \
  --set username=backup-reader --secret password --set backup_folder=daily
incentru connection test backups
```

```
works
  ok   Connected over SFTP
  ok   Newest backup 5 hours old
```

### A file server (SFTP)

Use the address of the server and the folder to look at. Sign in with a password, or paste a
private key under **Advanced settings**. If the key has a passphrase, put it in the password field.

The first time incentru connects, it remembers the server's key, and it refuses the server if that
key changes later: someone may be in the way. To be sure from the start, give the key's fingerprint
(it starts with `SHA256:`) in **Server key**. The server's administrator can read it with
`ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`.

### Nextcloud and other WebDAV storage

In Nextcloud, open **Files**, then **Files settings** at the bottom left: it shows the WebDAV
address, ending in `/remote.php/dav/files/` and your user name. Make an app password under your
**Personal settings**, **Security**, and use it instead of your own password. Other storage that
offers WebDAV (storage boxes, NAS devices) shows its WebDAV address in its settings.

### S3 storage

Give the bucket and, if you like, a folder in it: `s3://bucket/folder`. Use an access key that may
only read that bucket, and also write when you want reports uploaded.

For storage other than Amazon S3 (such as MinIO, Wasabi, Backblaze B2, Hetzner or Cloudflare R2),
give the provider's address in **Storage address**, such as `https://storage.example.org`, and its
**Region** if it names one.

## Backups

Under **Advanced settings**, give the **Backup folder** (inside the address above), which files in it
are backups (such as `*.tar.gz`), and how many hours may pass before the newest one is old (26
when empty, so a daily backup that runs a little late is not reported). incentru then checks:

- that there is a backup at all;
- that the newest one is recent;
- that it is not less than half the size of the one before, which often means a backup that broke
  part of the way.

## What it can do

| Action | What it does |
| --- | --- |
| List files (`list`) | The files and folders in a folder, with sizes and dates, or everything under it. |
| Read a spreadsheet (`read_table`) | The rows of an Excel or CSV file, up to 50 MB. A [task](tasks.md#tables) can go through all of them. |
| Count files and space (`usage`) | How many files and folders there are and the space they take. |
| Find old files (`old_files`) | Files not changed for a number of days, 365 unless you say. |
| Find large files (`large_files`) | Files of a size or more, 100 MB unless you say, largest first. |
| Look at the newest backup (`latest_backup`) | How old the newest backup is and whether its size looks right. |
| Upload a file (`upload`) | Uploads text as a new file, such as a report. A file that is already there is replaced only when you ask. |

Your AI tool reads the names of a spreadsheet's columns. A first row with an email address, a phone number or an account
number is taken for data, and the columns are called by their letters. List a spreadsheet that starts with other data, such as
people's names, under **Spreadsheets without column headings**. See [Column names](spreadsheets.md#column-names).

Ready-made tasks: **Is the newest backup there?**, **What takes the most space?**, **Old files to
clear out**, and **Upload a report**, which you give to your AI tool.

## Watches

- **Backup missing or old** tells you when there is no backup, the newest one is too old, or it is
  much smaller than the one before. The ready-made **Morning check** routine includes it.
- **New files** tells you about files added since the last check. The first check only notes what
  is there; the paths it saw are kept in the `files` folder of incentru's state directory.

## What your AI sees

Sizes, dates and counts reach your AI tool as they are. File and folder names can hold people's
names, so they get placeholders at the recommended privacy setting. See [Masking](masking.md).
