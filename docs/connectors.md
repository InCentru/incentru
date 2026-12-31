# Connectors

The connectors bundled with incentru. This page is generated from each connector's module
(`internal/connector/modules/<key>/connector.json`); [the connector contract](connector-contract.md)
describes the format, and [Write a connector](write-a-connector.md) shows how to write one.

The connectors for vendor systems are changed in the [integrations repository](https://github.com/InCentru/integrations).
The copies here come from its signed releases, pinned in `internal/connector/integrations.lock.json`
and updated with `go run ./tools/integrations vendor`; see [Integration releases](integration-releases.md#bundled-copies).

`incentru connector list` prints the same list on any machine. More systems can be connected with
integrations from the marketplace: see [Integrations](integrations.md).

| Connector | Key | Kind | Category | What it does |
|---|---|---|---|---|
| [BambooHR](#bamboohr) | `bamboohr` | declarative | hr | Look up employees, see who joined, left or changed since a date, and see who is out. |
| [Confluence](#confluence) | `confluence` | declarative | documents | Search and read your Confluence pages, find the ones nobody has changed in a long time, archive them, and see or limit who can open a page. |
| [Discord](#discord) | `discord` | declarative | chat | Post messages to a Discord channel, list the server's channels and members, and change channel topics. |
| [Echo](#echo) | `echo` | builtin | utility | Your AI can send a message and get it back, to check that a connection and a flow work. |
| [Entra ID](#entra_id) | `entra_id` | declarative | identity | Find and add people in Microsoft Entra ID, switch accounts on or off, change their groups and give out licences. |
| [File storage](#files) | `files` | builtin | documents | See what's in a file server, cloud storage or a folder: sizes, old and large files, whether the newest backup is there, and upload reports. |
| [Freshdesk](#freshdesk) | `freshdesk` | declarative | helpdesk | Find and read Freshdesk tickets, contacts and help articles, reply to customers, update tickets in bulk and see overdue tickets and ratings. |
| [Gitea](#gitea) | `gitea` | declarative | code | Manage Gitea users, teams, repositories, protected branches and releases, and follow issues, pull requests and failed workflow runs. |
| [GitHub](#github) | `github` | declarative | code | Manage the people, teams, repositories and releases of your GitHub organisation, and its issues, pull requests and security alerts. |
| [GitLab](#gitlab) | `gitlab` | declarative | code | Manage GitLab users, group members, projects, protected branches and releases, and follow issues, merge requests and pipelines. |
| [Google Workspace](#google_workspace) | `google_workspace` | declarative | directory | Manage people, account security, groups, shared files, mail settings and rooms in Google Workspace. |
| [Grafana](#grafana) | `grafana` | declarative | monitoring | Manage Grafana people, roles and teams, see firing alerts and silence them, list dashboards and check data sources. |
| [HTTP API](#http) | `http` | builtin | http | Call a web service's API, while the sign-in details stay on this computer. |
| [Jira](#jira) | `jira` | declarative | issues | Create, find and read Jira issues, comment on them, assign them, move them along or to another project, and manage versions. |
| [Keycloak](#keycloak) | `keycloak` | declarative | identity | Manage Keycloak users, passwords, groups and roles, see sessions and clients, sign people out and read failed sign-ins. |
| [LDAP and Active Directory](#ldap) | `ldap` | builtin | directory | Look up and change people, groups and passwords in Active Directory or another LDAP directory. |
| [The model](#llm) | `llm` | declarative | ai | Your AI can ask another language model, such as one running on this computer, and see which models it offers. |
| [Mailbox](#mailbox) | `mailbox` | builtin | mail | Count, find and read mail in a mailbox (IMAP), and turn messages from a form or a supplier into lists. Reads only, unless you allow changes. |
| [Matrix](#matrix) | `matrix` | declarative | chat | Send messages to Matrix rooms, find quiet rooms, invite or remove people, and add or deactivate users on a Synapse server. |
| [Mattermost](#mattermost) | `mattermost` | declarative | chat | Post messages in Mattermost, find, archive and describe channels, change who is in them, and manage user accounts. |
| [Microsoft Teams](#microsoft_teams) | `microsoft_teams` | declarative | chat | Post messages to a Microsoft Teams channel. |
| [Nextcloud](#nextcloud) | `nextcloud` | declarative | documents | Manage Nextcloud accounts, groups, apps and your shares, and check the server, storage per person and folder sizes. |
| [No-op](#noop) | `noop` | builtin | utility | A step that does nothing and reports success, to stand in for a real one while you try out a flow. |
| [ntfy](#ntfy) | `ntfy` | declarative | alerts | Send push notifications to phones and computers through ntfy. |
| [Okta](#okta) | `okta` | declarative | identity | Manage Okta people, groups and app access, reset passwords, sign people out and read failed sign-ins. |
| [PagerDuty](#pagerduty) | `pagerduty` | declarative | alerts | Raise PagerDuty alerts, then acknowledge or resolve them, see incidents and who is on call, and put services into maintenance. |
| [Redmine](#redmine) | `redmine` | declarative | issues | Create and update Redmine issues, one or many at a time, plan them in versions, manage users and who is in each project, and list projects. |
| [SCIM](#scim) | `scim` | declarative | identity | Find, add, turn on and off, and remove users, and manage group members, in any system with a SCIM 2.0 API. |
| [Password generator](#secret) | `secret` | builtin | utility | Your AI can make a new random password on this computer without ever seeing it. |
| [ServiceNow](#servicenow) | `servicenow` | declarative | helpdesk | Open and update ServiceNow incidents, update records in bulk, see breached SLAs and survey answers, query any table and manage users. |
| [Slack](#slack) | `slack` | declarative | chat | Send and schedule Slack messages, find people by email, and create, archive and describe channels and change who is in them. |
| [SMTP mail](#smtp) | `smtp` | builtin | mail | Send email through your mail server, from the address you choose. |
| [Snipe-IT](#snipe_it) | `snipe_it` | declarative | assets | Find assets in Snipe-IT, check them out to people and back in, and manage people. |
| [Spreadsheets](#spreadsheet) | `spreadsheet` | builtin | database | Read CSV and Excel files on this computer, find rows, and save lists and reports as new files. |
| [SQL database](#sql) | `sql` | builtin | database | Read and change data in a PostgreSQL, MySQL or SQL Server database. |
| [Website](#website) | `website` | builtin | website | See whether your websites are up, when their certificate and domain run out, and find broken links. Needs only the address. |
| [WooCommerce](#woocommerce) | `woocommerce` | declarative | shop | Look after your WooCommerce shop's orders, shipping, customers, products, stock, coupons and reviews, refund orders and report sales. |
| [WordPress](#wordpress) | `wordpress` | declarative | website | Manage people, posts, pages, comments, media and plugins on your WordPress site, and check its version and health. |
| [Zendesk](#zendesk) | `zendesk` | declarative | helpdesk | Search, assign, tag, merge and close Zendesk tickets, apply macros, read ratings and help articles, and manage users. |

<a id="bamboohr"></a>

## BambooHR

Look up employees, see who joined, left or changed since a date, and see who is out.

Key `bamboohr`, declarative module, version 1.12.1, published by incentru. Capabilities: test.

**Setup**

1. Sign in to BambooHR as the user incentru should act as, or make a user for it first.
2. Check that user's access level can see the employee fields the actions read, hire and termination dates included, and, to list time off, everyone's time off requests. A key can see only what its user can see.
3. Click your name in the lower left corner, choose API Keys and add a new key. Copy it.
4. Paste your company domain and the key here.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `company_domain` (Company domain) | string | required | The first part of your BambooHR address, before .bamboohr.com. |
| `api_key` (API key) | string | required, secret | A key that lets incentru act as one BambooHR user, with the same access that user has. |
| `base_url` (API address) | url | advanced | Only when BambooHR gives your company another API address. Leave as it is otherwise. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `changed_employees` (List changed employees) | reads | Lists the employees added, changed or deleted since a time. |
| `find_employee_by_email` (Find an employee by email) | reads | Finds the employee whose work email is the one given. |
| `get_employee` (Get an employee) | reads | Reads one employee's record: names, contact, job, status and dates. |
| `list_employees` (List employees) | reads | Lists the employees in the company directory, with their job title, department and supervisor. |
| `list_people` (List people) | reads | Lists everyone, leavers included, with status (Active or Inactive), work email, job title, department and any leaving date. |
| `list_time_off` (List time off) | reads | Lists the time off requests that fall between two dates, with who asked, the kind of leave, the dates and whether it is approved. |
| `starters_and_leavers` (List starters and leavers) | reads | Lists who is hired or leaves between two days. Reads up to 10000 employees and says if some were left out; counts the dates the key can't see. |
| `upcoming_starters` (List people about to start) | reads | Lists who starts today or later, with their first day, job title and department. Counts the people whose first day the key can't see. |
| `whos_out` (See who is out) | reads | Lists approved time off and company holidays between two days, ignoring saved calendar filters. Requests not yet approved are in the time off list. |

**Privacy defaults** on this connector's connections

- personal: `amount`, `created`, `date`, `display_name`, `employee_name`, `employment_status`, `end`, `first_day`, `first_name`, `hire_date`, `job_title`, `last_name`, `leaving_on`, `location`, `mobile_phone`, `name`, `preferred_name`, `start`, `supervisor_email`, `supervisor`, `termination_date`, `work_email`
- identifier: `employee_id`, `employee_number`, `request_id`, `supervisor_id`
- organisational: `action`, `count`, `department`, `found`, `hidden`, `holiday`, `last_changed`, `latest`, `more`, `status`, `type`, `unit`
- recommended preset for new connections: `hide-people`

<a id="confluence"></a>

## Confluence

Search and read your Confluence pages, find the ones nobody has changed in a long time, archive them, and see or limit who can open a page.

Key `confluence`, declarative module, version 1.7.0, published by incentru. Capabilities: test.

**Setup**

1. Use an account for incentru that can view the spaces whose pages it should read. To archive pages or limit who can open them, which works on Confluence Cloud only, it must also be able to edit those pages, and archiving needs the Archive permission in their space.
2. On Confluence Cloud: open the page with the link by the API token field, signed in as that account. Click Create API token, not the one with scopes, which does not work here. Type incentru as the name, choose when it expires, click Create and copy the token: Atlassian shows it only once.
3. On Confluence Data Center: open your profile picture → Settings → Personal Access Tokens, click Create token, type incentru as the name, choose when it expires and click Create. Paste the token as the personal access token.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Site address) | url | required | The address of your Confluence site. On Confluence Cloud it is the address you open it at plus /wiki. |
| `email` (Account email) | string |  | The email address of the Atlassian account the API token belongs to. For Confluence Cloud only. |
| `api_token` (API token) | string | secret | An API token of that account. For Confluence Cloud only. You can revoke it at any time on the same page. |
| `token` (Personal access token) | string | secret | A personal access token of the account incentru acts as. For Confluence Data Center only; when you give one, the email and API token are not used. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Check the TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | The PEM certificate of the authority that signed the server certificate, when it is not a public one. |

**Actions**

| Action | | What it does |
|---|---|---|
| `archive_pages` (Archive pages) | changes | Starts archiving up to 100 pages, restorable later. Needs a paid plan, Premium for several. One job at a time; none if one is already archived. Cloud only. |
| `find_person` (Find a person) | reads | Finds people, guests too, by name, with the account ids needed to restrict a page; at most 25, and says if more. Emails are often hidden. Cloud only. |
| `get_archive_task` (Check an archive job) | reads | Says how far an archive job is, whether it finished and succeeded, and which errors it met. Confluence Cloud only. |
| `get_article` (Read a page) | reads | Reads one page as plain text, in parts when it is long. |
| `get_page_access` (Show who can open a page) | reads | Shows who can view or edit a page, and its restriction: none, edit or view. With none, listed names have no effect. A page above can still close it. Cloud only. |
| `list_pages` (List pages) | reads | Lists the pages of the site, a batch at a time, with their titles, spaces, dates and addresses. |
| `list_spaces` (List spaces) | reads | Lists spaces the account can see, with key, name and type, a batch at a time. Type personal is someone's own space, usually named after them. |
| `restrict_page` (Restrict a page) | changes | Restricts a page to the people and groups given plus the account used; for view, pages below close too. Only for unrestricted pages. Cloud only. |
| `search_articles` (Search pages) | reads | Finds pages whose text contains the query, optionally in one space. Returns titles, addresses and ids. |
| `stale_pages` (Find pages nobody has changed) | reads | Lists pages unchanged for some days, oldest first, with who changed them last. It knows edits only, not whether people still read them. |
| `unrestrict_page` (Remove a page's restriction) | changes | Opens a page to all who see its space, under the space's edit rules; a view-restricted page above still closes it. Check its access first. Cloud only. |

**Privacy defaults** on this connector's connections

- personal: `email`, `name`, `updated_by`
- identifier: `account_id`, `article_id`, `space_url`, `space`, `task_id`
- text: `article_text`, `article_title`, `article_url`, `errors`, `space_name`
- organisational: `access`, `count`, `finished`, `group`, `groups`, `guest`, `more_parts`, `more`, `next_cursor`, `part`, `people`, `progress`, `restricted`, `started`, `status`, `successful`, `type`, `updated_at`
- holds text people outside an AI session can write
- privacy control **Page text** (`pages`): sets `article_title`, `article_text`, `article_url` to one of standin, summary, record, real; recommended: record
- recommended preset for new connections: `hide-people`

<a id="discord"></a>

## Discord

Post messages to a Discord channel, list the server's channels and members, and change channel topics.

Key `discord`, declarative module, version 1.8.1, published by incentru. Capabilities: test.

**Setup**

1. In Discord, open Server Settings → Integrations → Webhooks. You need the Manage Webhooks permission.
2. Click New Webhook, choose the channel it should post to and click Copy Webhook URL.
3. Only to list channels and members or change topics, also make a bot with the link by the Bot token field: type incentru as the name and click Create. Open Bot, turn on Server Members Intent, click Reset Token and copy the token.
4. Add the bot to your server: copy the Application ID from General Information and open https://discord.com/oauth2/authorize?scope=bot&permissions=1040&client_id= with that ID at its end. It asks for View Channels (to list them) and Manage Channels (to change topics).

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `webhook_url` (Webhook address) | url | required | The address of a Discord webhook for one channel. Anyone who has it can post to that channel, so keep it private. |
| `bot_token` (Bot token) | string | secret | Only to list channels and members and change channel topics: the token of a bot in the same server. Leave it empty to only post messages. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `get_channel` (Get a channel) | reads | Reads one channel of the Discord server: name, kind, topic, category and time of the newest message. Needs the bot token. |
| `list_channels` (List channels) | reads | Lists the Discord server's channels, not threads, with topic and newest message. With "Quiet since", only those silent since that day (UTC). Needs the bot token. |
| `list_members` (List members) | reads | Lists the server's members and roles, 1000 a page. Needs the bot token and the bot's Server Members Intent. |
| `send_message` (Send a message) | changes | Posts a message to the channel of the webhook, with no mentions unless you allow them. |
| `set_channel_topic` (Change a channel's topic) | changes | Changes a channel's topic, at most 1024 characters (4096 in forums and media), at most twice in ten minutes. The bot needs Manage Channels. |

**Privacy defaults** on this connector's connections

- personal: `display_name`, `name`, `nickname`, `username`
- identifier: `category_id`, `channel_id`, `id`, `message_id`, `next_after`, `user_id`
- text: `topic`
- organisational: `bot`, `category`, `count`, `joined`, `last_message`, `roles`, `sent`, `type`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-people`

<a id="echo"></a>

## Echo

Your AI can send a message and get it back, to check that a connection and a flow work.

Key `echo`, builtin module, version 1.0.0, published by incentru. Capabilities: test, discover, search.

**Setup**

1. Nothing to set up: the connector reaches no other system.
2. Give a prefix if the answers should show which connection produced them.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `prefix` (Prefix) | string |  | Text put in front of every message the connector returns; nothing when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `echo` (Echo a message) | reads | Returns the message, with the connection prefix in front when one is set. |

<a id="entra_id"></a>

## Entra ID

Find and add people in Microsoft Entra ID, switch accounts on or off, change their groups and give out licences.

Key `entra_id`, declarative module, version 1.23.0, published by incentru. Capabilities: test, discover, classify, search.

**Setup**

1. The quickest way is a script that you run yourself in Azure Cloud Shell, which needs an Azure subscription. It asks what incentru may do, makes the app registration and its client secret, and shows the page where the permissions are accepted. Accepting them takes a Global Administrator or a Privileged Role Administrator. One run also covers Microsoft 365, with the same app. What it makes, and how to remove it: https://github.com/InCentru/integrations/blob/main/setup/README.md
2. Open https://shell.azure.com, choose Bash and paste this line: curl -fsSL https://raw.githubusercontent.com/InCentru/integrations/53b65802fcf029d0a3c307645bb8605859e14457/setup/microsoft.sh -o incentru.sh && bash incentru.sh
3. Copy the whole block the script ends with and paste it into the Client secret field: the app fills in the other fields. If yours doesn't, copy the value of each line into its field: tenant_id is the Directory (tenant) ID, client_id the Application (client) ID, and client_secret the Client secret.
4. Without the script, or without an Azure subscription: open the page with the link by the Application (client) ID field as an administrator who can register applications. Click New registration, type incentru as the name and click Register. Copy the Application (client) ID and the Directory (tenant) ID.
5. Open Certificates & secrets → Client secrets → New client secret, click Add and copy the Value.
6. Open API permissions → Add a permission → Microsoft Graph → Application permissions. To look, add User.Read.All (people), GroupMember.Read.All (groups and their members), Directory.Read.All (the groups of a person, also to give a new person the groups of a colleague), LicenseAssignment.Read.All (licences) and Application.Read.All (apps, and when their secrets end). To change things, also add User.ReadWrite.All (people and their licences), User-PasswordProfile.ReadWrite.All (passwords) and GroupMember.ReadWrite.All (group members). Only to add people to groups that can hold administrator roles: RoleManagement.ReadWrite.Directory.
7. Click Grant admin consent for your organisation. Resetting passwords or disabling administrators also needs a directory role for the app, such as User Administrator.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `tenant_id` (Directory (tenant) ID) | string |  | The ID of your Microsoft Entra directory. It is shown on the overview page of the app you registered. |
| `client_id` (Application (client) ID) | string |  | The ID of the app you registered for incentru to sign in as. |
| `client_secret` (Client secret) | string | secret | A secret made for that app. Copy its Value, not its Secret ID. The value is shown only once, and the secret expires on the date you chose. |
| `authority_host` (Sign-in address) | url | advanced | Only for a national or sovereign cloud. Leave as it is for the public cloud. |
| `graph_base` (Microsoft Graph address) | url | advanced | Only for a national or sovereign cloud. Leave as it is for the public cloud. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_group_owner` (Add a group owner) | changes | Makes somebody an owner of a group, who may change it and its members. |
| `app_secrets` (List app secrets and certificates) | reads | Lists app registrations' client secrets and certificates, soonest to end first, from up to 10000 apps. Needs Application.Read.All. |
| `assign_license` (Assign a licence) | changes | Gives a user a licence plan. |
| `compare_group_members` (Compare group members) | reads | Compares a list of people with who is in a group now: who is missing and who is too many. Changes nothing. |
| `create_group` (Create a group) | changes | Creates a security group or a Microsoft 365 group (with a mailbox and files) with at least one owner. A name that is already used is refused. |
| `create_user` (Create a user) | changes | Creates a user with an initial password. |
| `delete_group` (Delete a group) | changes | Deletes a security group or a Microsoft 365 group with its mailbox, files and team. It can be restored for 30 days. |
| `delete_user` (Delete a user) | changes | Deletes a user; Entra ID keeps it recoverable for a limited time. |
| `disable_user` (Disable a user) | changes | Stops a user from signing in. An account that is already turned off is left as it is. |
| `enable_user` (Enable a user) | changes | Lets a user sign in. An account that is already turned on is left as it is. |
| `get_deleted` (Get a removed person or group) | reads | Shows a deleted account or group that can still be restored: its name, its address and until when. |
| `get_device` (Get a device) | reads | Shows a computer or phone known to Entra ID: its system, its owners, whether it is on and about when it was last used. |
| `get_group` (Get a group) | reads | Reads one group's record. |
| `get_group_details` (Get group details) | reads | Shows a group: its kind, description, address, who can join, its owners, how many members it has directly, and whether it gives administrator roles. |
| `get_group_member` (See if someone is in a group) | reads | Says whether a user was added to a group directly, with the names of both. |
| `get_person_details` (Get office details) | reads | Shows the job title, department, office, phones, address and manager of a person. |
| `get_person_role` (Check an administrator role) | reads | Shows whether a person holds an administrator role, directly or through a group, and how many others hold it. |
| `get_user` (Get a user) | reads | Reads one user's record, with whether they can sign in and the licence plans they have. |
| `give_admin_role` (Give an administrator role) | changes | Gives somebody an administrator role of Entra ID, for the whole organisation or a part of it. |
| `group_add_member` (Add a group member) | changes | Adds a user to a group. |
| `group_remove_member` (Remove a group member) | changes | Removes a user from a group; does nothing if they are not a member. |
| `invite_guest` (Invite a guest) | changes | Invites somebody from outside by email, so that they can be added to groups and teams. Somebody who already has an account here is left as they are. |
| `last_sign_ins` (Last sign-in of everybody) | reads | Lists when each person last signed in, longest ago first. Empty means that Entra ID has no record: never, or before it began to keep one (successful sign-ins since December 2023, attempts since April 2020). Needs a P1 or P2 licence. |
| `list_admin_roles` (List administrator roles) | reads | Lists the administrator roles of Entra ID, with what each may do. |
| `list_all_group_members` (List everybody inside) | reads | Lists everybody in a group, with the members of the groups inside it, each once. |
| `list_apps` (List apps) | reads | Lists the apps people sign in to, whether each is on and whether people must be assigned to it. Needs Application.Read.All. |
| `list_deleted_groups` (List removed groups) | reads | Lists the groups deleted in the last 30 days, newest first, with the day until which each can be restored. |
| `list_deleted_users` (List removed people) | reads | Lists the accounts deleted in the last 30 days, newest first, with the day until which each can be restored. |
| `list_devices` (List devices) | reads | Lists the computers and phones known to Entra ID, with their owners and about when each was last used. |
| `list_group_members` (List a group's members) | reads | Lists the people and other items that belong to one group. |
| `list_group_owners` (List group owners) | reads | Lists who owns a group and may change it and its members. |
| `list_groups` (List groups) | reads | Lists groups, optionally those whose name or mail starts with a text or match an OData filter. |
| `list_guests` (List guests) | reads | Lists guests, people from outside who were invited: when, whether they accepted and whether their account is on. |
| `list_licenses` (List licences) | reads | Lists the licence plans the tenant has, with how many are in use. |
| `list_role_holders` (List administrators) | reads | Lists who holds an administrator role: people, groups and apps, for the whole organisation or a part of it. It also shows who can switch a role on when needed, if the app may see that. |
| `list_sign_in_methods` (List sign-in methods) | reads | Lists what a person can sign in with: password, phones, authenticator apps, passkeys and more, with when each was added and last used, when Microsoft says it. |
| `list_sign_ins` (List sign-ins) | reads | Lists the latest interactive sign-ins of a person or of everybody, newest first: when, to which app, whether it worked, from which address, place and device. Entra ID keeps them for 30 days with a P1 or P2 licence. |
| `list_user_groups` (List a user's groups) | reads | Lists the groups a user is a direct member of. can_add is false for groups whose members cannot be changed here: dynamic ones, ones synced from a local directory, and mail groups that are not Microsoft 365 groups. admin says that the group can hold administrator roles. |
| `list_users` (List users) | reads | Lists users, optionally those whose name or address starts with a text or match an OData filter. |
| `put_back_group` (Put a group back) | changes | Sets the name, description and visibility of a group to exactly the values given, where an empty description clears it. Undo uses it. |
| `put_back_group_members` (Put back group members) | changes | Adds some people to a group and takes others out in one step. Undo uses it. |
| `put_back_manager` (Put back the manager) | changes | Sets the manager to exactly what is given, none when it is empty. Undo uses it. |
| `put_back_person_details` (Put back office details) | changes | Sets office details to exactly the values given, where an empty text clears the detail. Undo uses it. |
| `remove_group_owner` (Remove a group owner) | changes | Takes the ownership of a group from somebody. The last owner cannot be removed. |
| `remove_guest` (Remove a guest) | changes | Deletes the account of a guest. An account of the organisation itself is refused. |
| `remove_license` (Remove a licence) | changes | Takes a licence plan from a user. |
| `remove_sign_in_method` (Remove a sign-in method) | changes | Removes one way to sign in from a person, such as a lost phone or security key. The password cannot be removed. |
| `restore_group` (Restore a removed group) | changes | Brings back a group deleted in the last 30 days, with its members and owners. |
| `restore_user` (Restore a removed person) | changes | Brings back an account deleted in the last 30 days, with its groups and licences. |
| `set_group_members` (Set group members) | changes | Makes the people in a group exactly the list given: adds who is missing, then takes out who is too many. Groups, devices and apps in it stay. A dynamic or synced group, and an empty list, are refused. |
| `set_manager` (Set the manager) | changes | Sets who a person reports to, or takes their manager away. |
| `set_password` (Set a password) | changes | Sets a new password for a user. |
| `sign_out_everywhere` (Sign out everywhere) | changes | Ends every session of a person, so that all their devices and apps ask them to sign in again. |
| `take_admin_role` (Take an administrator role) | changes | Takes an administrator role from somebody who holds it directly. The last Global Administrator is refused, and a role that comes through a group is only named. |
| `turn_off_device` (Block a device) | changes | Blocks a Windows computer in Entra ID, so that nobody can sign in to the organisation from it. |
| `turn_on_device` (Unblock a device) | changes | Lets people sign in again from a Windows computer that was blocked in Entra ID. |
| `update_group` (Change a group) | changes | Changes the name, the description or who can join a security group or a Microsoft 365 group. |
| `update_person_details` (Change office details) | changes | Changes the job title, department, office, phones or address of a person. Only what is given is changed; empty lists the details to clear. |
| `update_user` (Update a user) | changes | Changes fields of a user. |

**Privacy defaults** on this connector's connections

- credential: `next_link`
- personal: `city`, `detail`, `device`, `displayname`, `email`, `extra`, `group`, `groups`, `job_title`, `jobtitle`, `mail`, `manager`, `members`, `missing`, `mobile`, `name`, `others`, `owners`, `phone`, `place`, `postal_code`, `state`, `street`, `through`, `user`, `username`, `userprincipalname`, `users`
- identifier: `added_ids`, `app_id`, `device_id`, `employee_id`, `group_id`, `id`, `ip`, `key_id`, `manager_id`, `method_id`, `not_added`, `not_removed`, `removed_ids`, `sku_id`, `skuid`, `skupartnumber`, `skus`, `user_id`
- text: `description`, `reason`
- organisational: `accepted`, `accountenabled`, `added`, `admin`, `app`, `assigned`, `assignment_required`, `built_in`, `by_rule`, `can_add`, `changed`, `company`, `compliant`, `consumed`, `count`, `country`, `created`, `createddatetime`, `deleted_on`, `deleted`, `department`, `direct`, `enabled`, `ends`, `fields`, `gives_roles`, `invitation`, `invited`, `isassignabletorole`, `joined`, `kind`, `label`, `last_attempt`, `last_background`, `last_seen`, `last_sign_in`, `last_used`, `left_alone`, `licences`, `managed`, `manager_known`, `member_count`, `member`, `more`, `must_change`, `office`, `ok`, `other_holders`, `people`, `plan`, `publisher`, `removed`, `restore_until`, `result`, `role_id`, `role`, `scope`, `securityenabled`, `sent`, `signed_out`, `switched_on`, `synced`, `system`, `visibility`, `what`, `when_needed_known`, `when`
- recommended preset for new connections: `hide-people`

<a id="files"></a>

## File storage

See what's in a file server, cloud storage or a folder: sizes, old and large files, whether the newest backup is there, and upload reports.

Key `files`, builtin module, version 1.0.0, published by incentru. Capabilities: test.

**Setup**

1. Give the address of the files: a file server (sftp://), web storage such as Nextcloud (https://), S3 storage (s3://) or a folder on this computer.
2. Sign in with a user that may read the files. To upload reports, it must also be allowed to write.
3. incentru never deletes or changes files that are there. It only uploads new files when you ask.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `address` (Where the files are) | string | required | One of these: a file server, such as sftp://files.example.org/srv/backups; web storage (WebDAV, such as Nextcloud), such as https://cloud.example.org/remote.php/dav/files/alex/; S3 storage, such as s3://example-backups/daily; or a folder on this computer, such as /srv/backups or ~/Backups. |
| `username` (User name, or for S3 storage the access key ID) | string |  | Leave empty for a folder on this computer. |
| `password` (Password or app password, or for S3 storage the secret access key) | string | secret | If your storage offers app passwords, make one for incentru rather than giving your own password. Leave empty for a folder on this computer. |
| `private_key` (Private key (SFTP)) | text | secret, advanced | To sign in to a file server with a key instead of a password, paste the whole private key, from -----BEGIN to -----END. If the key has a passphrase, put it in the password field. |
| `host_key` (Server key (SFTP)) | string | advanced | The file server's key fingerprint, starting with SHA256:. When empty, incentru trusts the key it sees the first time and refuses the server if its key changes later. |
| `endpoint` (Storage address (S3)) | string | advanced | For S3 storage other than Amazon's, the address your provider gives, such as https://storage.example.org. Leave empty for Amazon S3. |
| `region` (Region (S3)) | string | advanced | The bucket's region, such as eu-central-1. Leave empty when your provider doesn't name one. |
| `backup_folder` (Backup folder) | string | advanced | The folder your backups are saved in, inside the address above, such as daily. incentru checks that the newest file in it is recent. |
| `backup_pattern` (Backup file names) | string | advanced | Which files in the backup folder are backups, with * for any letters, such as *.tar.gz. When empty, every file is. |
| `backup_hours` (Hours before a backup is old) | integer | advanced | How old the newest backup may be before incentru tells you. 26 when empty, so a daily backup that runs a little late is not reported. |
| `no_headings` (Spreadsheets without column headings) | text | advanced | The files or sheets whose first row is already data, such as Names.csv, one per line, or * for all of them. incentru sees this by itself when the first row has an email address, a phone number or an account number. A list of names only must be named here, or your AI tool reads its first row. |

**Actions**

| Action | | What it does |
|---|---|---|
| `large_files` (Find large files) | reads | Finds the files of a size or more, largest first. |
| `latest_backup` (Look at the newest backup) | reads | Finds the newest file in the backup folder and tells how old it is, whether that is recent enough, and whether it is less than half the size of the one before. |
| `list` (List files) | reads | Lists the files and folders in a folder, with their sizes and when they last changed, or every file under it. |
| `old_files` (Find old files) | reads | Finds the files not changed for a number of days, oldest first. |
| `read_table` (Read a spreadsheet) | reads | Reads the rows of a spreadsheet or CSV file in the files. Picks rows whose columns hold given values (exact, ignoring case), or rows with a word in any cell, and only the columns asked for. |
| `upload` (Upload a file) | changes | Uploads text as a new file, such as a report. A file that is already there is replaced only when asked. |
| `usage` (Count files and space) | reads | Counts the files and folders under a folder and the space they take. Stops counting after 100,000. |
| `watch_backup_old` (Watch: backup missing or old) | reads | Finds whether the newest backup is missing, older than it should be, or much smaller than the one before. |
| `watch_new_files` (Watch: new files) | reads | Finds the files added since the last check. The first check only notes what is there. |

**Privacy defaults** on this connector's connections

- personal: `email`, `name`
- identifier: `folder`, `id`, `path`
- text: `title`
- organisational: `age_hours`, `amount`, `brand`, `bytes`, `category`, `change`, `color`, `colour`, `columns`, `cost`, `count`, `currency`, `discount`, `entries`, `files`, `first_check`, `folders`, `format`, `found`, `in stock`, `items`, `model`, `modified`, `more`, `newest`, `partial`, `people`, `previous_size`, `price`, `prices`, `problem`, `product`, `qty`, `quantity`, `recent`, `row`, `rows`, `says`, `sheet`, `sheets`, `size_text`, `size`, `sku`, `smaller_than_previous`, `stock`, `tax`, `things`, `total`, `unit price`, `unit`, `values`, `vat`, `weight`
- recommended preset for new connections: `hide-people`

<a id="freshdesk"></a>

## Freshdesk

Find and read Freshdesk tickets, contacts and help articles, reply to customers, update tickets in bulk and see overdue tickets and ratings.

Key `freshdesk`, declarative module, version 1.16.0, published by incentru. Capabilities: test.

**Setup**

1. Sign in to Freshdesk as the agent incentru should act as, or make an agent for it first. Its role must let it view tickets, contacts and solution articles, and edit tickets and add notes and replies if you want those changes.
2. Click your profile picture in the top right, choose Profile Settings, then View API Key in the right-hand pane. Solve the captcha and copy the key.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Helpdesk address) | url | required | The address you open your Freshdesk helpdesk at. |
| `api_key` (API key) | string | required, secret | The key that lets incentru act as one Freshdesk agent. Take it from that agent's own profile. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_note` (Add a note to a ticket) | changes | Adds a note to a ticket. It is private, seen by agents only, unless you say otherwise. |
| `agent_tickets` (Find an agent's unsolved tickets) | reads | Finds the tickets assigned to an agent that are open, pending or waiting for someone, up to 100, and says how many there are in all. Tickets with a status of your own are not included. |
| `find_contacts` (Find contacts) | reads | Finds contacts by email, phone or mobile number, or by the start of a name. |
| `get_article` (Get an article) | reads | Reads a knowledge base article as text, in parts of up to 6000 characters. |
| `get_contact` (Get a contact) | reads | Reads one contact's details: names, emails, phones, job title and custom fields. |
| `get_job` (Check a background job) | reads | Says whether a job Freshdesk runs in the background, such as updating several tickets, is done, and which tickets failed. |
| `get_ticket` (Get a ticket) | reads | Reads one ticket with its requester and a page of its conversation: replies and notes. |
| `hand_over_tickets` (Hand an agent's tickets to another) | changes | Assigns up to 100 tickets of one agent to another, in the background: see “Check a background job”. |
| `list_agents` (List agents) | reads | Lists the helpdesk's agents with their id, email and whether they are available, to assign tickets to. |
| `list_articles` (List all articles) | reads | Lists every article of the knowledge base, going through each category and folder, with its status and when it was last updated. |
| `list_contacts` (List contacts) | reads | Lists the contacts of the helpdesk, a page at a time, with their email address and job title. |
| `list_groups` (List groups) | reads | Lists the agent groups tickets can be assigned to. |
| `list_people` (List contacts and agents) | reads | Lists the contacts of the helpdesk, a page at a time, and on the first page its agents too. Agents are left out when the key may not list them. |
| `list_tickets` (List tickets) | reads | Lists tickets, newest first by default, optionally narrowed by a filter, a requester, a company or a time. |
| `oldest_open_tickets` (List the oldest open tickets) | reads | Lists the oldest open and pending tickets by opening date, or only those no agent has yet. Reads and sorts at most 300. |
| `overdue_tickets` (List overdue tickets) | reads | Lists open and pending tickets due on or before a day; give today for overdue and due today. Search finds at most 300. |
| `reply_to_ticket` (Reply to a ticket) | changes | Sends a reply on a ticket, which the requester receives by email. |
| `satisfaction_ratings` (List satisfaction ratings) | reads | Lists the satisfaction survey answers customers gave, with their feedback. Needs a Freshdesk plan with satisfaction surveys. |
| `search_articles` (Search articles) | reads | Searches the knowledge base for articles; drafts are left out unless asked for. |
| `search_tickets` (Search tickets) | reads | Finds tickets with a Freshdesk search query, up to 10 pages of 30. |
| `ticket_counts` (Count tickets) | reads | Counts tickets opened in a period, those resolved or closed and last changed in it (a later change counts them later), and those open or pending now. |
| `update_ticket` (Update a ticket) | changes | Changes the status, priority, assigned agent or group of a ticket. |
| `update_tickets` (Update several tickets) | changes | Assigns or changes up to 100 tickets at once, in the background: see “Check a background job”. Requesters may get email about a status change. |

**Privacy defaults** on this connector's connections

- personal: `custom_fields`, `email`, `from_email`, `job_title`, `language`, `mobile`, `name`, `other_emails`, `phone`, `requester_email`, `requester_mobile`, `requester_name`, `requester_phone`, `responder_name`, `time_zone`, `to_emails`, `with_agent_email`, `with_agent_name`
- identifier: `agent_id`, `agent_ids`, `article_id`, `author_id`, `category_id`, `company_id`, `contact_id`, `conversation_id`, `folder_id`, `group_id`, `group_ids`, `job_id`, `note_id`, `person_id`, `rating_id`, `reply_id`, `requester_id`, `responder_id`, `ticket_id`, `to_agent`, `unique_external_id`
- text: `article_text`, `article_title`, `article_url`, `body`, `description`, `feedback`, `message`, `subject`, `tags`
- organisational: `agents_hidden`, `agents`, `available`, `count`, `created_at`, `due_by`, `failed`, `first_response_due_by`, `found`, `group_name`, `group`, `groups`, `happy`, `incoming`, `last_sign_in`, `more_conversations`, `more_parts`, `more`, `next_page`, `occasional`, `opened`, `part`, `priority`, `private`, `progress`, `rating`, `ratings`, `role`, `sent`, `solved`, `source`, `status`, `tickets`, `total`, `unhappy`, `updated_at`, `waiting`, `with_group_name`
- holds text people outside an AI session can write
- privacy control **Help articles** (`articles`): sets `article_title`, `article_text`, `article_url` to one of standin, summary, record, real; recommended: record
- privacy control **Ticket text** (`ticket_text`): sets `subject`, `description`, `body` to one of standin, summary, record, real; recommended: summary
- recommended preset for new connections: `hide-people`

<a id="gitea"></a>

## Gitea

Manage Gitea users, teams, repositories, protected branches and releases, and follow issues, pull requests and failed workflow runs.

Key `gitea`, declarative module, version 1.19.0, published by incentru. Capabilities: test.

**Setup**

1. Sign in to Gitea as an account made for incentru. Managing teams needs an owner of the organisation, and creating, suspending or deleting users a site administrator.
2. Open Applications with the link by the token field and type incentru as the token name. Choose Read for user, and Read and Write for organization (teams and members), issue (issues and pull requests) and repository (repositories, branches, releases and workflow runs). Add Read and Write for admin only to manage users.
3. Click Generate Token and copy it: Gitea shows it only once.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address of your Gitea server, as you open it in your browser. Leave out /api/v1. |
| `token` (Access token) | string | required, secret | An access token of the Gitea user incentru acts as. You can delete it at any time on the same page. |
| `organisation` (Default organisation) | string |  | The organisation the team and member actions use when none is named. It is the name in the organisation's address on your server. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Verify the TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, when the server certificate is signed by a private authority. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_team` (Add a user to a team) | changes | Adds a user to a team of an organisation. |
| `create_issue` (Create an issue) | changes | Opens an issue in a repository. |
| `create_release` (Create a release) | changes | Creates a release, by default a draft only people with write access see. Publishing it notifies repository watchers and creates the tag if missing. |
| `create_user` (Create a user) | changes | Creates a user. Needs a token of a site administrator. |
| `delete_user` (Delete a user) | changes | Deletes a user. Needs a token of a site administrator. |
| `failing_workflow_runs` (List failed workflow runs) | reads | Lists Actions runs failed since a UTC day, newest first, for the organisation, account or one repository. A page may be empty and not the last. |
| `find_user` (Find a user) | reads | Finds a user by username. |
| `get_branch_protection` (Show a branch's protection) | reads | Shows a branch's protection rule: approvals, checks, direct and force pushes, and if it covers several branches. Needs repository administrator. |
| `get_repository` (Get a repository) | reads | Reads a repository: public or private, default branch, archived, stars and forks. In a private organisation, even a public one is seen only by members. |
| `get_team_member` (See if someone is in a team) | reads | Says whether a user is in a team, with the names of both. |
| `list_issues` (List issues and pull requests) | reads | Lists open and closed issues and pull requests in the organisation's repositories, or the account's, a page at a time. |
| `list_org_members` (List organisation members) | reads | Lists the members of an organisation, a page at a time. |
| `list_people` (List people) | reads | Lists the organisation's people, a page at a time; with none set, all users for a site administrator, else only the account. |
| `list_pull_requests` (List open pull requests) | reads | Lists open pull requests of the organisation (else the account) or one repository, newest first. Days are in UTC. |
| `list_releases` (List releases) | reads | Lists the releases of a repository, newest first, a page at a time. Drafts are included when the account can write to the repository. |
| `list_repositories` (List repositories) | reads | Lists the repositories of the organisation, or of the account when no organisation is set, a page at a time. |
| `list_team_members` (List a team's members) | reads | Lists the members of a team, a page at a time. |
| `list_teams` (List teams) | reads | Lists the teams of an organisation, a page at a time. |
| `make_repository_private` (Make a repository private) | changes | Makes a repository and its forks private, seen only by the owner, collaborators and teams with access; stars and watches are removed. |
| `make_repository_public` (Make a repository public) | changes | Makes a repository and its forks, others' too, public to all who reach the server; a non-public organisation still limits this. First check history for secrets. |
| `protect_branch` (Protect a branch) | changes | Protects an unprotected branch: pull requests with approvals (admins can skip them), no direct or force push, no deletion. Refuses if a rule covers it. |
| `remove_from_team` (Remove a user from a team) | changes | Removes a user from a team of an organisation. Nothing changes if they are not a member. |
| `search_users` (Search users) | reads | Searches users by name, username or email, a page at a time. |
| `suspend_user` (Suspend a user) | changes | Stops a user from signing in. Needs a token of a site administrator. |
| `unprotect_branch` (Remove a branch's protection) | changes | Removes the rule with exactly this name, so writers can push, force push or delete the branch. A wildcard rule, such as release/*, still protects it. |
| `unsuspend_user` (Unsuspend a user) | changes | Lets a suspended user sign in again. Needs a token of a site administrator. |

**Privacy defaults** on this connector's connections

- personal: `email`, `full_name`, `name`
- identifier: `assignees`, `author`, `branch`, `default_branch`, `id`, `next_page`, `number`, `release_id`, `repository`, `rule`, `run_id`, `started_by`, `tag`, `team_id`, `team`, `url`, `username`
- text: `description`, `title`
- organisational: `added`, `admins_included`, `archived`, `by_wildcard`, `changed`, `created`, `deleted`, `draft`, `event`, `force_pushes_allowed`, `forks`, `found`, `is_admin`, `last_sign_in`, `member`, `must_change`, `organisation_private`, `permission`, `prerelease`, `protected`, `published`, `push_limited`, `pushes_allowed`, `removed`, `required_checks`, `required_reviews`, `rule_removed`, `runs`, `stars`, `started`, `state`, `suspended`, `type`, `updated`, `visibility`, `workflow`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-personal`

<a id="github"></a>

## GitHub

Manage the people, teams, repositories and releases of your GitHub organisation, and its issues, pull requests and security alerts.

Key `github`, declarative module, version 1.19.0, published by incentru. Capabilities: test.

**Setup**

1. Type the organisation's name, sign in to GitHub as an owner of the organisation and open the page with the link by the token field.
2. The organisation and the permissions are filled in. Under Repository access choose All repositories, then click Generate token and copy it: GitHub shows it only once. It lasts 366 days.
3. What each permission is for: Members manages people and teams, Custom organization roles shows who has which role, Administration changes who can see a repository and protects branches, Contents makes releases, Issues shows and changes issues, Pull requests and Actions only show those, and the three alerts permissions show security alerts. Remove the ones you don't want incentru to use.
4. A token of someone who is not an owner may wait for an owner's approval: organisation → Settings → Personal access tokens → Pending requests.
5. If the organisation doesn't allow fine-grained tokens, make a classic one at https://github.com/settings/tokens/new?scopes=admin:org,repo&description=incentru. With SAML single sign-on, also authorise it for the organisation with Configure SSO.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `organisation` (Organisation) | string | required | The name of your organisation, as it appears in its address: github.com/<name>. |
| `token` (Access token) | string | required, secret | A token GitHub makes for the account incentru acts as, limited to one organisation and to the permissions you see on its page. A classic token with the scopes admin:org and repo works too. You can delete it at any time on the same page. |
| `base_url` (API address) | url | advanced | Only for GitHub Enterprise Server: the address of its API. Leave as it is for github.com. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_team` (Add to a team) | changes | Adds a person to a team, or changes their role in it. |
| `cancel_invitation` (Cancel an invitation) | changes | Cancels an invitation nobody has accepted yet. Needs an owner of the organisation. |
| `check_teams` (Check teams for administrator rights) | reads | Reads teams and the teams above them, and says which hold an organisation role that gives administrator rights, their own or from a team above. Teams that no longer exist are left out. Needs an owner of the organisation. |
| `comment_on_issue` (Comment on an issue) | changes | Adds a comment to an issue or pull request. |
| `create_issue` (Create an issue) | changes | Opens an issue in a repository. |
| `create_release` (Create a release) | changes | Creates a release, by default a draft only people with write access see. Publishing it notifies release watchers and creates the tag if missing. |
| `failing_workflow_runs` (List failed workflow runs) | reads | Lists failed GitHub Actions runs since a day, the 20 newest per repository (default: 50 last pushed to). It says what was left out or unreadable. |
| `get_branch_protection` (Show a branch's protection) | reads | Shows whether a branch is protected and how: approvals, checks, admins, force push and deletion. Rulesets are not shown, so rules may still apply. |
| `get_repository` (Get a repository) | reads | Reads a repository: public, private or internal, default branch, whether archived, and its star and fork counts. |
| `get_team_member` (See someone's role in a team) | reads | Says whether a person is in a team and with which role, with the names of both. An invitation they have not accepted yet has the state pending. |
| `invite_member` (Invite a member) | changes | Invites a person to the organisation, by GitHub username or by email. |
| `list_direct_team_members` (List a team's own members) | reads | Lists the people who were added to a team itself. The members of the teams under it, whom GitHub counts as members too, are left out. |
| `list_invitations` (List invitations) | reads | Lists the invitations to the organisation that nobody has accepted yet, or only the one sent to an email address. Needs an owner of the organisation. |
| `list_issues` (List issues and pull requests) | reads | Lists the issues and pull requests of the organisation's repositories that the access token can see, a page at a time. |
| `list_members` (List members) | reads | Lists the members of the organisation, a page at a time, with whether each is an owner (admin). It reads at most 1000 owners. |
| `list_pull_requests` (List open pull requests) | reads | Lists open pull requests of the organisation or one repository, longest untouched first, skipping archived ones. At most 1000 are listed; total can be higher. |
| `list_releases` (List releases) | reads | Lists the releases of a repository, newest first, a page at a time. Drafts are included when the account can write to the repository. |
| `list_repositories` (List repositories) | reads | Lists the repositories of the organisation, a page at a time. |
| `list_team_members` (List a team's members) | reads | Lists the members of a team, a page at a time. |
| `list_teams` (List teams) | reads | Lists the teams of the organisation, a page at a time. |
| `make_repository_private` (Make a repository private) | changes | Makes a repository private, for people with access only. GitHub removes its stars and watchers; forks made while it was public stay public. |
| `make_repository_public` (Make a repository public) | changes | Makes a repository public: anyone can read its code, history, issues and pull requests. First check for passwords, keys or private data, in old versions too. |
| `protect_branch` (Protect a branch) | changes | Protects an unprotected branch: pull requests with approvals, no force push or deletion; admins can bypass. Refuses a protected one: see its protection. |
| `remove_from_team` (Remove from a team) | changes | Removes a person from a team. |
| `remove_member` (Remove a member) | changes | Removes a person from the organisation, with their access to its repositories. |
| `security_alerts` (List open security alerts) | reads | Lists open security alerts (dependencies, code, secrets), up to 300 of each, never the secret itself. Kinds not checked are listed as unavailable, with why. |
| `set_team_role` (Set someone's role in a team) | changes | Gives a person the role member or maintainer in a team, adding them if needed; none takes them out. |
| `unprotect_branch` (Remove a branch's protection) | changes | Removes a branch's protection rules, so anyone with write access can push, force push or delete it. Rulesets stay. |

**Privacy defaults** on this connector's connections

- personal: `email`, `name`
- identifier: `above`, `assignees`, `author`, `branch`, `comment_id`, `default_branch`, `id`, `invitation_id`, `login`, `next_after`, `next_page`, `number`, `release_id`, `repository`, `run_id`, `slug`, `started_by`, `tag`, `team_slug`, `team`, `url`, `username`
- text: `description`, `error`, `reason`, `title`
- organisational: `admin`, `admins_included`, `alerts`, `archived`, `cancelled`, `changed`, `checked`, `code_owner_review`, `created`, `deletion_allowed`, `draft`, `event`, `failed`, `force_pushes_allowed`, `forks`, `incomplete`, `invited`, `kind`, `member`, `more`, `owner`, `package`, `prerelease`, `previous_role`, `privacy`, `protected`, `published`, `pull_request_required`, `push_limited`, `removed`, `required_checks`, `required_reviews`, `role`, `runs`, `severity`, `stars`, `state`, `total`, `two_step`, `type`, `unavailable`, `updated`, `visibility`, `workflow`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-personal`

<a id="gitlab"></a>

## GitLab

Manage GitLab users, group members, projects, protected branches and releases, and follow issues, merge requests and pipelines.

Key `gitlab`, declarative module, version 1.18.1, published by incentru. Capabilities: test.

**Setup**

1. Sign in to GitLab as the user incentru acts as: an account made for incentru, or a service account.
2. Open the page with the link by the token field. The name and the api scope are filled in: choose an expiry date, click Generate token and copy the token. GitLab shows it only once.
3. What the account may do decides the rest. Changing group members and making a project public or private need an owner, protecting branches a maintainer, and blocking users an administrator of the server.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (GitLab address) | url | required | The address of your GitLab server, as you open it in your browser. |
| `access_token` (Access token) | string | required, secret | A personal access token of the account incentru acts as. The api scope lets it read and make changes; read_api is enough to only read. You can revoke it at any time on the same page. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Verify the TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, for a server whose certificate is signed by a private authority. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_issue_comment` (Comment on an issue) | changes | Adds a comment to an issue. |
| `add_to_group` (Add to a group) | changes | Adds a user to a group with an access level. |
| `block_user` (Block a user) | changes | Blocks a user, who then cannot sign in. |
| `create_issue` (Create an issue) | changes | Opens an issue in a project. |
| `create_release` (Create a release) | changes | Publishes a release at once (GitLab has no drafts); people following releases are notified. Creates the tag from ref if missing. |
| `failed_pipelines` (List failed pipelines) | reads | Lists pipelines failed since a UTC day, 20 newest per project (default: 50 last active projects), no child ones. It says what was left out or unreadable. |
| `find_user` (Find a user) | reads | Finds users by exact username, by their ID or by a search text. |
| `get_branch_protection` (Show a branch's protection) | reads | Shows if a branch is protected, who can push and merge, and whether force push is allowed. Says if only a rule like release/* covers it (settings not shown). |
| `get_group_member` (See if someone is in a group) | reads | Says whether a user was added to a group itself, with their role and the names of both. Access they have through a parent group is not counted. |
| `get_project` (Get a project) | reads | Reads one project: whether it is public, internal or private, its default branch, whether it is archived and how many stars it has. |
| `list_access_tokens` (List personal access tokens) | reads | Lists active personal access tokens, soonest to expire first, at most 10000. An administrator's token sees everyone's, others only their own. |
| `list_all_merge_requests` (List merge requests in every project) | reads | Lists open, merged and closed merge requests in the account's projects; at most 1000 projects and 10000 merge requests each. |
| `list_group_members` (List group members) | reads | Lists the members of a group, with their access level, a page at a time. |
| `list_groups` (List groups) | reads | Lists the groups the access token's account is a member of, a page at a time. |
| `list_issues` (List issues) | reads | Lists open and closed issues in the projects of the token's account; at most 1000 projects and 10000 issues each. |
| `list_merge_requests` (List open merge requests) | reads | Lists open merge requests of a project, group or 50 last active projects, longest untouched first; the last two skip archived ones. Says if some are left out. |
| `list_projects` (List projects) | reads | Lists the projects the access token's account is a member of, a page at a time. |
| `list_releases` (List releases) | reads | Lists a project's releases, newest first, a page at a time. Those dated in the future are marked as upcoming. |
| `list_users` (List users) | reads | Lists users in the groups of the token's account, each once; at most 1000 groups and 10000 members per group. |
| `make_project_private` (Make a project private) | changes | Makes a project private, seen only by members of it and of its group; others lose access. Forks keep their visibility, so a public fork still shows the code. |
| `make_project_public` (Make a project public) | changes | Makes a project public: anyone reaching the server can read its code, history and issues. Check for secrets first, old versions too. Its group must be public. |
| `protect_branch` (Protect a branch) | changes | Protects an unprotected branch: sets who pushes and merges, blocks force push and deletion, requires no approvals. Refuses if a rule, wildcard too, covers it. |
| `remove_from_group` (Remove from a group) | changes | Removes a user from a group, and from its subgroups and projects they were added to, unless you keep those; it is not an error when they are not in it. |
| `unblock_user` (Unblock a user) | changes | Lets a blocked user sign in again. |
| `unprotect_branch` (Remove a branch's protection) | changes | Removes the rule with exactly this name, letting developers push, force push or delete the branch. A wildcard rule, such as release/*, still protects it. |

**Privacy defaults** on this connector's connections

- personal: `name`
- identifier: `assignees`, `author`, `branch`, `default_branch`, `group_id`, `id`, `iid`, `issue_iid`, `next_page`, `note_id`, `path`, `pipeline_id`, `project_id`, `project`, `reference`, `tag`, `url`, `user_id`, `username`
- text: `error`, `group`, `title`
- organisational: `access_level`, `added`, `admin`, `archived`, `blocked`, `by_wildcard`, `changed`, `checked`, `count`, `created`, `draft`, `expires_at`, `expires`, `failed`, `force_pushes_allowed`, `found`, `labels`, `last_used`, `member`, `more`, `pipelines`, `previous_expires_at`, `previous_role`, `protected`, `released`, `removed`, `role`, `rule_removed`, `scopes`, `source`, `stars`, `state`, `synced`, `target_branch`, `two_step`, `upcoming`, `updated`, `visibility`, `who_can_merge`, `who_can_push`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-personal`

<a id="google_workspace"></a>

## Google Workspace

Manage people, account security, groups, shared files, mail settings and rooms in Google Workspace.

Key `google_workspace`, declarative module, version 1.28.0, published by incentru. Capabilities: test, discover, search.

**Setup**

1. The quickest way is a script that you run yourself in Google Cloud Shell, as a super administrator. It asks what incentru may do, makes the service account and its key, and shows what to allow in the Admin console. What it makes, and how to remove it: https://github.com/InCentru/integrations/blob/main/setup/README.md
2. Open https://shell.cloud.google.com and paste this line: curl -fsSL https://raw.githubusercontent.com/InCentru/integrations/8fa09aa2fd7bb4efcd9c3b32772d25bb3393fac6/setup/google_workspace.sh -o incentru.sh && bash incentru.sh
3. Copy the whole block the script ends with and paste it into the Service account key field: the app fills in the other fields. If yours doesn't, copy the value of each line into its field: service_account_json is the Service account key, subject the Administrator to act as, scopes the Allowed scopes, and mail_from, if you chose to send email, Send email as.
4. Without the script: choose or create a project in the Google Cloud console and turn on the four APIs incentru uses at once: https://console.cloud.google.com/flows/enableapi?apiid=admin.googleapis.com,drive.googleapis.com,gmail.googleapis.com,groupssettings.googleapis.com
5. Open the page with the link by the Service account key field and click Create service account. Open the account, choose Keys → Add key → Create new key → JSON and save the file. If Google says that making keys is not allowed, an organisation administrator has to lift the policy iam.disableServiceAccountKeyCreation for this project.
6. As a super administrator, open the page with the link by the Administrator to act as field and click Add new. The client ID is the number after client_id in the JSON file. Paste this as the scopes: https://www.googleapis.com/auth/admin.directory.user,https://www.googleapis.com/auth/admin.directory.group,https://www.googleapis.com/auth/admin.directory.group.member,https://www.googleapis.com/auth/admin.directory.orgunit,https://www.googleapis.com/auth/drive,https://www.googleapis.com/auth/admin.reports.audit.readonly,https://www.googleapis.com/auth/admin.reports.usage.readonly,https://www.googleapis.com/auth/admin.datatransfer,https://www.googleapis.com/auth/gmail.settings.basic,https://www.googleapis.com/auth/gmail.settings.sharing,https://www.googleapis.com/auth/admin.directory.resource.calendar,https://www.googleapis.com/auth/apps.groups.settings,https://www.googleapis.com/auth/admin.directory.user.security
7. You can allow less. The first four scopes are people, groups, their members and organisational units, which incentru always needs; with .readonly after each of them it can only look. The others are files and shared drives, files shared outside and sign-ins, storage, giving files to someone, mail settings (two), rooms, group settings, and signing people out with their app passwords, connected apps and 2-step verification. If you allow less than the whole line, put the same list in Allowed scopes.
8. Only if incentru should send email, such as reports and alerts: add https://www.googleapis.com/auth/gmail.send to the scopes too, and fill in Send email as with the address of the mailbox it comes from. Google can't limit this to one mailbox: whoever has the key can send as anyone in your organisation. What else you can do: https://github.com/InCentru/integrations/blob/main/setup/README.md#send-email
9. Only if incentru should find messages in people's mailboxes and move them to the bin: add https://www.googleapis.com/auth/gmail.modify to the scopes too. Google has no smaller scope for it and can't limit it to some mailboxes: whoever has the key can read, change and send mail as anyone in your organisation. If Allowed scopes is filled in, add it there too. What to know first: https://github.com/InCentru/integrations/blob/main/setup/README.md#find-and-bin-messages
10. Only if incentru should show, give or take away administrator roles: add https://www.googleapis.com/auth/admin.directory.rolemanagement to the scopes too, or the same with .readonly to only look. Whoever has the key can then make anyone an administrator. Google lets only a super administrator give and take roles, so choose one as the administrator to act as. Put the scope in Allowed scopes too, with all the others: the connection check covers it only when it is named there. What to know first: https://github.com/InCentru/integrations/blob/main/setup/README.md#administrator-roles-and-licences
11. Only if incentru should show or change licences: turn on the Enterprise License Manager API in the same Google Cloud project (https://console.cloud.google.com/apis/library/licensing.googleapis.com) and add https://www.googleapis.com/auth/apps.licensing to the scopes too. The administrator to act as needs the privilege License management. Giving a licence can cost money, and taking one away can delete data. Put the scope in Allowed scopes too, with all the others. What to know first: https://github.com/InCentru/integrations/blob/main/setup/README.md#administrator-roles-and-licences
12. Choose an administrator account for incentru to act as. It needs the user and group management privileges for the actions you use.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `service_account_json` (Service account key) | text | secret | The JSON key file of a service account that has domain-wide delegation. Open the file and paste all of it. |
| `subject` (Administrator to act as) | string |  | The email address of the Google Workspace administrator the service account acts for. |
| `customer_id` (Customer ID) | string |  | The ID of your Google Workspace account. Leave it as my_customer to use the account of the administrator above. |
| `domain` (Domain) | string |  | Limits user and group lists to one domain of the account. Empty means all domains. |
| `scopes` (Allowed scopes) | string |  | Only if you allowed fewer scopes than the setup steps list: the same list here, with commas or spaces between. Leave it empty otherwise. |
| `mail_from` (Send email as) | string |  | Only if incentru should send email, such as reports and alerts: the address of the mailbox it comes from. It needs the scope gmail.send, which the setup steps explain. |
| `base_url` (Directory address) | url | advanced | Only to reach the Google Workspace directory through a proxy or a test server. Leave as it is otherwise. |
| `auth_url` (Token address) | url | advanced | Only for a key that names no token address (token_uri), to get tokens through a proxy or a test server. Leave as it is otherwise. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_group_alias` (Give a group another address) | changes | Adds another address to a group, in one of your own domains; email to it arrives as before. At most 30 each. It can take up to 24 hours to work. |
| `add_mail_delegate` (Give someone access to a person's mailbox) | changes | Lets one person read, send and delete mail in another's Gmail mailbox. Both must be in the organisation. |
| `add_mail_filter` (Put back a mail filter) | changes | Adds a filter to a Gmail mailbox as list_mail_filters or remove_mail_filter gave it. It gets a new ID. |
| `add_send_as` (Let a person send mail as another address) | changes | Adds an address a person can send mail as from Gmail. Google asks the owner of an address outside the organisation to confirm it by email. |
| `add_shared_drive_member` (Add someone to a shared drive) | changes | Adds a person or group to a shared drive with a role, or changes the role of someone already in it. Sends no email. |
| `add_user_alias` (Give a person another address) | changes | Adds another address to a person, in one of your own domains; email to it arrives as before. At most 30 each. It can take up to 24 hours to work. |
| `bin_messages` (Move messages to the bin) | changes | Moves the messages of a mailbox that match the sender, subject and time to the bin, at most 1,000 at once. They can be put back until Google empties the bin after 30 days. Needs the scope gmail.modify. |
| `change_file_share` (Change what someone can do with a file) | changes | Changes one share of a Drive file to view, comment or edit. With “Organisation only”, a link anyone can open becomes a domain-only one with the same role. |
| `change_licence` (Change a person's licence) | changes | Replaces a person's licence with another one of the same product, such as Business Starter with Business Standard. Does nothing if they have the new one already. |
| `compare_group_members` (Compare a group with a list of people) | reads | Shows who would join and who would leave a group if exactly these people should be in it. Changes nothing. |
| `create_group` (Make a group) | changes | Makes a group with an address, a name and a description. It starts empty, with Google's settings for new groups. |
| `create_org_unit` (Make an organisational unit) | changes | Makes an organisational unit under another one. People moved into it get the settings of the unit above until it has its own. |
| `create_room` (Add a room) | changes | Adds a room people can book in Google Calendar. |
| `create_user` (Create a user) | changes | Creates a user with a name and an optional initial password. |
| `delete_group` (Delete a group) | changes | Deletes a group for good. Google can't bring it back: its members lose what they had access to through it, and email to its address is refused. The people keep their accounts. |
| `delete_org_unit` (Delete an organisational unit) | changes | Deletes an organisational unit. Google refuses while it holds people, devices or other units. |
| `delete_room` (Delete a room) | changes | Deletes a room or other calendar resource. Bookings of it are lost. |
| `delete_user` (Delete a user) | changes | Deletes a user. Google keeps the account for 20 days, and it can be brought back in that time. |
| `find_messages` (Find a message in a mailbox) | reads | Counts the messages of a mailbox by sender, subject and time, and shows the sender, subject and time of the newest 10, never their text. Leaves out the bin and spam. Needs the scope gmail.modify. |
| `find_outside_members` (Find group members from outside the organisation) | reads | Lists a group's members whose email address is not in the organisation's domains. |
| `find_shared_files` (Find files shared outside the organisation) | reads | Finds files shared by link, publicly or outside, in about six months of Drive's audit log: each file's latest change, not current shares. Needs the audit scope. |
| `get_group` (Get a group) | reads | Reads one group's record. |
| `get_group_member` (Look up someone's role in a group) | reads | Says whether someone is in a group, and their role and email delivery there. |
| `get_group_settings` (Show a group's settings) | reads | Shows who may post to a group, join it and see its members and posts, and whether outsiders may be members. |
| `get_mail_settings` (Show a person's mail settings) | reads | Shows a person's mail forwarding, delegates, out-of-office reply, filters, IMAP and POP, and send-as addresses. Needs the Gmail settings scopes. |
| `get_org_unit` (Look up an organisational unit) | reads | Shows an organisational unit: its name, description and the unit it is under. |
| `get_room` (Show a room) | reads | Shows one room or other calendar resource. |
| `get_transfer` (Check a file transfer) | reads | Shows how far a file transfer has got. |
| `get_two_step` (Check a person's 2-step verification) | reads | Shows whether 2-step verification is on, whether the organisation requires it, and how many backup codes are left, never the codes. |
| `get_user` (Get a user) | reads | Reads one user's full record. |
| `give_admin_role` (Give an administrator role) | changes | Makes a person or a group an administrator with one role, over the whole organisation or one organisational unit. Does nothing if they have it already. |
| `give_licence` (Give a person a licence) | changes | Gives a person a licence your organisation has bought. Does nothing if they have it already. |
| `group_add_member` (Add a group member) | changes | Adds a user to a group; does nothing if they are already a member. |
| `group_remove_member` (Remove a group member) | changes | Removes a user from a group; does nothing if they are not a member. |
| `list_admin_roles` (List administrator roles) | reads | Lists the administrator roles there are: Google's own and the ones your organisation made. |
| `list_admins` (List who is an administrator) | reads | Lists who has which administrator role, over the whole organisation or one organisational unit. For one person it also shows roles they have through a group. Names are filled in for the first 1,000. |
| `list_app_passwords` (List a person's app passwords) | reads | Lists the app passwords a person made: name, when each was made and last used. They let a mail program in without 2-step verification. |
| `list_connected_apps` (List the apps connected to an account) | reads | Lists the apps a person let into their Google account: name, what each may do (scopes), and whether Google knows the app's maker. |
| `list_deleted_users` (List people deleted lately) | reads | Lists the people whose accounts were deleted in the last 20 days, who can still be brought back. |
| `list_file_shares` (Show who can open a file) | reads | Shows a Drive file's name and owner and everyone it is shared with: people, groups, the whole domain, or anyone with the link. |
| `list_group_aliases` (List the other addresses of a group) | reads | Lists the other addresses that also reach a group. Those Google made itself are marked, and can't be removed. |
| `list_group_members` (List who is in a group) | reads | Lists a group's members and their role (owner, manager or member). Long lists come in pages. |
| `list_groups` (List groups) | reads | Lists the groups of the account or domain, or the groups one user belongs to. |
| `list_licence_holders` (List who has a licence) | reads | Lists the people who have a licence, up to 10,000. Google answers about one question a second. |
| `list_licences` (List licences and how many use them) | reads | Lists the licences people have and how many people have each. Google doesn't tell how many were bought. It asks about every product, which takes a minute or more. |
| `list_mail_filters` (List a person's mail filters) | reads | Lists the filters of a Gmail mailbox: which mail each one looks for, what it does with it, and whether it hides mail from the inbox or forwards it. |
| `list_org_units` (List organisational units) | reads | Lists the organisational units of the account. |
| `list_rooms` (List rooms and other bookable resources) | reads | Lists the rooms and other calendar resources people can book, with their capacity, building and floor. |
| `list_send_as` (List a person's send-as addresses) | reads | Lists the addresses a person can send mail as from Gmail, and which of them belong to another domain than their own address. |
| `list_shared_drive_members` (List who is in a shared drive) | reads | Lists the members of a shared drive and their roles: organizer (manager), fileOrganizer (content manager), writer, commenter, reader. |
| `list_shared_drives` (List shared drives) | reads | Lists the organisation's shared drives, with their IDs and who may open their files. Needs the drive scope. |
| `list_sign_ins` (Show a person's sign-ins) | reads | Lists sign-ins, failed ones and security changes from Google's log, newest first: when, IP address, country, how. 7 days by default; the log keeps six months. |
| `list_user_aliases` (List the other addresses of a person) | reads | Lists the other addresses that also reach a person. Those Google made itself are marked, and can't be removed. |
| `list_users` (List users) | reads | Lists the users of the account or domain, optionally narrowed by a search query or an organisational unit. |
| `move_user` (Move a user) | changes | Moves a user to another organisational unit, which can change their settings and licences. Does nothing if they are there already. |
| `new_backup_codes` (Make new backup codes) | changes | Makes ten new backup codes for 2-step verification; the old ones stop working. An administrator reads them in the Admin console: the person's page, Security. |
| `person_groups` (List the groups a person is in) | reads | Lists every group a person is in: directly, with their role, and through another group, up to five groups deep. |
| `person_licences` (List a person's licences) | reads | Lists the licences a person has. Google is asked about each licence in turn, so all of them take two minutes or more; name a product or a licence to ask less. |
| `put_back_group` (Put back the details of a group) | changes | Gives a group the name, description and address it had. The undo of changing a group. |
| `put_back_group_members` (Put back who was in a group) | changes | Puts people back into a group with the role and email delivery they had, and takes others out again. The undo of setting who is in a group. |
| `put_back_licence` (Put back a person's licence) | changes | Gives a person the licence they had instead of the one they have now. The undo of changing a licence. |
| `put_back_org_unit` (Put back an organisational unit) | changes | Gives a unit the name, description and place it had. The undo of changing a unit. |
| `put_back_user_unit` (Move a person back) | changes | Moves a person back to the organisational unit they were in. The undo of moving a user. |
| `remove_app_password` (Remove an app password) | changes | Removes one app password of a person, so the program that uses it can no longer sign in. |
| `remove_connected_app` (Take away an app’s access) | changes | Takes away the access a person gave an app to their Google account. The person can let the app in again. |
| `remove_file_share` (Stop sharing a file with someone) | changes | Removes one share of a Drive file: a person, a group, the domain, or the link anyone can open. |
| `remove_group_alias` (Remove another address of a group) | changes | Takes another address away from a group; email to it no longer arrives. Does nothing if they don't have it. The main address and the ones Google made itself can't be removed. |
| `remove_mail_delegate` (Take away someone's access to a person's mailbox) | changes | Removes a delegate from a person's Gmail mailbox. |
| `remove_mail_filter` (Remove a person's mail filter) | changes | Removes one filter of a Gmail mailbox. Mail it already moved, forwarded or labelled stays as it is. |
| `remove_send_as` (Remove a person's send-as address) | changes | Removes an address a person can send mail as from Gmail. Their own address always stays. |
| `remove_shared_drive_member` (Remove someone from a shared drive) | changes | Removes a person or group from a shared drive. They lose access to its files unless they are shared with them another way. |
| `remove_user_alias` (Remove another address of a person) | changes | Takes another address away from a person; email to it no longer arrives. Does nothing if they don't have it. The main address and the ones Google made itself can't be removed. |
| `restore_imap_pop` (Put back a person's IMAP and POP settings) | changes | Puts the IMAP and POP settings of a Gmail mailbox back as they were. |
| `restore_messages` (Take messages out of the bin) | changes | Takes messages out of a mailbox's bin, and puts those that were in the inbox back there. Needs the scope gmail.modify. |
| `restore_out_of_office` (Put back a person's out-of-office reply) | changes | Puts a person's out-of-office reply back as it was: its text, days, who gets it and whether it was on. |
| `restore_user` (Bring back a deleted person) | changes | Brings back an account deleted in the last 20 days, with its mail and files. Does nothing if the account is there. The connection has to sign in as a super administrator. |
| `send` (Send an email) | changes | Sends one plain-text email to the recipients given, with up to 5 files of 3 MB in all. It comes from the address in the connection's Send email as. |
| `set_group_member_role` (Change someone's role in a group) | changes | Makes a member of a group its owner, a manager or an ordinary member. Does nothing if they have that role already. |
| `set_group_members` (Set exactly who is in a group) | changes | Makes a list of people the only members of a group: adds who is missing and takes out everyone else, at most 1,000 at once. Those who stay keep their role; new ones become ordinary members. |
| `set_out_of_office` (Turn a person's out-of-office reply on or off) | changes | Turns a person's Gmail out-of-office reply on, with a subject, a message and optional first and last days, or off. |
| `set_password` (Set a password) | changes | Sets a new password for a user. |
| `set_shared_drive_role` (Set a role in a shared drive) | changes | Gives a member of a shared drive exactly this role and end date, or takes them out of it. Sends no email. |
| `sign_out_everywhere` (Sign someone out everywhere) | changes | Ends all of a person's Google sessions, on the web and on devices. Gmail can take an hour; connected apps and app passwords keep working until removed. |
| `storage_per_person` (Show how much storage each person uses) | reads | Shows storage per person (total, Drive, Gmail; MB) on a day. Figures come 2-3 days late; if empty with a warning, try an earlier day. Needs the usage scope. |
| `suspend_user` (Suspend a user) | changes | Suspends a user so they can no longer sign in. |
| `take_admin_role` (Take an administrator role away) | changes | Takes an administrator role away from a person or a group. Does nothing if they don't have it. It refuses the last super administrator and the one this connection signs in as. |
| `take_licence` (Take a person's licence away) | changes | Takes a licence away from a person; they lose the services that came with it. Does nothing if they don't have it. What the licence kept can be deleted, above all with Google Vault - Former Employee. |
| `transfer_files` (Give a person's files to someone else) | changes | Gives all of one person's Drive files to another, e.g. when they leave. Runs in background; see “Check a file transfer”. Needs the admin.datatransfer scope. |
| `turn_off_forwarding` (Turn off a person's mail forwarding) | changes | Stops Gmail from forwarding a person's new mail automatically to another address. The forwarding address stays in their settings. |
| `turn_off_imap_pop` (Turn off IMAP and POP for a person) | changes | Stops mail programs from reading a Gmail mailbox over IMAP or POP. Gmail on the web and in Google's own apps keeps working. |
| `turn_off_two_step` (Turn off 2-step verification) | changes | Turns off a person's 2-step verification and removes their second steps, so they can set it up again. Not possible while the organisation requires it. |
| `unsuspend_user` (Unsuspend a user) | changes | Lets a suspended user sign in again. |
| `update_group` (Change a group) | changes | Changes a group's name, description or address. Only what is given changes. After a new address, the earlier one usually stays as another address of the group. |
| `update_group_settings` (Change who can post to or join a group) | changes | Changes who may post to a group, join it and see its members and posts, and whether outsiders may be members. Only the values given change. |
| `update_org_unit` (Change an organisational unit) | changes | Changes a unit's name or description, or moves it under another unit with everyone in it. Only what is given changes. Moving it can change people's settings. |
| `update_room` (Change a room) | changes | Changes a room's name, capacity, building, floor, kind or description. Only the values given change. |
| `update_user` (Update a user) | changes | Changes fields of a user. |

**Privacy defaults** on this connector's connections

- credential: `next_page_token`
- personal: `added`, `address`, `admins`, `alias`, `aliases`, `changed_by`, `country`, `creationtime`, `delegate`, `delegates`, `earlier`, `email`, `familyname`, `files`, `forward_to`, `forwarding_addresses`, `forwarding`, `from_user`, `from`, `fullname`, `givenname`, `group`, `groups`, `holder`, `holders`, `ip`, `joins`, `lastlogintime`, `leaves`, `members`, `name`, `not_added`, `not_taken_out`, `outside`, `owner`, `owners`, `people`, `primaryemail`, `recipients`, `reply_to`, `send_as`, `sender`, `shared_with`, `shares`, `sign_ins`, `taken_out`, `through`, `to_user`, `to`, `unit_name`, `user`, `users`, `who`
- identifier: `assignment_id`, `client_id`, `code_id`, `drive_id`, `earlier_sku`, `earlier_unit`, `file_id`, `filter_id`, `group_id`, `group_key`, `holder_id`, `id`, `inbox_ids`, `link`, `login`, `member_key`, `message_id`, `message_ids`, `org_unit_id`, `org_unit_path`, `org_unit`, `org_units`, `orgunitid`, `orgunitpath`, `parent`, `parentorgunitpath`, `permission_id`, `role_id`, `room_id`, `sku`, `transfer_id`, `unit`, `user_id`, `user_key`
- text: `app`, `apps`, `description`, `file_name`, `filter`, `filters`, `imap_settings`, `message`, `messages`, `out_of_office`, `pop_settings`, `program`, `programs`, `reason`, `settings`, `signature`, `subject`, `title`, `warnings`, `words`
- organisational: `asked`, `backup_codes_left`, `building_id`, `calendar`, `capacity`, `category`, `changed_at`, `changed`, `condition`, `copy_needs_writer`, `count_after`, `count`, `created`, `date`, `default`, `deleted_at`, `deleted`, `delivery_settings`, `direct`, `directmemberscount`, `discoverable`, `does`, `domain_only`, `domain`, `drive_mb`, `drive_title`, `drives`, `earlier_licence`, `earlier_role`, `enabled`, `end`, `enforced`, `expires`, `failed_count`, `failed`, `floor`, `forwarding_on`, `google_role`, `held_by_group`, `hidden`, `hiding_count`, `hiding`, `holder_count`, `imap_on`, `imap`, `in_inbox`, `installed`, `isadmin`, `isdelegatedadmin`, `isenrolledin2sv`, `keep`, `last_used`, `licence`, `licences`, `made_by_google`, `made`, `member_count`, `member`, `members_only`, `messages_mb`, `method`, `more`, `moved`, `must_change`, `not_known`, `on`, `only_domain`, `organisation_only`, `other_domain`, `outside_members_allowed`, `pop_on`, `pop`, `previous_expires_at`, `previous_role`, `primary`, `product`, `quota_mb`, `removed`, `requested`, `role`, `roles`, `room_title`, `room`, `rooms`, `scopes`, `sent`, `signed_out`, `since`, `start`, `status`, `super_admin`, `suspended`, `suspicious_count`, `suspicious`, `time`, `treat_as_alias`, `type`, `unregistered`, `until`, `used_mb`, `visibility`, `was_group`, `what`, `who_can_join`, `who_can_post`, `who_can_view_members`, `who_can_view_posts`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-people`

<a id="grafana"></a>

## Grafana

Manage Grafana people, roles and teams, see firing alerts and silence them, list dashboards and check data sources.

Key `grafana`, declarative module, version 1.19.0, published by incentru. Capabilities: test.

**Setup**

1. Sign in to Grafana as an administrator and open the page with the link by the token field. Type incentru as the display name, choose the role Admin and click Create. Admin is needed for people and teams; Editor is enough for alerts, silences and dashboards.
2. Click Add service account token, then Generate token, and copy the token: Grafana shows it only once.
3. Creating, disabling and deleting users needs a Grafana server administrator, which a service account can't be. For those, leave the token empty and enter a server administrator's username and password.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address you open Grafana at in your browser, without /api. |
| `token` (Service account token) | string | secret | A token of a Grafana service account. incentru uses it when it is set, and the username and password only when it is empty. |
| `username` (Admin username) | string |  | Only when no token is given: the username of a Grafana server administrator. |
| `password` (Admin password) | string | secret | Only when no token is given: the password of that server administrator. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Verify TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, for a server whose certificate a private authority signed. Empty uses the system authorities. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_team` (Add a person to a team) | changes | Adds a person to a team, as a member or a team administrator. Nothing changes if they are already in it. |
| `create_user` (Create a person) | changes | Creates a user, and sets the role in the organisation when one is given. |
| `data_source_health` (Check data sources) | reads | Checks up to 100 data sources: ok, problem (with Grafana's message), no health check or no answer, and counts the problems. |
| `delete_user` (Delete a person) | changes | Deletes a user from Grafana, with their memberships in every organisation and team. |
| `disable_user` (Disable a person) | changes | Disables a user so they cannot sign in. |
| `enable_user` (Enable a person) | changes | Enables a disabled user. |
| `find_user` (Find a person) | reads | Finds the person in the organisation whose login or email is the one given. |
| `firing_alerts` (List firing alerts) | reads | Lists Grafana's own alerts firing now, with rule, folder, labels, summary and start. Silenced ones need “Include silenced”; no other Alertmanagers. |
| `get_team_member` (See if someone is in a team) | reads | Says whether a person is in a team, with their role in it and the names of both. |
| `list_dashboards` (List dashboards) | reads | Lists dashboards with their folder and tags, 100 a page, optionally those whose title contains a text or that have a tag. |
| `list_silences` (List silences) | reads | Lists silences of Grafana's own Alertmanager: what they match, until when, why and who made them. Ended ones need “Include ended”. |
| `list_team_members` (List a team's members) | reads | Lists the members of a team, with their login and email. |
| `list_teams` (List teams) | reads | Lists the teams in the organisation, a page at a time. |
| `list_users` (List people) | reads | Lists the people in the organisation, with their role and when they were last active, a page at a time. |
| `remove_from_org` (Remove a person from the organisation) | changes | Removes a person from the organisation; Grafana deletes a user who is in no other. For a non-member nothing changes. |
| `remove_from_team` (Remove a person from a team) | changes | Removes a person from a team. Nothing changes if they are not in it. |
| `remove_silence` (Remove a silence) | changes | Ends a silence, so the alerts it muted send notifications again at once. Silence IDs come from “List silences”. |
| `set_role` (Set a role) | changes | Sets a person's role in the organisation. |
| `silence_alert` (Silence an alert) | changes | Stops one alert rule's notifications for a time, optionally only for some labels; it still fires and shows. Rule IDs: “List firing alerts”. |

**Privacy defaults** on this connector's connections

- personal: `created_by`, `email`, `name`, `team`
- identifier: `fingerprint`, `id`, `login`, `rule_uid`, `silence_id`, `team_id`, `uid`, `url`, `user_id`
- text: `comment`, `message`, `summary`
- organisational: `added`, `alert`, `changed`, `count`, `deleted`, `disabled`, `folder`, `found`, `health`, `labels`, `last_seen`, `matchers`, `member_count`, `member`, `more`, `next_page`, `previous_role`, `problems`, `removed`, `role`, `silenced`, `since`, `source`, `state`, `synced`, `tags`, `title`, `type`, `until`
- recommended preset for new connections: `hide-personal`

<a id="http"></a>

## HTTP API

Call a web service's API, while the sign-in details stay on this computer.

Key `http`, builtin module, version 1.0.0, published by incentru. Capabilities: test, poll.

**Setup**

1. In the system, create a dedicated account or API client for incentru with only the rights the actions need.
2. Create its credential: an access token, a user name and password, or an API key.
3. Enter the address of the API, how to sign in, and the credential here.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Address of the API) | url | required | The web address that all requests start from, for example https://api.example.org/v1. Requests cannot go outside it. The system's developer or API documentation lists it. |
| `api_key` (API key) | string | secret | The secret key that identifies incentru to the system. Used when the sign-in method is API key. |
| `api_key_header` (Name of the API key header) | string | secret | The name the system expects the key under (an HTTP header). X-API-Key when empty; only change it if the system's documentation says so. |
| `auth_type` (How to sign in) | select |  | How the system checks who is calling. Choose the method the system's API documentation names. No sign-in when empty. |
| `password` (Password) | string | secret | The password for signing in with a user name and password. |
| `token` (Access token) | string | secret | The secret token that identifies incentru to the system (a bearer token). Used when the sign-in method is access token. |
| `username` (User name) | string |  | The user name for signing in with a user name and password. Use an account made for this. |
| `verify_tls` (Check the server certificate) | boolean | advanced | Checks that the system is really the one at this address. On when not set. Turn off only for a test system. |

**Actions**

| Action | | What it does |
|---|---|---|
| `request` (Send an HTTP request) | changes | Sends a request to a path under the connection address and returns the status, headers and body of the answer. |

**Privacy defaults** on this connector's connections

- credential: `headers`
- personal: `json`
- text: `body`, `comment`, `comments`, `description`, `details`, `message`, `note`, `notes`, `subject`, `summary`, `text`

<a id="jira"></a>

## Jira

Create, find and read Jira issues, comment on them, assign them, move them along or to another project, and manage versions.

Key `jira`, declarative module, version 1.9.0, published by incentru. Capabilities: test.

**Setup**

1. Use an Atlassian account for incentru and give it access to the projects it should work with. In them it needs the permissions to browse, create, edit, assign and transition issues and to add comments, and Administer projects to create or release versions.
2. To move issues to another project it also needs the global permission Make bulk changes (Jira settings → System → Global permissions).
3. Open the page with the link by the API token field, signed in as that account. Click Create API token, not the one with scopes, which does not work here. Type incentru as the name, choose when it expires, click Create and copy the token: Atlassian shows it only once.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Site address) | url | required | The address you open your Jira site at. |
| `email` (Account email) | string |  | The email address of the Atlassian account incentru acts as. |
| `api_token` (API token) | string | secret | An API token of that account. It is used instead of a password. You can revoke it at any time on the same page. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_comment` (Add a comment) | changes | Adds a comment to an issue. |
| `assign_issue` (Assign an issue) | changes | Assigns an issue to a person, or removes the assignee when no account is given. |
| `assign_issues` (Assign several issues) | changes | Assigns up to 100 issues to one person, or unassigns them when no account is given. Lists those Jira refused, with why. |
| `count_issues` (Count issues) | reads | Counts issues, in all projects or one: created and done between two days, open now and overdue. Estimates: very recent changes may be missing. |
| `create_issue` (Create an issue) | changes | Creates an issue in a project and returns its key and link. |
| `create_version` (Create a version) | changes | Creates an unreleased version (release) in a project, which issues can then have as fix version. |
| `find_user` (Find a person) | reads | Finds people by name or email. |
| `get_bulk_task` (Check a move between projects) | reads | Shows a move's status, done and failed issues, kept 14 days. COMPLETE only means finished: check for failed and inaccessible issues too. |
| `get_issue` (Get an issue) | reads | Reads an issue: title, status, type, project, assignee, priority and labels. |
| `get_version` (Get a version) | reads | Reads a version (release) of a project, with how many issues have it as fix version and how many of those are not resolved yet. |
| `list_projects` (List projects) | reads | Lists the projects you can see, a page at a time. |
| `list_transitions` (List transitions) | reads | Lists the workflow steps an issue can move to now. |
| `list_versions` (List a project's versions) | reads | Lists a project's versions (releases) with their dates and whether they are released, archived or overdue, a page at a time. |
| `move_issues` (Move issues to another project) | changes | Starts moving up to 100 issues and subtasks to a project as one type: keys change, unknown statuses reset, issues missing required fields stay. Check it after. |
| `release_version` (Release a version) | changes | Marks a version released, or not released if "Mark as released" is off. Its issues stay as they are; "Get a version" counts the unresolved ones. |
| `search_issues` (Search issues) | reads | Finds issues with JQL, a page at a time. Relative dates work, such as updated <= -30d AND statusCategory != Done for stale open issues. |
| `set_fix_version` (Set the fix version of several issues) | changes | Adds a fix version to up to 100 issues, removes it, or makes it their only one. It must exist in their projects; refused issues are listed with why. |
| `transition_issue` (Move an issue) | changes | Moves an issue through a workflow step, given by its id or name. |
| `transition_issues` (Move several issues to another status) | changes | Moves up to 100 issues by step or target status name, such as Done (no ids). Those lacking the step or needing more fields are listed under failed. |

**Privacy defaults** on this connector's connections

- personal: `assignee_email`, `assignee`, `display_name`, `email`, `lead`, `name`, `person`, `reporter_email`, `reporter`
- identifier: `account_id`, `assignee_account_id`, `comment_id`, `done`, `id`, `issue_id`, `issue_key`, `key`, `processed`, `project_key`, `project`, `reporter_account_id`, `task_id`, `url`, `version_id`
- text: `description`, `error`, `labels`, `summary`
- organisational: `archived`, `assigned`, `closed`, `count`, `created`, `due_date`, `failed`, `fix_versions`, `found`, `inaccessible`, `issue_type`, `issues`, `moved`, `next_start`, `open_now`, `opened`, `overdue`, `priority`, `progress`, `project_name`, `project_type`, `release_date`, `released`, `start_date`, `started`, `status_category`, `status`, `to`, `total`, `transitioned`, `unresolved`, `updated`, `version_name`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-personal`

<a id="keycloak"></a>

## Keycloak

Manage Keycloak users, passwords, groups and roles, see sessions and clients, sign people out and read failed sign-ins.

Key `keycloak`, declarative module, version 1.20.0, published by incentru. Capabilities: test, discover, classify, search.

**Setup**

1. Fill in the server address and the realm, sign in to Keycloak as an administrator and open the page with the link by the Client ID field.
2. Type incentru as the Client ID and click Next. Turn on Client authentication and Service accounts roles, turn the other flows off, then click Next and Save.
3. Open the client's Service accounts roles tab and assign these realm-management roles: manage-users (accounts, passwords and groups), view-users, query-groups and view-realm (groups and roles), view-clients (clients, and which groups give administrator rights), view-events (failed sign-ins). Add manage-realm only to sync user federations.
4. Open the client's Credentials tab and copy the Client Secret.
5. Failed sign-ins are recorded only from the moment user events are on: Realm settings → Events.
6. Instead of a client you can give an admin user's username and password; then leave the client secret empty.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `server_url` (Server address) | url |  | The address you open Keycloak at, without /admin. Add the context path if Keycloak runs under one. |
| `realm` (Realm) | string |  | The realm whose users and groups incentru manages. Use its name as the realm list in the admin console shows it. |
| `auth_realm` (Sign-in realm) | string | advanced | The realm the client or admin user signs in to, when that is not the realm you manage (often master). Leave empty to use the realm above. |
| `client_id` (Client ID) | string |  | The client incentru signs in with. Use the client you made for incentru when you give a client secret; otherwise a public client such as admin-cli. Empty means admin-cli. |
| `client_secret` (Client secret) | string | secret | The secret of a client that has service accounts turned on. Use it instead of an admin username and password. |
| `username` (Admin username) | string |  | A user who may manage the realm. Only fill this in, with the password, if you are not using a client and its secret. |
| `password` (Admin password) | string | secret | The password of that admin user. Only needed together with the admin username. |
| `verify_tls` (Check the TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | The PEM certificate of the authority that signed the server certificate, when it is not a public one. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `assign_realm_role` (Assign a realm role) | changes | Gives a user a realm role. |
| `client_users` (List who is signed in to a client) | reads | Lists who is signed in to a client (an app using Keycloak), with normal and offline sessions, in UTC. Needs view-clients. |
| `create_user` (Create a user) | changes | Creates a user in the realm and returns its id. Extra fields are merged into the record. |
| `delete_user` (Delete a user) | changes | Deletes a user and its data from the realm. This cannot be undone. |
| `disable_user` (Disable a user) | changes | Stops a user from signing in, keeping the account. |
| `enable_user` (Enable a user) | changes | Lets a user sign in again. |
| `failed_sign_ins` (List failed sign-ins) | reads | Lists failed sign-ins, newest first, in UTC. Recorded only with user events on; says if they are and for how long kept (none: for ever). Needs view-events. |
| `get_group` (Get a group) | reads | Reads one group's full record. |
| `get_group_member` (See if someone is in a group) | reads | Says whether a user is in a group, with the names of both. |
| `get_user` (Get a user) | reads | Reads one user's full record, with attributes. |
| `get_user_realm_role` (See if someone has a realm role) | reads | Says whether a user has a realm role, given directly or through another role or a group. |
| `group_add_member` (Add a user to a group) | changes | Makes a user a member of a group. Does nothing when the user already is one. |
| `group_remove_member` (Remove a user from a group) | changes | Removes a user from a group. Does nothing when the user is not a member. |
| `list_clients` (List clients) | reads | Lists the apps (clients) that sign people in through Keycloak, optionally by part of their client ID. Gives no secrets. Needs view-clients. |
| `list_group_members` (List the members of a group) | reads | Lists the users in one group, a page at a time. Returns a short row for each. |
| `list_groups` (List groups) | reads | Lists the realm's top-level groups, optionally matching a search text, and their subgroups when you ask for them. |
| `list_realm_roles` (List realm roles) | reads | Lists the roles defined in the realm. |
| `list_sessions` (List a person's sessions) | reads | Lists a person's sessions, normal and offline (which outlive the browser), with address, start and last use in UTC, and the apps (client IDs). |
| `list_user_federations` (List user federations) | reads | Lists the external user directories (such as LDAP) the realm is linked to. |
| `list_user_groups` (List a user's groups) | reads | Lists the groups a user is a direct member of, subgroups included, and whether each gives administrator rights through its own roles, its parent groups or its name. |
| `list_users` (List users) | reads | Lists the realm's users, optionally matching a search text or with their groups. Returns the full records and a short row for each. |
| `remove_realm_role` (Remove a realm role) | changes | Takes away a realm role that was given to a user directly. They keep it if they also have it through another role or a group. |
| `set_password` (Set a password) | changes | Sets a user's password, optionally to be changed at the next sign-in. |
| `sign_out_everywhere` (Sign someone out everywhere) | changes | Ends all of a person's sessions, offline ones too; issued access tokens work until they expire. Reports offline sessions it could not end. |
| `sync_federation` (Sync a user federation) | changes | Starts a synchronisation of users from a linked directory and returns Keycloak's result. |
| `update_user` (Update a user) | changes | Changes fields of a user. Fields not named stay as they are; attributes are merged. |

**Privacy defaults** on this connector's connections

- personal: `email`, `federations`, `firstname`, `group`, `groups`, `ip`, `lastname`, `name`, `result`, `role_name`, `roles`, `user`, `users`
- identifier: `federation_id`, `group_id`, `id`, `next_first`, `path`, `providerid`, `session_id`, `user_id`, `username`
- text: `description`, `note`
- organisational: `action`, `admin`, `apps`, `assigned`, `changed`, `client_id`, `client`, `count`, `deleted`, `direct`, `enabled`, `ended_offline`, `error`, `has`, `kept_days`, `label`, `last_used`, `member`, `must_change`, `offline_count`, `offline`, `protocol`, `reason`, `recording`, `removed`, `service_account`, `signed_out`, `started`, `time`, `type`
- recommended preset for new connections: `hide-people`

<a id="ldap"></a>

## LDAP and Active Directory

Look up and change people, groups and passwords in Active Directory or another LDAP directory.

Key `ldap`, builtin module, version 1.0.0, published by incentru. Capabilities: test, discover, classify, search.

**Setup**

1. Ask your IT administrator for the directory address, or find it in your domain settings.
2. Create a dedicated account for incentru in the directory, and note its full name (bind DN) for the sign-in account.
3. To search only, give the account read access to the entries it should see.
4. To change entries, give it write rights only on the folder you enter under Where to search; changes outside it are refused.
5. To reset passwords or enable, disable and unlock accounts, give it the matching rights (reset password, or write to userAccountControl or lockoutTime). On 389 Directory Server and FreeIPA, enabling and disabling need read and write on nsAccountLock. Unlocking needs read and write on accountUnlockTime and passwordRetryCount on 389 Directory Server, and the permission System: Unlock User on FreeIPA.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `uri` (Directory address) | string | required | The address of your directory server. Use ldaps:// followed by the server name for a protected connection (port 636), or ldap:// for a plain one (port 389). The port is added for you when you leave it out. Your IT administrator can tell you the server name. |
| `bind_dn` (Sign-in account) | string | required | The full name (bind DN) of the account incentru signs in with, for example cn=incentru,ou=Service Accounts,dc=example,dc=org. Use a dedicated account made for this, not a person's account. |
| `bind_password` (Password) | string | required, secret | The password of the sign-in account. |
| `base_dn` (Where to search (base DN)) | string |  | The part of the directory to search, for example dc=example,dc=org for everything. It is also the limit for changes: nothing outside it can be changed. If you leave it empty, incentru looks in the whole directory. |
| `ca_cert` (Certificate of your own authority) | text | advanced | Only needed when the directory uses a certificate from your own organisation rather than a public one. Paste the authority's certificate here (PEM format, it starts with -----BEGIN CERTIFICATE-----). Your IT administrator can give it to you. |
| `connect_timeout_s` (Connect timeout (seconds)) | integer | advanced | How many seconds to wait for the directory to answer. 10 when empty. |
| `directory_type` (Type of directory) | select |  | Choose Active Directory if your directory is a Windows domain. Choose Other for any other directory, such as OpenLDAP. |
| `start_tls` (Upgrade to a protected connection (StartTLS)) | boolean | advanced | Turn on if your address starts with ldap:// and the server supports upgrading to a protected connection. |
| `tls_validate` (Check the server certificate) | select | advanced | Checks that the directory server is really yours. Only choose "Do not check it" for a closed test directory. |
| `use_ssl` (Protected connection from the start (TLS)) | boolean | advanced | Turn on to protect the connection from the first moment, even on an ldap:// address. Addresses starting with ldaps:// always do. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add` (Add an entry) | changes | Creates a new entry with the given object classes and attributes. |
| `change_group_members` (Add and remove several group members) | changes | Adds and removes several people and groups at once, up to 10,000. Nothing changes when a name is unknown or not clear. Who already is as asked stays so. |
| `clone` (Clone an entry) | changes | Creates a new entry from a copy of an existing one's attributes, with changes, and optionally adds it to the same groups. |
| `compare_group_members` (Compare a group with a list) | reads | Says who would join and who would leave a group, without changing anything: for a list of everybody who should be in it (members), or for people to add and to remove. |
| `create_folder` (Make a folder) | changes | Makes a folder (organizational unit) for people, groups and other folders. |
| `create_group` (Make a group) | changes | Makes a group of the same kind and in the same place as the directory's other groups, with its members if you give them. Nothing is made when a member is unknown or not clear. |
| `create_person` (Make an account for a person) | changes | Creates a person's account with a first password. With a colleague, it goes in the same place and gets the same department, company, manager and address, never their groups. The person chooses a new password at the first sign-in where the directory asks for one (must_change). |
| `delete` (Delete an entry) | changes | Deletes one entry. |
| `delete_folder` (Delete an empty folder) | changes | Deletes a folder (organizational unit) with nothing in it. |
| `delete_group` (Delete a group) | changes | Deletes a group. Its members stay in the directory. A group that has members is deleted only when with_members says so. |
| `disable` (Disable an account) | changes | Disables a directory account. |
| `enable` (Enable an account) | changes | Enables a directory account. |
| `find_available` (Find an available value) | reads | Finds the first value of an attribute no entry has yet: the candidate, then the candidate with 2, 3 and so on added. |
| `group_add_member` (Add a group member) | changes | Adds an entry to a group. Nothing changes when it is already a member. |
| `group_remove_member` (Remove a group member) | changes | Removes an entry from a group. Nothing changes when it is not a member. |
| `list_deleted` (List what was deleted) | reads | Lists the people, groups and folders deleted from Active Directory that can still be restored. Other directories don't keep them, and is_kept is false. |
| `list_group_members` (List who is in a group) | reads | Lists who is in a group, with the people in the groups inside it, each once and with the shortest way they got there. |
| `list_locked_accounts` (List locked accounts) | reads | Lists the accounts that are locked now after too many failed sign-ins. Where the directory doesn't say, is_kept is false and nobody is listed. |
| `list_passwords_ending` (List passwords that end soon) | reads | Lists the accounts that are on and whose password ends within some days, with the day, by the directory's own password rules. Where the directory doesn't keep them, is_kept is false and nobody is listed. |
| `list_unused_accounts` (List accounts nobody uses) | reads | Lists the accounts whose last sign-in is more than some days ago, on any type of directory. Where the directory doesn't keep the last sign-in, is_kept is false and nobody is listed. |
| `list_user_groups` (List somebody's groups) | reads | Lists the groups a person or a group is in, directly and through other groups, each once and with the shortest way to it. |
| `modify` (Modify an entry) | changes | Replaces, adds or deletes attribute values on an entry. The answer shows the values before the change. |
| `move` (Move an entry) | changes | Moves an entry into another container, keeping its name. |
| `put_back` (Put back what was deleted) | changes | Makes a deleted group or folder again from what its deletion gave: its details, the members that still exist and the groups it was in. |
| `rename_folder` (Rename a folder) | changes | Renames a folder (organizational unit). The full name of everything in it changes with it, and groups keep their members. |
| `rename_folder_back` (Give a folder its old name) | changes | Gives a renamed folder its old name again, with everything in it. |
| `restore` (Restore entry attributes) | changes | Puts back the values from Modify an entry if the entry has not changed. An empty list removes the attribute. Passwords cannot be restored. |
| `restore_deleted` (Restore what was deleted) | changes | Restores a person, group or folder deleted from Active Directory. Without its recycle bin, the password, groups and most details don't come back, and not_back says which. |
| `restore_group_members` (Put back who was in a group) | changes | Takes out who joined a group and puts back who left it, as a change of its members gave them. Later changes by others stay. |
| `search` (Search entries) | reads | Searches the directory with a filter and returns the matching entries and their attributes. For the last sign-in, turned off, locked, password age and end date of accounts, use facts: they are the same on every type of directory. Password attributes are never returned. |
| `set_group_members` (Set exactly who is in a group) | changes | Makes a list of people and groups the only members of a group: adds who is missing and takes out everybody else, together, up to 10,000 at once. Nothing changes when a name on the list is unknown or not clear. |
| `set_password` (Set a password) | changes | Sets the password of an account. The password is not returned. |
| `unlock` (Unlock an account) | changes | Clears the lock an account gets after too many failed sign-ins, on Active Directory, 389 Directory Server, FreeIPA and OpenLDAP with ppolicy. |
| `update_group` (Change what a group is for) | changes | Sets the description of a group. |

**Privacy defaults** on this connector's connections

- personal: `after`, `attributes`, `before`, `email`, `end_date`, `joins`, `last_sign_in`, `leaves`, `name`, `old_name`, `pw_changed`, `pw_ends`, `rows`, `unclear`, `unknown`, `value`
- identifier: `attribute`, `dn`, `group_dn`, `id`, `joined`, `left`, `login`, `member_dn`, `missing`, `new_dn`, `was_in`, `way`
- text: `comment`, `description`, `info`
- organisational: `all_checked`, `changed`, `count`, `created_at`, `created`, `deleted_at`, `deleted`, `departmentnumber`, `direct`, `employeetype`, `how_exact`, `is_kept`, `keeps_all`, `kind`, `links_fixed`, `links_left`, `locked_out`, `members`, `modified`, `more_values`, `more`, `moved`, `must_change`, `next`, `no_date`, `not_back`, `not_kept`, `o`, `ou`, `pw_must_change`, `replayed_memberships`, `restored`, `same_entry`, `stays`, `tries`, `turned_off`, `why_not`
- `cn` hides behind a `name` placeholder
- `uid` hides behind a `name` placeholder
- recommended preset for new connections: `hide-people`

<a id="llm"></a>

## The model

Your AI can ask another language model, such as one running on this computer, and see which models it offers.

Key `llm`, declarative module, version 1.0.0, published by incentru. Capabilities: test.

**Setup**

1. Run or choose an OpenAI-compatible service: a local model server, or a hosted one.
2. For a hosted service, create an API key limited to chat requests and listing models.
3. Give the API address, the key if there is one, and the name of the model to use.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (API address) | url |  | The address of an OpenAI-compatible API, up to and including its version path. |
| `api_key` (API key) | string | secret | The key the service gives you. Leave empty for a local server that needs none. |
| `model` (Model) | string |  | The model to ask when a request names none. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 120 when empty. |
| `verify_tls` (Check the TLS certificate) | boolean | advanced | Leave on. Turn off only for a test server with a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate of the authority that signed the server certificate, when it is not a public one. |

**Actions**

| Action | | What it does |
|---|---|---|
| `chat` (Ask the model) | reads | Sends a conversation to the model and returns its reply, which may be a request to call a tool. |
| `list_models` (List models) | reads | Lists the names of the models the service offers. |

**Privacy defaults** on this connector's connections

- text: `content`, `tool_calls`
- organisational: `finish_reason`, `model`, `models`, `usage`

<a id="mailbox"></a>

## Mailbox

Count, find and read mail in a mailbox (IMAP), and turn messages from a form or a supplier into lists. Reads only, unless you allow changes.

Key `mailbox`, builtin module, version 1.0.0, published by incentru. Capabilities: test.

**Setup**

1. Give the incoming mail server, the address you sign in with and the password. Your mail provider's help pages list the IMAP server.
2. If your account has two-step sign-in, make an app password for incentru and use it here.
3. incentru only reads mail unless you turn on Allow changes, and it never deletes anything. Reading a message leaves it unread.
4. Mailboxes that only allow a Microsoft or Google sign-in, with no app password, can't be reached this way.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `host` (Incoming mail server (IMAP)) | string | required | The address of your mail service's incoming (IMAP) server. Your mail provider's help pages give it, often as imap. followed by the provider's domain. |
| `username` (Email address or user name) | string | required | What you sign in to the mailbox with, usually the email address. |
| `password` (Password or app password) | string | required, secret | Many mail services ask for an app password for programs like incentru: make one in your account's security settings and paste it here. It stays on this computer. |
| `port` (Port) | integer | advanced | 993 when empty, or 143 with STARTTLS. Change it only if your provider says so. |
| `security` (Encryption) | select | advanced | How the connection is encrypted. Mail is never read over an unencrypted connection. |
| `folder` (Folder) | string | advanced | The folder incentru reads when you don't name one. INBOX when empty. |
| `allow_changes` (Let incentru mark messages read and move them) | boolean | advanced | Off: incentru only reads, and reading leaves messages unread. On: it may also mark messages read and move them to another folder. It never deletes mail. |
| `watch_for` (New mail to watch for) | text | advanced | Words in the sender or subject the New mail watch looks for, such as a supplier's name or Order form, one per line. When empty, it tells you of all new mail. |
| `no_headings` (Spreadsheets without column headings) | text | advanced | The files or sheets whose first row is already data, such as Names.csv, one per line, or * for all of them. incentru sees this by itself when the first row has an email address, a phone number or an account number. A list of names only must be named here, or your AI tool reads its first row. |

**Actions**

| Action | | What it does |
|---|---|---|
| `attachment_rows` (Read a spreadsheet attachment) | reads | Reads the rows of a CSV or Excel file attached to a message, such as a supplier's price list. |
| `count` (Count messages) | reads | Counts the messages in a folder that match: by sender, recipient, subject, dates or unread. |
| `find` (Find messages) | reads | Finds messages in a folder, newest first, with their date, sender, subject, size and number of attachments. Reads no message text. |
| `folders` (List folders) | reads | Lists the mailbox's folders with how many messages each holds and how many are unread. |
| `mark_read` (Mark messages read) | changes | Marks messages read. Works only when the connection allows changes. |
| `move` (Move messages) | changes | Moves messages to another folder. Works only when the connection allows changes and the server can move messages in one step. |
| `read` (Read a message) | reads | Reads one message's text, as plain text, and lists its attachments. The message stays unread. |
| `records` (Read form messages) | reads | Reads the messages that match and gives the "Name: value" lines of each, such as those a website's contact form sends. |
| `watch_new` (Watch: new mail) | reads | Finds the messages that arrived since the last check, from the senders or with the words the connection watches for. The first check only notes what is there. |

**Privacy defaults** on this connector's connections

- personal: `cc`, `from_email`, `from`, `to`
- identifier: `name`
- text: `subject`, `text`
- organisational: `amount`, `attachment`, `attachments`, `brand`, `category`, `color`, `colour`, `columns`, `cost`, `count`, `currency`, `date`, `discount`, `fields`, `first_check`, `folder`, `folders`, `found`, `id`, `in stock`, `items`, `messages`, `model`, `more`, `price`, `prices`, `product`, `qty`, `quantity`, `row`, `rows`, `says`, `sheet`, `size`, `sku`, `stock`, `tax`, `text_cut`, `total`, `type`, `unit price`, `unit`, `unread`, `values`, `vat`, `weight`
- `cc` hides behind a `email` placeholder
- `from` hides behind a `name` placeholder
- `from_email` hides behind a `email` placeholder
- `to` hides behind a `email` placeholder
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-people`

<a id="matrix"></a>

## Matrix

Send messages to Matrix rooms, find quiet rooms, invite or remove people, and add or deactivate users on a Synapse server.

Key `matrix`, declarative module, version 1.14.0, published by incentru. Capabilities: test.

**Setup**

1. Create a Matrix user for incentru. Make it a server administrator (Synapse) if it should manage users or add people to rooms.
2. Sign in as that user in a Matrix client such as Element, open Settings → Help & About, scroll to the bottom, expand Access Token and copy it. Do not sign out of that session afterwards.
3. Invite the user to the rooms it should send messages to or manage.
4. Paste the homeserver address, the token and the server name here.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Homeserver address) | url | required | The address of your Matrix homeserver, as clients connect to it. |
| `access_token` (Access token) | string | required, secret | The access token of the Matrix user incentru acts as. Keep it secret: it works like that user's password. |
| `server_name` (Server name) | string |  | The part after the colon in your Matrix IDs. It lets actions accept a short user name such as ada instead of @ada:example.org. |
| `announcement_channel` (Room for announcements) | string | advanced | The room the "Send an announcement" task posts in: its ID, such as !abc123:example.org, or its address, such as #general:example.org. Invite the incentru user to that room first. Leave it empty to leave Matrix out of announcements. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Verify the TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, when the server certificate is signed by a private authority. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_room` (Add a user to a room) | changes | Makes a user join a room without an invitation. Needs a server administrator. |
| `create_user` (Create a user) | changes | Creates a user. Refuses a Matrix ID or an email address that is taken. Needs a server administrator. |
| `deactivate_user` (Deactivate a user) | changes | Deactivates a user so that they can no longer sign in. Needs a server administrator. |
| `find_user_by_email` (Find a user by email) | reads | Finds the user an email address belongs to. Needs a server administrator. |
| `get_room` (Get a room) | reads | Reads one room: name, address, topic, number of members, and whether it is public and encrypted. Needs a server administrator. |
| `get_user` (Get a user) | reads | Reads a user's display name, status and email addresses from the homeserver. Needs a server administrator. |
| `invite_to_room` (Invite a user to a room) | changes | Invites a user to a room. Nothing changes if they are already in it. |
| `list_room_members` (List room members) | reads | Lists the users in a room. Needs a server administrator. |
| `list_rooms` (List rooms) | reads | Lists the rooms of the homeserver, a page at a time, with their name, address and number of members. Needs a server administrator. |
| `list_user_rooms` (List a user's rooms) | reads | Lists up to 500 rooms a user has joined, with their name, address and number of members, and whether the account incentru uses is in them, so it can invite others; those come first. Needs a server administrator. |
| `list_users` (List users) | reads | Lists the users of the homeserver, a page at a time. Needs a server administrator. |
| `quiet_rooms` (Find quiet rooms) | reads | Shows each room's last message time (joins don't count; none when nobody wrote or old messages were deleted), private chats too, longest silent first per page. An empty page may not be last. Needs a server admin. |
| `remove_from_room` (Remove a user from a room) | changes | Removes a user from a room. |
| `send_message` (Send a message) | changes | Sends a text message to a room. |
| `set_room_topic` (Change a room's topic) | changes | Changes the topic of a room, shown under its name; an empty one clears it. The account must be in the room and allowed to change it. |
| `update_user` (Change a user) | changes | Changes a user's display name, email address, password or administrator rights. What is not given stays as it is. Needs a server administrator. |

**Privacy defaults** on this connector's connections

- personal: `alias`, `display_name`, `emails`, `name`, `previous_display_name`, `previous_emails`
- identifier: `event_id`, `login`, `members`, `next_from`, `room_id`, `user_id`
- text: `error`, `topic`
- organisational: `added`, `admin`, `can_invite`, `changed`, `checked`, `created`, `deactivated`, `encrypted`, `failed`, `found`, `invited`, `last_message`, `last_seen`, `locked`, `member_count`, `more`, `previous_admin`, `public`, `removed`, `sent`, `updated`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-people`

<a id="mattermost"></a>

## Mattermost

Post messages in Mattermost, find, archive and describe channels, change who is in them, and manage user accounts.

Key `mattermost`, declarative module, version 1.16.1, published by incentru. Capabilities: test.

**Setup**

1. A Mattermost system administrator opens System Console → Integrations → Bot Accounts and turns on Enable Bot Account Creation.
2. Open the page with the link by the token field, click Add Bot Account, type incentru as the username and create it. Choose the role System Admin to manage users and to see private and archived channels. Otherwise keep Member, and add the bot to the teams and channels it should use; post:channels lets it post in every public channel.
3. Copy the token Mattermost shows when the bot is made: it is shown only once.
4. To use a user's account instead of a bot, an administrator first turns on personal access tokens in System Console → Integrations → Integration Management, and allows them for that user in System Console → User Management → Users → Manage Roles.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address you open Mattermost at in your browser, without anything after the host name. |
| `access_token` (Personal access token) | string | required, secret | The token of a bot account, or of a user. incentru acts as that account, with its rights. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Check the TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | The PEM certificate of the authority that signed the server certificate, when it is not a public one. |
| `announcement_channel` (Channel for announcements) | string | advanced | The id of the channel that Send an announcement posts to. Open the channel, click its name at the top, choose View Info and copy the ID. Leave it empty to keep Mattermost out of announcements. |

**Actions**

| Action | | What it does |
|---|---|---|
| `activate_user` (Activate a user) | changes | Lets a deactivated user sign in again. |
| `add_to_channel` (Add a user to a channel) | changes | Makes a user a member of a channel. |
| `add_to_team` (Add a user to a team) | changes | Makes a user a member of a team. Nothing changes if they are already in it. |
| `archive_channel` (Archive a channel) | changes | Archives a channel: it leaves the channel list and nobody can post in it. Its messages are kept, and it can be restored. |
| `create_user` (Create a user) | changes | Creates a user account. |
| `deactivate_user` (Deactivate a user) | changes | Deactivates a user so they cannot sign in. Their posts stay. |
| `find_user_by_email` (Find a user by email) | reads | Finds the user with the email address given. |
| `find_user_by_username` (Find a user by username) | reads | Finds the user with the username given, deactivated ones included. |
| `get_channel` (Get a channel) | reads | Reads one channel: its name, header and purpose, whether it is archived, and when something was last posted in it. |
| `list_all_channels` (List all channels) | reads | Lists every channel on the server, public and private, archived ones too, a page at a time. Needs a system administrator's account. |
| `list_channel_members` (List a channel's members) | reads | Lists the people and bots in a channel, 200 a page, with who administers it and whose account is deactivated. |
| `list_channels` (List channels) | reads | Lists a team's public channels, or its archived ones, a page at a time. |
| `list_team_channels` (List channels of every team) | reads | Lists the public channels of every team the account belongs to, all pages. |
| `list_user_memberships` (List a user's teams) | reads | Lists the teams a user is in and the public and private channels they are in there, without direct messages. can_add is false where the members come from a synced group, and for the channels every new member of a team joins by themselves. |
| `list_users` (List users) | reads | Lists the users on the server, a page at a time. |
| `post_message` (Post a message) | changes | Posts a message to a channel, or as a reply in a thread. |
| `quiet_channels` (Find quiet channels) | reads | Lists public, unarchived channels with no post since a day (UTC), longest silent first, at most 500. Join notices count as posts; unused channels are marked. |
| `remove_from_channel` (Remove a user from a channel) | changes | Removes a user from a channel. |
| `remove_from_team` (Remove a user from a team) | changes | Takes a user out of a team and its channels. Nothing changes if they are not in it. |
| `restore_channel` (Restore an archived channel) | changes | Brings an archived channel back with its messages and members. Needs the right to manage the team; listing archived channels shows which can be. |
| `set_channel_topic` (Change a channel's header or purpose) | changes | Changes the header of a channel, the line shown at its top, its purpose, or both. What is left empty stays as it is. |

**Privacy defaults** on this connector's connections

- personal: `display_name`, `email`, `first_name`, `last_name`, `name`
- identifier: `channel_id`, `id`, `post_id`, `team_id`, `user_id`, `username`
- text: `header`, `purpose`
- organisational: `active`, `added`, `archived`, `can_add`, `changed`, `channel_admin`, `checked`, `create_at`, `deactivated`, `delete_at`, `found`, `last_activity`, `more`, `never_used`, `next_page`, `posted`, `private`, `removed`, `roles`, `team`, `two_step`, `type`, `update_at`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-people`

<a id="microsoft_teams"></a>

## Microsoft Teams

Post messages to a Microsoft Teams channel.

Key `microsoft_teams`, declarative module, version 1.6.0, published by incentru. Capabilities: none.

**Setup**

1. In Teams, open the Workflows app.
2. Choose the template Send webhook alerts to a channel.
3. Choose the team and channel that should receive the messages and click Save.
4. Copy the webhook address shown on the workflow's page and paste it here.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `webhook_url` (Workflow address) | url | required | The address of a Teams workflow that posts to one channel when it receives a webhook request. Anyone who has it can post to that channel, so keep it private. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `send_message` (Send a message) | changes | Posts a card with an optional title and an optional link button to the channel. |

**Privacy defaults** on this connector's connections

- organisational: `sent`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-people`

<a id="nextcloud"></a>

## Nextcloud

Manage Nextcloud accounts, groups, apps and your shares, and check the server, storage per person and folder sizes.

Key `nextcloud`, declarative module, version 1.18.0, published by incentru. Capabilities: test.

**Setup**

1. To read, check and share files: sign in to Nextcloud with the button and approve incentru.
2. To also change people, groups and apps: make a Nextcloud account for incentru with a long password and without two-factor sign-in, then type its username and password. Nextcloud doesn't let an app password make these changes.
3. The account must be in the admin group. A subadmin can manage only the people of its own groups.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address you open Nextcloud at in your browser, without anything after the host name. |
| `username` (Username) | string |  | The username of an administrator account, or of a subadmin for the groups it manages. incentru acts as this account. |
| `password` (Password) | string | secret | The account's own password lets incentru do everything the account may do, but Nextcloud refuses it when two-factor sign-in is on. An app password works with two-factor sign-in too, and can read everything and share files, but Nextcloud doesn't let it change people, groups or apps. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Verify TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, for a server whose certificate a private authority signed. Empty uses the system authorities. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_group` (Add a person to a group) | changes | Adds an account to a group. |
| `create_group` (Create a group) | changes | Creates a group. |
| `create_share_link` (Make a public link) | changes | Makes a read-only public link to a file or folder of the connection's account, optionally with a password and a last day. Anyone with the link can open it. |
| `create_user` (Create a person) | changes | Creates an account. Give a password, or an email address for Nextcloud to send a link to set one. |
| `delete_user` (Delete a person) | changes | Deletes an account and its files. |
| `disable_app` (Turn an app off) | changes | Turns an app off for everyone; its data and settings stay. |
| `disable_user` (Disable a person) | changes | Disables an account so the person cannot sign in. Their files are kept. |
| `enable_app` (Turn an app on) | changes | Turns an installed app on for everyone. An app that is not installed is downloaded from the Nextcloud app store first. |
| `enable_user` (Enable a person) | changes | Enables a disabled account. |
| `find_users` (Find people) | reads | Lists the accounts matching a search text, a page at a time. |
| `get_app` (See if an app is on) | reads | Says whether an app is installed and on, and for which groups when it is not on for everyone. |
| `get_group_member` (See if someone is in a group) | reads | Says whether a person is in a group, with their name. |
| `get_share` (Read a share) | reads | Gives one share of the connection's account. |
| `get_user` (Get a person) | reads | Reads one person's account: name, email, state, groups and last login. |
| `list_apps` (List apps) | reads | Lists installed apps and whether each is on. Nextcloud's API cannot update apps: "Check the server" shows which have updates; an administrator installs them. |
| `list_changeable_groups` (See which groups can be changed) | reads | Lists every group and says whether people can be added to it and taken out. A group that comes from a directory, such as LDAP, is changed only there. |
| `list_folder` (List a folder) | reads | Lists the files and folders in a folder of the connection's account, with their sizes (a folder's size includes everything in it). |
| `list_group_members` (List the members of a group) | reads | Lists the account ids in a group. |
| `list_groups` (List groups) | reads | Lists the groups matching a search text, a page at a time. |
| `list_shares` (List my shares) | reads | Lists what the connection's account shares, or what is shared with it. Nextcloud shows nobody else's shares, even to an admin; "Check the server" counts them. |
| `quota_usage` (Check storage per person) | reads | Gives each person's storage use and quota, if any, largest first. Looks at the first accounts in Nextcloud's order (200 by default) and says if there are more. |
| `remove_from_group` (Remove a person from a group) | changes | Removes an account from a group. |
| `remove_share` (Stop sharing) | changes | Removes a share: the people or the link lose access. The file or folder itself stays. |
| `restore_app` (Set an app on or off) | changes | Turns an installed app on for everyone, or off. Nextcloud lets no program limit an app to groups. |
| `server_status` (Check the server) | reads | Gives version and available update, free disk space, accounts and activity, files and shares (public links included), and app updates. Needs the Monitoring app. |
| `set_share_expiry` (Change when a share ends) | changes | Sets or removes the last day a share works. Nextcloud's sharing settings may require a last day for public links. |
| `update_user` (Change a person) | changes | Changes an account's display name, email address or storage quota. |

**Privacy defaults** on this connector's connections

- personal: `display_name`, `email`, `last_login`, `shared_with_name`
- identifier: `group_id`, `groups`, `link`, `members`, `owner`, `share_id`, `shared_with`, `user_id`
- text: `name`, `path`
- organisational: `accounts`, `active_last_day`, `active_last_month`, `added`, `app`, `apps_installed`, `apps_with_updates`, `apps`, `can_add`, `can_edit`, `can_remove`, `changed`, `content_type`, `count`, `created`, `database`, `deleted`, `disabled_accounts`, `disabled_count`, `enabled_count`, `enabled`, `entries`, `expires`, `files`, `folder_size_mb`, `found`, `free_space_gb`, `installed`, `is_folder`, `item_type`, `kind`, `known`, `link_protected`, `member`, `modified`, `more`, `next_offset`, `only_groups`, `people`, `percent`, `php_version`, `previous_groups`, `previous_state`, `public_links`, `quota_gb`, `removed`, `shares`, `size_mb`, `state`, `unprotected_public_links`, `update_available`, `updated`, `used_gb`, `version`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-people`

<a id="noop"></a>

## No-op

A step that does nothing and reports success, to stand in for a real one while you try out a flow.

Key `noop`, builtin module, version 1.0.0, published by incentru. Capabilities: none.

**Setup**

1. Nothing to set up: the connector has no connection settings and reaches no other system.

**Actions**

| Action | | What it does |
|---|---|---|
| `noop` (Do nothing) | reads | Changes nothing anywhere and answers ok. |

<a id="ntfy"></a>

## ntfy

Send push notifications to phones and computers through ntfy.

Key `ntfy`, declarative module, version 1.5.0, published by incentru. Capabilities: test.

**Setup**

1. Open topics need no sign-in: leave the token, username and password empty.
2. For a protected topic, use a ntfy user for incentru. On your own server, an administrator adds users with the ntfy user command.
3. Give that user write-only access to the topics incentru should publish to.
4. Sign in to the ntfy web app as that user, open Account, and under Access tokens click Create access token. Copy it, because ntfy shows it only once.
5. Paste the token here, or enter the username and password instead. Leave the server address as it is for ntfy.sh.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url |  | The address of your ntfy server. Leave as it is to use the public ntfy.sh; only change it for your own server. |
| `token` (Access token) | string | secret | A token of the ntfy user to publish as. Use it, or a username and password, when the topic is protected. Leave empty for open topics. |
| `username` (Username) | string |  | The ntfy user to publish as, with the password. Leave both empty for open topics or when you use a token. |
| `password` (Password) | string | secret | The password of that ntfy user. |
| `announcement_channel` (Topic for announcements) | string | advanced | The topic the "Send an announcement" task publishes to: just its name, such as announcements. Leave it empty to leave ntfy out of announcements. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Check the TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate of the authority that signed the server certificate, when it is not a public one. |

**Actions**

| Action | | What it does |
|---|---|---|
| `send_notification` (Send a notification) | changes | Publishes a notification to a topic, with an optional title, priority, tags and link. |

**Privacy defaults** on this connector's connections

- identifier: `message_id`, `topic`
- organisational: `sent`
- recommended preset for new connections: `hide-personal`

<a id="okta"></a>

## Okta

Manage Okta people, groups and app access, reset passwords, sign people out and read failed sign-ins.

Key `okta`, declarative module, version 1.21.0, published by incentru. Capabilities: test, discover, search.

**Setup**

1. Sign in to the Okta Admin Console as an administrator made for incentru, with only the roles it needs. The token can do everything that administrator can: managing people and groups needs a role for that, failed sign-ins one that can read the System Log, and app access one that can manage apps.
2. Open Security → API → Tokens, click Create token, type incentru as the name and copy the token: Okta shows it only once.
3. Leave the Client ID and Client secret empty. Okta gives its own API scopes only to apps that sign in with a key pair, and refuses a client secret.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `org_url` (Okta address) | url | required | The address of your Okta organisation, such as https://example.okta.com. Use the address without -admin in it. |
| `api_token` (API token) | string | secret | A token made in the Okta Admin Console. It acts with the rights of the administrator who made it. |
| `client_id` (Client ID) | string |  | The client ID of an API Services app, used with the client secret when there is no API token. Okta refuses a client secret for its own API scopes, so use an API token. |
| `client_secret` (Client secret) | string | secret | The client secret of the same app. |
| `scopes` (Scopes) | string | advanced | The permissions requested for the app, separated by spaces. Leave as it is unless you granted the app different Okta API scopes. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `activate_user` (Activate a user) | changes | Activates a user without sending an email. |
| `app_users` (List who has an app) | reads | Lists the people who have access to an app, and whether each has it directly or through a group. Needs okta.apps.read. |
| `assign_to_app` (Give someone an app) | changes | Gives a person direct access to an app. Nothing changes when they already have it, directly or through a group. Needs okta.apps.manage. |
| `create_user` (Create a user) | changes | Creates a user, optionally with a password, and activates it unless told not to. |
| `deactivate_user` (Deactivate a user) | changes | Deactivates a user without sending an email. |
| `delete_user` (Delete a user) | changes | Deactivates a user if needed and deletes it permanently. |
| `failed_sign_ins` (List failed sign-ins) | reads | Lists failed sign-ins (wrong password or MFA), newest first, from Okta's 90-day log. Dates are UTC. Needs okta.logs.read. |
| `get_app` (Get an app) | reads | Reads an app and, given a person, whether they have access to it, directly or through a group. Needs okta.apps.read. |
| `get_group` (Get a group) | reads | Reads one group's full Okta record. |
| `get_group_member` (See if someone is in a group) | reads | Says whether a user is in a group, with the names of both. |
| `get_user` (Get a user) | reads | Reads one user's full Okta record. |
| `group_add_member` (Add a group member) | changes | Adds a user to a group. Does nothing when the user already is a member. |
| `group_remove_member` (Remove a group member) | changes | Removes a user from a group; it is not an error when the user is not a member. If a group rule added them, the rule leaves them out from then on. |
| `list_apps` (List apps) | reads | Lists the apps in Okta, active and inactive, optionally only those whose name starts with a text. Needs okta.apps.read. |
| `list_group_members` (List the members of a group) | reads | Lists the people in one Okta group. Returns a page and a cursor for the next one. |
| `list_groups` (List groups) | reads | Lists Okta groups, optionally matching a search text. Returns a page and a cursor for the next one. |
| `list_user_groups` (List a user's groups) | reads | Lists the groups a user is in. can_add is false for groups Okta or an app fills. admin says that the group holds administrator roles; it is empty for groups Okta or an app fills, which are not looked up. It needs the scope okta.roles.read, or a token of an administrator who can see roles. |
| `list_users` (List users) | reads | Lists users, found by search text or an Okta filter, optionally with their groups. Returns the users and a cursor to continue from. |
| `person_apps` (List a person's apps) | reads | Lists the apps on a person's Okta dashboard, including those given through a group. Apps hidden from the dashboard are not listed. |
| `remove_from_app` (Take away someone's app) | changes | Removes direct access to an app and deletes the person's profile in it for good (with provisioning, maybe the account too). Needs okta.apps.manage. |
| `restore_user_status` (Bring back a deactivated user) | changes | Activates a deactivated user without sending an email, and suspends them again if they were suspended before. Without a password, Okta may leave them waiting for activation; the answer gives the status they ended with. |
| `set_password` (Set a password) | changes | Sets a new password for a user. |
| `sign_out_everywhere` (Sign someone out everywhere) | changes | Ends all of a person's sessions, revokes their tokens and forgets devices, so MFA is asked again. Apps checking tokens themselves accept them until expiry. |
| `suspend_user` (Suspend a user) | changes | Suspends a user, who then cannot sign in until unsuspended. |
| `unsuspend_user` (Unsuspend a user) | changes | Lets a suspended user sign in again. |
| `update_user` (Update a user) | changes | Changes profile attributes of a user. |

**Privacy defaults** on this connector's connections

- personal: `city`, `country`, `email`, `firstname`, `ip`, `lastlogin`, `lastname`, `name`, `user`, `users`
- identifier: `app_id`, `group_id`, `id`, `login`, `next_after`, `user_id`, `username`
- text: `client`, `group`, `groups`, `reason`
- organisational: `activated`, `admin`, `by_rule`, `can_add`, `changed`, `created`, `deactivated`, `deleted`, `how`, `integration`, `kind`, `label`, `member`, `must_change`, `previous_status`, `sign_on`, `signed_out`, `status`, `suspended`, `time`
- recommended preset for new connections: `hide-people`

<a id="pagerduty"></a>

## PagerDuty

Raise PagerDuty alerts, then acknowledge or resolve them, see incidents and who is on call, and put services into maintenance.

Key `pagerduty`, declarative module, version 1.13.0, published by incentru. Capabilities: test.

**Setup**

1. Sign in to PagerDuty and open Services → Service Directory.
2. Open the service that should receive the alerts, or create one.
3. On its Integrations tab click Add another integration, choose Events API V2 and click Add.
4. Click the new integration, copy its Integration Key and paste it here.
5. To read incidents, on-call and services or to start and end maintenance windows, also create an API access key under Integrations → Developer Tools → API Access Keys (read-only is enough for reading) and give the email address of a PagerDuty user.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `routing_key` (Integration key) | string | secret | The key of an Events API V2 integration on one PagerDuty service. It lets incentru send alerts to that service only. |
| `base_url` (Events address) | url | advanced | Only when PagerDuty gives your account another events address. Leave as it is otherwise. |
| `api_token` (API access key) | string | secret | Only to read incidents, on-call and services and to start or end maintenance windows. A read-only key is enough for reading. |
| `from_email` (Your email address in PagerDuty) | string |  | The email address of a PagerDuty user. PagerDuty records that user as the one who started a maintenance window. |
| `api_url` (API address) | url | advanced | Use https://api.eu.pagerduty.com for an account in the EU service region. Leave as it is otherwise. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `acknowledge_alert` (Acknowledge an alert) | changes | Marks an open alert as being worked on. |
| `end_maintenance_window` (End a maintenance window) | changes | Ends a running maintenance window or deletes a future one; its services page people again at once. A window already over cannot be ended. |
| `get_maintenance_window` (Get a maintenance window) | reads | Reads one maintenance window: its services, when it starts and ends, and its description. |
| `list_incidents` (List incidents) | reads | Lists incidents, newest first, 100 a page; by default triggered or acknowledged, of any age. Filters by creation day (2026-12-01) or time with zone. |
| `list_maintenance_windows` (List maintenance windows) | reads | Lists maintenance windows, open ones (ongoing or to come) by default, 100 a page. While one is on, its services create no incidents. |
| `list_services` (List services) | reads | Lists services with ID and status (active, warning, critical, maintenance or disabled), 100 a page, optionally filtered by name. |
| `resolve_alert` (Resolve an alert) | changes | Closes an alert. |
| `start_maintenance_window` (Start a maintenance window) | changes | Stops incidents and paging for services, for some hours or until a time, from now or a set start. Needs a PagerDuty user's email set up. |
| `trigger_alert` (Trigger an alert) | changes | Opens an alert, or adds to the open one with the same alert key, on the service of the integration. |
| `who_is_on_call` (Show who is on call) | reads | Shows who is on call now per escalation policy and level, with schedule (empty if direct) and shift end (empty if none). 100 a page. |

**Privacy defaults** on this connector's connections

- personal: `assigned_to`, `created_by`, `email`, `person`
- identifier: `dedup_key`, `incident_id`, `number`, `policy_id`, `service_id`, `service_ids`, `url`, `user_id`, `window_id`
- text: `description`, `title`
- organisational: `acknowledged`, `count`, `created`, `end`, `ended`, `escalation_policy`, `level`, `next_offset`, `policy`, `priority`, `resolved`, `schedule`, `service`, `services`, `start`, `status`, `triggered`, `urgency`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-personal`

<a id="redmine"></a>

## Redmine

Create and update Redmine issues, one or many at a time, plan them in versions, manage users and who is in each project, and list projects.

Key `redmine`, declarative module, version 1.13.0, published by incentru. Capabilities: test.

**Setup**

1. As a Redmine administrator, open Administration → Settings → API, tick Enable REST web service and click Save.
2. Under Administration → Users, make a user for incentru: an administrator to manage users and groups, otherwise a member of the projects it works in. Its role needs the permission Manage versions to create and change versions.
3. Sign in as that user and open My account with the link by the key field. Under API access key, click Show and copy the key.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address of your Redmine server, without a path after the host name. |
| `api_key` (API access key) | string | required, secret | The key Redmine gives each user for programs that act as that user. incentru uses it to work with Redmine as that user. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Verify the TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, when the server certificate is signed by a private authority. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_project_member` (Add a project member) | changes | Adds a user to a project with one or more roles. Nothing changes if they already are a member. |
| `add_to_group` (Add a user to a group) | changes | Adds a user to a group. Nothing changes if they are already in it. Needs an administrator. |
| `count_issues` (Count issues) | reads | Counts issues, in all projects or one: created between two days, closed between them and still closed, open now and overdue. |
| `create_issue` (Create an issue) | changes | Creates an issue in a project, with an optional tracker, priority and assignee. |
| `create_user` (Create a user) | changes | Creates a Redmine user. A password is generated unless one is given. |
| `create_version` (Create a version) | changes | Creates a version (milestone) in a project, which its issues can then be planned for. |
| `delete_user` (Delete a user) | changes | Deletes a user. Their issues, comments and time stay, and Redmine shows them as made by Anonymous. Needs an administrator. |
| `find_user` (Find a user) | reads | Finds the user whose login or email is the one given. |
| `get_group_member` (See if someone is in a group) | reads | Says whether a person is in a group, with the names of both. Needs an administrator. |
| `get_issue` (Get an issue) | reads | Reads one issue: title, text, status, tracker, priority, author and assignee. |
| `get_user` (Get a user) | reads | Reads one user account by its id: the name, login, email address and whether it is locked. Needs an administrator's API key. |
| `get_version` (Get a version) | reads | Reads one version (milestone): its name, project, status and due date. |
| `list_group_members` (List a group's members) | reads | Lists the people in a group. Needs an administrator. |
| `list_groups` (List groups) | reads | Lists the groups people can be in. Redmine's own groups for everyone who is signed in or not signed in are left out. Needs an administrator. |
| `list_issues` (List issues) | reads | Lists open and closed issues the key can see, a page at a time, filtered by project, assignee, version, status, due date, age or time untouched. |
| `list_projects` (List projects) | reads | Lists the projects, a page at a time. |
| `list_users` (List users) | reads | Lists the user accounts, active, registered and locked, a page at a time. Needs an administrator's API key. |
| `list_versions` (List a project's versions) | reads | Lists the versions (milestones) a project's issues can be planned for, with status and due date, including ones shared by other projects. |
| `lock_user` (Lock a user) | changes | Locks a user so that they can no longer sign in. |
| `remove_from_group` (Remove a user from a group) | changes | Removes a user from a group. Nothing changes if they are not in it. Needs an administrator. |
| `remove_project_member` (Remove a project member) | changes | Removes a user from a project. Nothing changes if they are not a member. |
| `set_user_status` (Set an account's status) | changes | Makes an account active, locked, or waiting for an administrator's approval. Only an active account can sign in. |
| `unlock_user` (Unlock a user) | changes | Unlocks a locked user so that they can sign in again. |
| `update_issue` (Update an issue) | changes | Adds a note to an issue, or changes its status, priority or assignee. |
| `update_issues` (Update several issues) | changes | Changes up to 100 issues: assignee, status, project, version or a note. Those that did not take every change are listed under failed; notes are not checked. |
| `update_version` (Update a version) | changes | Renames a version or changes its description, due date or status. Closing it does not close its issues; "List issues" can show them by version. |
| `user_access` (See a user's access) | reads | Lists the groups a user is in and the projects they are a member of themselves, with their roles there. Roles that come from a group are left out. Needs an administrator. |

**Privacy defaults** on this connector's connections

- personal: `assigned_to`, `author`, `email`, `first_name`, `firstname`, `last_name`, `lastname`, `mail`, `name`, `person`
- identifier: `assigned_to_id`, `group_id`, `id`, `identifier`, `issue_id`, `login`, `next_offset`, `project`, `user_id`, `version_id`
- text: `description`, `error`, `subject`
- organisational: `added`, `admin`, `changed`, `closed`, `count`, `created_on`, `created`, `deleted`, `done_ratio`, `due_date`, `failed`, `found`, `group`, `groups`, `is_public`, `last_active`, `locked`, `member`, `more`, `must_change`, `open_now`, `opened`, `overdue`, `previous_status`, `priority`, `projects`, `removed`, `role`, `roles`, `sharing`, `status`, `tracker`, `two_step`, `updated_on`, `updated`, `version`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-personal`

<a id="scim"></a>

## SCIM

Find, add, turn on and off, and remove users, and manage group members, in any system with a SCIM 2.0 API.

Key `scim`, declarative module, version 1.0.0, published by incentru. Capabilities: test, classify.

**Setup**

1. In the system that offers SCIM, enable SCIM provisioning and create a bearer token for it.
2. Use a token that can read, create and change users and groups, and delete users if you use delete_user.
3. Give the SCIM address and the token in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (SCIM address) | url | required | The address of the SCIM API, as the system gives it, usually ending in /scim/v2. |
| `token` (Bearer token) | string | required, secret | The token the system issues for SCIM provisioning, often under its provisioning or API settings. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Verify the TLS certificate) | boolean | advanced | Turn off only for a test system with a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, for a system whose certificate is signed by a private authority. |

**Actions**

| Action | | What it does |
|---|---|---|
| `activate_user` (Activate a user) | changes | Marks a user active again. |
| `add_to_group` (Add to a group) | changes | Adds a user to a group. Nothing changes when they are already a member. |
| `create_user` (Create a user) | changes | Creates a user, active unless told otherwise. |
| `deactivate_user` (Deactivate a user) | changes | Marks a user inactive, so the user can no longer sign in. |
| `delete_user` (Delete a user) | changes | Deletes a user; it is not an error when the user does not exist. |
| `find_group` (Find a group) | reads | Finds one group by its exact name. |
| `find_user` (Find a user) | reads | Finds one user by user name or by email address. |
| `get_group` (Get a group) | reads | Reads one group by id, with the ids of its members; found is false when there is no such group. |
| `get_user` (Get a user) | reads | Reads one user by id; found is false when there is no such user. |
| `list_groups` (List groups) | reads | Lists the groups, a page at a time, with the ids of their members. |
| `list_users` (List users) | reads | Lists the users, a page at a time, with their email addresses, groups and roles. |
| `put_back_details` (Put back office details) | changes | Sets office details to exactly the values given, where an empty text clears the detail. Undo uses it. |
| `remove_from_group` (Remove from a group) | changes | Removes a user from a group. Nothing changes when they are not a member. |
| `update_details` (Change office details) | changes | Changes the job title or department of a person. Only what is given is changed; empty lists the details to clear. |

**Privacy defaults** on this connector's connections

- personal: `display_name`, `email`, `emails`, `family_name`, `given_name`, `name`, `title`
- identifier: `external_id`, `group_id`, `members`, `user_id`, `user_name`
- organisational: `added`, `changed`, `deleted`, `department`, `fields`, `found`, `groups`, `next_start_index`, `removed`, `roles`, `total`, `updated_at`
- recommended preset for new connections: `hide-people`

<a id="secret"></a>

## Password generator

Your AI can make a new random password on this computer without ever seeing it.

Key `secret`, builtin module, version 1.0.0, published by incentru. Capabilities: none.

**Setup**

1. Nothing to set up: the connector has no connection settings and reaches no other system.
2. The machine needs an organisation key, so that the password can be sealed.

**Actions**

| Action | | What it does |
|---|---|---|
| `generate` (Generate a password) | changes | Creates a random password and seals it. The answer holds a reference that a later step can open where the password is used, never the password itself. |

**Privacy defaults** on this connector's connections

- credential: `secret_ref`
- organisational: `length`

<a id="servicenow"></a>

## ServiceNow

Open and update ServiceNow incidents, update records in bulk, see breached SLAs and survey answers, query any table and manage users.

Key `servicenow`, declarative module, version 1.17.1, published by incentru. Capabilities: test.

**Setup**

1. Sign in to ServiceNow as an administrator.
2. Open All → User Administration → Users and click New. Make a user for incentru with a user name and a password, and click Submit.
3. Give that user the roles it needs: access to read the tables you query (the test reads the User table), itil to create and update incidents, and user_admin to change users if you use the user actions. To give someone the groups of a colleague, it also has to read the tables sys_group_has_role and sys_user_role_contains, which say which groups give administrator rights.
4. Paste your instance address, the user name and the password here.
5. To sign in with OAuth instead, open All → System OAuth → Application Registry, click New, choose Create an OAuth API endpoint for external clients, give it a name and click Submit. Paste its client ID and client secret here as well.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Instance address) | url | required | The address of your ServiceNow instance, as you open it in a browser. |
| `username` (User name) | string |  | The user name of the account incentru signs in as. Use a separate account made for this, not a person's own. |
| `password` (Password) | string | secret | The password of that account. Leave empty if you sign in with OAuth. |
| `client_id` (OAuth client ID) | string |  | Only to sign in with OAuth: the client ID of the OAuth application you registered in your instance. |
| `client_secret` (OAuth client secret) | string | secret | The client secret of the same OAuth application. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_group` (Add a user to a group) | changes | Adds a user to a group. Nothing changes if they are already in it. |
| `breached_slas` (List breached SLAs) | reads | Lists breached SLAs still running, oldest deadline first, with record, assignee, deadline (UTC) and percent of SLA time used (over 100). |
| `create_incident` (Create an incident) | changes | Opens a new incident. |
| `create_user` (Create a user) | changes | Creates an active user account. |
| `deactivate_user` (Deactivate a user) | changes | Deactivates a user account and locks it out. An account that is already deactivated is left as it is. |
| `find_user` (Find a user) | reads | Finds a user by user name or email address. |
| `get_group_member` (See if someone is in a group) | reads | Says whether a user is in a group, with the names of both. |
| `get_record` (Get a record) | reads | Reads one record of any table by its record ID, with reference fields shown as readable values. |
| `list_groups` (List groups) | reads | Lists the active groups, a page at a time. It can also say who is in each group and whether the group gives administrator rights. |
| `list_user_groups` (List a user's groups) | reads | Lists the active groups a user is in, and whether each gives administrator rights: by its name, or because it, or a group above it, has a role with admin in its name or a role that contains one. |
| `query_table` (Query a table) | reads | Lists records of any table that match an encoded query, a page at a time, with values as people see them, or as stored. |
| `reactivate_user` (Reactivate a user) | changes | Turns a deactivated account back on and unlocks it, unless you choose to keep it locked out. An account already active is left as it is. |
| `remove_from_group` (Remove a user from a group) | changes | Removes a user from a group. Nothing changes if they are not in it. |
| `survey_results` (List survey answers) | reads | Lists survey answers, such as customer satisfaction, newest first: the question, the answer and the record the survey was about. |
| `ticket_counts` (Count tickets) | reads | Counts the records of a table, incidents by default, opened in a period and resolved in the period, and the records still active now. |
| `update_incident` (Update an incident) | changes | Changes the state of an incident, adds a work note or a comment, or assigns it. |
| `update_records` (Update several records) | changes | Updates up to 100 records of one table, by display names. Priority may follow impact and urgency, resolving may need close notes; check the results. |

**Privacy defaults** on this connector's connections

- personal: `assigned_to`, `email`, `first_name`, `last_name`, `name`, `record`, `records`, `title`
- identifier: `about`, `group_id`, `id`, `login`, `next_offset`, `number`, `sys_id`, `user_name`, `user`
- text: `answer`, `close_notes`, `comments`, `description`, `error`, `short_description`, `work_notes`
- organisational: `active`, `added`, `admin`, `answers`, `assignment_group`, `changed`, `count`, `deadline`, `elapsed_percent`, `failed`, `found`, `group`, `member`, `members_cut`, `more`, `opened`, `priority`, `question`, `removed`, `sla`, `slas`, `solved`, `state`, `survey`, `synced`, `table`, `taken`, `updated`, `value`, `waiting`, `was_locked_out`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-people`
- recommended for text fields: summary (Anyone can raise a ticket and tickets often name other people, so your AI gets a short summary written by a model you run, not the text.)

<a id="slack"></a>

## Slack

Send and schedule Slack messages, find people by email, and create, archive and describe channels and change who is in them.

Key `slack`, declarative module, version 1.14.0, published by incentru. Capabilities: test.

**Setup**

1. Open the page with the link by the token field and sign in to Slack. An app called incentru, with every permission it needs, is filled in: choose your workspace, click Next, then Create.
2. Click Install to Workspace and allow it. In some workspaces an administrator has to approve this first.
3. Open OAuth & Permissions and copy the Bot User OAuth Token.
4. What the permissions are for: chat:write sends and schedules messages; users:read and users:read.email find and list people; channels:read lists channels, channels:history finds quiet ones, and channels:manage creates, archives and describes channels and changes their members. groups:read, groups:history and groups:write do the same for private channels.
5. In Slack, invite the bot to the channels it should post in or manage.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `bot_token` (Bot User OAuth Token) | string | required, secret | The token Slack gives your app's bot when you install the app. It starts with xoxb-. |
| `announcement_channel` (Channel for announcements) | string | advanced | The channel the "Send an announcement" task posts in: its name, such as general, or its ID, such as C0123456789. Invite the bot to that channel first. Leave it empty to leave Slack out of announcements. |
| `base_url` (API address) | url | advanced | Only when Slack gives your workspace another address for its API. Leave as it is otherwise. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `archive_channel` (Archive a channel) | changes | Archives a channel: nobody can post in it, and its messages stay readable. incentru cannot undo this: only a person can unarchive it, in Slack. |
| `create_channel` (Create a channel) | changes | Creates a public or private channel. |
| `delete_scheduled_message` (Cancel a scheduled message) | changes | Deletes a message this app scheduled, so it is not sent. Slack refuses when it was already sent or goes out within a minute. |
| `find_user_by_email` (Find a user by email) | reads | Finds the workspace member with an email address. |
| `get_channel` (Get a channel) | reads | Reads one channel: its name, topic and description, whether it is private or archived, how many members it has and whether the bot is in it. |
| `invite_to_channel` (Invite to a channel) | changes | Adds a user to a channel. |
| `list_channel_members` (List a channel's members) | reads | Lists the people and bots in a channel, 100 a page. Without the users:read scope it gives only IDs and marks the list incomplete. |
| `list_channels` (List channels) | reads | Lists channels of the workspace, a page at a time. |
| `list_person_channels` (List a person's channels) | reads | Lists the channels a person and the bot are both in, up to 200, without the general channel: the ones the bot can add someone to or take someone out of. |
| `list_scheduled_messages` (List scheduled messages) | reads | Lists messages this app scheduled that are not sent yet, a page at a time. Not those people scheduled in Slack themselves. |
| `list_users` (List people) | reads | Lists the workspace's people, a page at a time. Needs the users:read scope; email addresses come only with users:read.email. |
| `quiet_channels` (Find quiet channels) | reads | Shows when someone last wrote in each channel the bot is in (invite it to others first), longest silent first, 50 a page. Thread replies and join notices do not count. No last message means only notices, or none; a new channel can look quiet. |
| `remove_from_channel` (Remove from a channel) | changes | Removes a user from a channel. |
| `schedule_message` (Schedule a message) | changes | Schedules a message or thread reply, up to 120 days ahead. People do not see it until it is sent, and you can cancel it until then. |
| `send_message` (Send a message) | changes | Posts a message to a channel, or as a reply in a thread. |
| `set_channel_topic` (Change a channel's topic or description) | changes | Changes the topic of a channel, its description, or both. What is left empty stays as it is. The bot must be in the channel. |

**Privacy defaults** on this connector's connections

- credential: `next_cursor`
- personal: `email`, `name`, `real_name`
- identifier: `channel_id`, `channel`, `id`, `scheduled_message_id`, `ts`, `user_id`
- text: `description`, `error`, `text`, `topic`
- organisational: `archived`, `changed`, `checked`, `count`, `created`, `deleted`, `description_changed`, `failed`, `found`, `has_2fa`, `incomplete`, `is_admin`, `is_archived`, `is_bot`, `is_member`, `is_owner`, `is_private`, `last_activity`, `last_message`, `more`, `num_members`, `private_hidden`, `scheduled`, `send_at`, `sent`, `topic_changed`, `updated`
- holds text people outside an AI session can write
- recommended preset for new connections: `hide-people`

<a id="smtp"></a>

## SMTP mail

Send email through your mail server, from the address you choose.

Key `smtp`, builtin module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. Ask your email provider or IT administrator for the mail server address and port.
2. Create a mailbox or sending account for incentru, allowed to send only, and note the sender address it should use.
3. Enter the server address, the sender address and, if the server asks for a sign-in, the user name and password here.
4. Keep the connection protection on STARTTLS or TLS whenever a sign-in is used.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `host` (Mail server address) | string | required | The address of the server that sends your mail, for example smtp.example.org (an SMTP server). Your email provider or IT administrator can tell you. |
| `from_address` (Sender address) | string | required | The address the mail is sent from: a plain address, or a name followed by an address in angle brackets. |
| `password` (Password) | string | secret | The password for signing in to the mail server. Some providers (for example Gmail or Yahoo Mail) require an app password instead of your normal password. |
| `port` (Port) | integer | advanced | The port of the mail server. 587 when empty, the usual one for a protected connection. Some servers use 465 with Protected from the start. |
| `security` (Connection protection) | select | advanced | How the connection to the mail server is protected. Upgrade to protected (STARTTLS) when empty. |
| `username` (User name) | string |  | The name used to sign in to the mail server, often the full email address. Leave empty when the server needs no sign-in. Signing in needs a protected connection. |

**Actions**

| Action | | What it does |
|---|---|---|
| `send` (Send an email) | changes | Sends one plain-text email, or a text and HTML email, to the recipients given, with up to 5 files attached. The sender is the connection address. |

**Privacy defaults** on this connector's connections

- personal: `recipients`
- organisational: `sent`

<a id="snipe_it"></a>

## Snipe-IT

Find assets in Snipe-IT, check them out to people and back in, and manage people.

Key `snipe_it`, declarative module, version 1.21.1, published by incentru. Capabilities: test.

**Setup**

1. Sign in to Snipe-IT as an administrator and create a user for incentru under Admin → People, with permission to view assets and users, and to make API keys.
2. Give it more permissions only for what incentru should do: check assets out and in, create assets, or create, edit and delete users. To find licences and consumables running out and to create assets, also let it view licences, consumables, models and status labels.
3. Sign in as that user and open the page with the link by the token field. Click Create New Token, type incentru as the name, click Create and copy the token: Snipe-IT shows it only once.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address of your Snipe-IT server, without anything after the host name. |
| `api_key` (API token) | string | required, secret | A personal token Snipe-IT makes for a user. incentru uses it to work with Snipe-IT as that user. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Verify TLS certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, for a server whose certificate a private authority signed. Empty uses the system authorities. |

**Actions**

| Action | | What it does |
|---|---|---|
| `asset_moves` (List devices handed out and returned) | reads | Lists assets checked out and in during a period, newest first, the latest up to “How many” each way; says if some were left out. |
| `audits_due` (Find assets due for an audit) | reads | Lists assets overdue or due for audit (within Snipe-IT's warning days), with holder and location. Up to 1000 of each; says if cut. |
| `check_in_asset` (Check in an asset) | changes | Checks an asset back in. Nothing changes if nobody has it. |
| `check_out_asset` (Check out an asset) | changes | Checks an asset out to a person, a place or another asset. |
| `create_assets` (Create assets) | changes | Creates up to 100 assets; IDs come from “List asset models” and “List status labels”. Tags may be empty only if Snipe-IT numbers. Lists failures. |
| `create_user` (Create a person) | changes | Creates a person in Snipe-IT who can have assets checked out to them, and optionally sign in. |
| `delete_user` (Delete a person) | changes | Deletes a person. Snipe-IT refuses while they still have assets, licences or accessories. An administrator can restore them in Snipe-IT. |
| `find_asset` (Find an asset) | reads | Finds an asset by its tag or id and returns its model, status and who has it. |
| `find_user` (Find a person) | reads | Finds the person whose username or email is the one given. |
| `list_assets` (List assets) | reads | Lists assets, optionally those matching a search text, a page at a time. |
| `list_licences` (List software licences) | reads | Lists software licences with seats, free seats and expiry, 100 a page; “Expires by” reads up to 2000, soonest first. No product keys. |
| `list_models` (List asset models) | reads | Lists the asset models, such as a laptop model, with their IDs, 100 a page. “Create assets” needs a model ID. |
| `list_status_labels` (List status labels) | reads | Lists asset status labels with ID and type (deployable, pending, undeployable or archived). “Create assets” needs a status ID. |
| `list_user_assets` (List the assets of a person) | reads | Lists the assets checked out to one person. |
| `list_users` (List people) | reads | Lists the people in Snipe-IT, a page at a time. |
| `low_consumables` (Find consumables that are running low) | reads | Lists consumables at or below their minimum, reading up to 5000 (says if cut). Counts those with no minimum without judging them. |
| `set_sign_in` (Allow or block sign-in) | changes | Sets whether a person may sign in to Snipe-IT. |
| `warranties_ending` (Find warranties that end soon) | reads | Lists assets whose warranty ends by a day (expired too if “From” is empty), soonest first, at most 500. Skips unknown ends. Says if cut. |

**Privacy defaults** on this connector's connections

- personal: `assigned_to`, `assigned_username`, `device`, `email`, `from`, `handed_out`, `last_login`, `name`, `returned`, `to`
- identifier: `asset_id`, `asset_tag`, `assigned_to_id`, `consumable_id`, `licence_id`, `location_id`, `model_id`, `model_number`, `previous_holder_id`, `serial`, `status_id`, `to_asset_id`, `user_id`, `username`
- text: `reason`
- organisational: `admin`, `assets_count`, `assets`, `assigned_type`, `audit`, `can_sign_in`, `category`, `changed`, `checked_in`, `checked_out`, `consumable`, `count`, `created_at`, `date`, `deleted`, `expected_checkin`, `expires`, `found`, `free`, `handed_out_count`, `label`, `last_audit_date`, `licence`, `location`, `manufacturer`, `minimum`, `model`, `more`, `next_audit_date`, `next_offset`, `not_judged`, `previous_holder_type`, `purchase_date`, `remaining`, `returned_count`, `seats`, `supplier`, `terminates`, `total`, `two_step`, `type`, `updated_at`, `warranty_expires`, `was_checked_out`
- recommended preset for new connections: `hide-personal`

<a id="spreadsheet"></a>

## Spreadsheets

Read CSV and Excel files on this computer, find rows, and save lists and reports as new files.

Key `spreadsheet`, builtin module, version 1.0.0, published by incentru. Capabilities: test, classify.

**Setup**

1. Choose one spreadsheet, or a folder that holds them. incentru reads .xlsx, .xlsm, .csv and .tsv files.
2. Only the files in the folder itself are read, not those in folders inside it.
3. incentru never changes your spreadsheets. When you ask for a list or a report, it is saved as a new file.
4. When incentru runs as a service, it must be allowed to open the folder: a folder in your own Documents may be closed to it.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `path` (Where your spreadsheets are) | string | required | A spreadsheet, or a folder of them. In your file manager, right-click the file or folder and copy its path (on a Mac, hold Option and choose Copy as Pathname; on Windows, hold Shift, right-click and choose Copy as path), then paste it here. |
| `save_folder` (Where to save lists and reports) | string | advanced | The folder new lists and reports are saved in. When empty, they are saved next to your spreadsheets. |
| `people` (Spreadsheets that list people) | text | advanced | The files or sheets that list people, such as Staff.xlsx or Contacts, one per line. When empty, any sheet with an email column lists people. |
| `no_headings` (Spreadsheets without column headings) | text | advanced | The files or sheets whose first row is already data, such as Names.csv, one per line, or * for all of them. incentru sees this by itself when the first row has an email address, a phone number or an account number. A list of names only must be named here, or your AI tool reads its first row. |

**Actions**

| Action | | What it does |
|---|---|---|
| `files` (List the spreadsheets) | reads | Lists the spreadsheets, each with its size, when it last changed, and its sheets with their columns and how many rows they hold. Reads no cells but the column names. |
| `records` (List people and things) | reads | Lists the people in sheets with an email column, or in the sheets the connection names, and the other sheets' rows by a title. |
| `rows` (Read rows) | reads | Reads the rows of a sheet. Picks rows whose columns hold given values (exact, ignoring case), or rows with a word in any cell, and only the columns asked for. |
| `save` (Save a list or report) | changes | Saves rows as a new spreadsheet in the folder for lists and reports. A name ending in .csv makes a CSV file, anything else an Excel workbook. A file that is already there is replaced only when asked. |
| `watch_changed` (Watch: spreadsheets changed) | reads | Finds the spreadsheets added or changed since the last check. The first check only notes what is there. |

**Privacy defaults** on this connector's connections

- personal: `email`, `name`
- identifier: `id`
- text: `title`
- organisational: `amount`, `brand`, `category`, `change`, `color`, `colour`, `columns`, `cost`, `count`, `currency`, `discount`, `file`, `files`, `first_check`, `folder`, `format`, `found`, `in stock`, `items`, `model`, `modified`, `more`, `people`, `price`, `prices`, `problem`, `product`, `qty`, `quantity`, `row`, `rows`, `says`, `sheet`, `sheets`, `size_text`, `size`, `sku`, `stock`, `tax`, `things`, `total`, `unit price`, `unit`, `values`, `vat`, `weight`
- `email` hides behind a `email` placeholder
- `name` hides behind a `name` placeholder
- recommended preset for new connections: `hide-people`

<a id="sql"></a>

## SQL database

Read and change data in a PostgreSQL, MySQL or SQL Server database.

Key `sql`, builtin module, version 1.0.0, published by incentru. Capabilities: test, discover, classify.

**Setup**

1. Create a database user for incentru, with a password.
2. To look at data only, give it permission to read (SELECT) the tables it should see, and turn on Read only in the connection.
3. To change data, also give it permission to add, change or delete (INSERT, UPDATE, DELETE) in just the tables the actions should change.
4. Enter the server address, database name and user here; actions only work on tables the user can see.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `host` (Server address) | string | required | The name or address of the computer that runs the database, for example db.example.org. Your hosting provider or IT administrator can tell you. |
| `database` (Database name) | string | required | The name of the database to use. |
| `user` (User name) | string | required | The database user incentru signs in as. Use a dedicated user made for this. |
| `ca_cert` (Certificate of your own authority) | text | advanced | Only needed when the server uses a certificate from your own organisation rather than a public one. Paste the authority's certificate here (PEM format, it starts with -----BEGIN CERTIFICATE-----). |
| `connect_timeout_s` (Connect timeout (seconds)) | integer | advanced | How many seconds to wait for the server to answer. 10 when empty, 30 at most. |
| `dialect` (Database software) | select | advanced | Which database software the server runs. PostgreSQL when empty. WordPress sites usually use MySQL or MariaDB. |
| `password` (Password) | string | secret | The password of the database user. |
| `port` (Port) | integer |  | The port of the database server. Leave empty to use the usual one: 5432 for PostgreSQL, 3306 for MySQL or MariaDB, 1433 for SQL Server. |
| `read_only` (Read only) | boolean |  | Turn on to allow looking at data only. Every action that changes data is refused. |
| `search_path` (Schema search path) | string | advanced | PostgreSQL only: the groups of tables (schemas) searched for table names, in order. public when empty. |
| `statement_timeout_ms` (Statement timeout (milliseconds)) | integer | advanced | How many milliseconds one request may run before it is stopped. 15000 (15 seconds) when empty, 20000 at most. |
| `tls_mode` (Protected connection (TLS)) | select | advanced | How the connection to the server is protected. Protected without checking the certificate when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `delete_rows` (Delete rows) | changes | Deletes the rows of a table that match the conditions. Without conditions it refuses, unless all_rows is true. |
| `execute` (Run a statement) | changes | Runs one statement that changes data or the schema, inside a transaction, and returns how many rows it affected. |
| `insert_rows` (Insert a row) | changes | Inserts one row into a table. |
| `query` (Run a query) | reads | Runs one read-only statement and returns its rows. |
| `update_rows` (Update rows) | changes | Sets columns on the rows of a table that match the conditions. Without conditions it refuses, unless all_rows is true. |
| `upsert_rows` (Insert or update a row) | changes | Inserts a row, or updates the existing one when the conflict_on columns already match a row. |

**Privacy defaults** on this connector's connections

- personal: `rows`
- identifier: `columns`
- text: `body`, `comment`, `comments`, `description`, `details`, `message`, `note`, `notes`, `subject`, `summary`, `text`
- organisational: `affected_rows`, `row_count`, `truncated`
- recommended preset for new connections: `hide-people`

<a id="website"></a>

## Website

See whether your websites are up, when their certificate and domain run out, and find broken links. Needs only the address.

Key `website`, builtin module, version 1.0.0, published by incentru. Capabilities: test.

**Setup**

1. Type the address of your website, the way you would in a browser.
2. There is nothing to sign in to: incentru looks at the site the way a visitor does.
3. When it looks for broken links, incentru reads one page at a time and keeps out of the parts the site's robots.txt file asks visitors like it to leave alone.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `addresses` (Website addresses) | text | required | One or more addresses, such as example.org or https://shop.example.org. Put each on its own line, or separate them with commas. |
| `pages` (Pages to watch for changes) | text | advanced | Pages whose content you want to hear about when it changes, one per line, such as https://example.org/prices. Leave empty to watch none. |
| `link_limit` (Pages to check for broken links) | integer | advanced | How many pages of each site are read when looking for broken links. 50 when empty. |
| `ca_cert` (Certificate authority) | text | advanced | A PEM certificate authority to trust, for a site whose certificate a private authority signed, such as a site inside your company. Empty uses the usual authorities. |

**Actions**

| Action | | What it does |
|---|---|---|
| `broken_links` (Find broken links) | reads | Reads the pages of each website, one at a time and at least a second apart, never a page its robots.txt keeps out, and checks every link on them. A link is broken when it is not found, gone, gives a server error or does not answer. Stops after 5 minutes per site, or sooner with max_seconds. |
| `certificate` (Read the certificate) | reads | Reads the TLS certificate each website shows: who issued it, when it runs out, the names it covers and whether browsers trust it. |
| `check_up` (Check up on a website) | reads | Looks each website over and tells what to fix now, what is worth doing and what is fine: whether it answers and how fast, its certificate and https, until when its domain is registered, whether others can send mail in its name (SPF, DMARC, DKIM), whether search engines may show it, page titles and descriptions, unprotected content, broken links, and an old WordPress or PHP. Reads up to 25 pages of each site, one at a time and at least a second apart, and never a page its robots.txt keeps out. Takes about a minute. |
| `dns` (Read the DNS records) | reads | Reads the DNS records of each website: A, AAAA and CNAME for its host; MX, TXT, NS and CAA for its domain. Tells what changed since the DNS watch last ran, without moving that watch on. |
| `domain` (Read the domain registration) | reads | Asks the domain's registry (over RDAP) when the domain of each website was registered, when its registration runs out and with which registrar. Some registries do not publish this. |
| `page_changes` (Check pages for changes) | reads | Reads each chosen page and tells whether its visible text changed since the last check, then remembers it for the next one. The first check of a page only remembers it. |
| `status` (Check that a website is up) | reads | Requests each website and tells whether it answers, with its status code, how long it took and the address it ends on after redirects. Also tells whether the plain http address moves visitors to https. |
| `uptime` (Tell how often a website was up) | reads | Tells, for a period, how often each website answered incentru's checks, how fast it answered on average and when it did not answer. It counts the checks incentru made itself, so turn on the routine that tells you when a website is down to have them all day. |
| `watch_dns_changed` (Watch: DNS records changed) | reads | Finds the DNS records added or removed since this watch last ran, then remembers the records for the next run. The first run only remembers them. A dry run moves the watch on too. |
| `watch_down` (Watch: website down) | reads | Finds the websites that do not answer, or answer with a server error. |
| `watch_expiring` (Watch: certificate or domain running out) | reads | Finds certificates and domain registrations that run out within the days given, and certificates browsers would not accept. |
| `watch_new_broken_links` (Watch: new broken links) | reads | Looks for broken links like Find broken links, and finds the ones this watch has not reported before, then remembers them for the next run. The first run only remembers them. A dry run moves the watch on too. |

**Privacy defaults** on this connector's connections

- organisational: `added`, `address`, `average_seconds`, `broken`, `certificates`, `change`, `changed`, `changes`, `checked`, `checks`, `complete`, `could_not_read`, `count`, `covers_host`, `covers`, `days_left`, `dkim`, `dmarc`, `do`, `domain`, `domains`, `down`, `ended`, `expires`, `final_url`, `findings`, `first_check`, `found_on`, `found`, `from`, `group`, `host`, `how`, `https_redirect`, `issuer`, `items`, `key`, `known`, `last_changed`, `links_checked`, `means`, `minutes`, `mx`, `new`, `outages`, `pages_checked`, `pages`, `provider`, `records`, `registered`, `registrar`, `released`, `removed`, `says`, `seconds`, `since`, `site`, `sites`, `skipped`, `spf`, `status`, `stopped`, `title`, `to`, `trusted`, `type`, `up_percent`, `up`, `url`, `valid_from`, `value`, `values`, `version`, `what`, `who`, `why`
- recommended preset for new connections: `hide-personal`

<a id="woocommerce"></a>

## WooCommerce

Look after your WooCommerce shop's orders, shipping, customers, products, stock, coupons and reviews, refund orders and report sales.

Key `woocommerce`, declarative module, version 1.16.0, published by incentru. Capabilities: test.

**Setup**

1. Sign in to WordPress as an administrator or a shop manager and approve incentru. WordPress makes a password for incentru alone.
2. In WordPress, Settings → Permalinks must be set to anything except Plain, and the shop's address must start with https://.
3. On a WordPress older than 7.0, make a key with the link by the first field instead: type incentru as the description, choose your own account as the user, set Permissions to Read/Write and click Generate API key. Copy the consumer key and the consumer secret; the secret is shown only once.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Shop address) | url | required | The address of your shop's website, as visitors see it. |
| `consumer_key` (Consumer key or username) | string | required, secret | A consumer key starts with ck_, and WooCommerce makes it for incentru. With an application password, give your WordPress username here. You can take either back at any time. |
| `consumer_secret` (Consumer secret or password) | string | required, secret | The consumer secret starts with cs_, and WooCommerce shows it only once, right after you make the key. With a username, give an application password WordPress made for incentru. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Check the site's certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (Certificate authority) | text | advanced | A PEM certificate authority to trust, for a site whose certificate a private authority signed. Empty uses the usual authorities. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_order_note` (Add a note to an order) | changes | Adds a note to an order. A private note is seen only by the shop's staff; a note to the customer is also emailed to them. |
| `change_order_status` (Change an order's status) | changes | Sets an order to pending payment, processing, on hold, completed or cancelled. May email the customer; cancelling restocks the items. To refund, use Refund an order. |
| `change_stock` (Add to or take from the stock) | changes | Changes the number in stock of a product, or of one of its options, by a number, on top of sales made meanwhile. Its stock must be tracked. |
| `count_orders` (Count orders by status) | reads | Counts the shop's orders in each status: pending payment, processing, on hold, completed, cancelled, refunded and failed. |
| `create_coupon` (Create a coupon) | changes | Creates a coupon code customers type at checkout. It works as soon as it is created. |
| `delete_coupon` (Delete a coupon) | changes | Deletes a coupon for good; customers can no longer use its code. |
| `find_customers` (Find customers) | reads | Lists customers with a shop account, newest first, by search text or email. Guest buyers have no account: find them with Find orders. |
| `find_orders` (Find orders) | reads | Lists orders, newest or oldest first, by status, customer, text or date placed. For orders over 3 days old, ask for those placed before the day 3 days ago. |
| `find_products` (Find products) | reads | Lists the shop's products, by a search text, a SKU, a status or whether they are in stock, with their prices and stock. |
| `get_coupon` (Read a coupon) | reads | Gives one coupon with its discount, limits and expiry date. |
| `get_customer` (Look at a customer) | reads | Shows one customer: their details and addresses, and their 10 latest orders. |
| `get_order` (Look at an order) | reads | Shows one order: items, totals, amounts refunded and still refundable, payment method, the customer and their addresses, and the order's notes. |
| `get_product` (Look at a product) | reads | Shows one product's prices, stock and categories, and each option (size, colour) with its price and stock, or only one option. |
| `get_review` (Read a product review) | reads | Gives one product review with its text, rating and status. |
| `list_coupons` (List coupons) | reads | Lists the shop's coupons with their discount, expiry date and how often each was used. |
| `list_options` (List product options) | reads | Lists the sizes, colours and other options of every product, 100 at a time, each with its own SKU, price and stock. For one product use Look at a product; for one SKU use Find products. |
| `list_reviews` (List product reviews) | reads | Lists product reviews, newest first, by status or product. |
| `low_stock` (List what is running low) | reads | Lists published products, and their options (sizes, colours), that are sold out or at or below the shop's low-stock amount. |
| `mark_orders_shipped` (Mark orders as shipped) | changes | Completes up to 100 orders in processing; others are skipped and listed. Customers are emailed. An optional note, for staff only, goes on each. |
| `orders_to_ship` (List orders to ship) | reads | Lists orders in processing, oldest first: shipping name and address, items, days waited since payment, and a packing list totalling each product. |
| `refund_order` (Refund an order) | changes | Refunds part or all of an order: sends the money back through the payment provider, or only records the refund. Items are not restocked. |
| `restore_product` (Put a product's prices and status back) | changes | Puts back the prices, sale dates and status a product or option had. What is empty stays as it is; none clears a price or a date. |
| `sales_report` (Report sales) | reads | Adds up the shop's sales between two dates: totals, each day's sales and orders, and the best-selling products. |
| `set_review_status` (Approve, hold or mark a review as spam) | changes | Approves a product review so it shows on the shop, holds it for approval, marks it as spam or moves it to the trash. |
| `set_stock` (Set how many are in stock) | changes | Sets the number in stock of a product, or of one size, colour or other option of a product, and turns on stock tracking for it. |
| `update_coupon` (Change a coupon) | changes | Changes a coupon's discount, expiry date or usage limit; what is not given stays as it is. |
| `update_product` (Change a product's price or status) | changes | Changes the regular or sale price of a product or one of its options, ends a sale, or sets it published, draft or private. |

**Privacy defaults** on this connector's connections

- personal: `author`, `billing_address`, `company`, `customer_name`, `email`, `phone`, `reviewer_email`, `reviewer`, `shipping_address`, `shipping_name`
- identifier: `customer_id`, `username`
- text: `customer_note`, `description`, `note`, `reason`, `review`
- organisational: `amount`, `categories`, `change`, `changed`, `checked`, `code`, `completed`, `count`, `country`, `coupon_id`, `coupons`, `created_gmt`, `created`, `currency`, `date`, `days`, `deleted`, `discount_total`, `discount_type`, `discounts`, `expires`, `found`, `free_shipping`, `individual_use`, `items_count`, `items`, `label`, `left_to_refund`, `line_id`, `link`, `low_stock_at`, `low`, `manages_stock`, `minimum_spend`, `modified_gmt`, `money_returned`, `more`, `net_sales`, `next_page`, `note_id`, `number`, `ok`, `on_sale`, `options`, `order_id`, `orders_count`, `orders`, `packing_list`, `paid`, `paying`, `payment_method`, `placed_gmt`, `placed`, `previous_regular_price`, `previous_sale_from`, `previous_sale_price`, `previous_sale_to`, `previous_status`, `previous_stock`, `price`, `product_id`, `product`, `quantity`, `rating`, `refund_id`, `refunded`, `refunds`, `registered_gmt`, `registered`, `regular_price`, `review_id`, `reviews`, `role`, `sale_from`, `sale_price`, `sale_to`, `sales`, `shipped`, `shipping_method`, `shipping_total`, `shipping`, `skipped`, `sku`, `sold_out`, `status`, `stock_status`, `stock`, `tax`, `to_customer`, `top_products`, `total_sales`, `total_tax`, `total`, `type`, `updated`, `usage_limit_per_person`, `usage_limit`, `used`, `variation_id`, `variation`, `verified`, `waiting_days`
- `author` hides behind a `name` placeholder
- `billing_address` hides behind a `value` placeholder
- `company` hides behind a `value` placeholder
- `customer_name` hides behind a `name` placeholder
- `email` hides behind a `email` placeholder
- `phone` hides behind a `phone` placeholder
- `shipping_address` hides behind a `value` placeholder
- `shipping_name` hides behind a `name` placeholder
- holds text people outside an AI session can write
- privacy control **Order notes and customer messages** (`notes`): sets `customer_note`, `note`, `reason` to one of standin, summary, record, real; recommended: record
- recommended preset for new connections: `hide-people`

<a id="wordpress"></a>

## WordPress

Manage people, posts, pages, comments, media and plugins on your WordPress site, and check its version and health.

Key `wordpress`, declarative module, version 1.16.0, published by incentru. Capabilities: test.

**Setup**

1. Sign in to WordPress as an administrator and approve incentru. WordPress makes a password for incentru alone.
2. In WordPress, Settings → Permalinks must be set to anything except Plain, and the site's address must start with https://.
3. On a WordPress older than 7.0, use the link by the Application password field instead: approve incentru there and copy the password. It is shown only once.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Site address) | url | required | The address of your site, as visitors see it. |
| `username` (WordPress username) | string | required | The username you sign in to WordPress with. The account must be an administrator. |
| `app_password` (Application password) | string | required, secret | A password WordPress makes for incentru, separate from the one you sign in with. You can take it back at any time on the same page. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |
| `verify_tls` (Check the site's certificate) | boolean | advanced | Leave on. Turn off only for a test system that uses a certificate it made itself. |
| `ca_cert` (Certificate authority) | text | advanced | A PEM certificate authority to trust, for a site whose certificate a private authority signed. Empty uses the usual authorities. |

**Actions**

| Action | | What it does |
|---|---|---|
| `approve_comment` (Approve a comment) | changes | Approves a comment, so it shows on the site. |
| `change_role` (Change someone's role) | changes | Gives a person a new role, which replaces the one they have: administrator, editor, author, contributor or subscriber. |
| `core_version` (Check the WordPress version) | reads | Gives the WordPress version, read from the news feed; empty if hidden (some security plugins do). Latest: wordpress.org/download/releases. |
| `create_draft` (Write a draft) | changes | Saves a new post or page as a draft, which nobody sees on the site until it is published. |
| `create_user` (Add a person) | changes | Creates an account with a role (subscriber if not given) and a first password; the person can set their own with "Lost your password?" at login. |
| `delete_comment` (Delete a comment) | changes | Moves a comment to the trash, where WordPress keeps it for 30 days, or deletes it for good. |
| `delete_media` (Delete a media file) | changes | Deletes a media file and its resized copies for good (media has no trash). Pages that still show it get a broken image or link. |
| `find_users` (Find people) | reads | Lists the people with an account on the site, newest first, by a search text or a role. |
| `get_comment` (Read a comment) | reads | Gives one comment with who wrote it and its status. |
| `get_media` (Read a media file) | reads | Gives one file of the media library with its size and the post or page it is attached to (0 when none). |
| `get_post` (Read a post or page) | reads | Gives one post or page with its full text. |
| `get_user` (Look up a person) | reads | Gives one person's account: username, name, email, roles and when they signed up. |
| `list_comments` (List comments) | reads | Lists comments, newest first: those waiting for approval unless another status is asked for. |
| `list_media` (List media files) | reads | Lists media files, newest first, with size (empty if uploaded before WordPress 6.0) and attached post (0 if none). Unattached does not prove a file is unused. |
| `list_plugins` (List plugins) | reads | Lists the installed plugins with their versions, whether each is turned on, and the WordPress and PHP versions each needs. |
| `list_posts` (List posts or pages) | reads | Lists posts or pages, newest first, by status or a search text. |
| `list_themes` (List themes) | reads | Lists the installed themes with their versions, which one is in use, and the WordPress and PHP versions each needs. |
| `remove_user` (Remove a person) | changes | Deletes a person's account. Their posts and pages go to another person or are deleted too; one of the two must be chosen. |
| `reset_password` (Set a new password) | changes | Gives a person's account a new password. Their old password stops working; application passwords keep working. |
| `schedule_post` (Schedule a post or page) | changes | Sets a post or page to go live at a date and time (site's time zone). A published one goes offline until then; a past date publishes it now. |
| `set_plugin_status` (Turn a plugin on or off) | changes | Turns an installed plugin on (active) or off (inactive). Turning one off keeps its settings. |
| `set_roles` (Set someone's roles) | changes | Gives a person exactly these roles, in place of the ones they have. An empty list leaves them with no role, so they can only sign in. |
| `site_activity` (Count posts and comments) | reads | Counts the posts published and the approved comments written in a period, by the site's time. |
| `site_health` (Check the site's health) | reads | Runs WordPress's site health checks (updates, HTTPS, reaching WordPress.org, page cache and more) and rates each good, recommended or critical. |
| `spam_comment` (Mark a comment as spam) | changes | Marks a comment as spam, which takes it off the site and helps spot similar ones. |
| `update_post` (Change a post or page) | changes | Changes the title, text, summary or status of a post or page; what is not given stays as it is. Status publish puts it on the site. |

**Privacy defaults** on this connector's connections

- personal: `author_email`, `author_ip`, `author_name`, `email`, `name`, `with_person_email`, `with_person_name`
- identifier: `added_by`, `reassigned_to`, `user_id`, `username`
- text: `comment_text`, `content`, `excerpt`, `note`, `title`
- organisational: `attached_to`, `changed`, `comment_id`, `comments`, `count`, `created`, `critical`, `date_gmt`, `date`, `deleted`, `file_url`, `found`, `good`, `label`, `link`, `made_by`, `media_id`, `mime_type`, `modified_gmt`, `modified`, `more`, `next_page`, `ok`, `permanently`, `plugin_title`, `plugin`, `post_id`, `posts`, `previous_roles`, `recommended`, `registered`, `removed`, `requires_php`, `requires_wp`, `roles`, `scheduled`, `size_mb`, `status`, `test`, `theme_title`, `theme`, `type`, `updated`, `version`
- `author_email` hides behind a `email` placeholder
- `author_ip` hides behind a `value` placeholder
- `author_name` hides behind a `name` placeholder
- `email` hides behind a `email` placeholder
- `name` hides behind a `name` placeholder
- holds text people outside an AI session can write
- privacy control **Posts and pages** (`posts`): sets `title`, `content`, `excerpt` to one of standin, record, real; recommended: real
- privacy control **Comments** (`comments`): sets `comment_text` to one of standin, summary, record, real; recommended: record
- privacy control **Sign-ups** (`signups`): sets `username`, `email` to one of standin, hints, real
- recommended preset for new connections: `hide-people`

<a id="zendesk"></a>

## Zendesk

Search, assign, tag, merge and close Zendesk tickets, apply macros, read ratings and help articles, and manage users.

Key `zendesk`, declarative module, version 1.24.0, published by incentru. Capabilities: test.

**Setup**

1. Sign in to Zendesk as the administrator incentru should act as. Tickets and changes are made as this administrator, so an administrator made for incentru keeps them apart from yours.
2. In the Admin Center, open Apps and integrations → APIs → OAuth clients and click Add OAuth client. Type incentru as the name, set Client kind to Confidential and leave Scopes empty. If Zendesk asks for a Redirect URL, enter your account address: incentru does not use it.
3. Click Save, copy the Secret (Zendesk shows it in full only once), then click Save again. Paste it here with the client's Identifier.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Account address) | url | required | The address of your Zendesk account, with no path after it. |
| `client_id` (OAuth client identifier) | string |  | The Identifier of the OAuth client you add in Zendesk for incentru. |
| `client_secret` (OAuth client secret) | string | secret | The Secret Zendesk shows once when you save the OAuth client. |
| `email` (Email address) | string | advanced | Only for a connection made with an API token, which Zendesk stops accepting on 30 April 2027: the email address of the user the token belongs to. |
| `api_token` (API token) | string | secret, advanced | Only for a connection made with an API token, which Zendesk stops accepting on 30 April 2027: the token, used with the email address in place of a password. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long to wait for an answer before giving up, in seconds. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_group` (Add an agent to a group) | changes | Adds an agent to a group. Nothing changes if they are already in it. |
| `apply_macro` (Apply a macro to a ticket) | changes | Applies a macro to a ticket and saves its changes and any reply it adds. A public reply is emailed to the requester. |
| `archive_article` (Archive a help article) | changes | Archives a help center article: it leaves the help center but stays in Guide's archive, where it can be restored. |
| `assign_tickets` (Assign tickets) | changes | Assigns up to 100 tickets to an agent (by email), a group (by name) or both, in the background: see “Check a background job”. |
| `close_solved_tickets` (Close solved tickets) | changes | Closes up to 100 solved tickets for good; others are skipped and listed. No reopening: a reply makes a new ticket. See “Check a background job”. |
| `create_ticket` (Create a ticket) | changes | Creates a ticket with a first comment, and optionally a requester, priority and tags. |
| `create_user` (Create a user) | changes | Creates a user, by default an end user. |
| `delete_user` (Delete a user) | changes | Deletes a user. This cannot be undone. |
| `find_user` (Find users) | reads | Searches users by name or email. |
| `get_article` (Read a help article) | reads | Gives one help center article with its text. |
| `get_group_member` (See if someone is in a group) | reads | Says whether an agent is in a group, with the names of both. |
| `get_job` (Check a background job) | reads | Says whether a job Zendesk runs in the background, such as assigning, tagging or merging tickets, is done, and which tickets failed. |
| `get_ticket` (Get a ticket) | reads | Reads one ticket with its requester and assignee. |
| `list_articles` (List all help articles) | reads | Lists the help center articles, with whether each is a draft and when it last changed. Long lists come in pages. |
| `list_group_members` (List a group's members) | reads | Lists the agents in a group, with their role. Long lists come in pages. |
| `list_groups` (List groups) | reads | Lists the agent groups tickets can be assigned to. |
| `list_macros` (List macros) | reads | Lists the active macros: saved sets of changes and replies agents apply to tickets. |
| `list_tickets` (List all tickets) | reads | Lists tickets, oldest first, with the status, priority, requester and assignee of each. Long lists come in pages. |
| `list_user_groups` (List an agent's groups) | reads | Lists the groups an agent is in. |
| `list_users` (List all users) | reads | Lists agents and customers, with their role and whether they are suspended. Long lists come in pages. |
| `list_views` (List views) | reads | Lists the active ticket views the connection's account can see, such as Your unsolved tickets. |
| `merge_tickets` (Merge tickets) | changes | Merges up to 5 tickets into another: their comments go to it as a private note and they close. Can't be undone. See “Check a background job”. |
| `remove_from_group` (Remove an agent from a group) | changes | Takes an agent out of a group. Zendesk unassigns the unsolved tickets they have in it. Nothing changes if they are not in it. |
| `satisfaction_ratings` (List satisfaction ratings) | reads | Lists requesters' ratings of solved tickets, newest first, with comment and reason. Needs satisfaction ratings turned on in Zendesk. |
| `search_articles` (Search help articles) | reads | Finds help center articles by words in their title or text. |
| `search_tickets` (Search tickets) | reads | Finds tickets by status, assignee, group, tag, time since the last change or text. At most 1000; changes from the last few minutes may be missing. |
| `suspend_user` (Suspend a user) | changes | Suspends a user so that they can no longer sign in. |
| `tag_tickets` (Tag tickets) | changes | Adds tags to up to 100 tickets, keeping their other tags. Runs in the background: see “Check a background job”. |
| `ticket_counts` (Count tickets) | reads | Counts tickets opened and solved in a period and those unsolved now. Search may miss changes from the last few minutes. |
| `unsuspend_user` (Unsuspend a user) | changes | Lets a suspended user sign in again. |
| `untag_tickets` (Remove tags from tickets) | changes | Removes tags from up to 100 tickets, keeping their other tags. Runs in the background: see “Check a background job”. |
| `update_ticket` (Update a ticket) | changes | Adds a comment to a ticket, or changes its status or priority. |
| `view_tickets` (List a view's tickets) | reads | Lists the tickets in a view, in the view's order. |

**Privacy defaults** on this connector's connections

- personal: `assignee_email`, `assignee_name`, `email`, `name`, `requester_email`, `requester_name`
- identifier: `assignee_id`, `author_id`, `closing`, `id`, `job_id`, `requester_id`, `ticket_id`, `user_id`
- text: `body`, `changes`, `comment`, `description`, `error`, `message`, `reason`, `snippet`, `subject`, `tags`, `title`
- organisational: `added`, `archived`, `article_id`, `bad`, `changed`, `default`, `deleted`, `draft`, `found`, `good`, `group_id`, `group`, `last_active`, `link`, `locale`, `macro_id`, `member`, `more`, `next_after`, `opened`, `priority`, `progress`, `rating_id`, `removed`, `replied`, `results`, `role`, `score`, `section_id`, `skipped`, `solved`, `status`, `suspended`, `two_step`, `type`, `view_id`, `waiting`, `was_default`
- holds text people outside an AI session can write
- privacy control **Ticket text** (`ticket_text`): sets `subject`, `description` to one of standin, summary, record, real; recommended: summary
- recommended preset for new connections: `hide-people`
