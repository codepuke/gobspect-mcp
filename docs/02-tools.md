---
title: Tools and Queries
---

# Tools and queries

Every tool takes exactly one of `data` (standard base64) or `file` (an
absolute path), described in [Input convention](00-overview.md#input-convention),
plus `read_limit` and `output_limit`, described in
[Resource limits](#resource-limits) below. The tables leave these shared
parameters out. A tool rejects any argument it does not declare, so a
misspelled parameter is an error rather than a silent no-op. As in gq, an
argument that would have no effect is an error too: `raw`, `bytes` or
`max_bytes` with `format: "json"`, `compact` or `large_ints` with pretty
output, `sort_desc`, `sort_fold` or `sort_drop_missing` without `sort`, and
`null_on_miss` without a query, each with a message such as
`raw has no effect with format json`. So is a negative `offset`, `limit` or
`max_bytes`.

The examples run on the demo stream from gq's
[Getting sample data](https://github.com/codepuke/gobspect/blob/main/cmd/gq/docs/00-overview.md#getting-sample-data),
1,500 top-level `Order` records, written to `/tmp/demo_data.gob`:

```sh
go run github.com/codepuke/gobspect/cmd/demo@latest /tmp/demo_data.gob
```

## `gob_schema`

Prints the Go-style type declarations embedded in the stream. This is the
right first call on a file you know nothing about: the names it returns are
the vocabulary every query path is built from.

```json
{ "file": "/tmp/demo_data.gob" }
```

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

Types are sorted by name. A struct's fields are listed in the order the stream
defines them, which is the order the original Go struct declares them. Types
marked `// GobEncoder` are opaque; see [Opaque types](00-overview.md#opaque-types).

`gob_schema` takes no parameters beyond the shared ones.

## `gob_types`

Returns the type definitions as a JSON array: each type's ID, name and wire
kind (`struct`, `slice`, `map`, `gob-encoder` and so on), with the type IDs
its fields, elements and keys refer to. Use it when something downstream needs
to consume the shape programmatically; use `gob_schema` when a human or an
assistant is reading it.

```json
{ "file": "/tmp/demo_data.gob" }
```

`gob_types` takes no parameters beyond the shared ones. Because the response
is one JSON document, it cannot be truncated to fit `output_limit`; an
oversized result is an error instead.

## `gob_decode`

Decodes the stream and renders the values a query selects. This is the general
purpose tool; the others are specializations of it.

```json
{ "file": "/tmp/demo_data.gob", "index": 0 }
```

```text
Order{
  Customer: "Bob"
  ID: 1000
  Items: []LineItem{
    LineItem{
      Price: 47.5
      Quantity: 9
      SKU: "D2"
    }
  }
  PlacedAt: 2024-03-26T21:56:00Z
  Status: "cancelled"
  Tags: map[string]string{"region": "US", "source": "web"}
}
```

| Parameter | Default | Description |
|---|---|---|
| `query` | `""` | Path expression; empty selects the entire value |
| `format` | `"pretty"` | `"pretty"` or `"json"` |
| `index` | all | Use only the Nth top-level value (0-based); omit for all |
| `offset` | `0` | Skip the first N results |
| `limit` | `0` | Stop after N results (0 = no limit) |
| `sort` | `""` | Comma-separated sort keys: query paths into each result, such as `Name` or `Address.Zip` (`.` for a scalar result), each optionally suffixed `:asc` or `:desc` |
| `sort_desc` | `false` | Sort keys without an `:asc`/`:desc` suffix in descending order (needs `sort`) |
| `sort_fold` | `false` | Case-insensitive string comparison when sorting (needs `sort`) |
| `sort_drop_missing` | `false` | Exclude rows missing all sort keys (needs `sort`) |
| `raw` | `false` | For string results, omit the surrounding quotes (pretty only) |
| `compact` | `false` | Compact JSON, without indentation (json only) |
| `bytes` | `"hex"` | Byte rendering: `hex`, `base64`, or `literal` (pretty only) |
| `max_bytes` | `64` | Truncation limit for byte slices (0 = no limit; pretty only) |
| `null_on_miss` | `false` | Emit `null` instead of erroring when the query matches nothing (needs `query`) |
| `large_ints` | `"numbers"` | JSON rendering of integers beyond ±(2^53−1), which JavaScript rounds: `numbers` or `strings` (json only) |
| `time_format` | RFC3339Nano | Go time layout for `time.Time` values |

With `format: "json"` the output is a **sequence of JSON documents**, one per
result, not a JSON array, so there is no enclosing bracket to parse. Each
document is indented over several lines; with `compact` each is a single line
(JSON Lines).

`null_on_miss` needs a `query`. An empty query, or `.`, selects each value
whole and can never miss, so with it the flag is an error:
`null_on_miss has no effect without a query expression`.

### Sort keys

A sort key is a query path into each **result**, not into the top-level
value: the query runs first, and the keys name parts of what it yields. So a
query that yields scalars sorts with `.`, the result itself:

```json
{ "file": "/tmp/demo_data.gob", "query": "ID", "sort": ".:desc", "limit": 3 }
```

```text
2499
2498
2497
```

With `"sort": "ID:desc"` instead, the key looks for an `ID` inside each ID,
finds nothing, and the results come back in stream order, 1000, 1001, 1002,
with no error. A key that matches nothing in a result sorts as nil, which
ranks lowest: such results come first in ascending order and last in
descending order. `sort_drop_missing` drops the results that match none of
the keys, so the same request with it returns nothing at all. A key that
matches several values in one result, such as `Items.*.Price`, sorts by the
first of them. `gob_tabular` sorts the same way.

`limit` is worth reaching for early. It bounds the decoding work rather than
just the size of the response, which `output_limit` alone does not.

## `gob_tabular`

Renders selected values as CSV or TSV rows. Most useful after a field
projection has flattened the values into uniform columns.

```json
{ "file": "/tmp/demo_data.gob", "query": "ID,Customer,PlacedAt", "limit": 3, "time_format": "2006-01-02" }
```

```text
ID,Customer,PlacedAt
1000,Bob,2024-03-26
1001,Eve,2024-03-16
1002,Charlie,2024-03-27
```

| Parameter | Default | Description |
|---|---|---|
| `query` | `""` | Path expression; empty selects the entire value |
| `format` | `"csv"` | `"csv"` or `"tsv"` |
| `no_headers` | `false` | Suppress the header row |
| `csv_safe` | `false` | Prefix cells a spreadsheet would run as formulas (starting with `=`, `+`, `-`, `@`, tab or carriage return) with `'`; plain numbers such as `-5` are left alone |
| `hetero` | `"first"` | Mixed-type handling; see below |
| `index` | all | Use only the Nth top-level value (0-based); omit for all |
| `offset` | `0` | Skip the first N results |
| `limit` | `0` | Stop after N results (0 = no limit) |
| `sort` | `""` | Comma-separated sort keys: query paths into each result, such as `Name` or `Address.Zip` (`.` for a scalar result), each optionally suffixed `:asc` or `:desc` |
| `sort_desc` | `false` | Sort keys without an `:asc`/`:desc` suffix in descending order (needs `sort`) |
| `sort_fold` | `false` | Case-insensitive string comparison when sorting (needs `sort`) |
| `sort_drop_missing` | `false` | Exclude rows missing all sort keys (needs `sort`) |
| `bytes` | `"hex"` | Byte rendering: `hex`, `base64`, or `literal` |
| `max_bytes` | `64` | Truncation limit for byte slices (0 = no limit) |
| `time_format` | RFC3339Nano | Go time layout for `time.Time` values |

TSV output escapes rather than quotes: a tab, newline, carriage return or
backslash inside a cell is written as `\t`, `\n`, `\r` or `\\`, so every row
stays on one line. Turn on `csv_safe` when the output may be opened in a
spreadsheet; leave it off when a program needs the exact cell text.

Note that `gob_tabular` is not simply `gob_decode` with a different renderer.
It has no `raw`, `compact`, or `null_on_miss`, since none of them have a
meaning for tabular output, and its `format` selects `csv`/`tsv` rather than
`pretty`/`json`. A query that matches nothing returns an empty response
rather than an error.

### Heterogeneous types

A query can match structs of several different Go types, which have no single
set of columns. `hetero` decides what to do:

| Mode | Behavior |
|---|---|
| `first` | Keep the first type matched; skip every row of a different type |
| `reject` | Return an error on the first type mismatch |
| `union` | Buffer every row, then print one table whose header holds every column seen; rows get empty cells for the columns their type lacks |
| `partition` | Start a new table (blank line, then a fresh header) whenever the type changes |

`first` is the safe default for the common case where a stray value of another
type would otherwise corrupt the columns. `reject` turns that silent skip into
an error, which is what you want when uniformity is an assumption you would
rather have checked. `union` and `partition` both keep everything, differing
in whether you want one wide table or several narrow ones. `union` holds every
row in memory until the stream ends; the other modes stream.

In `partition` mode, `sort` orders rows **within** each partition rather than
across the whole result, so the row order matches the tables actually printed.

## `gob_keys`

Returns the navigable keys at a path, as a JSON string array. For a struct,
the field names; for a slice or array, index strings (`"0"`, `"1"`, …); for a
`map[string]T`, the map keys, in the order the stream holds them.

A JSON string holds only valid UTF-8, so a key that is not valid UTF-8 comes
back Go-quoted, as `"\xff"` (in JSON, `"\"\\xff\""`), rather than with its
bad bytes replaced, which would make two such keys look alike. A key that
begins with a double quote is Go-quoted too, so that no other key can pass
for a quoted one. Every other key comes back as it is.

This is the tool for walking an unfamiliar shape one level at a time, and the
only way to discover map keys: a schema shows that a field is a
`map[string]T`, but not which keys a particular value holds.

The keys are those of the value in hand, so a struct lists only the fields it
carries. gob leaves out a field that holds its zero value (`0`, `""`,
`false`, nil or empty), so such a field is not listed. For every field a type
declares, use `gob_schema`.

| Parameter | Default | Description |
|---|---|---|
| `query` | `""` | Path to navigate to before listing keys |
| `index` | `0` | Use only the Nth top-level value (0-based) |

There is no `time_format`, since v0.5.0: field names, indices and string map
keys are the same whatever the time layout, and so is what a query selects,
because filters compare only strings and numbers. Sending it is an error.

**`index` defaults differently here.** `gob_decode` and `gob_tabular` process
every top-level value in the stream when `index` is omitted; `gob_keys`
inspects only the first. A single set of keys is the useful answer for
navigation, and a stream's values are usually the same type anyway, but it
does mean one argument blob reused across tools will not mean the same thing
in each.

Like `gob_types`, this returns a single JSON document, so an oversized result
is an error rather than a truncation.

## Resource limits

All input to this server is untrusted, and the entire formatted result comes
back as a single MCP text response. Both the bytes read and the bytes returned
therefore have a ceiling. Every tool accepts both limits:

| Parameter | Default | Maximum | Bounds |
|---|---|---|---|
| `read_limit` | 16 MiB for `gob_decode`, `gob_tabular` and `gob_keys`; 64 MiB for `gob_schema` and `gob_types` | 1 GiB | **Decompressed** bytes read from the input |
| `output_limit` | 1 MiB | 16 MiB | Response bytes, the truncation notice included; at least 256 |

Both take a byte count: the defaults are `16777216` (or `67108864`) and
`1048576`, the maximums `1073741824` and `16777216`.

`read_limit` applies after decompression, which is the number that matters: a
small compressed input can expand enormously, and capping the compressed size
would not stop it. A stream that passes it is an error that says so:

```text
decoding stream: gob: message 562 at offset 65464: stream passes the read limit of 65536 bytes; raise read_limit (the maximum is 1073741824)
```

Zero is rejected for both. Unlimited is precisely the configuration these
limits exist to prevent. An `output_limit` below 256 is rejected too, since
the truncation notice needs the room.

Inline `data` has one more ceiling, set by the MCP SDK rather than this
server: a single request over stdio may be at most 16 MiB, which leaves room
for about 12 MiB of gob once it is base64-encoded. A larger request is not an
error the tool can return. The server stops reading, writes `inbound
JSON-RPC frame exceeded the configured maximum line length` to stderr and
exits, and the client must start it again. Pass anything that large as
`file`.

### Memory

`read_limit` is also what bounds the server's memory, and the two groups of
tools need very different amounts. `gob_decode`, `gob_tabular` and
`gob_keys` hold a whole top-level value while they work on it, and with
`sort`, or `gob_tabular`'s `union` mode, every result until the stream ends.
A decoded value takes far more memory than its encoding, so these tools
default to 16 MiB. `gob_schema` and `gob_types` decode and check every value
but keep none, so their memory does not grow with the stream, only with its
largest message, which gobspect caps at 64 MiB; they default to 64 MiB.

Peak memory (resident set) of the server for one call, measured on
Linux/amd64:

| Call | Stream | Peak memory |
|---|---|---|
| `gob_decode`, pretty or json | One `[]int` of 16 million zeros, 16 MiB | 1.1 GB, 66 bytes per input byte |
| `gob_tabular` | The same | 1.1 GB |
| `gob_keys` | The same, listing its 16 million indices | 1.1 GB: the indices are written as they are made, so listing costs no more than decoding |
| `gob_decode` with `sort` | 880,000 small records, 16 MiB | 443 MB, 28 bytes per input byte |
| `gob_tabular` with `hetero: "union"` | The same | 558 MB |
| `gob_decode` without `sort` | The same | 26 MB: results stream |
| `gob_decode` | One `[]int` of 64 million zeros, 64 MiB, the old default | 3.0 GB |
| `gob_schema`, `gob_types` | 3.3 million small records, 62 MB | 17 MB |
| `gob_schema`, `gob_types` | 14 million small records, 256 MiB | 17 MB |
| `gob_schema`, `gob_types` | One `[]int` of 64 million zeros: one 64 MiB message | 290 MB |

A stream of small numbers is the worst case, because each one costs a byte
or two on the wire and much more decoded. Raise `read_limit` for the first
three tools only as far as the machine's memory allows: at the 1 GiB maximum
such a stream could need about 70 GB.

### What happens at the output limit

A result that fits in `output_limit` comes back whole. One that does not is
cut short, and its last line is a notice:

```text
... output truncated at 1048576 bytes; narrow the query, lower limit, or raise output_limit
```

The notice counts toward the limit, so a truncated response is never longer
than `output_limit`. Where the cut falls differs per tool, because their
output has different natural boundaries:

| Tool | Behavior at `output_limit` |
|---|---|
| `gob_decode` | Stops between whole rendered values and appends a truncation notice |
| `gob_tabular` | Trims to a whole row and appends a truncation notice; a CSV row whose quoted cell holds a newline is kept or dropped whole |
| `gob_schema` | Trims to a whole line and appends a truncation notice |
| `gob_types` | Returns an error |
| `gob_keys` | Returns an error |

`gob_types` and `gob_keys` each emit a single JSON document. Cutting one short
would produce text that does not parse, so they refuse rather than truncate.

When a response is truncated, raising `output_limit` is the last resort.
Narrowing `query` or setting `limit` is better: those bound the work, not just
the text, and they leave you with a result you can actually read.

## Queries

`gob_decode`, `gob_tabular` and `gob_keys` take a `query` in gq's query
language, documented in full on gq's
[Query language](https://github.com/codepuke/gobspect/blob/main/cmd/gq/docs/01-query-language.md)
page. gq's examples start each query with a dot and quote it for the shell;
here the query is a JSON string, so neither is needed: `Customer` and
`.Customer` are the same path.

The query runs against each top-level value in turn. In the demo stream those
are the `Order` records, so `Customer` selects one name per order:

| Query | Selects |
|---|---|
| `""` (empty) | Every top-level value, whole |
| `Customer` | A struct field, or the entry of a `map[string]T` with that key: `Tags.region` |
| `Items.0`, `Items.-1` | A slice or array element by index; `-1` is the last |
| `Items.*.Price` | `*` fans out over every element of a slice, array or map |
| `..Price` | Recursive descent: every `Price` field at any depth |
| `[Status=shipped]` | A filter: only the orders whose `Status` matches |
| `ID,Customer,Status` | A projection: a struct holding just those fields, ready for `gob_tabular`; `Address/Zip` reaches into a nested struct |

Filters, in brief:

- `[F=glob]` and `[F!=glob]` match a string field. In a glob, `*` matches any
  run of characters, `/` included, `?` matches exactly one, and a quoted
  pattern may use classes such as `"[A-C]*"`.
- `[F~glob]` and `[F!~glob]` test a collection: the string elements of a slice
  or array, or the **keys** of a map. `[Tags~reg*]` matches every demo order,
  because each `Tags` map has the key `region`.
- `[F==n]`, `<`, `>`, `<=` and `>=` compare a number; `==` also takes `true`
  or `false`.
- `[F!]` and `[F!!]` test whether a field is present or absent. gob omits a
  struct field holding its zero value, so `[Count==0]` never matches a struct;
  write `[Count!!]`.
- `[a][b]` requires both; `[a]|[b]` requires either.

A query that matches nothing in any value, such as `Items.9` (no demo order
has ten items), is an error, `path "Items.9" not found`, unless `gob_decode`'s
`null_on_miss` is set. A fan-out that matches some values succeeds, so
`Items.4.SKU` returns the fifth item's SKU from each order that has one.

## A worked pass over an unknown file

Call `gob_schema` first:

```json
{ "file": "/tmp/demo_data.gob" }
```

It shows the stream holds `Order` values with an `Items []LineItem` field and
a `Tags map[string]string` field. `gob_keys` with no query confirms the field
names on the first real value:

```json
{ "file": "/tmp/demo_data.gob" }
```

```json
["Customer","ID","Items","PlacedAt","Status","Tags"]
```

The schema cannot say which keys `Tags` holds; `gob_keys` can. A Go map is
encoded in random order, so another copy of the stream may list them the
other way round:

```json
{ "file": "/tmp/demo_data.gob", "query": "Tags" }
```

```json
["region","source"]
```

Then narrow with `gob_decode`:

```json
{ "file": "/tmp/demo_data.gob", "query": "[Status=shipped].Customer", "limit": 5 }
```

```text
"Diana"
"Charlie"
"Charlie"
"Charlie"
"Eve"
```

And once the shape is settled, export it with `gob_tabular`:

```json
{ "file": "/tmp/demo_data.gob", "query": "ID,Customer,Status", "limit": 5 }
```

```text
ID,Customer,Status
1000,Bob,cancelled
1001,Eve,delivered
1002,Charlie,delivered
1003,Diana,shipped
1004,Diana,refunded
```
