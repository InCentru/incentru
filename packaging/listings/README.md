# Listings

How a maintainer lists a release where people look for apps. The release workflow writes the files and
keeps them as the artifact `listings` of its run; nothing is submitted by itself. Publish the release on
GitHub first: both listings point at its files.

To write them for any release:

```sh
gh release download v1.2.3 -p checksums.txt
go run ./tools/release listings -version 1.2.3 -checksums checksums.txt -date 2026-01-02 -out listings
python3 packaging/listings/check.py listings   # needs PyYAML and jsonschema
```

`-date` is the day the release was published. A pre-release is not listed.

## winget

`listings/winget/` holds three manifests, in the folders
[microsoft/winget-pkgs](https://github.com/microsoft/winget-pkgs) uses.

1. On Windows, check them and install from them. Installing from a file has to be allowed once, as an
   administrator, with `winget settings --enable LocalManifestFiles`.

   ```powershell
   winget validate --manifest listings\winget\manifests\i\InCentru\InCentru\1.2.3
   winget install --manifest listings\winget\manifests\i\InCentru\InCentru\1.2.3
   incentru version   # in a new terminal
   winget uninstall --id InCentru.InCentru
   ```

2. Copy the `manifests` folder into a fork of microsoft/winget-pkgs and open a pull request with that one
   version. Microsoft's bot asks for its contributor licence agreement on the first one, tests the
   setup, and a moderator reviews it.

The manifests say `RequireExplicitUpgrade`, because InCentru updates itself: `winget upgrade --all` leaves
it alone.

## MCP registry

`listings/server.json` describes the container image `ghcr.io/incentru/incentru`, which an AI tool runs as
described under [In a container](../../docs/ai-tools.md#in-a-container). The registry checks that the
image's label `io.modelcontextprotocol.server.name` has the entry's name, so releases from before the
label can't be listed.

Run the workflow **MCP registry** (`.github/workflows/mcp-registry.yml`) with the version. It writes the
file again from the release and publishes it as `io.github.InCentru/incentru`. A listed version can't be
changed, only hidden, so check `server.json` first.
