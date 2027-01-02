# GateKeep

**Let AI coding agents work with your production data, with your approval on every command.**

GateKeep is a local MCP server for macOS that sits between your AI agent and your databases, APIs, and cloud accounts. When an agent wants to run a command, GateKeep holds it and shows you exactly what will run and why. Nothing executes until you approve it. If you reject a command, your reason goes back to the agent so it can try a better one.

![An agent requests customer contact and card details, the user rejects the query in GateKeep, and the agent retries with names and totals only](docs/demo.gif)

<sub>*Not real data</sub>

## Supported platforms and resources

GateKeep runs on **macOS 12 or later**, on both Apple Silicon and Intel Macs. Linux and Windows are not yet supported.

| Category | Resources |
|---|---|
| SQL databases | PostgreSQL, MySQL, ClickHouse |
| NoSQL databases | MongoDB, Redis |
| APIs and cloud | HTTP APIs, AWS (requires the [AWS CLI](https://aws.amazon.com/cli/)) |

## Installation

Install with Homebrew or the DMG, not both.

### Homebrew

```bash
brew install upobir/tap/gatekeep
```

This builds GateKeep from source on your Mac. Start it with:

```bash
gatekeep
```

### DMG

1. Download the latest DMG for your Mac from the [Releases](../../releases) page:

   | Mac | File |
   |---|---|
   | Apple Silicon (M1 or newer) | `GateKeep-<version>-macos-arm64.dmg` |
   | Intel | `GateKeep-<version>-macos-amd64.dmg` |

2. Open the DMG and drag **GateKeep** into **Applications**.
3. Launch GateKeep. Because the app is not notarized by Apple, macOS blocks it the first time. To allow it, open **System Settings → Privacy & Security** and click **Open Anyway**, or remove the quarantine flag from a terminal:

   ```bash
   xattr -dr com.apple.quarantine /Applications/GateKeep.app
   ```

Once running, GateKeep stays in your menu bar. Click its icon to open the web UI at <http://127.0.0.1:8765>, where you manage resources and review commands.

### Updates

GateKeep checks GitHub for new releases at startup. When an update is available, **Get v…** appears in the menu bar menu and takes you to the release page. If you installed with Homebrew, run `brew upgrade gatekeep`, then quit GateKeep from the menu bar and start it again. Your current version is listed in the same menu and in the web UI sidebar. Development builds do not check for updates.

### Verifying a DMG

Every release is built by GitHub Actions directly from this repository. You can use the [GitHub CLI](https://cli.github.com/) to confirm that your DMG is an authentic, unmodified build:

```bash
gh attestation verify GateKeep-<version>-macos-arm64.dmg --repo upobir/GateKeep
```

## Connecting an agent

GateKeep works with any MCP client that supports HTTP servers. Use this endpoint:

```
http://127.0.0.1:8765/mcp
```

For Claude Code, register it with a single command:

```bash
claude mcp add --transport http gatekeep http://127.0.0.1:8765/mcp
```

Next, open **Resources** in the web UI and add the databases and services your agent should be able to reach.

You can attach notes to each resource, such as a description of its schema, naming conventions, or operations to avoid. GateKeep publishes these notes as MCP resources, giving agents the context to write better commands from the start.

## Handling large results

Large results can quickly fill an agent's context window. When a result exceeds 20,000 characters, GateKeep saves it to a temporary JSON file and sends the agent a short preview with the file path. The agent can then read the full result if it needs to.

Nothing is hidden from you: the complete result stays available in GateKeep, marked with a **Truncated** badge and the file path. If you review a result before sending it, GateKeep keeps it in memory. It is saved to history or written to a file only when you send it. If you reject it, it is discarded.

To adjust the threshold, change **Settings → MCP output limit (characters)**. A value of `0` removes the limit.

## Building from source

You will need Go, Node.js 22.12 or later, and the Xcode Command Line Tools.

| Command | Description |
|---|---|
| `make install` | Build GateKeep and install it to `~/Applications` |
| `make dmg` | Build a DMG for the current Mac's architecture |
| `make release RELEASE_VERSION=v0.2.1` | Build DMGs for both architectures from that exact tag (requires a clean checkout) |
