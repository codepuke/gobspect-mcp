---
name: gobspect
description: "Inspect Go gob binary streams: schema, decode, query, CSV/TSV export."
trigger: /gobspect
---

# /gobspect

You have access to the **gobspect-mcp** server, which decodes and inspects Go `encoding/gob` binary streams without the original type definitions.

## When to invoke this skill

Use these tools when the user wants to:
- Understand the types inside a `.gob` file they don't have source for
- Extract specific fields or records from a gob stream
- Filter, sort, or paginate gob-encoded data
- Export gob records as CSV or TSV for further analysis

## The five tools at a glance

| Tool | Purpose | Analogous to |
|------|---------|-------------|
| `gob_schema` | Print Go-style type declarations embedded in the stream | `gq -schema` |
| `gob_types` | Return type metadata as a JSON array | `gq -types` |
| `gob_decode` | Decode values with optional query, sort, and pagination | `gq [flags] [query]` |
| `gob_tabular` | Export values as CSV or TSV | `gq -format csv/tsv` |
| `gob_keys` | List navigable keys at a given path | — |

---

## Input convention

Every tool accepts **exactly one** of:

- `data` (string): the raw gob bytes encoded as **standard base64** (RFC 4648, padding optional).
- `file` (string): absolute path to a `.gob` file on the filesystem the server can read. It must be a regular file; pipes (including `/dev/stdin`), devices and directories are refused.

Providing both, or neither, is an error, and so is a relative path. Every tool also rejects an argument it does not declare: `gob_schema` and `gob_types` take only `data`/`file`, `read_limit` and `output_limit`, and `gob_keys` adds only `query` and `index`: none of the three takes `time_format`. Like gq, the tools also reject an argument that would have no effect (`raw`, `bytes` or `max_bytes` with json; `compact` or `large_ints` with pretty; `sort_desc`/`sort_fold`/`sort_drop_missing` without `sort`; `null_on_miss` without `query`) and a negative `offset`, `limit` or `max_bytes`: leave such arguments out instead of sending defaults.

**To base64-encode a file for inline use:**
```bash
# Linux / Mac
base64 < data.gob

# PowerShell (Windows)
[Convert]::ToBase64String([IO.File]::ReadAllBytes("C:\path\to\data.gob"))
```

If the user gives you a file path, always prefer `file` — it avoids transmitting large base64 blobs. Never send more than about 12 MiB of gob as `data`: a request over 16 MiB ends the server instead of returning an error.

**Compressed input is auto-decompressed** on both `data` and `file`. The server sniffs the leading magic bytes, so detection does not depend on the file name:

| Format | Notes |
|--------|-------|
| gzip | |
| zstandard | |
| bzip2 | |
| xz | |
| zip | single entry only |

Pass `/data/orders.gob.gz` directly — no need to decompress first. A gzipped file named `.gob`, or a plain gob file named `.gz`, both work: the extension is ignored entirely. Base64 `data` may also be compressed.

**Resource limits.** Every tool accepts `read_limit` (decompressed input; default 16 MiB for `gob_decode`, `gob_tabular` and `gob_keys`, which hold decoded values in memory at up to ~70 bytes per input byte, and 64 MiB for `gob_schema` and `gob_types`, which keep none; max 1 GiB) and `output_limit` (default 1 MiB of response text, notice included; at least 256, max 16 MiB). Neither accepts 0. If a response comes back ending in `... output truncated at N bytes`, narrow the `query` or lower `limit` rather than raising `output_limit` — a smaller result is usually the better answer. `gob_types` and `gob_keys` return one JSON document, so they error instead of truncating. An error ending `raise read_limit (the maximum is 1073741824)` means the stream is longer than `read_limit`: retry with a larger one, mindful of the memory the value tools need.

---

## Recommended workflow for an unknown gob stream

1. **`gob_schema`** — see the Go type declarations. This is the fastest way to understand what's inside.
2. **`gob_keys`** — if the schema is large, explore specific paths interactively.
3. **`gob_decode`** — extract values, optionally filtered by a query path.
4. **`gob_tabular`** — when the user wants structured rows for analysis or copy-paste.

**Mind the stream's shape.** Most gob streams are a sequence of top-level records, and every query runs against each top-level value in turn. When `gob_schema` shows one record type (say `Order`) and `gob_keys` with no query returns that type's fields, query the fields directly: `Customer`, `[Status=shipped]`. Only when the top-level value is a wrapper struct holding the records do you navigate into it first (`Orders.*.Customer`).

---

## Query syntax

