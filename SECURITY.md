# Security

## Reporting a vulnerability

Please do not report security problems in public issues or pull requests.

Use GitHub's private vulnerability reporting for this repository (**Security → Report a vulnerability**).
Include the affected version, what an attacker can do, and steps to reproduce it. We will confirm that we
received the report, keep you informed while we work on it, and credit you in the release notes unless you
ask us not to.

## Supported versions

Until the first stable release, only the latest release receives security fixes.

## What incentru protects

Credentials are opened only on the machine `incentru` runs on, and the AI model gets placeholders
in place of values. [The security model](docs/security-model.md) says who sees what, what the model
can still learn, and what `incentru` does not protect against. [Privacy](docs/privacy.md) lists what it connects to, and the
[code signing policy](docs/code-signing.md) says which files are signed and by whom.
