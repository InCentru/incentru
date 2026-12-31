# Rules about who may do what

An organisation can say which person may do what in which system. Its administrators sign the rules as one document,
and InCentru Cloud passes it on to the organisation's machines. Each machine checks the signature itself, so InCentru
Cloud can't write or change a rule.

Without such a document nothing changes: whoever can use incentru on a machine may use everything there, within
the [locks](locks.md). Both apply together: a rule never opens what a lock closes.

Whether an organisation also [collects the records of AI sessions](oversight.md) is a signed document of its own.

## What a rule says

A rule gives one person, or everybody in a group, a level in one system:

| Level | What it allows |
| --- | --- |
| `nothing` | Nothing. It is the same as no rule. |
| `look` | Everything that only reads. |
| `ask` | Reading, and changes after an OK. |
| `change` | Reading and changing. |

A rule can also have:

- **Actions**: the rule is only about these actions, such as resetting a password.
- **Whose OK**: with `ask`, the people or groups who may give it. Without them, the person gives it themselves, as on a
  machine without rules. Somebody who is in the group that gives the OK can't give it for a change of their own.
- **Fields**: the fields of the system whose values the person's AI tool gets as they are. Every other field is hidden from it,
  also where the machine's own [privacy settings](masking.md) would show it. A field those settings hide by name, and the
  lock on privacy, stay stricter than a rule.
- **An end**: from that moment the rule no longer counts.

What no rule allows is not allowed.

## Rules add up

Several rules can be about the same person and system: some for them, some for their groups. They add up, and for each
action the widest one counts. For example:

- The Helpdesk group may **look** at the directory.
- Priya, who is in that group, may also **reset passwords** there after an OK of somebody in Leads, until Friday
  at 17:00.

Until then, Priya can look at everything in the directory and ask for a password reset, which waits for somebody in Leads.
She can't change anything else. From Friday 17:00 she can only look, as the rest of the group. Nobody has to do anything
for that, and it happens on a machine without a connection too.

So a rule can't take away what another one gives. To narrow somebody down, change the wider rule.

## What people see

A system somebody has no rule for doesn't show for them: not in the app, not in search, not in the tools their AI tool
gets. An action they may not use isn't offered. When something asks for it anyway, the answer is one sentence that is the same
for what is forbidden and for what doesn't exist, and the [activity log](siem.md) gets an entry with who asked.

Search shows only the kinds of things whose list the person may read.

- **Tasks** run only when the person may use every step. A task that looks at every system, such as finding where
  somebody has an account, leaves out the systems they may not use. When a change needs somebody else's OK, the task waits
  for it, for up to a day, and then runs exactly as it was shown.
- **Routines** run for the person who turned them on, with what that person may do at that moment. A routine from
  before there were rules, on a machine that isn't one person's own, has nobody to run for. It says so, and runs again once
  somebody turns it off and on.
  It learns only of changes its owner may see. It can tell its owner in the ways chosen in Settings and email the
  addresses there and those of the clients; any other address takes the right to send with that email system.
- **Runs, lists, routines and changes that wait** show to the person who started them. A change also shows to who may
  give its OK.

## Who is who

- **An AI tool using the server's [MCP address](servers.md#an-address-for-ai-tools)** works as the
  person signed in to InCentru Cloud. The server checks that person's rules on each call. An open
  document or no document gives nobody network access on an enrolled server.

- **A paired app** belongs to the person the rules name with its key. An app they don't name gets one page that
  says so, and nothing else.
- **A person's own computer** is named in the rules too. Whoever uses incentru there, in the app or through an AI tool, is
  that person. Systems they add there themselves, which the rules don't name, stay theirs to use.
- **The people who look after incentru** are the organisation's administrators. Only they add systems and change
  locks, privacy and other settings of a machine with rules. That alone doesn't let them use a system: for that they need a
  rule like anybody else.
- **Access reviews, check-ups, copies without names and tasks of your own** are kept for the whole machine. On a
  server only who looks after incentru sees them, and on a person's own computer that person does too.

## Systems this machine holds

Administrators can write rules for a local system without importing its connection. The machine
identifies it by its connection id and sends its name, integration and version. The integration
describes the fields its actions return and what each action can do. An action can read (`look`),
make a change (`change`) or do either depending on the request (`both`). A server also sends
paired app names and key fingerprints so the document can name the person who uses each app.

A server shares this list by default. On your own computer, choose **Tell your organisation which
systems are on this computer** when joining or afterwards in InCentru Cloud. Once the signed
document names a system, the rules apply to it even on your own computer. Turning sharing off
doesn't remove a signed rule.

## New actions and new systems

The document lists the actions every system had when it was signed. After an update brings a new action, one that only
reads counts as `look`. One that changes something is allowed to nobody until the administrators sign rules
that know it. The same goes for an action that only read before and now changes something. A new system is
nobody's until a rule names it.

## How a machine takes the rules

- It takes a document only when a device of an administrator signed it. It knows those from the [list it
  checks](secrets.md) against the fingerprint pinned when it joined. A machine without a pinned fingerprint takes no rules, and
  tells InCentru Cloud so.
- Each document has a number that only grows. An older one is refused, and so is another with the same number. When a new
  document is refused, the one in force stays.
- The rules are kept on the machine, and hold without a connection.
- When the file with the rules can't be read any more, incentru refuses everything until it gets them again. It never goes
  on as if there were none.
- Rules end with a newer document that says so, or when the machine leaves the organisation.

## What they don't protect against

Rules are about people who use incentru, not about people who control the machine it runs on. Whoever can read incentru's
files there can use the sign-ins in them, and commands typed on the machine by its owner are not narrowed. The
computer's clock decides when a rule ends. See [the security model](security-model.md#rules-about-who-may-do-what).
