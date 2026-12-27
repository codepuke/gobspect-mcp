# Changelog

All notable changes to gobspect-mcp are tracked here. The format loosely
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the
project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Releases before v0.5.0 are described in their
[GitHub release notes](https://github.com/codepuke/gobspect-mcp/releases).

## v0.5.1

Dependency updates, on gobspect v0.5.1.

- **The MCP Go SDK is v1.9.1** (was v1.7.0). Its stdio transport now caps
  one request at 16 MiB, so inline `data` holds at most about 12 MiB of
  gob. A larger request ends the server, which logs `inbound JSON-RPC frame
  exceeded the configured maximum line length` and exits, where before it
  was read in full; `file` has no such limit. The SDK also refuses JSON
  nested more than 1,000 levels deep. Tool errors still come back as tool
  results.
- github.com/codepuke/gobspect v0.5.1, github.com/klauspost/compress
  v1.21.0 (zstd input), github.com/stretchr/testify v1.12.1, and newer
  golang.org/x modules.

## v0.5.0

Fixes from a bug hunt of the server, on gobspect v0.5.0. Several refuse
requests that used to be accepted, so this is a minor release. Every fix
has a test that failed before it.

### Breaking changes

- **`gob_decode`, `gob_tabular` and `gob_keys` default to a 16 MiB
  `read_limit`**, down from 64 MiB. They hold a whole decoded value, and
  with `sort` every result, at up to about 70 bytes of memory per input
  byte: at 64 MiB, `gob_decode` on one `[]int` of 64 million zeros peaked
  at 3.0 GB. `gob_schema` and `gob_types` keep no values and stay at
  64 MiB. The maximum is still 1 GiB. docs/02-tools.md has the measured
  memory of each tool.
- **`file` must be an absolute path to a regular file.** A relative path
  was resolved against the server's working directory, which a caller
  cannot know; it is now refused with `file must be an absolute path; got
  "data.gob"`. A named pipe, a device, a directory, or a path such as
  `/dev/stdin` that leads to a pipe is refused too (`... is a pipe, not a
  regular file`): a FIFO with no writer hung the request forever, past
  cancellation, and `/dev/stdin` read the server's own JSON-RPC input.
- **`output_limit` must be at least 256, and the truncation notice counts
  toward it.** A truncated response used to run past the limit by the
  notice: `gob_schema` with `output_limit` 50 returned 128 bytes. A result
  that fits still comes back whole.
- **Arguments that would have no effect are errors, as in gq**: a negative
  `offset`, `limit` or `max_bytes` (`max_bytes: -5` meant no limit);
  `raw`, `bytes` or `max_bytes` with `format: "json"`; `compact` or
  `large_ints` with pretty output; `sort_desc`, `sort_fold` or
  `sort_drop_missing` without `sort`; and `null_on_miss` without a query.
  The messages are gq's, such as `raw has no effect with format json`,
  `sort_desc has no effect without sort` and `null_on_miss has no effect
  without a query expression`.
- **`gob_keys` no longer takes `time_format`**, which could not change its
  output; sending it is an error, as for `gob_schema` and `gob_types`.
- **`gob_keys` Go-quotes a key that is not valid UTF-8, or that begins
  with `"`**, as `"\xff"`. Such keys used to become U+FFFD in the JSON,
  so two of them looked alike. Every other key comes back as it is.
- **From gobspect v0.5.0:** types that share a gob name get distinct
  declarations in `gob_schema` (the lowest type ID keeps the name, the
  others are `Name_ID`); `gob_types` writes a name that is not valid
  UTF-8 as base64 with a `nameEncoding` marker; a name that begins with
  `"` is quoted when rendered; and the read-limit error reads `stream
  passes the read limit of N bytes`.

### Fixed

- **`gob_decode` stops rendering at `output_limit`.** It rendered each
  value whole before checking the limit: a 40 KB stream holding one
  linked list 9,990 nodes deep (123 bytes gzipped) took 9.5 s and 10.5 GB
  in json format to return only the truncation notice. Values now render
  into the capped response and stop at the limit; the same request takes
  16 ms and 27 MB.
- **Cancellation stops every tool.** Reads of the input and writes of the
  response check the request's context, so a cancelled request stops at
  once; a cancelled sort used to run on for seconds.
- **A truncated `gob_tabular` response ends with a whole row.** It ended
  with part of a row, the notice glued to it, sometimes inside a UTF-8
  sequence. CSV is now trimmed where a whole record ends, so a quoted cell
  that holds a newline is never split.
- **`gob_keys` lists a long slice's indices without building them first.**
  It took every index as a string before checking `output_limit`: on one
  `[]int` of 16 million zeros it peaked at 1.4 to 1.7 GB and took 5.4 to
  6.1 s to report that the list does not fit. The indices are now written
  as they are made, so the same call takes 1.1 GB and 2 s, what decoding
  the slice costs.
- **`gob_types` keeps no values.** It collected every value to read the
  type table: 622 MB for 3.3 million small records, now 17 MB.
- **An error the read limit caused says what to do**: it ends `; raise
  read_limit (the maximum is 1073741824)`, for the source cap on a zip
  archive as well as the decoder's limit.
- **A tiny xz input no longer allocates a huge dictionary.**
  github.com/ulikunitz/xz is now v0.5.18, which grows the dictionary only
  as data arrives, and gobspect v0.5.0 refuses a block that declares one
  over 64 MiB.

### Documentation

- **Sort keys are paths into each result.** A query that yields scalars
  sorts with `.`; `query: "ID"` with `sort: "ID:desc"` matches nothing and
  comes back in stream order. A key that matches nothing sorts as nil,
  first ascending and last descending.
- **`gob_keys` lists only the fields a value carries**: gob omits a field
  that holds its zero value. `gob_schema` lists every declared field.
- **Memory**: docs/02-tools.md gives each tool's peak memory, measured
  over stdio, next to `read_limit`.
