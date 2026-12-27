---
title: Overview
---

# gobspect-mcp

An MCP server that exposes Go [`encoding/gob`](https://pkg.go.dev/encoding/gob)
stream inspection as structured tool calls. It wraps the
[gobspect](https://github.com/codepuke/gobspect/blob/main/docs/00-overview.md)
library, so an assistant can decode and query an arbitrary gob stream without
holding the original Go type definitions: the type information the encoder
embedded in the stream is enough.

Gob is a self-describing format. Every stream carries the definitions of the
types it transmits before the values themselves, which is what makes
inspection without the source types possible at all. gobspect reads those
definitions and reconstructs a value tree; this server puts that tree behind
five tools.

The server speaks the stdio transport, requires no configuration, no
environment variables, and no arguments.

## Quick start

With Go 1.26 or later and Claude Code:

```sh
go install github.com/codepuke/gobspect-mcp/cmd/gobspect-mcp@latest
claude mcp add --scope user gobspect-mcp -- "$(go env GOPATH)/bin/gobspect-mcp"
```

Then ask Claude to run `gob_schema` on a gob file, giving its absolute path.
No gob file to hand? [Getting sample data](https://github.com/codepuke/gobspect/blob/main/cmd/gq/docs/00-overview.md#getting-sample-data)
writes `demo_data.gob`, a stream of 1,500 top-level `Order` records, which the
examples in these docs use. [Setup](01-setup.md) covers Windows and other
clients.

## The five tools

| Tool | What it does |
|---|---|
| `gob_schema` | Print the Go-style type declarations embedded in the stream |
| `gob_types` | Return the same type metadata as a JSON array, for programmatic use |
| `gob_decode` | Decode and query values, rendered as pretty text or a sequence of JSON documents |
| `gob_tabular` | Decode and query values, rendered as CSV or TSV rows |
| `gob_keys` | List the navigable keys at a path, as a JSON string array |

`gob_schema` is almost always the right first call on an unfamiliar stream: it
tells you the type names and field names that every later query path is built
from. From there, `gob_keys` walks the shape one level at a time, and
`gob_decode` or `gob_tabular` extracts the data.

Full parameter tables, the resource limits and a summary of the query language
are in [Tools and queries](02-tools.md).

## Input convention

Every tool takes its input the same way. Provide **exactly one** of:

- `data`: the raw gob bytes encoded as standard base64 (RFC 4648). Padding is
  optional; both padded and unpadded input decode.
- `file`: an absolute path to a file the server process can read. It must
  be a regular file: a named pipe, a device, a directory, or a path such as
  `/dev/stdin` that leads to a pipe is refused, since reading one could hang
  the server or read its own input.

Providing both, or neither, is an error. There is no default input and no
implicit working directory: a relative `file` is an error,
`file must be an absolute path; got "data.gob"`.

To produce base64 for the `data` form on Linux or macOS:

```sh
base64 < data.gob
```

On Windows, in PowerShell:

```powershell
[Convert]::ToBase64String([IO.File]::ReadAllBytes("C:\path\to\data.gob"))
```

The `file` form avoids base64's 33% size inflation and keeps large streams out
of the conversation, so prefer it whenever the server and the file are on the
same machine. Inline `data` is limited to about 12 MiB of gob: a request over
16 MiB ends the server (see [Resource limits](02-tools.md#resource-limits)).

Every tool also takes `read_limit` and `output_limit`, which cap the bytes
read and the bytes returned. See [Resource limits](02-tools.md#resource-limits).

## Automatic decompression

Input compressed with gzip, zstandard, bzip2, xz or zip is detected and
decompressed transparently, on both `data` and `file`. A zip archive must hold
exactly one entry, and it is buffered fully in memory.

Detection reads the input's leading magic bytes. **It never looks at the file
name.** A gzipped stream works whether it is called `orders.gob.gz`,
`orders.gob`, or `notes.txt`, and, more importantly, a file misleadingly
named `.gz` cannot trick the server into running the wrong codec.

Exactly one compression layer is removed. A gzipped zip archive decompresses
to a zip archive, not to its contents. Input that matches none of these
formats passes through byte-identical.

## Opaque types

Some Go types implement `GobEncoder` or `BinaryMarshaler` and travel the wire
as an opaque byte blob rather than as structured fields. `gob_schema` marks
each with a comment naming how it was encoded: `// GobEncoder`,
`// BinaryMarshaler`, or, in streams written before Go 1.26,
`// TextMarshaler`.

gobspect decodes the common ones automatically: `time.Time`, `math/big.Int`,
`math/big.Float`, `math/big.Rat`, `uuid.UUID` (google, gofrs and satori),
shopspring's `decimal.Decimal`, and `netip.Addr`, `netip.Prefix` and
`netip.AddrPort`. Anything else renders as its type name and its bytes in hex.

A `?` after the type name in decoded output, as in
`(time.Time?) 2024-03-26T21:56:00Z`, marks a value whose decoder was chosen by
recognizing its bytes, because gob sent no type name with it. Pointer fields,
map entries and slice elements often arrive that way. See
[Opaque type decoding](https://github.com/codepuke/gobspect/blob/main/docs/02-opaque-types.md)
for how that works.

## Related

- [gobspect](https://github.com/codepuke/gobspect/blob/main/docs/00-overview.md):
  the underlying decode-only library.
- [gq](https://github.com/codepuke/gobspect/blob/main/cmd/gq/docs/00-overview.md):
  the command-line tool built on the same library and query language, useful
  when a shell is a better fit than an assistant. Besides what these tools do,
  gq adds stream statistics, aggregation (`-count`, `-sum`, `-min`, `-max`,
  `-avg`) and a structural diff of two streams.
