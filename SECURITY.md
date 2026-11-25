# Security

## Reporting a vulnerability

Please do not report security problems in public issues or pull requests.

Use GitHub's private vulnerability reporting for this repository (**Security → Report a vulnerability**).
Include the affected version, what an attacker can do, and steps to reproduce it. We will confirm that we
received the report, keep you informed while we work on it, and credit you in the release notes unless you
ask us not to.

## Supported versions

Until the first stable release, only the latest release receives security fixes.

## What the agent protects

- The agent's private keys and the secrets it holds never leave the machine it runs on.
- The agent makes outbound connections only.
- The operator's local egress policy cannot be loosened remotely.
