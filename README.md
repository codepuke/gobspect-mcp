# gobspect-mcp

An MCP server that exposes Go [`encoding/gob`](https://pkg.go.dev/encoding/gob) stream inspection as structured tool calls. Wraps the [`gobspect`](https://github.com/codepuke/gobspect) library — decode and query arbitrary gob streams without the original type definitions.

Five tools are exposed:

| Tool | What it does |
|------|-------------|
| `gob_schema` | Print Go-style type declarations embedded in a stream |
| `gob_types` | Return type metadata as a JSON array |
| `gob_decode` | Decode and query values (pretty or JSON output) |
| `gob_tabular` | Export records as CSV or TSV |
| `gob_keys` | List navigable keys at a given path |

The full documentation is in [docs/](docs/00-overview.md): [Overview](docs/00-overview.md), [Setup](docs/01-setup.md), and [Tools and queries](docs/02-tools.md).

## Quick start

With Go 1.26 or later and Claude Code:

```sh
go install github.com/codepuke/gobspect-mcp/cmd/gobspect-mcp@latest
claude mcp add --scope user gobspect-mcp -- "$(go env GOPATH)/bin/gobspect-mcp"
```

Then ask Claude to run `gob_schema` on a gob file, giving its absolute path. For a stream to try, gq's [Getting sample data](https://github.com/codepuke/gobspect/blob/main/cmd/gq/docs/00-overview.md#getting-sample-data) writes `demo_data.gob`, 1,500 top-level `Order` records; the examples below use it, written to `/tmp/demo_data.gob`:

```sh
go run github.com/codepuke/gobspect/cmd/demo@latest /tmp/demo_data.gob
```

---

## Installation

### Prerequisites

Go 1.26 or later. Download from [go.dev](https://go.dev/dl/).

### Install the binary

```sh
go install github.com/codepuke/gobspect-mcp/cmd/gobspect-mcp@latest
```

The binary is placed in `$(go env GOPATH)/bin` (or `$GOBIN`, if set). Unless you changed `GOPATH`, that is `~/go/bin` on Linux and Mac and `%USERPROFILE%\go\bin` on Windows.

MCP clients often do not inherit your shell's `PATH`, so give them the absolute path to the binary. `$(go env GOPATH)/bin` works in shell commands only: JSON and YAML config files run no shell, so they need the literal path. The examples below use `/home/yourname/go/bin/gobspect-mcp` and `C:\Users\yourname\go\bin\gobspect-mcp.exe`.

### Build from source

```sh
git clone https://github.com/codepuke/gobspect-mcp.git
cd gobspect-mcp
go build -o dist/gobspect-mcp ./cmd/gobspect-mcp   # Linux / Mac
go build -o dist\gobspect-mcp.exe .\cmd\gobspect-mcp  # Windows (PowerShell)
```

---

## MCP Client Setup

The server speaks the stdio transport: it reads JSON-RPC from stdin and writes to stdout. Any MCP-compatible client can use it.

---

### Claude Code

**Via the CLI.** `--scope user` makes the server available in every project; without it, `claude mcp add` registers it for the current project only.

Linux / Mac:

```sh
claude mcp add --scope user gobspect-mcp -- "$(go env GOPATH)/bin/gobspect-mcp"
```

Windows (PowerShell):

```powershell
claude mcp add --scope user gobspect-mcp -- "$(go env GOPATH)\bin\gobspect-mcp.exe"
```

Claude Code keeps user-scoped servers in `~/.claude.json`, alongside its other state, so let `claude mcp add` edit that file.

**Via a project `.mcp.json`**, checked into the project root to share the server with everyone who works there (`claude mcp add --scope project` writes it for you):

```json
{
  "mcpServers": {
    "gobspect-mcp": {
      "command": "/home/yourname/go/bin/gobspect-mcp"
    }
  }
}
```

Claude Code expands `${VAR}` in `.mcp.json`, so a shared file can use `"command": "${HOME}/go/bin/gobspect-mcp"` where everyone has the default `GOPATH`.

#### Claude Code skill

A `/gobspect` skill is available that teaches Claude the tool workflow, query syntax, and common patterns. To install it, copy `skill/SKILL.md` to your Claude Code skills directory.

Linux / Mac:

```sh
mkdir -p ~/.claude/skills/gobspect
cp skill/SKILL.md ~/.claude/skills/gobspect/SKILL.md
```

Windows (PowerShell):

```powershell
New-Item -ItemType Directory -Force "$env:USERPROFILE\.claude\skills\gobspect"
Copy-Item skill\SKILL.md "$env:USERPROFILE\.claude\skills\gobspect\SKILL.md"
```

Claude Code discovers skills in `~/.claude/skills` by itself, with no restart and nothing to register. Claude can load the skill when a task involves a gob stream, or you can type `/gobspect`.

---

### Claude Desktop

Edit the config file for your platform:

| Platform | Config file |
|----------|-------------|
| Mac | `~/Library/Application Support/Claude/claude_desktop_config.json` |
| Windows | `%APPDATA%\Claude\claude_desktop_config.json` |
| Linux | `~/.config/Claude/claude_desktop_config.json` |

Linux / Mac:

```json
{
  "mcpServers": {
    "gobspect-mcp": {
      "command": "/home/yourname/go/bin/gobspect-mcp"
    }
  }
}
```

Windows, where backslashes in JSON must be escaped:

```json
{
  "mcpServers": {
    "gobspect-mcp": {
      "command": "C:\\Users\\yourname\\go\\bin\\gobspect-mcp.exe"
    }
  }
}
```

Restart Claude Desktop after saving. The `gobspect-mcp` tools will appear in the tool list.

---

### Cursor

Edit `~/.cursor/mcp.json` for user-wide config, or `.cursor/mcp.json` in your project root. The entry is the same as Claude Desktop's, Windows path included:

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

Reload the Cursor window after saving (`Ctrl+Shift+P` → "Developer: Reload Window").

---

### Continue (VS Code / JetBrains)

Add the server to the `mcpServers` list in `~/.continue/config.yaml`:

```yaml
mcpServers:
  - name: gobspect-mcp
    type: stdio
    command: /home/yourname/go/bin/gobspect-mcp
    args: []
```

On Windows, write the command as `C:\Users\yourname\go\bin\gobspect-mcp.exe`; an unquoted YAML string needs no escaping. Continue runs MCP tools only in agent mode.

---

### Other MCP clients

The server requires no environment variables, no config files, and no arguments. Any client that supports stdio MCP transport can launch it with:

```yaml
command: /path/to/gobspect-mcp
args:    []
env:     {}
```

---

## Tool Reference

### Input convention

Every tool accepts **exactly one** of:

- `data` (string): the raw gob bytes encoded as **standard base64** (RFC 4648, padding optional).
- `file` (string): absolute path to a `.gob` file the server process can read. It must be a regular file: a named pipe, a device, a directory, or a path such as `/dev/stdin` that leads to a pipe is refused, since reading one could hang the server or read its own input.

Providing both, or neither, returns an error, and so does a relative `file` path: the server's working directory is wherever the client started it. A tool also rejects any argument it does not declare and, as gq does, one that would have no effect: `raw`, `bytes` or `max_bytes` with `format: "json"`, `compact` or `large_ints` with pretty output, a `sort_*` flag without `sort` (`sort_desc has no effect without sort`), or `null_on_miss` without a query. A negative `offset`, `limit` or `max_bytes` is an error too.

Encoding a file for inline use on Linux / Mac:

```sh
base64 < data.gob
```

In PowerShell:

```powershell
[Convert]::ToBase64String([IO.File]::ReadAllBytes("C:\path\to\data.gob"))
```

#### Automatic decompression

Input compressed with gzip, zstandard, bzip2, xz or zip is detected by its leading magic bytes and decompressed transparently, on **both** `data` and `file`. A zip archive must hold exactly one entry, and it is buffered fully in memory.

Detection is by content, never by file name, so `/data/orders.gob.gz`, `/data/orders.gob`, and a gzipped file that someone named `.txt` all work. A mislabeled extension cannot select the wrong codec. Anything that is not one of these formats passes through unchanged, and one compression layer is removed: a gzipped zip is not recursed into.

#### Resource limits

Every tool accepts two limits, because all input is untrusted and the whole formatted result comes back as a single response:

| Parameter | Default | Maximum | Description |
|-----------|---------|---------|-------------|
| `read_limit` | 16777216 (16 MiB) for `gob_decode`, `gob_tabular` and `gob_keys`; 67108864 (64 MiB) for `gob_schema` and `gob_types` | 1073741824 (1 GiB) | Maximum **decompressed** bytes read from the input. Stops decompression bombs: a small compressed input can expand enormously. |
| `output_limit` | 1048576 (1 MiB) | 16777216 (16 MiB) | Maximum response bytes, the truncation notice included. At least 256. |

Zero is not accepted for either — unlimited is the configuration these guard against — and `output_limit` must be at least 256, which leaves room for the notice. A result that fits in `output_limit` comes back whole. One that does not is cut short so that what is kept and a final line, `... output truncated at N bytes; narrow the query, lower limit, or raise output_limit`, fit together. Where the cut falls differs per tool, because their output has different natural boundaries:

| Tool | Behavior at `output_limit` |
|------|---------------------------|
| `gob_decode` | Stops between whole rendered values, then appends a truncation notice |
| `gob_tabular` | Trims to a whole row, then appends a truncation notice; a CSV row whose quoted cell holds a newline is kept or dropped whole |
| `gob_schema` | Trims to a whole line, then appends a truncation notice |
| `gob_types` | Returns an error |
| `gob_keys` | Returns an error |

`gob_types` and `gob_keys` each emit a single JSON document, so a truncated response would not parse — they refuse rather than cut.

A stream that passes `read_limit` is an error ending `stream passes the read limit of N bytes; raise read_limit (the maximum is 1073741824)`.

Inline `data` is also bounded by the MCP SDK's 16 MiB limit on one stdio request, about 12 MiB of gob after base64. A request over it ends the server (it logs `inbound JSON-RPC frame exceeded the configured maximum line length` and exits), so pass anything that large as `file`.

`read_limit` is also what bounds the server's memory. `gob_decode`, `gob_tabular` and `gob_keys` hold a whole top-level value while they work on it, and with `sort` (or `gob_tabular`'s `union` mode) every result, and a decoded value takes far more memory than its encoding: up to about 70 bytes per input byte, so 1.1 GB for a 16 MiB stream that is one long slice of small numbers, whether `gob_decode` renders it or `gob_keys` lists its indices. `gob_schema` and `gob_types` decode every value but keep none: their memory does not grow with the stream (17 MB for 256 MiB of small records), only with its largest message, which gobspect caps at 64 MiB (290 MB for one such message). Raise `read_limit` on the first three only as far as the machine's memory allows. [Resource limits](docs/02-tools.md#resource-limits) has the measurements.

---

### `gob_schema`

Print Go-style type declarations. Always the right first call on an unknown file.

```json
{ "file": "/tmp/demo_data.gob" }
```

Output:

```text
type LineItem struct {
  Price     float
  Quantity  int
  SKU       string
}

type Order struct {
  Customer  string
  ID        uint
  Items     []LineItem
  PlacedAt  Time  // GobEncoder
  Status    string
  Tags      map[string]string
}

type Time // GobEncoder
```

Types are sorted by name, and a struct's fields are in the order the stream defines them, which is the order the Go struct declares them.

Types annotated `// GobEncoder` or `// BinaryMarshaler` (`// TextMarshaler` in streams written before Go 1.26) are opaque. The library decodes the common ones: `time.Time`, `math/big.Int`, `math/big.Float`, `math/big.Rat`, `uuid.UUID` (google, gofrs and satori), `decimal.Decimal` (shopspring), `netip.Addr`, `netip.Prefix`, `netip.AddrPort`. Anything else renders as its type name and its bytes in hex. A `?` after the type name in decoded output, as in `(time.Time?)`, marks a value whose decoder was chosen from its bytes because gob sent no type name.

Optional parameters: `read_limit`, `output_limit`.

`gob_schema` and `gob_types` no longer take `time_format` (since v0.4.1), nor does `gob_keys` (since v0.5.0): their output holds no time values, so it never had an effect. The server rejects any argument a tool does not declare, so a caller that still sends it gets an error instead of a result:

```text
validating "arguments": validating root: unexpected additional properties ["time_format"]
```

---

### `gob_types`

Return type metadata as a JSON array: each type's ID, name and wire kind, with the type IDs its fields, elements and keys refer to. For programmatic inspection.

```json
{ "file": "/tmp/demo_data.gob" }
```

Optional parameters: `read_limit`, `output_limit`.

---

### `gob_decode`

Decode and query values. The most versatile tool.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `data` / `file` | — | Input source (one required) |
| `query` | `""` | Path expression (empty = entire value) |
| `format` | `"pretty"` | `"pretty"` or `"json"` |
| `index` | all | Which top-level value to use (0-based); omit for all |
| `limit` | 0 | Stop after N results (0 = no limit) |
| `offset` | 0 | Skip first N results |
| `sort` | `""` | Comma-separated sort keys: query paths into each result, such as `Name` or `Address.Zip` (`.` for a scalar result), each optionally suffixed `:asc` or `:desc` |
| `sort_desc` | false | Sort keys without an `:asc`/`:desc` suffix in descending order (needs `sort`) |
| `sort_fold` | false | Case-insensitive string sort (needs `sort`) |
| `sort_drop_missing` | false | Exclude rows missing all sort keys (needs `sort`) |
| `raw` | false | Omit quotes for top-level string values (pretty only) |
| `compact` | false | Compact JSON (no indentation; json only) |
| `bytes` | `"hex"` | Byte rendering: `hex`, `base64`, `literal` (pretty only) |
| `max_bytes` | 64 | Truncation limit for byte slices (0 = no limit; pretty only) |
| `null_on_miss` | false | Emit `null` instead of an error when the query matches nothing (needs `query`) |
| `large_ints` | `"numbers"` | JSON rendering of integers beyond ±(2^53−1), which JavaScript rounds: `numbers` or `strings` (json only) |
| `time_format` | RFC3339Nano | Go time layout for `time.Time` |
| `read_limit` | 16 MiB | Max decompressed input bytes |
| `output_limit` | 1 MiB | Max response bytes |

JSON output is a sequence of JSON documents, one per result, not a JSON array. Each is indented over several lines; with `compact` each is a single line (JSON Lines).

Sort keys are paths into each **result**, applied after the query, not into the top-level value. A query that yields scalars sorts with `.`: `{"query": "ID", "sort": ".:desc"}` lists the IDs from the highest. `"sort": "ID:desc"` there looks for an `ID` inside each ID, matches nothing, and leaves the results in stream order without an error. A key that matches nothing in a result sorts as nil, the lowest rank (first ascending, last descending); `sort_drop_missing` drops the results that match none of the keys. `gob_tabular` sorts the same way.

```json
{ "file": "/tmp/demo_data.gob", "query": "[Status=shipped].Customer", "limit": 5 }
```

Output:

```text
"Diana"
"Charlie"
"Charlie"
"Charlie"
"Eve"
```

---

### `gob_tabular`

Export values as CSV or TSV.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `data` / `file` | — | Input source (one required) |
| `query` | `""` | Path expression (empty = entire value) |
| `format` | `"csv"` | `"csv"` or `"tsv"` |
| `no_headers` | false | Suppress the header row |
| `csv_safe` | false | Prefix cells a spreadsheet would run as formulas (starting with `=`, `+`, `-`, `@`, tab or carriage return) with `'`; plain numbers such as `-5` are left alone |
| `hetero` | `"first"` | Mixed-type handling (see below) |
| `index` | all | Which top-level value to use (0-based); omit for all |
| `limit` | 0 | Stop after N results (0 = no limit) |
| `offset` | 0 | Skip first N results |
| `sort` | `""` | Comma-separated sort keys: query paths into each result, such as `Name` or `Address.Zip` (`.` for a scalar result), each optionally suffixed `:asc` or `:desc` |
| `sort_desc` | false | Sort keys without an `:asc`/`:desc` suffix in descending order (needs `sort`) |
| `sort_fold` | false | Case-insensitive string sort (needs `sort`) |
| `sort_drop_missing` | false | Exclude rows missing all sort keys (needs `sort`) |
| `bytes` | `"hex"` | Byte rendering: `hex`, `base64`, `literal` |
| `max_bytes` | 64 | Truncation limit for byte slices (0 = no limit) |
| `time_format` | RFC3339Nano | Go time layout for `time.Time` |
| `read_limit` | 16 MiB | Max decompressed input bytes |
| `output_limit` | 1 MiB | Max response bytes |

```json
{ "file": "/tmp/demo_data.gob", "query": "ID,Customer,Status", "limit": 5 }
```

Output:

```text
ID,Customer,Status
1000,Bob,cancelled
1001,Eve,delivered
1002,Charlie,delivered
1003,Diana,shipped
1004,Diana,refunded
```

This is not `gob_decode` with a different renderer: there is no `raw`, `compact`, or `null_on_miss` (none of them mean anything for tabular output), and `format` selects `csv`/`tsv` rather than `pretty`/`json`. A query that matches nothing returns an empty response.

**Heterogeneous mode** controls what happens when the query matches structs of different Go types:

| Mode | Behavior |
|------|----------|
| `first` | Skip rows whose type differs from the first matched type |
| `reject` | Return an error on any type mismatch |
| `union` | Buffer every row, then print one table whose header holds every column seen; rows get empty cells for columns their type lacks |
| `partition` | Emit a blank line and a new header when the type changes |

In `partition` mode a `sort` orders rows **within** each partition, so row order matches the tables that are printed.

---

### `gob_keys`

List navigable keys at a given path. Returns a JSON string array.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `data` / `file` | — | Input source (one required) |
| `query` | `""` | Path to navigate to before listing keys |
| `index` | 0 | Which top-level value to inspect (0-based); omit for the first |
| `read_limit` | 16 MiB | Max decompressed input bytes |
| `output_limit` | 1 MiB | Max response bytes |

For a struct: field names. For a slice/array: index strings (`"0"`, `"1"`, …). For a `map[string]T`: map keys, in stream order (random, for a Go map). A key that is not valid UTF-8, which a JSON string cannot hold, comes back Go-quoted (`"\xff"`), and so does a key that begins with `"`, so no two keys look alike; every other key comes back as it is.

```json
{ "file": "/tmp/demo_data.gob" }
```

Output:

```json
["Customer","ID","Items","PlacedAt","Status","Tags"]
```

The keys are those of the value in hand: gob leaves out a struct field that holds its zero value, so a field that was `0`, `""`, `false`, nil or empty when encoded is not listed. `gob_schema` lists every field a type declares.

Note that `index` defaults differently here. `gob_decode` and `gob_tabular` process every top-level value when `index` is omitted; `gob_keys` inspects only the first, because a single set of keys is the useful answer for navigation. One argument blob reused across tools does not mean the same thing in each.

---

## Queries

`gob_decode`, `gob_tabular` and `gob_keys` take a `query` in gq's query language, documented in full on gq's [Query language](https://github.com/codepuke/gobspect/blob/main/cmd/gq/docs/01-query-language.md) page. A leading `.` is optional, and no shell quoting is needed: the query is a JSON string. The query runs against each top-level value in turn:

| Query | Selects |
|-------|---------|
| `""` (empty) | Every top-level value, whole |
| `Customer` | A struct field, or a string map key: `Tags.region` |
| `Items.0`, `Items.-1` | A slice or array element by index; `-1` is the last |
| `Items.*.Price` | `*` fans out over every element of a slice, array, or map |
| `..Price` | Recursive descent: every `Price` field at any depth |
| `[Status=shipped]` | A filter: only the values whose `Status` matches |
| `ID,Customer,Status` | A projection, ready for `gob_tabular`; `Address/Zip` reaches into a nested struct |

Filters: `=` and `!=` match a string against a glob, where `*` matches any run of characters, `/` included, and `?` exactly one. `~` and `!~` test the string elements of a slice or array, or the **keys** of a map. `==`, `<`, `>`, `<=`, `>=` compare numbers (`==` also bools). `[F!]` and `[F!!]` test presence and absence; gob omits zero-valued struct fields, so use `[Count!!]`, not `[Count==0]`. `[a][b]` is AND, `[a]|[b]` is OR.

A query that matches nothing in any value, such as an index past the end, is an error unless `null_on_miss` is set.

See [Tools and queries](docs/02-tools.md#queries) for more, and a worked pass over an unknown file.

---

## Related projects

- [`gobspect`](https://github.com/codepuke/gobspect/blob/main/docs/00-overview.md): the underlying decode library
- [`gq`](https://github.com/codepuke/gobspect/blob/main/cmd/gq/docs/00-overview.md): the command-line tool built on the same library and query language, which adds stream statistics, aggregation and structural diff

## License

[MIT](LICENSE.txt)
