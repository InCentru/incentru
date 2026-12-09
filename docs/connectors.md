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
| [BambooHR](#bamboohr) | `bamboohr` | declarative | hr | Employees in BambooHR: the directory, one employee, and who changed since a date. |
| [Confluence](#confluence) | `confluence` | declarative | documents | Searches Confluence pages and reads one page as text, on Confluence Cloud or Data Center. |
| [Discord](#discord) | `discord` | declarative | chat | Posts messages to a Discord channel through its webhook. |
| [Echo](#echo) | `echo` | builtin | utility | Returns the message it is given, after an optional prefix. Useful to check that a connection and a flow work. |
| [Entra ID](#entra_id) | `entra_id` | declarative | identity | Microsoft Entra ID users, groups and licences: look up, create, enable, disable, change group members and assign licences. |
| [Freshdesk](#freshdesk) | `freshdesk` | declarative | helpdesk | Tickets, contacts and knowledge base articles in Freshdesk: search and read them, add notes and replies, update tickets. |
| [Gitea](#gitea) | `gitea` | declarative | code | Gitea users, organisation members and teams, and issues: find, create and suspend users, manage teams, open issues. |
| [GitHub](#github) | `github` | declarative | code | GitHub organisation members, teams and issues: invite and remove people, manage teams, open and comment on issues. |
| [GitLab](#gitlab) | `gitlab` | declarative | code | GitLab users, groups and issues: find users, manage group members, open issues and comment on them, block and unblock users. |
| [Google Workspace](#google_workspace) | `google_workspace` | declarative | directory | Google Workspace users, groups and organisational units: look up, create, suspend, move and change group members. |
| [Grafana](#grafana) | `grafana` | declarative | monitoring | People and teams in Grafana: find and create users, set roles, disable or remove them, and manage team membership. |
| [HTTP API](#http) | `http` | builtin | http | Calls any HTTP API under a base address, with the credentials of the connection kept on this machine. |
| [Jira](#jira) | `jira` | declarative | issues | Issues in Jira: create, read, search, comment on, assign and move issues through their workflow, and find people. |
| [Keycloak](#keycloak) | `keycloak` | declarative | identity | Keycloak users, groups, realm roles and user federation: find, create, change, disable, set passwords, manage membership. |
| [LDAP and Active Directory](#ldap) | `ldap` | builtin | directory | Searches and changes entries, groups and passwords in an LDAP directory or Active Directory. |
| [The model](#llm) | `llm` | declarative | ai | Asks a language model through an OpenAI-compatible API, such as a local server, and lists its models. |
| [Matrix](#matrix) | `matrix` | declarative | chat | Matrix rooms and Synapse users: send messages, invite or remove people, and create or deactivate users. |
| [Mattermost](#mattermost) | `mattermost` | declarative | chat | Mattermost chat: post messages, list channels, manage channel members and user accounts. |
| [Microsoft Teams](#microsoft_teams) | `microsoft_teams` | declarative | chat | Posts messages to a Microsoft Teams channel through a workflow that accepts webhook requests. |
| [Nextcloud](#nextcloud) | `nextcloud` | declarative | documents | People and groups in Nextcloud: find, create, change, disable and delete accounts, and manage group membership. |
| [No-op](#noop) | `noop` | builtin | utility | Does nothing and reports success. Useful as a step that stands for a real action. |
| [ntfy](#ntfy) | `ntfy` | declarative | alerts | Sends push notifications to ntfy topics, on ntfy.sh or your own server. |
| [Okta](#okta) | `okta` | declarative | identity | Okta accounts and groups: find, create, change, suspend and delete users, reset passwords, and manage group members. |
| [PagerDuty](#pagerduty) | `pagerduty` | declarative | alerts | Sends alerts to PagerDuty through an Events API v2 integration: trigger, acknowledge and resolve. |
| [Redmine](#redmine) | `redmine` | declarative | issues | Redmine issues, users, and project memberships: create and update issues, manage users, and list projects. |
| [SCIM](#scim) | `scim` | declarative | identity | Users and groups of any system with a SCIM 2.0 API: find, create, activate, deactivate and delete users, and manage group members. |
| [Password generator](#secret) | `secret` | builtin | utility | Generates a random password on this machine and hands back only a sealed reference to it. |
| [ServiceNow](#servicenow) | `servicenow` | declarative | helpdesk | ServiceNow incidents and users: create and update incidents, read and query any table, and manage user accounts. |
| [Slack](#slack) | `slack` | declarative | chat | Slack: send messages, find people by email, and list, create and manage channel members. |
| [SMTP mail](#smtp) | `smtp` | builtin | mail | Sends email through an SMTP relay, as the sender address of the connection. |
| [Snipe-IT](#snipe_it) | `snipe_it` | declarative | assets | Assets and people in Snipe-IT: find and list assets, check them in and out, and manage people. |
| [SQL database](#sql) | `sql` | builtin | database | Reads and writes a PostgreSQL, MySQL or SQL Server database with parameterised statements and table actions. |
| [Zendesk](#zendesk) | `zendesk` | declarative | helpdesk | Zendesk tickets and users: create, read and update tickets, and find, create and suspend users. |

<a id="bamboohr"></a>

## BambooHR

Employees in BambooHR: the directory, one employee, and who changed since a date.

Key `bamboohr`, declarative module, version 1.0.0, published by incentru. Capabilities: test.

**Setup**

1. Create a BambooHR user for incentru, or use an existing one, with an access level that can see the employee fields the actions read.
2. Signed in as that user, open the account menu, choose API Keys and add a key.
3. Give the company domain and the key in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `company_domain` (Company domain) | string | required | The name in your BambooHR address: example for example.bamboohr.com. |
| `api_key` (API key) | string | required, secret | An API key of the BambooHR user incentru acts as, made under the account menu, API Keys. |
| `base_url` (API address) | url | advanced | Only when BambooHR gives your company another API address; https://api.bamboohr.com when empty. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `changed_employees` (List changed employees) | reads | Lists the employees added, changed or deleted since a time. |
| `find_employee_by_email` (Find an employee by email) | reads | Finds the employee whose work email is the one given. |
| `get_employee` (Get an employee) | reads | Reads one employee's record: names, contact, job, status and dates. |
| `list_employees` (List employees) | reads | Lists the employees in the company directory, with their job title, department and supervisor. |

**Privacy defaults** on this connector's connections

- personal: `display_name`, `employment_status`, `first_name`, `hire_date`, `job_title`, `last_name`, `location`, `mobile_phone`, `preferred_name`, `supervisor_email`, `supervisor`, `termination_date`, `work_email`
- identifier: `employee_id`, `employee_number`, `supervisor_id`
- organisational: `action`, `found`, `last_changed`, `latest`

<a id="confluence"></a>

## Confluence

Searches Confluence pages and reads one page as text, on Confluence Cloud or Data Center.

Key `confluence`, declarative module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. Create an account for incentru that can view the spaces whose pages it should read.
2. On Confluence Cloud, make an API token for that account and give its email and the token.
3. On Data Center, make a personal access token for the account and give it as the personal access token.
4. Give the site address, including /wiki on Confluence Cloud.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Site address) | url | required | The address of the Confluence site. On Confluence Cloud it ends in /wiki. |
| `email` (Email) | string |  | The email address of the Atlassian account the API token belongs to. Confluence Cloud only. |
| `api_token` (API token) | string | secret | An API token of that account, made in the Atlassian account security settings. Confluence Cloud only. |
| `token` (Personal access token) | string | secret | A personal access token, made in the profile settings. Confluence Data Center only; when set, the email and API token are not used. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Check the TLS certificate) | boolean | advanced | Turn off only for a test system with a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | The PEM certificate of the authority that signed the server certificate, when it is not a public one. |

**Actions**

| Action | | What it does |
|---|---|---|
| `get_article` (Read a page) | reads | Reads one page as plain text, in parts when it is long. |
| `search_articles` (Search pages) | reads | Finds pages whose text contains the query, optionally in one space. Returns titles, addresses and ids. |

**Privacy defaults** on this connector's connections

- identifier: `article_id`, `space`
- text: `article_text`, `article_title`, `article_url`
- organisational: `more_parts`, `part`
- holds text people outside an AI session can write
- privacy control **Page text** (`pages`): sets `article_title`, `article_text`, `article_url` to one of standin, summary, record, real

<a id="discord"></a>

## Discord

Posts messages to a Discord channel through its webhook.

Key `discord`, declarative module, version 1.1.1, published by incentru. Capabilities: test.

**Setup**

1. Open the settings of the channel that should receive the messages and choose Integrations, then Webhooks.
2. Create a webhook, name it and copy its address.
3. Give the address in the connection. It lets incentru post to that one channel and nothing else.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `webhook_url` (Webhook address) | url | required | The address of a channel webhook, made in the channel settings under Integrations, Webhooks. Anyone who has it can post to the channel. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `send_message` (Send a message) | changes | Posts a message to the channel of the webhook, with no mentions unless you allow them. |

**Privacy defaults** on this connector's connections

- identifier: `channel_id`, `message_id`
- organisational: `sent`
- holds text people outside an AI session can write

<a id="echo"></a>

## Echo

Returns the message it is given, after an optional prefix. Useful to check that a connection and a flow work.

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

Microsoft Entra ID users, groups and licences: look up, create, enable, disable, change group members and assign licences.

Key `entra_id`, declarative module, version 1.0.0, published by incentru. Capabilities: test, discover, classify, search.

**Setup**

1. In the Entra admin center, register an application for incentru and note its tenant ID and application ID.
2. Under Certificates and secrets, add a client secret and copy its value.
3. Under API permissions, add Microsoft Graph application permissions: User.ReadWrite.All for the user actions, Group.ReadWrite.All for groups, and Organization.Read.All for licences.
4. Grant admin consent for those permissions. Resetting passwords or disabling administrators needs a directory role for the application too.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `tenant_id` (Tenant ID) | string |  | The directory (tenant) ID, shown on the app registration's overview page. |
| `client_id` (Application (client) ID) | string |  | The application ID of the app registration incentru signs in as. |
| `client_secret` (Client secret) | string | secret | A client secret of the app registration, made under Certificates and secrets. Copy its value, not its ID. |
| `authority_host` (Sign-in address) | url | advanced | Only for a national or sovereign cloud; the public cloud's sign-in address when empty. |
| `graph_base` (Graph API address) | url | advanced | Only for a national or sovereign cloud; the public cloud's Microsoft Graph v1.0 address when empty. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `assign_license` (Assign a licence) | changes | Gives a user a licence plan. |
| `create_user` (Create a user) | changes | Creates a user with an initial password. |
| `delete_user` (Delete a user) | changes | Deletes a user; Entra ID keeps it recoverable for a limited time. |
| `disable_user` (Disable a user) | changes | Stops a user from signing in. |
| `enable_user` (Enable a user) | changes | Lets a user sign in. |
| `get_group` (Get a group) | reads | Reads one group's record. |
| `get_user` (Get a user) | reads | Reads one user's record. |
| `group_add_member` (Add a group member) | changes | Adds a user to a group. |
| `group_remove_member` (Remove a group member) | changes | Removes a user from a group; does nothing if they are not a member. |
| `list_groups` (List groups) | reads | Lists groups, optionally those whose name or mail starts with a text or match an OData filter. |
| `list_licenses` (List licences) | reads | Lists the licence plans the tenant has, with how many are in use. |
| `list_users` (List users) | reads | Lists users, optionally those whose name or address starts with a text or match an OData filter. |
| `remove_license` (Remove a licence) | changes | Takes a licence plan from a user. |
| `set_password` (Set a password) | changes | Sets a new password for a user. |
| `update_user` (Update a user) | changes | Changes fields of a user. |

**Privacy defaults** on this connector's connections

- credential: `next_link`
- personal: `displayname`, `group`, `groups`, `jobtitle`, `mail`, `user`, `userprincipalname`, `users`
- identifier: `group_id`, `id`, `sku_id`, `skuid`, `skupartnumber`, `skus`, `user_id`
- organisational: `accountenabled`, `assigned`, `changed`, `consumed`, `deleted`, `removed`

<a id="freshdesk"></a>

## Freshdesk

Tickets, contacts and knowledge base articles in Freshdesk: search and read them, add notes and replies, update tickets.

Key `freshdesk`, declarative module, version 1.0.0, published by incentru. Capabilities: test.

**Setup**

1. Create a Freshdesk agent for incentru, or use an existing one.
2. Give the agent a role that can view tickets, contacts and solution articles, and that can add notes and replies and edit tickets if those actions are used.
3. Signed in as that agent, open profile settings and copy the API key.
4. Give the helpdesk address and the key in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Helpdesk address) | url | required | The address of your Freshdesk helpdesk, as you open it in a browser. |
| `api_key` (API key) | string | required, secret | The API key of the agent incentru acts as: profile settings, then View API key. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_note` (Add a note to a ticket) | changes | Adds a note to a ticket. It is private, seen by agents only, unless you say otherwise. |
| `find_contacts` (Find contacts) | reads | Finds contacts by email, phone or mobile number, or by the start of a name. |
| `get_article` (Get an article) | reads | Reads a knowledge base article as text, in parts of up to 6000 characters. |
| `get_contact` (Get a contact) | reads | Reads one contact's details: names, emails, phones, job title and custom fields. |
| `get_ticket` (Get a ticket) | reads | Reads one ticket with its requester and a page of its conversation: replies and notes. |
| `list_tickets` (List tickets) | reads | Lists tickets, newest first by default, optionally narrowed by a filter, a requester, a company or a time. |
| `reply_to_ticket` (Reply to a ticket) | changes | Sends a reply on a ticket, which the requester receives by email. |
| `search_articles` (Search articles) | reads | Searches the knowledge base for articles; drafts are left out unless asked for. |
| `search_tickets` (Search tickets) | reads | Finds tickets with a Freshdesk search query, up to 10 pages of 30. |
| `update_ticket` (Update a ticket) | changes | Changes the status, priority, assigned agent or group of a ticket. |

**Privacy defaults** on this connector's connections

- personal: `custom_fields`, `email`, `from_email`, `job_title`, `language`, `mobile`, `name`, `other_emails`, `phone`, `requester_email`, `requester_mobile`, `requester_name`, `requester_phone`, `time_zone`, `to_emails`
- identifier: `article_id`, `author_id`, `category_id`, `company_id`, `contact_id`, `conversation_id`, `folder_id`, `group_id`, `note_id`, `reply_id`, `requester_id`, `responder_id`, `ticket_id`, `unique_external_id`
- text: `article_text`, `article_title`, `article_url`, `body`, `description`, `subject`, `tags`
- organisational: `due_by`, `found`, `incoming`, `more_conversations`, `more_parts`, `next_page`, `part`, `priority`, `private`, `sent`, `source`, `status`
- holds text people outside an AI session can write
- privacy control **Help articles** (`articles`): sets `article_title`, `article_text`, `article_url` to one of standin, summary, record, real
- privacy control **Ticket text** (`ticket_text`): sets `subject`, `description`, `body` to one of standin, summary, record, real

<a id="gitea"></a>

## Gitea

Gitea users, organisation members and teams, and issues: find, create and suspend users, manage teams, open issues.

Key `gitea`, declarative module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. Create a Gitea user for incentru. Make it a site administrator if it should create, suspend or delete users; otherwise an owner of the organisation is enough for teams.
2. Signed in as that user, open Settings, Applications and generate a token.
3. Give the token the scopes for what the actions do: users and organisations for management, issues for opening issues.
4. Give the server address and the token in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address of your Gitea server, without /api/v1. |
| `token` (Access token) | string | required, secret | An access token of the Gitea user incentru acts as, made under Settings, Applications. |
| `organisation` (Default organisation) | string |  | The organisation used by the team and member actions when none is given. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Verify the TLS certificate) | boolean | advanced | Check the server certificate. Leave on unless the server uses a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, when the server certificate is signed by a private authority. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_team` (Add a user to a team) | changes | Adds a user to a team of an organisation. |
| `create_issue` (Create an issue) | changes | Opens an issue in a repository. |
| `create_user` (Create a user) | changes | Creates a user. Needs a token of a site administrator. |
| `delete_user` (Delete a user) | changes | Deletes a user. Needs a token of a site administrator. |
| `find_user` (Find a user) | reads | Finds a user by username. |
| `list_org_members` (List organisation members) | reads | Lists the members of an organisation, a page at a time. |
| `list_teams` (List teams) | reads | Lists the teams of an organisation, a page at a time. |
| `remove_from_team` (Remove a user from a team) | changes | Removes a user from a team of an organisation. Nothing changes if they are not a member. |
| `search_users` (Search users) | reads | Searches users by name, username or email, a page at a time. |
| `suspend_user` (Suspend a user) | changes | Stops a user from signing in. Needs a token of a site administrator. |
| `unsuspend_user` (Unsuspend a user) | changes | Lets a suspended user sign in again. Needs a token of a site administrator. |

**Privacy defaults** on this connector's connections

- personal: `email`, `full_name`, `name`
- identifier: `id`, `next_page`, `number`, `team`, `url`, `username`
- organisational: `added`, `deleted`, `found`, `is_admin`, `permission`, `removed`, `suspended`
- holds text people outside an AI session can write

<a id="github"></a>

## GitHub

GitHub organisation members, teams and issues: invite and remove people, manage teams, open and comment on issues.

Key `github`, declarative module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. Use an account that is an owner of the organisation, or create a machine account and make it one.
2. Create a personal access token for that account with the admin:org scope to manage members and teams, and repo (or issues access) to open and comment on issues.
3. Give the token and the organisation name in the connection. If the organisation enforces SAML single sign-on, authorise the token for it.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `token` (Access token) | string | required, secret | A personal access token of the account incentru acts as, made under Settings, Developer settings. |
| `organisation` (Organisation) | string | required | The name of the organisation, as in its address. |
| `base_url` (API address) | url | advanced | Only for GitHub Enterprise Server: its API address. https://api.github.com when empty. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_team` (Add to a team) | changes | Adds a person to a team, or changes their role in it. |
| `comment_on_issue` (Comment on an issue) | changes | Adds a comment to an issue or pull request. |
| `create_issue` (Create an issue) | changes | Opens an issue in a repository. |
| `invite_member` (Invite a member) | changes | Invites a person to the organisation, by GitHub username or by email. |
| `list_members` (List members) | reads | Lists the members of the organisation, a page at a time. |
| `list_teams` (List teams) | reads | Lists the teams of the organisation, a page at a time. |
| `remove_from_team` (Remove from a team) | changes | Removes a person from a team. |
| `remove_member` (Remove a member) | changes | Removes a person from the organisation, with their access to its repositories. |

**Privacy defaults** on this connector's connections

- personal: `name`
- identifier: `comment_id`, `id`, `login`, `next_page`, `number`, `slug`, `team_slug`, `url`, `username`
- organisational: `invited`, `privacy`, `removed`, `role`
- holds text people outside an AI session can write

<a id="gitlab"></a>

## GitLab

GitLab users, groups and issues: find users, manage group members, open issues and comment on them, block and unblock users.

Key `gitlab`, declarative module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. In GitLab, create a user for incentru, or use a service account.
2. Create an access token for it with the api scope. Blocking users and changing group members need an administrator or an owner of the group.
3. Give the GitLab address and the token in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (GitLab address) | url | required | The address of your GitLab server, such as https://gitlab.example.org. |
| `access_token` (Access token) | string | required, secret | A personal or group access token, made under the user menu, Preferences, Access tokens, with the api scope. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Verify the TLS certificate) | boolean | advanced | Turn off only for a test server with a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, for a server whose certificate is signed by a private authority. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_issue_comment` (Comment on an issue) | changes | Adds a comment to an issue. |
| `add_to_group` (Add to a group) | changes | Adds a user to a group with an access level. |
| `block_user` (Block a user) | changes | Blocks a user, who then cannot sign in. |
| `create_issue` (Create an issue) | changes | Opens an issue in a project. |
| `find_user` (Find a user) | reads | Finds users by exact username or by a search text. |
| `list_group_members` (List group members) | reads | Lists the members of a group, with their access level, a page at a time. |
| `remove_from_group` (Remove from a group) | changes | Removes a user from a group. |
| `unblock_user` (Unblock a user) | changes | Lets a blocked user sign in again. |

**Privacy defaults** on this connector's connections

- personal: `name`
- identifier: `group_id`, `id`, `issue_iid`, `next_page`, `note_id`, `url`, `user_id`, `username`
- organisational: `access_level`, `added`, `blocked`, `found`, `removed`
- holds text people outside an AI session can write

<a id="google_workspace"></a>

## Google Workspace

Google Workspace users, groups and organisational units: look up, create, suspend, move and change group members.

Key `google_workspace`, declarative module, version 1.1.1, published by incentru. Capabilities: test, discover, search.

**Setup**

1. In a Google Cloud project, create a service account and download a JSON key for it.
2. Turn on the Admin SDK API for that project and enable domain-wide delegation on the service account.
3. In the Admin console, under API controls, authorise the service account's client ID for the user, group, group member and organisational unit scopes of the Directory API.
4. Choose an administrator account for incentru to act as; it needs the user and group management privileges for the actions you use.
5. Give the key and the administrator's email in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `service_account_json` (Service account key) | text | secret | The JSON key file of a service account that has domain-wide delegation, pasted whole. |
| `subject` (Administrator to act as) | string |  | The email of the Google Workspace administrator the service account acts for. |
| `customer_id` (Customer ID) | string |  | The ID of your Google Workspace account, shown in the Admin console under Account settings. "my_customer" when empty. |
| `domain` (Domain) | string |  | Limits user and group lists to one domain of the account. All domains when empty. |
| `base_url` (API address) | url | advanced | Only to reach the Directory API through a proxy or a test server; https://admin.googleapis.com/admin/directory/v1 when empty. |
| `auth_url` (Token address) | url | advanced | Only for a key that names no token address (token_uri), to get tokens through a proxy or a test server; https://oauth2.googleapis.com/token when empty. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `create_user` (Create a user) | changes | Creates a user with a name and an optional initial password. |
| `delete_user` (Delete a user) | changes | Deletes a user; Google keeps the account recoverable for a limited time. |
| `get_group` (Get a group) | reads | Reads one group's record. |
| `get_user` (Get a user) | reads | Reads one user's full record. |
| `group_add_member` (Add a group member) | changes | Adds a user to a group; does nothing if they are already a member. |
| `group_remove_member` (Remove a group member) | changes | Removes a user from a group; does nothing if they are not a member. |
| `list_groups` (List groups) | reads | Lists the groups of the account or domain, or the groups one user belongs to. |
| `list_org_units` (List organisational units) | reads | Lists the organisational units of the account. |
| `list_users` (List users) | reads | Lists the users of the account or domain, optionally narrowed by a search query or an organisational unit. |
| `move_user` (Move a user) | changes | Moves a user to another organisational unit. |
| `set_password` (Set a password) | changes | Sets a new password for a user. |
| `suspend_user` (Suspend a user) | changes | Suspends a user so they can no longer sign in. |
| `unsuspend_user` (Unsuspend a user) | changes | Lets a suspended user sign in again. |
| `update_user` (Update a user) | changes | Changes fields of a user. |

**Privacy defaults** on this connector's connections

- credential: `next_page_token`
- personal: `email`, `familyname`, `fullname`, `givenname`, `group`, `groups`, `lastlogintime`, `name`, `primaryemail`, `user`, `users`
- identifier: `group_key`, `id`, `member_key`, `org_unit_path`, `org_units`, `orgunitpath`, `user_key`
- organisational: `changed`, `deleted`, `directmemberscount`, `isadmin`, `moved`, `suspended`

<a id="grafana"></a>

## Grafana

People and teams in Grafana: find and create users, set roles, disable or remove them, and manage team membership.

Key `grafana`, declarative module, version 1.1.1, published by incentru. Capabilities: test.

**Setup**

1. In Grafana create a service account for incentru with the Admin role in the organisation, and add a token to it.
2. Creating, disabling and enabling users uses the server admin API, which a service account token cannot reach: for those actions use the username and password of a server admin instead.
3. Give the server address and the token, or the admin username and password, in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address of your Grafana server, without /api. |
| `token` (Service account token) | string | secret | A token of a Grafana service account with the Admin role, made under Administration, Users and access, Service accounts. Used when set. |
| `username` (Admin username) | string |  | Only when no token is given: the username of a Grafana server admin. |
| `password` (Admin password) | string | secret | Only when no token is given: the password of that admin. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Verify TLS certificate) | boolean | advanced | Turn off only for a test server with a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, for a server whose certificate a private authority signed. Empty uses the system authorities. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_team` (Add a person to a team) | changes | Adds a person to a team. Nothing changes if they are already in it. |
| `create_user` (Create a person) | changes | Creates a user, and sets the role in the organisation when one is given. |
| `delete_user` (Delete a person) | changes | Deletes a user from Grafana, with their memberships in every organisation and team. |
| `disable_user` (Disable a person) | changes | Disables a user so they cannot sign in. |
| `enable_user` (Enable a person) | changes | Enables a disabled user. |
| `find_user` (Find a person) | reads | Finds the person in the organisation whose login or email is the one given. |
| `list_teams` (List teams) | reads | Lists the teams in the organisation, a page at a time. |
| `list_users` (List people) | reads | Lists the people in the organisation, a page at a time. |
| `remove_from_org` (Remove a person from the organisation) | changes | Removes a person from the organisation. Grafana deletes a user who belongs to no other organisation. For someone who is not a member, nothing changes and removed is false. |
| `remove_from_team` (Remove a person from a team) | changes | Removes a person from a team. Nothing changes if they are not in it. |
| `set_role` (Set a role) | changes | Sets a person's role in the organisation. |

**Privacy defaults** on this connector's connections

- personal: `email`, `name`, `team`
- identifier: `id`, `login`, `user_id`
- organisational: `added`, `deleted`, `found`, `member_count`, `next_page`, `removed`, `role`

<a id="http"></a>

## HTTP API

Calls any HTTP API under a base address, with the credentials of the connection kept on this machine.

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

Issues in Jira: create, read, search, comment on, assign and move issues through their workflow, and find people.

Key `jira`, declarative module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. Create an Atlassian account for incentru, or use an existing one.
2. Give it access to the projects the actions use, with permission to browse, create and edit issues, add comments, assign and transition issues.
3. Signed in as that account, create an API token in the Atlassian account settings.
4. Give the site address, the account email and the token in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Site address) | url | required | The address of your Jira site. |
| `email` (Account email) | string |  | The email address of the Jira account incentru acts as. |
| `api_token` (API token) | string | secret | An API token of that account, made in the Atlassian account settings under Security, API tokens. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_comment` (Add a comment) | changes | Adds a comment to an issue. |
| `assign_issue` (Assign an issue) | changes | Assigns an issue to a person, or removes the assignee when no account is given. |
| `create_issue` (Create an issue) | changes | Creates an issue in a project and returns its key and link. |
| `find_user` (Find a person) | reads | Finds people by name or email. |
| `get_issue` (Get an issue) | reads | Reads an issue: title, status, type, project, assignee, priority and labels. |
| `list_transitions` (List transitions) | reads | Lists the workflow steps an issue can move to now. |
| `search_issues` (Search issues) | reads | Finds issues with a JQL query, a page at a time. |
| `transition_issue` (Move an issue) | changes | Moves an issue through a workflow step, given by its id or name. |

**Privacy defaults** on this connector's connections

- personal: `assignee`, `display_name`, `email`, `name`
- identifier: `account_id`, `assignee_account_id`, `comment_id`, `id`, `issue_key`, `key`, `project_key`, `url`
- text: `labels`, `summary`
- organisational: `assigned`, `found`, `issue_type`, `priority`, `to`, `transitioned`
- holds text people outside an AI session can write

<a id="keycloak"></a>

## Keycloak

Keycloak users, groups, realm roles and user federation: find, create, change, disable, set passwords, manage membership.

Key `keycloak`, declarative module, version 1.0.2, published by incentru. Capabilities: test, discover, classify, search.

**Setup**

1. Preferred: in the realm, create a client for incentru with Client authentication and Service accounts roles turned on.
2. Under the client's Service account roles, add the realm-management roles manage-users and view-users; add query-groups and view-realm if the actions need to list groups and roles.
3. Copy the client ID and the secret from the Credentials tab into the connection. Alternatively use an admin user and password.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `server_url` (Server address) | url |  | The address people open Keycloak at, without the /admin path. Add the context path if Keycloak runs under one. |
| `realm` (Realm) | string |  | The realm whose users and groups the actions manage: its name in the realm list. |
| `auth_realm` (Sign-in realm) | string | advanced | The realm the account or client signs in to, when it is not the managed realm (often master); the managed realm when empty. |
| `client_id` (Client ID) | string |  | The client used to sign in: the service account client when there is a client secret, otherwise a public client such as admin-cli. admin-cli when empty. |
| `client_secret` (Client secret) | string | secret | The secret of a client with service accounts enabled, from the client Credentials tab. Use it instead of a username and password. |
| `username` (Admin username) | string |  | A user that may manage the realm, when signing in as a user instead of with a client secret. |
| `password` (Admin password) | string | secret | The password of that user. |
| `verify_tls` (Check the TLS certificate) | boolean | advanced | Turn off only for a test system with a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | The PEM certificate of the authority that signed the server certificate, when it is not a public one. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `assign_realm_role` (Assign a realm role) | changes | Gives a user a realm role. |
| `create_user` (Create a user) | changes | Creates a user in the realm and returns its id. Extra fields are merged into the record. |
| `delete_user` (Delete a user) | changes | Deletes a user and its data from the realm. This cannot be undone. |
| `disable_user` (Disable a user) | changes | Stops a user from signing in, keeping the account. |
| `enable_user` (Enable a user) | changes | Lets a user sign in again. |
| `get_group` (Get a group) | reads | Reads one group's full record. |
| `get_user` (Get a user) | reads | Reads one user's full record, with attributes. |
| `group_add_member` (Add a user to a group) | changes | Makes a user a member of a group. Does nothing when the user already is one. |
| `group_remove_member` (Remove a user from a group) | changes | Removes a user from a group. Does nothing when the user is not a member. |
| `list_groups` (List groups) | reads | Lists the realm's top-level groups, optionally matching a search text. |
| `list_realm_roles` (List realm roles) | reads | Lists the roles defined in the realm. |
| `list_user_federations` (List user federations) | reads | Lists the external user directories (such as LDAP) the realm is linked to. |
| `list_users` (List users) | reads | Lists the realm's users, optionally matching a search text, fetching as many pages as max needs, optionally with each user's groups. Returns the full records and a short row for each. |
| `remove_realm_role` (Remove a realm role) | changes | Takes a realm role away from a user. |
| `set_password` (Set a password) | changes | Sets a user's password, optionally to be changed at the next sign-in. |
| `sync_federation` (Sync a user federation) | changes | Starts a synchronisation of users from a linked directory and returns Keycloak's result. |
| `update_user` (Update a user) | changes | Changes fields of a user. Fields not named stay as they are; attributes are merged. |

**Privacy defaults** on this connector's connections

- personal: `email`, `federations`, `firstname`, `group`, `groups`, `lastname`, `name`, `result`, `role_name`, `roles`, `user`, `users`
- identifier: `federation_id`, `group_id`, `id`, `path`, `providerid`, `user_id`, `username`
- organisational: `action`, `assigned`, `changed`, `deleted`, `removed`

<a id="ldap"></a>

## LDAP and Active Directory

Searches and changes entries, groups and passwords in an LDAP directory or Active Directory.

Key `ldap`, builtin module, version 1.0.0, published by incentru. Capabilities: test, discover, classify, search.

**Setup**

1. Ask your IT administrator for the directory address, or find it in your domain settings.
2. Create a dedicated account for incentru in the directory, and note its full name (bind DN) for the sign-in account.
3. To search only, give the account read access to the entries it should see.
4. To change entries, give it write rights only on the folder you enter under Where to search; changes outside it are refused.
5. To reset passwords or enable, disable and unlock accounts, give it the matching rights (reset password, or write to userAccountControl or lockoutTime).

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `uri` (Directory address) | string | required | The address of your directory server. Use ldaps:// followed by the server name for a protected connection (port 636), or ldap:// for a plain one (port 389). The port is added for you when you leave it out. Your IT administrator can tell you the server name. |
| `bind_dn` (Sign-in account) | string | required | The full name (bind DN) of the account incentru signs in with, for example cn=incentru,ou=Service Accounts,dc=example,dc=org. Use a dedicated account made for this, not a person's account. |
| `bind_password` (Password) | string | required, secret | The password of the sign-in account. |
| `base_dn` (Where to search (base DN)) | string |  | The part of the directory to search, for example dc=example,dc=org for everything. It is also the limit for changes: nothing outside it can be changed. If you leave it empty, each search must say where to look. |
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
| `clone` (Clone an entry) | changes | Creates a new entry from a copy of an existing one's attributes, with changes, and optionally adds it to the same groups. |
| `delete` (Delete an entry) | changes | Deletes one entry. |
| `disable` (Disable an account) | changes | Disables an Active Directory account. |
| `enable` (Enable an account) | changes | Enables an Active Directory account. |
| `find_available` (Find an available value) | reads | Finds the first value of an attribute no entry has yet: the candidate, then the candidate with 2, 3 and so on added. |
| `group_add_member` (Add a group member) | changes | Adds an entry to a group. Nothing changes when it is already a member. |
| `group_remove_member` (Remove a group member) | changes | Removes an entry from a group. Nothing changes when it is not a member. |
| `modify` (Modify an entry) | changes | Replaces, adds or deletes attribute values on an entry. The answer shows the values before the change. |
| `move` (Move an entry) | changes | Moves an entry into another container, keeping its name. |
| `search` (Search entries) | reads | Searches the directory with a filter and returns the matching entries and their attributes. Password attributes are never returned. |
| `set_password` (Set a password) | changes | Sets the password of an account. The password is not returned. |
| `unlock` (Unlock an account) | changes | Clears the lockout of an Active Directory account. |

**Privacy defaults** on this connector's connections

- personal: `attributes`, `before`, `rows`, `value`
- identifier: `attribute`, `dn`, `group_dn`, `member_dn`, `new_dn`
- text: `comment`, `description`, `info`
- organisational: `changed`, `deleted`, `departmentnumber`, `employeetype`, `modified`, `moved`, `o`, `ou`, `replayed_memberships`, `tries`
- `cn` hides behind a `name` placeholder
- `uid` hides behind a `name` placeholder
- recommended preset for new connections: `hide-people`

<a id="llm"></a>

## The model

Asks a language model through an OpenAI-compatible API, such as a local server, and lists its models.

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

<a id="matrix"></a>

## Matrix

Matrix rooms and Synapse users: send messages, invite or remove people, and create or deactivate users.

Key `matrix`, declarative module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. Create a Matrix user for incentru. Make it a Synapse server administrator if it should manage users or add people to rooms.
2. Sign in as that user and copy its access token.
3. Invite the user to the rooms it should send messages to or manage.
4. Give the homeserver address, the token and the server name in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Homeserver address) | url | required | The address of your Matrix homeserver. |
| `access_token` (Access token) | string | required, secret | The access token of the Matrix user incentru acts as. In a Matrix client it is under Settings, Help and About, Advanced. |
| `server_name` (Server name) | string |  | The part after the colon in your Matrix IDs; lets actions take a short user name such as ada instead of @ada:example.org. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Verify the TLS certificate) | boolean | advanced | Check the server certificate. Leave on unless the server uses a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, when the server certificate is signed by a private authority. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_room` (Add a user to a room) | changes | Makes a user join a room without an invitation. Needs a server administrator. |
| `create_user` (Create a user) | changes | Creates a user, or updates it if it exists. Needs a server administrator. |
| `deactivate_user` (Deactivate a user) | changes | Deactivates a user so that they can no longer sign in. Needs a server administrator. |
| `get_user` (Get a user) | reads | Reads a user's display name, status and email addresses from the homeserver. Needs a server administrator. |
| `invite_to_room` (Invite a user to a room) | changes | Invites a user to a room. Nothing changes if they are already in it. |
| `list_room_members` (List room members) | reads | Lists the users in a room. Needs a server administrator. |
| `list_users` (List users) | reads | Lists the users of the homeserver, a page at a time. Needs a server administrator. |
| `remove_from_room` (Remove a user from a room) | changes | Removes a user from a room. |
| `send_message` (Send a message) | changes | Sends a text message to a room. |

**Privacy defaults** on this connector's connections

- personal: `display_name`, `emails`
- identifier: `event_id`, `members`, `next_from`, `room_id`, `user_id`
- organisational: `added`, `admin`, `deactivated`, `found`, `invited`, `removed`, `sent`
- holds text people outside an AI session can write

<a id="mattermost"></a>

## Mattermost

Mattermost chat: post messages, list channels, manage channel members and user accounts.

Key `mattermost`, declarative module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. Create a bot account for incentru under Integrations, Bot Accounts, or use a user.
2. For the user actions give it the system role that manages users; for posting and channel members, make it a member of those channels or give it a role that may manage them.
3. Create a personal access token for it and give the token and the server address.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address people open Mattermost at, without /api. |
| `access_token` (Access token) | string | required, secret | A personal access token of a user or bot, made under the profile or in the integrations settings. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Check the TLS certificate) | boolean | advanced | Turn off only for a test system with a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | The PEM certificate of the authority that signed the server certificate, when it is not a public one. |

**Actions**

| Action | | What it does |
|---|---|---|
| `activate_user` (Activate a user) | changes | Lets a deactivated user sign in again. |
| `add_to_channel` (Add a user to a channel) | changes | Makes a user a member of a channel. |
| `create_user` (Create a user) | changes | Creates a user account. |
| `deactivate_user` (Deactivate a user) | changes | Deactivates a user so they cannot sign in. Their posts stay. |
| `find_user_by_email` (Find a user by email) | reads | Finds the user with the email address given. |
| `list_channels` (List channels) | reads | Lists a team's public channels, a page at a time. |
| `post_message` (Post a message) | changes | Posts a message to a channel, or as a reply in a thread. |
| `remove_from_channel` (Remove a user from a channel) | changes | Removes a user from a channel. |

**Privacy defaults** on this connector's connections

- personal: `display_name`, `email`, `first_name`, `last_name`, `name`
- identifier: `channel_id`, `id`, `post_id`, `user_id`, `username`
- text: `purpose`
- organisational: `added`, `deactivated`, `found`, `next_page`, `posted`, `removed`
- holds text people outside an AI session can write

<a id="microsoft_teams"></a>

## Microsoft Teams

Posts messages to a Microsoft Teams channel through a workflow that accepts webhook requests.

Key `microsoft_teams`, declarative module, version 1.1.0, published by incentru. Capabilities: none.

**Setup**

1. In Teams, open the channel that should receive the messages and add a workflow that posts a card when a webhook request arrives.
2. Copy the address of the workflow trigger once it is saved.
3. Give the address in the connection. It lets incentru post to that one channel and nothing else.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `webhook_url` (Workflow address) | url | required | The address of a Teams workflow that starts on a webhook request and posts to a channel. Anyone who has it can post to the channel. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `send_message` (Send a message) | changes | Posts a card with an optional title and an optional link button to the channel. |

**Privacy defaults** on this connector's connections

- organisational: `sent`
- holds text people outside an AI session can write

<a id="nextcloud"></a>

## Nextcloud

People and groups in Nextcloud: find, create, change, disable and delete accounts, and manage group membership.

Key `nextcloud`, declarative module, version 1.0.2, published by incentru. Capabilities: test.

**Setup**

1. Create a Nextcloud account for incentru and add it to the admin group, or make it a subadmin of the groups it should manage.
2. Signed in as that account, open Personal settings, Security, and create an app password.
3. Give the server address, the username and the app password in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address of your Nextcloud server. |
| `username` (Admin username) | string |  | The username of an administrator account, or of a subadmin for the groups it manages. |
| `password` (App password) | string | secret | An app password for that account, made under Personal settings, Security, Devices and sessions. The account password also works. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Verify TLS certificate) | boolean | advanced | Turn off only for a test server with a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, for a server whose certificate a private authority signed. Empty uses the system authorities. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_to_group` (Add a person to a group) | changes | Adds an account to a group. |
| `create_group` (Create a group) | changes | Creates a group. |
| `create_user` (Create a person) | changes | Creates an account. Give a password, or an email address for Nextcloud to send a link to set one. |
| `delete_user` (Delete a person) | changes | Deletes an account and its files. |
| `disable_user` (Disable a person) | changes | Disables an account so the person cannot sign in. Their files are kept. |
| `enable_user` (Enable a person) | changes | Enables a disabled account. |
| `find_users` (Find people) | reads | Lists the accounts matching a search text, a page at a time. |
| `get_user` (Get a person) | reads | Reads one person's account: name, email, state, groups and last login. |
| `list_group_members` (List the members of a group) | reads | Lists the account ids in a group. |
| `list_groups` (List groups) | reads | Lists the groups matching a search text, a page at a time. |
| `remove_from_group` (Remove a person from a group) | changes | Removes an account from a group. |
| `update_user` (Change a person) | changes | Changes an account's display name, email address or storage quota. |

**Privacy defaults** on this connector's connections

- personal: `display_name`, `email`, `last_login`
- identifier: `group_id`, `groups`, `members`, `user_id`
- organisational: `added`, `deleted`, `found`, `next_offset`, `removed`
- holds text people outside an AI session can write

<a id="noop"></a>

## No-op

Does nothing and reports success. Useful as a step that stands for a real action.

Key `noop`, builtin module, version 1.0.0, published by incentru. Capabilities: none.

**Setup**

1. Nothing to set up: the connector has no connection settings and reaches no other system.

**Actions**

| Action | | What it does |
|---|---|---|
| `noop` (Do nothing) | reads | Changes nothing anywhere and answers ok. |

<a id="ntfy"></a>

## ntfy

Sends push notifications to ntfy topics, on ntfy.sh or your own server.

Key `ntfy`, declarative module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. For a protected topic, create a ntfy user for incentru, or an access token for an existing one.
2. Give that user write access to the topics incentru should publish to, and no read access.
3. Give the server address and the token, or the username and password, in the connection. Open topics need neither.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url |  | The address of your ntfy server; https://ntfy.sh when empty. |
| `token` (Access token) | string | secret | An access token of the ntfy user to publish as. Use it, or a username and password, when the topic is protected. |
| `username` (Username) | string |  | The ntfy user to publish as, with the password. Leave both empty for open topics or when you use a token. |
| `password` (Password) | string | secret | The password of that user. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Check the TLS certificate) | boolean | advanced | Leave on. Turn off only for a test server with a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate of the authority that signed the server certificate, when it is not a public one. |

**Actions**

| Action | | What it does |
|---|---|---|
| `send_notification` (Send a notification) | changes | Publishes a notification to a topic, with an optional title, priority, tags and link. |

**Privacy defaults** on this connector's connections

- identifier: `message_id`, `topic`
- organisational: `sent`

<a id="okta"></a>

## Okta

Okta accounts and groups: find, create, change, suspend and delete users, reset passwords, and manage group members.

Key `okta`, declarative module, version 1.0.1, published by incentru. Capabilities: test, discover, search.

**Setup**

1. In the Okta admin console, create an API token under Security, API, Tokens, or an API services app with a client secret.
2. Use an administrator role that can manage users and groups, such as a group administrator for the groups concerned.
3. For an app, grant the scopes okta.users.read, okta.users.manage, okta.groups.read and okta.groups.manage.
4. Give the Okta address and either the token or the client ID and secret in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `org_url` (Okta address) | url | required | The address of your Okta organisation, such as https://example.okta.com. |
| `api_token` (API token) | string | secret | An API token created in the Okta admin console under Security, API, Tokens. Use this or the app credentials below. |
| `client_id` (Client ID) | string |  | The client ID of an API services app in Okta. Use with the client secret instead of an API token. |
| `client_secret` (Client secret) | string | secret | The client secret of the same app. |
| `scopes` (Scopes) | string | advanced | The scopes requested for the app, separated by spaces; okta.users.manage okta.groups.manage okta.users.read okta.groups.read when empty. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `activate_user` (Activate a user) | changes | Activates a user without sending an email. |
| `create_user` (Create a user) | changes | Creates a user, optionally with a password, and activates it unless told not to. |
| `deactivate_user` (Deactivate a user) | changes | Deactivates a user without sending an email. |
| `delete_user` (Delete a user) | changes | Deactivates a user if needed and deletes it permanently. |
| `get_group` (Get a group) | reads | Reads one group's full Okta record. |
| `get_user` (Get a user) | reads | Reads one user's full Okta record. |
| `group_add_member` (Add a group member) | changes | Adds a user to a group. |
| `group_remove_member` (Remove a group member) | changes | Removes a user from a group; it is not an error when the user is not a member. |
| `list_groups` (List groups) | reads | Lists Okta groups, optionally matching a search text. Returns a page and a cursor for the next one. |
| `list_users` (List users) | reads | Lists Okta users, optionally filtered by an Okta expression or a search text, fetching as many pages as the limit needs, optionally with each user's groups. Returns the users and a cursor to continue from. |
| `set_password` (Set a password) | changes | Sets a new password for a user. |
| `suspend_user` (Suspend a user) | changes | Suspends a user, who then cannot sign in until unsuspended. |
| `unsuspend_user` (Unsuspend a user) | changes | Lets a suspended user sign in again. |
| `update_user` (Update a user) | changes | Changes profile attributes of a user. |

**Privacy defaults** on this connector's connections

- personal: `email`, `firstname`, `lastname`, `name`, `user`, `users`
- identifier: `group_id`, `id`, `login`, `next_after`, `user_id`
- text: `group`, `groups`
- organisational: `activated`, `changed`, `created`, `deactivated`, `deleted`, `suspended`

<a id="pagerduty"></a>

## PagerDuty

Sends alerts to PagerDuty through an Events API v2 integration: trigger, acknowledge and resolve.

Key `pagerduty`, declarative module, version 1.0.1, published by incentru. Capabilities: none.

**Setup**

1. In PagerDuty, open the service that should receive the alerts, or create one.
2. On its Integrations tab add an integration of type Events API v2.
3. Copy its integration key into the connection. That key is all the actions need.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `routing_key` (Integration key) | string | required, secret | The integration key of an Events API v2 integration on a service, shown on the service's Integrations tab. |
| `base_url` (Events address) | url | advanced | Only when PagerDuty gives your account another events address; https://events.pagerduty.com when empty. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `acknowledge_alert` (Acknowledge an alert) | changes | Marks an open alert as being worked on. |
| `resolve_alert` (Resolve an alert) | changes | Closes an alert. |
| `trigger_alert` (Trigger an alert) | changes | Opens an alert, or adds to the open one with the same dedup key, on the service of the integration. |

**Privacy defaults** on this connector's connections

- identifier: `dedup_key`
- organisational: `acknowledged`, `resolved`, `triggered`
- holds text people outside an AI session can write

<a id="redmine"></a>

## Redmine

Redmine issues, users, and project memberships: create and update issues, manage users, and list projects.

Key `redmine`, declarative module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. Under Administration, Settings, API, switch on the REST web service.
2. Create a Redmine user for incentru. Make it an administrator if it should manage users; otherwise a member of the projects it works in is enough.
3. Signed in as that user, open My account and show the API access key.
4. Give the server address and the key in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address of your Redmine server, without a path. |
| `api_key` (API key) | string | required, secret | The REST API key of the Redmine user incentru acts as, shown on that user's My account page. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Verify the TLS certificate) | boolean | advanced | Check the server certificate. Leave on unless the server uses a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, when the server certificate is signed by a private authority. |

**Actions**

| Action | | What it does |
|---|---|---|
| `add_project_member` (Add a project member) | changes | Adds a user to a project with a role. Nothing changes if they already are a member. |
| `create_issue` (Create an issue) | changes | Creates an issue in a project, with an optional tracker, priority and assignee. |
| `create_user` (Create a user) | changes | Creates a Redmine user. A password is generated unless one is given. |
| `find_user` (Find a user) | reads | Finds the user whose login or email is the one given. |
| `get_issue` (Get an issue) | reads | Reads one issue: title, text, status, tracker, priority, author and assignee. |
| `list_projects` (List projects) | reads | Lists the projects, a page at a time. |
| `lock_user` (Lock a user) | changes | Locks a user so that they can no longer sign in. |
| `remove_project_member` (Remove a project member) | changes | Removes a user from a project. Nothing changes if they are not a member. |
| `unlock_user` (Unlock a user) | changes | Unlocks a locked user so that they can sign in again. |
| `update_issue` (Update an issue) | changes | Adds a note to an issue, or changes its status, priority or assignee. |

**Privacy defaults** on this connector's connections

- personal: `assigned_to`, `author`, `email`, `first_name`, `last_name`, `name`
- identifier: `id`, `identifier`, `issue_id`, `login`, `next_offset`, `project`, `user_id`
- text: `description`, `subject`
- organisational: `added`, `done_ratio`, `found`, `priority`, `removed`, `role`, `status`, `tracker`
- holds text people outside an AI session can write

<a id="scim"></a>

## SCIM

Users and groups of any system with a SCIM 2.0 API: find, create, activate, deactivate and delete users, and manage group members.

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
| `add_to_group` (Add to a group) | changes | Adds a user to a group. |
| `create_user` (Create a user) | changes | Creates a user, active unless told otherwise. |
| `deactivate_user` (Deactivate a user) | changes | Marks a user inactive, so the user can no longer sign in. |
| `delete_user` (Delete a user) | changes | Deletes a user; it is not an error when the user does not exist. |
| `find_group` (Find a group) | reads | Finds one group by its exact name. |
| `find_user` (Find a user) | reads | Finds one user by user name or by email address. |
| `get_user` (Get a user) | reads | Reads one user by id; found is false when there is no such user. |
| `remove_from_group` (Remove from a group) | changes | Removes a user from a group. |

**Privacy defaults** on this connector's connections

- personal: `display_name`, `email`, `family_name`, `given_name`, `name`
- identifier: `external_id`, `group_id`, `user_id`, `user_name`
- organisational: `added`, `deleted`, `found`, `removed`
- recommended preset for new connections: `hide-people`

<a id="secret"></a>

## Password generator

Generates a random password on this machine and hands back only a sealed reference to it.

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

ServiceNow incidents and users: create and update incidents, read and query any table, and manage user accounts.

Key `servicenow`, declarative module, version 1.0.0, published by incentru. Capabilities: test.

**Setup**

1. In ServiceNow, create a user for incentru, an integration account that signs in only through the API.
2. Give it the roles to read the tables you query, to create and update incidents (itil), and to change users (user_admin) if you use the user actions.
3. Give the instance address, the user name and the password in the connection.
4. To use OAuth instead of basic sign-in, register an OAuth application under System OAuth and add its client ID and secret.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Instance address) | url | required | The address of your ServiceNow instance, such as https://example.service-now.com. |
| `username` (Username) | string |  | The user name of the integration account incentru signs in as. |
| `password` (Password) | string | secret | The password of that account. |
| `client_id` (OAuth client ID) | string |  | Only when you sign in with OAuth: the client ID of an OAuth application registered in the instance, under System OAuth, Application Registry. |
| `client_secret` (OAuth client secret) | string | secret | The client secret of the same OAuth application. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `create_incident` (Create an incident) | changes | Opens a new incident. |
| `create_user` (Create a user) | changes | Creates an active user account. |
| `deactivate_user` (Deactivate a user) | changes | Deactivates a user account and locks it out. |
| `find_user` (Find a user) | reads | Finds a user by user name or email address. |
| `get_record` (Get a record) | reads | Reads one record of any table by its sys_id, with reference fields shown as readable values. |
| `query_table` (Query a table) | reads | Lists records of any table that match an encoded query, a page at a time. |
| `update_incident` (Update an incident) | changes | Changes the state of an incident, adds a work note or a comment, or assigns it. |

**Privacy defaults** on this connector's connections

- personal: `email`, `first_name`, `last_name`, `record`, `records`, `title`
- identifier: `next_offset`, `number`, `sys_id`, `user_name`
- text: `close_notes`, `comments`, `description`, `short_description`, `work_notes`
- organisational: `found`
- holds text people outside an AI session can write

<a id="slack"></a>

## Slack

Slack: send messages, find people by email, and list, create and manage channel members.

Key `slack`, declarative module, version 1.0.0, published by incentru. Capabilities: test.

**Setup**

1. Create a Slack app for your workspace and add a bot user to it.
2. Under OAuth and Permissions, add the bot scopes the actions need: chat:write to send messages, users:read.email to find people, channels:read (and groups:read for private channels) to list channels, and channels:manage (groups:write for private channels) to create channels and change members.
3. Install the app to the workspace and copy the bot user OAuth token.
4. Invite the bot to the channels it should post in or manage.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `bot_token` (Bot token) | string | required, secret | The bot user OAuth token of your Slack app; it starts with xoxb-. Find it under OAuth and Permissions. |
| `base_url` (API address) | url | advanced | Only when Slack gives your workspace another API address; https://slack.com/api when empty. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `create_channel` (Create a channel) | changes | Creates a public or private channel. |
| `find_user_by_email` (Find a user by email) | reads | Finds the workspace member with an email address. |
| `invite_to_channel` (Invite to a channel) | changes | Adds a user to a channel. |
| `list_channels` (List channels) | reads | Lists channels of the workspace, a page at a time. |
| `remove_from_channel` (Remove from a channel) | changes | Removes a user from a channel. |
| `send_message` (Send a message) | changes | Posts a message to a channel, or as a reply in a thread. |

**Privacy defaults** on this connector's connections

- credential: `next_cursor`
- personal: `email`, `name`, `real_name`
- identifier: `channel_id`, `channel`, `id`, `ts`, `user_id`
- organisational: `changed`, `deleted`, `found`, `is_archived`, `is_private`, `num_members`, `sent`
- holds text people outside an AI session can write

<a id="smtp"></a>

## SMTP mail

Sends email through an SMTP relay, as the sender address of the connection.

Key `smtp`, builtin module, version 1.0.0, published by incentru. Capabilities: test.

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
| `password` (Password) | string | secret | The password for signing in to the mail server. Some providers (for example Gmail or Microsoft 365) require an app password instead of your normal password. |
| `port` (Port) | integer | advanced | The port of the mail server. 587 when empty, the usual one for a protected connection. Some servers use 465 with Protected from the start. |
| `security` (Connection protection) | select | advanced | How the connection to the mail server is protected. Upgrade to protected (STARTTLS) when empty. |
| `username` (User name) | string |  | The name used to sign in to the mail server, often the full email address. Leave empty when the server needs no sign-in. Signing in needs a protected connection. |

**Actions**

| Action | | What it does |
|---|---|---|
| `send` (Send an email) | changes | Sends one plain-text email, or a text and HTML email, to the recipients given. The sender is the connection address. |

**Privacy defaults** on this connector's connections

- personal: `recipients`
- organisational: `sent`

<a id="snipe_it"></a>

## Snipe-IT

Assets and people in Snipe-IT: find and list assets, check them in and out, and manage people.

Key `snipe_it`, declarative module, version 1.0.0, published by incentru. Capabilities: test.

**Setup**

1. Create a Snipe-IT user for incentru with permission to view and check out assets, and to create and edit users if those actions are used.
2. Signed in as that user, open the account menu, choose Manage API Keys and create a personal token.
3. Give the server address and the token in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Server address) | url | required | The address of your Snipe-IT server, without /api. |
| `api_key` (API key) | string | required, secret | A personal API token of the Snipe-IT user incentru acts as, made under the account menu, Manage API Keys. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |
| `verify_tls` (Verify TLS certificate) | boolean | advanced | Turn off only for a test server with a self-signed certificate; on when empty. |
| `ca_cert` (CA certificate) | text | advanced | A PEM certificate authority to trust, for a server whose certificate a private authority signed. Empty uses the system authorities. |

**Actions**

| Action | | What it does |
|---|---|---|
| `check_in_asset` (Check in an asset) | changes | Checks an asset back in. Nothing changes if nobody has it. |
| `check_out_asset` (Check out an asset) | changes | Checks an asset out to a person. |
| `create_user` (Create a person) | changes | Creates a person in Snipe-IT who can have assets checked out to them, and optionally sign in. |
| `find_asset` (Find an asset) | reads | Finds an asset by its tag and returns its model, status and who has it. |
| `find_user` (Find a person) | reads | Finds the person whose username or email is the one given. |
| `list_assets` (List assets) | reads | Lists assets, optionally those matching a search text, a page at a time. |
| `list_user_assets` (List the assets of a person) | reads | Lists the assets checked out to one person. |
| `set_sign_in` (Allow or block sign-in) | changes | Sets whether a person may sign in to Snipe-IT. |

**Privacy defaults** on this connector's connections

- personal: `assigned_to`, `email`, `name`
- identifier: `asset_id`, `asset_tag`, `assigned_to_id`, `serial`, `user_id`, `username`
- organisational: `assets_count`, `assigned_type`, `can_sign_in`, `checked_in`, `checked_out`, `found`, `model`, `next_offset`, `was_checked_out`

<a id="sql"></a>

## SQL database

Reads and writes a PostgreSQL, MySQL or SQL Server database with parameterised statements and table actions.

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

<a id="zendesk"></a>

## Zendesk

Zendesk tickets and users: create, read and update tickets, and find, create and suspend users.

Key `zendesk`, declarative module, version 1.0.1, published by incentru. Capabilities: test.

**Setup**

1. Create an agent in Zendesk for incentru. Make it an administrator if it should create or suspend users; an agent is enough for tickets.
2. In the Admin Center, open Apps and integrations, APIs, Zendesk API and switch on token access.
3. Add an API token and copy it; it is shown once.
4. Give the account address, the agent's email address and the token in the connection.

**Connection fields**

| Field | Type | | What it is |
|---|---|---|---|
| `base_url` (Account address) | url | required | The address of your Zendesk account, without a path. |
| `email` (Email address) | string |  | The email address of the Zendesk user incentru acts as. |
| `api_token` (API token) | string | secret | An API token made in the Admin Center, under Apps and integrations, APIs, Zendesk API. |
| `timeout_s` (Timeout (seconds)) | integer | advanced | How long a request may take before it fails; 30 when empty. |

**Actions**

| Action | | What it does |
|---|---|---|
| `create_ticket` (Create a ticket) | changes | Creates a ticket with a first comment, and optionally a requester, priority and tags. |
| `create_user` (Create a user) | changes | Creates a user, by default an end user. |
| `find_user` (Find users) | reads | Searches users by name or email. |
| `get_ticket` (Get a ticket) | reads | Reads one ticket with its requester and assignee. |
| `suspend_user` (Suspend a user) | changes | Suspends a user so that they can no longer sign in. |
| `unsuspend_user` (Unsuspend a user) | changes | Lets a suspended user sign in again. |
| `update_ticket` (Update a ticket) | changes | Adds a comment to a ticket, or changes its status or priority. |

**Privacy defaults** on this connector's connections

- personal: `assignee_email`, `assignee_name`, `email`, `name`, `requester_email`, `requester_name`
- identifier: `assignee_id`, `id`, `requester_id`, `ticket_id`, `user_id`
- text: `description`, `subject`, `tags`
- organisational: `found`, `priority`, `role`, `suspended`
- holds text people outside an AI session can write
- privacy control **Ticket text** (`ticket_text`): sets `subject`, `description` to one of standin, summary, record, real
