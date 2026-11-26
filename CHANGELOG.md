# Changelog

Notable changes to the agent, newest first. Releases are tagged `vX.Y.Z`.

## Unreleased

### Added
- A directory edit can reach the node sealed, so the control plane never sees the entry or the new values. Before the run starts, the node checks that the entry, and a move's new parent, are under one of the base DNs the page allows and that only allowed attributes change.
- Testing a connection now reports, in plain words, what the account may do in the target (create and disable accounts, reset passwords, change group members), how to fix what it may not, and how many people, groups and folders it found. This covers LDAP and Active Directory, Keycloak, Microsoft Entra ID, Okta and Google Workspace; the checks only read. HTTP, SMTP and SQL connections report what they reached and who they signed in as.

### Changed
- `install.sh` is published with each release, so `https://github.com/InCentru/incentru/releases/latest/download/install.sh` works.
- The trust messages and the README point to Organisation → Security → Member approvals in the console, where the administrators' fingerprint is shown.

### Security
- Builds trust releases signed with key `de3d29e071552fce` only.
