# Changelog

Notable changes to the agent, newest first. Releases are tagged `vX.Y.Z`.

## Unreleased

### Added
- Contributors sign the Contributor License Agreement in [CLA.md](CLA.md) with a comment on their pull request; a `cla` check records the signature.
- A bulk run can take its rows from a cohort query whose run data is sealed: the node opens the query's outputs, finds the rows, renames their columns if asked, and prepares each one. A row that does not fit the workflow's inputs fails on its own; the others still run.
- Testing a connection now reports, in plain words, what the account may do in the target (create and disable accounts, reset passwords, change group members), how to fix what it may not, and how many people, groups and folders it found. This covers LDAP and Active Directory, Keycloak, Microsoft Entra ID, Okta and Google Workspace; the checks only read. HTTP, SMTP and SQL connections report what they reached and who they signed in as.

### Changed
- The enrolment name is read from `INCENTRU_NAME` (it was `INCENTRU_AGENT_NAME`) in `install.sh`, `incentru up`, `incentru service install`, the service's settings file and the Helm chart. Help text and the console paths it mentions say node instead of agent.
- `install.sh` is published with each release, so `https://github.com/InCentru/incentru/releases/latest/download/install.sh` works.
- The trust messages and the README point to Organisation → Security → Member approvals in the console, where the administrators' fingerprint is shown.

### Security
- Builds trust releases signed with key `de3d29e071552fce` only.