Path expressions are **dot-separated segments**, in the same language as gq (full reference: https://github.com/codepuke/gobspect/blob/main/cmd/gq/docs/01-query-language.md). A leading `.` is optional (`.Field` and `Field` are equivalent), and no shell quoting is needed.

### Navigation segments

| Segment | Meaning |
|---------|---------|
| `Field` | Named struct field, or string map key |
| `0`, `42` | Non-negative slice/array index |
| `-1`, `-2` | Negative index: `-1` = last element |
| `*` | All elements of a slice, array, or map |
| `..Field` | Recursive descent — `Field` at any depth, depth-first |
| `..[Filter]` | Wildcard descent — every node matching `Filter` at any depth |
| `A,B,C` | **Field projection** — returns an anonymous struct with only those fields |

### Filter syntax `[…]`

Filters narrow a slice, array, or map. They apply to the elements, not the container.

| Filter | Matches elements where… |
|--------|------------------------|
| `[Field!]` | `Field` is present and non-zero (gob omits zero-value fields) |
| `[Field!!]` | `Field` is absent |
| `[Field=pattern]` | `Field` is a string matching the glob (`*` = any run, including `/`; `?` = one char; `"[a-z]"` = a class, quoted) |
| `[Field!=pattern]` | `Field` is a string NOT matching the glob |
| `[Field~pattern]` | `Field` is a slice/array with a matching string element, or a map with a matching string **key** (values are not tested) |
| `[Field!~pattern]` | `Field` is a collection with no matching string element or key |
| `[Field==value]` | `Field` is a number equal to `value` (also `<`, `>`, `<=`, `>=`) |
| `[Field==true]` | `Field` is a bool equal to `true` or `false` |
| `[F1=a]\|[F2=b]` | OR of two conditions |

**Tip:** Use `[Field=?*]` (not `[Field=*]`) to require a non-empty string — `?` demands at least one character.

**Misses are errors.** A query that matches nothing in any value (a missing field, an index past the end, a filter nothing passes) returns `path "…" not found` from `gob_decode` and `gob_keys`, unless `gob_decode`'s `null_on_miss` is set. `gob_tabular` returns an empty response instead. A fan-out that matches some values succeeds.

### Field projections

`Field1,Field2,Field3` extracts named fields into an anonymous struct. Missing fields become `NilValue`.

Use `/` for nested fields within a projection: `Address/Zip` projects the `Zip` field of a nested `Address` struct (the output column name is `Zip`).

```text
# Field projection in gob_decode
gob_decode(file: "…", query: "ID,Customer,Status")

# Projection in gob_tabular — defines the CSV columns
gob_tabular(file: "…", query: "Items.*.SKU,Price,Quantity")
```

---

## Tool reference

### gob_schema

Returns Go-style type declarations as plain text. Always start here for an unknown file.

```json
{ "file": "/tmp/demo_data.gob" }
```

Output example (gq's demo stream, 1,500 top-level `Order` records):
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

Types are sorted by name; a struct's fields are in Go declaration order. Types marked `// GobEncoder` or `// BinaryMarshaler` (`// TextMarshaler` in streams from before Go 1.26) are opaque (e.g. `time.Time`, `math/big.Int`, `decimal.Decimal`).
The library decodes the common ones automatically (see Common pitfalls).

### gob_keys

Returns a JSON array of navigable keys at a path. Use this when you want to discover field names
without reading the full schema, or to inspect a deeply nested node.

```json
{ "file": "/tmp/demo_data.gob" }
```

Returns: `["Customer","ID","Items","PlacedAt","Status","Tags"]`. With `"query": "Tags"` it returns that map's keys, `["region","source"]`, in stream order (random, for a Go map). A key that is not valid UTF-8, or that begins with `"`, comes back Go-quoted (`"\xff"`); every other key as it is.

`index` (default: 0) selects which top-level value to inspect. The keys are that value's: gob omits zero-valued struct fields, so a field that was zero is not listed; use `gob_schema` for every declared field.

### gob_decode

Decodes and formats values. The most versatile tool.

Key parameters:
| Parameter | Default | Notes |
|-----------|---------|-------|
| `query` | `""` | Path expression; empty = entire value |
| `format` | `"pretty"` | `"pretty"` or `"json"` |
| `index` | all values | `*int`: which top-level value to use |
| `limit` | 0 (no limit) | Stop after N results |
| `offset` | 0 | Skip first N results |
| `sort` | `""` | Comma-separated sort keys: query paths into each result, such as `Name` or `Address.Zip` (`.` for a scalar result), each optionally suffixed `:asc` or `:desc` |
| `sort_desc` | false | Sort keys without an `:asc`/`:desc` suffix in descending order (needs `sort`) |
| `sort_fold` | false | Case-insensitive string sort (needs `sort`) |
| `sort_drop_missing` | false | Exclude rows missing all sort keys (needs `sort`) |
| `raw` | false | Omit quotes for top-level string results (pretty only) |
| `compact` | false | Compact JSON (no indentation; json only) |
| `bytes` | `"hex"` | Byte rendering: `hex`, `base64`, `literal` (pretty only in `gob_decode`) |
| `max_bytes` | 64 | Truncation limit; 0 = no limit (pretty only in `gob_decode`) |
| `null_on_miss` | false | Return `"null"` instead of error on no match (needs `query`) |
| `large_ints` | `"numbers"` | JSON rendering of integers beyond ±(2^53−1), which JavaScript rounds: `numbers` or `strings` (json only) |
| `time_format` | RFC3339Nano | Go time layout for `time.Time` |
| `read_limit` | 16 MiB | Max decompressed input bytes |
| `output_limit` | 1 MiB | Max response bytes before truncation |

**JSON output** is one JSON document per result, not an array: indented by default, one line each with `compact: true`. Use `format: "json"` when the user wants to pipe results or inspect the AST.

**Sort keys are paths into each result**, after the query, not into the top-level value (the same in `gob_tabular`). For scalar results sort with `.`: `query: "ID", sort: ".:desc"`. `query: "ID", sort: "ID:desc"` is a key that matches nothing, and it comes back in stream order with no error. A key that matches nothing sorts as nil, the lowest rank (first ascending, last descending); `sort_drop_missing` drops results that match none of the keys. So `query: "[Status=shipped]", sort: "PlacedAt"` sorts orders by date, while `query: "Customer"` needs `sort: "."`.

### gob_tabular

Exports values as CSV or TSV rows. Column order follows the Go type definition.

Key parameters (in addition to the shared ones above):
| Parameter | Default | Notes |
|-----------|---------|-------|
| `format` | `"csv"` | `"csv"` or `"tsv"` |
| `no_headers` | false | Suppress header row |
| `csv_safe` | false | Prefix cells a spreadsheet would run as formulas (starting with `=`, `+`, `-`, `@`, tab or carriage return) with `'`; plain numbers such as `-5` are left alone |
| `hetero` | `"first"` | Mixed-type handling (see below) |

TSV output escapes tab, newline, carriage return and backslash inside a cell as `\t`, `\n`, `\r`, `\\`, so each row is one line. Set `csv_safe: true` when the user will open the output in a spreadsheet.

**Heterogeneous mode** — when the query matches structs of different Go types:
| Mode | Behavior |
|------|----------|
| `first` | Silently skip rows whose type differs from the first row |
| `reject` | Return an error on any type mismatch |
| `union` | Buffer every row, then print one table with every column seen; rows get empty cells for columns their type lacks |
| `partition` | Emit a blank line and a new header when the type changes; a `sort` orders rows within each partition |

### gob_types

Returns the full type metadata as a JSON array of `TypeInfo` objects. Use when you need
programmatic access to type IDs, field lists, and wire-format kinds.

```json
{ "file": "/tmp/demo_data.gob" }
```

---

## Examples

These run on gq's demo stream, 1,500 top-level `Order` records:

```text
# What types are in this file?
gob_schema(file: "/tmp/demo_data.gob")

# Explore the first order's fields
gob_keys(file: "/tmp/demo_data.gob")

# Print all customer names
gob_decode(file: "/tmp/demo_data.gob", query: "Customer")

# The 10 most recent shipped orders
gob_decode(
  file: "/tmp/demo_data.gob",
  query: "[Status=shipped]",
  sort: "PlacedAt",
  sort_desc: true,
  limit: 10
)

# Export line items as CSV, columns: SKU, Price, Quantity
gob_tabular(file: "/tmp/demo_data.gob", query: "Items.*.SKU,Price,Quantity")

# SKUs of line items priced over 90
gob_decode(file: "/tmp/demo_data.gob", query: "Items[Price>90].SKU")

# Find any Price field anywhere in the tree
gob_decode(file: "/tmp/demo_data.gob", query: "..Price")

# Inline base64 data
gob_schema(data: "Ag8BBf8C...")
```

---

## Common pitfalls

- **gob omits zero-value fields on the wire.** `[Field!]` tests for presence; a missing field was zero when encoded. So on struct records `[Enabled==false]` and `[Count==0]` never match: use `[Enabled!!]` / `[Count!!]` instead. Map records keep every entry, so `==false` works on them.
- **Invalid paths are tool errors**, starting `invalid query expression`, with the position of the problem.
- **Map keys must be strings.** `map[int]T` entries are not navigable by path; use `*` to expand and filter instead.
- **Opaque types** (anything implementing `GobEncoder` or `BinaryMarshaler`) appear as their type name with raw hex bytes unless the library has a built-in decoder. Built-ins: `time.Time`, `math/big.Int`, `math/big.Float`, `math/big.Rat`, `uuid.UUID` (google, gofrs, satori), `decimal.Decimal` (shopspring), `netip.Addr`, `netip.Prefix`, `netip.AddrPort`.
- **A `?` after an opaque type name** — `(time.Time?) 2024-01-02T…` — means gob sent no type name (pointer fields, map entries and slice elements often arrive unnamed), so the decoder was chosen by recognizing the bytes. It is very likely right, but it is a guess.
- **Large results:** use `limit` to bound output for LLM consumption.
