---
title: Setup
---

# Setup

gobspect-mcp is a single static binary that speaks the MCP stdio transport: it
reads JSON-RPC from stdin and writes to stdout. It needs no configuration
file, no environment variables, and no command-line arguments. Installing it
is therefore two steps: put the binary somewhere, then tell your client where
it is.

## Install

You need Go 1.26 or later. Download it from [go.dev](https://go.dev/dl/).

```sh
go install github.com/codepuke/gobspect-mcp/cmd/gobspect-mcp@latest
```

`go install` writes the binary to `$(go env GOPATH)/bin` (or to `$GOBIN`, if
you set it). Unless you changed `GOPATH`, that is `~/go/bin` on Linux and
macOS and `%USERPROFILE%\go\bin` on Windows. Confirm it landed and is
executable:

```sh
ls -l "$(go env GOPATH)/bin/gobspect-mcp"
```

Most MCP clients do not inherit your interactive shell's `PATH`, so the safest
choice is to give every client the **absolute path** to the binary rather than
a bare `gobspect-mcp`. In a shell command, `$(go env GOPATH)/bin` expands to
the right directory. JSON and YAML config files run no shell, so they need the
literal path: the examples below use `/home/yourname/go/bin/gobspect-mcp` and
`C:\Users\yourname\go\bin\gobspect-mcp.exe`; substitute your own throughout.

Running the binary directly is not useful on its own: with no client on the
other end of the pipe it simply waits for JSON-RPC input. Launch it from a
client instead.

## Claude Code

The CLI is the shortest path. `--scope user` makes the server available in
every project; without it, `claude mcp add` registers the server for the
current project only.

On Linux or macOS:

```sh
claude mcp add --scope user gobspect-mcp -- "$(go env GOPATH)/bin/gobspect-mcp"
```

On Windows, in PowerShell:

```powershell
claude mcp add --scope user gobspect-mcp -- "$(go env GOPATH)\bin\gobspect-mcp.exe"
```

Claude Code keeps user-scoped servers in `~/.claude.json`, which also holds
its other state, so let `claude mcp add` edit that file rather than editing it
by hand.

To share the server with everyone who works in a project, put a `.mcp.json`
in the project root and check it in. `claude mcp add --scope project` writes
it for you, or write it by hand:

```json
{
  "mcpServers": {
    "gobspect-mcp": {
      "command": "/home/yourname/go/bin/gobspect-mcp"
    }
  }
}
```

A literal home directory differs from person to person, but Claude Code
expands `${VAR}` in `.mcp.json`, so a shared file can say
`"command": "${HOME}/go/bin/gobspect-mcp"` wherever everyone uses the default
`GOPATH`. Claude Code asks each person to approve a project's servers before
it starts them.

## Claude Desktop

Edit the config file for your platform:

| Platform | Config file |
|---|---|
| macOS | `~/Library/Application Support/Claude/claude_desktop_config.json` |
| Windows | `%APPDATA%\Claude\claude_desktop_config.json` |
| Linux | `~/.config/Claude/claude_desktop_config.json` |

On Linux or macOS:

```json
{
  "mcpServers": {
    "gobspect-mcp": {
      "command": "/home/yourname/go/bin/gobspect-mcp"
    }
  }
}
```

On Windows, where backslashes in JSON must be escaped:

```json
{
  "mcpServers": {
    "gobspect-mcp": {
      "command": "C:\\Users\\yourname\\go\\bin\\gobspect-mcp.exe"
    }
  }
}
```

Restart Claude Desktop after saving. The five `gob_*` tools then appear in the
tool list.

## Cursor

Edit `~/.cursor/mcp.json` for a user-wide server, or `.cursor/mcp.json` in a
project root to scope it to that project. The `mcpServers` entry is the same
as Claude Desktop's above, Windows path included:

```json
{
  "mcpServers": {
    "gobspect-mcp": {
      "command": "/home/yourname/go/bin/gobspect-mcp",
      "args": []
    }
  }
}
```

Reload the window after saving: `Ctrl+Shift+P` → "Developer: Reload Window".

## Continue (VS Code / JetBrains)

Add the server to the `mcpServers` list in `~/.continue/config.yaml`:

```yaml
mcpServers:
  - name: gobspect-mcp
    type: stdio
    command: /home/yourname/go/bin/gobspect-mcp
    args: []
```

On Windows, write the command as `C:\Users\yourname\go\bin\gobspect-mcp.exe`;
an unquoted YAML string needs no escaping. Continue runs MCP tools only in
agent mode, so switch to it before asking about a gob file.

## Any other MCP client

Because the server takes no arguments and reads no configuration, any client
supporting the stdio transport can launch it with:

```yaml
command: /path/to/gobspect-mcp
args:    []
env:     {}
```

## Optional: the Claude Code skill

The repository ships a `/gobspect` skill that teaches Claude the tool
workflow, the query syntax, and the common inspection patterns: which tool to
reach for first, how to build a path expression, when to switch from
`gob_decode` to `gob_tabular`. It is a plain Markdown file, independent of the
server itself; the server works without it.

Fetch `skill/SKILL.md` from
[the repository](https://github.com/codepuke/gobspect-mcp/blob/main/skill/SKILL.md)
and save it into your skills directory.

On Linux or macOS:

```sh
mkdir -p ~/.claude/skills/gobspect
curl -fsSL https://raw.githubusercontent.com/codepuke/gobspect-mcp/main/skill/SKILL.md \
  -o ~/.claude/skills/gobspect/SKILL.md
```

On Windows, in PowerShell:

```powershell
New-Item -ItemType Directory -Force "$env:USERPROFILE\.claude\skills\gobspect"
Invoke-WebRequest `
  -Uri https://raw.githubusercontent.com/codepuke/gobspect-mcp/main/skill/SKILL.md `
  -OutFile "$env:USERPROFILE\.claude\skills\gobspect\SKILL.md"
```

Claude Code finds skills in `~/.claude/skills` by itself and picks up a new
one without a restart; there is nothing to register. Claude can load it by
itself when a task involves a gob stream, or you can type `/gobspect`.

## Verifying the install

Ask your assistant to run `gob_schema` against any `.gob` file with an
absolute path. A stream that decodes returns Go-style type declarations. If
you get `provide either data or file`, the tool is reachable and the input was
simply missing, which is itself confirmation the server is running.

Next: [Tools and queries](02-tools.md).
