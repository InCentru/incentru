# Code signing policy

Which incentru files are signed, by whom, and how to check them.

## Windows programs

Windows shows the publisher of a program in the file's **Properties**, under **Digital Signatures**, and
when you open a setup you downloaded.

- Where the publisher is **SignPath Foundation**: free code signing provided by
  [SignPath.io](https://about.signpath.io/), certificate by [SignPath Foundation](https://signpath.org/).
- Where there is no publisher, the release is not signed for Windows. Compare the file with the release's
  signed checksums instead: see [Verifying a release](install.md#verifying-a-release).

A signed release has a signature on the setup (`incentru_setup_windows_amd64.exe` and
`incentru_setup_windows_arm64.exe`), on `incentru.exe` and `incentru-tray.exe`, and on the uninstaller.
Each of them names the product InCentru and the release's version.

## How a release is built and signed

- Every release is built from a version tag of [this repository](https://github.com/InCentru/incentru)
  by the [release workflow](../.github/workflows/release.yml), on machines GitHub provides. Nothing built on a
  person's computer is signed.
- Only files built from this repository are signed with its name. They include the open-source
  libraries listed in [NOTICE](../NOTICE).
- A person approves each signing. Nothing is signed by a push or a merge alone.
- If a signing is refused, or a signature is not valid, the release stops.

## Who does what

- **Committers and reviewers**, who may change the code and review the changes others propose:
  [the members of InCentru](https://github.com/orgs/InCentru/people).
- **Approvers**, who approve each signing:
  [the owners of InCentru](https://github.com/orgs/InCentru/people?query=role%3Aowner).

A change from anyone else is a pull request that a committer reviews before it is merged.

## Privacy

[Privacy](privacy.md) lists what incentru connects to, by itself and when you ask, and what it keeps.

## Report a problem

If a signed file does something it should not, or a file that claims to be incentru is signed by somebody
else, report it as [SECURITY.md](../SECURITY.md) describes.
