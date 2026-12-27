# Project: gobspect-mcp

An MCP server wrapping the [`gobspect`](https://github.com/codepuke/gobspect) library. Exposes gob stream inspection, querying, and extraction capabilities as MCP tools for use with LLMs and MCP-compatible clients.

## PRD.md Execution

ALWAYS check off each box as tasks are completed.

When asked to implement a PRD.md:
1. Read the full PRD file before starting
2. Implement features in the order they appear — dependencies flow top to bottom
3. Do not start the next phase until the current one has passing tests
4. After all phases complete, run `go test ./...` and report results

## Architecture

```
gobspect-mcp/
├── cmd/gobspect-mcp/
│   ├── main.go                 # Entry point: server setup, StdioTransport, tool registration, version
│   └── version_test.go         # Pins the version const to the git tag
├── internal/tools/
│   ├── input.go                # Resolve(ctx, data, file, readLimit) (io.ReadCloser, error)
│   ├── limits.go               # read/output limits and the output-cap helpers
│   ├── args.go                 # argument checks shared by gob_decode and gob_tabular
│   ├── schema.go               # gob_schema tool handler
│   ├── types.go                # gob_types tool handler
│   ├── decode.go               # gob_decode tool handler
│   ├── tabular.go              # gob_tabular tool handler
│   └── keys.go                 # gob_keys tool handler
├── docs/                       # Published to codepuke.com by the sync in the codepuke repo
└── PRD.md
```

The server registers five tools with `mcp.AddTool` and runs forever via `server.Connect` + `session.Wait()` over `StdioTransport`.

## Key Dependencies

- `github.com/codepuke/gobspect` — decode-only gob inspection library (tagged release, see go.mod)
- `github.com/modelcontextprotocol/go-sdk` — MCP server/client SDK

## Tool Input Convention

Every tool accepts exactly one of:
- `data` (string): Base64 Standard Encoding of raw gob bytes
- `file` (string): Absolute path to a `.gob` file on the filesystem. It must be a regular file: `Resolve` opens it with `O_NONBLOCK` (a FIFO must not block the open) and checks the opened file, refusing pipes, devices and directories, since a FIFO hangs and `/dev/stdin` is the server's own JSON-RPC input

`tools.Resolve(ctx context.Context, data, file string, readLimit int64) (io.ReadCloser, error)` enforces this exclusivity. All tool handlers call it first, with the request's context, and `defer r.Close()`. Every read of the source and of the decompressed stream checks that context, so a cancelled request stops reading.

Every tool also accepts `read_limit` and `output_limit`; see "Resource limits" below.

### Automatic decompression

`Resolve` hands the source to `gobspect/decompress.Reader`, which sniffs the leading magic bytes and removes one compression layer — gzip, zstd, xz, bzip2, or single-entry zip — so handlers always see raw gob bytes. Unrecognized input passes through byte-identical.

Detection is by **content, never by extension**, and it applies to `data` and `file` alike. Do not add extension dispatch back: a mislabeled name must not select a codec. Zip input is buffered fully in memory, which is why `Resolve` caps the source reader.

### Resource limits

All input is untrusted and the whole response is returned as one MCP text block, so both are bounded (see `internal/tools/limits.go`):

- `read_limit` — decompressed bytes, wired to `gobspect.WithReadLimit`, and also used as the source cap inside `Resolve`. Default 16 MiB for `gob_decode`, `gob_tabular` and `gob_keys`, which hold decoded values (up to ~70 bytes of RAM per input byte; see docs/02-tools.md "Memory"), and 64 MiB for `gob_schema` and `gob_types`, which keep none; max 1 GiB.
- `output_limit` — response bytes, the truncation notice included. Default 1 MiB, min 256, max 16 MiB. A result that fits is never truncated; one that does not is trimmed to leave room for the notice (`truncatedResponse` in limits.go).

Zero is rejected for both; unlimited is the configuration these prevent. `gob_decode` renders each result straight into the capped response (`output` in limits.go), so a value that does not fit stops rendering at the limit and is dropped whole; the cap's `errOutputLimit` comes back from the pipeline sink. The cap also checks the request's context on every write, so cancellation stops a render; `gob_tabular` caps the printer's writer (it cannot see rows: the printer buffers, and union and partition write rows at flush) and trims what is kept to the last whole record, at the last newline for TSV and where `encoding/csv` last finished a record for CSV, whose quoted cells may hold newlines; `gob_schema` truncates at a line boundary; `gob_types` and `gob_keys` emit a single JSON document, so they error rather than produce invalid JSON.

## Code Style

- Standard Go conventions. Run `gofmt`, `go vet`, `staticcheck`.
- Error messages: lowercase, no trailing punctuation, include context: `"decoding stream: %w"`. Note that `Resolve`'s errors are returned verbatim by handlers, not re-wrapped — tests assert on the unwrapped text.
- No panics in tool handlers. Return errors; the SDK converts them to tool errors.
- Use the generic `mcp.AddTool[In, Out]` function with typed input structs — do NOT use `server.AddTool` (raw handler).
- Input structs live in the same file as the handler. Keep tool input structs small and focused.
- Go 1.26+: use `any` not `interface{}`, use `slices`/`maps` stdlib packages.

## Testing

- Use `github.com/stretchr/testify` for assertions.
- Table-driven tests with `t.Run()`.
- Gob test fixtures live in `internal/tools/testdata/`.
- Regenerate fixtures with `cd internal/tools && go run testdata/generate.go` when types change. Do not commit a regenerated `map_value.gob` — gob's map byte order is unstable, so it diffs spuriously.
- Test each tool handler directly (not via MCP protocol); wire up an in-memory MCP connection only for integration tests.
- Fuzz targets live in `internal/tools/fuzz_test.go` and follow gobspect's convention: a first-line `// Fuzzing baseline: <date>. Ran <t>, no failures, <n> corpus entries.` comment, updated after each real run. Fuzzed bytes always go through the base64 `data` input — never fuzz caller-supplied file paths against the real filesystem.
- Where a tool claims equivalence to a gq invocation, prefer a parity assertion. `TestHandleTabular_PartitionMatchesGQ` cross-checks the real binary when `gq` is on `PATH` and skips otherwise.

## Releasing

The version reported to MCP clients must equal the repository tag. It is the one piece of release metadata not derived from anything else, so it drifts silently unless a release follows this checklist.

`serverVersion()` in `cmd/gobspect-mcp/main.go` prefers the module version the toolchain stamps into a binary installed with `go install ...@vX.Y.Z`, which comes from the tag and cannot drift. The `version` const is the fallback for a plain `go build`, and it is the value a human has to keep correct.

This repo versions independently of the `github.com/codepuke/gobspect` version in go.mod. The two numbers coincided at v0.3.1 — the tag jumped v0.1.2 → v0.3.1 to line up with the library at the time — but that is history, not a rule. Either can need a patch the other does not, so pick this repo's next version from its own changes.

To cut a release:

1. Set the `version` const in `cmd/gobspect-mcp/main.go` to the version being released, without the `v`, and add the release's section to `CHANGELOG.md`.
2. `go test ./...`, then commit and push to `main`.
3. `git tag -a vX.Y.Z -m "vX.Y.Z" && git push origin vX.Y.Z`.
4. `go test ./cmd/...` again. `TestVersionMatchesGitTag` runs only on a tagged commit — this is the run that exercises it, and the last chance to catch a mismatch before the release notes go out.
5. `gh release create vX.Y.Z`, with the CHANGELOG section as the notes.

## Things to Watch Out For

- The query→index→sort→offset→limit pipeline and gq's value renderer come from `gobspect/gq` (`gq.Pipeline`, `gq.Render`); decompression comes from `gobspect/decompress`; sorting and tabular output from `gobspect/sortval` and `gobspect/tabular`. Do NOT reimplement any of them — that duplication is exactly what v0.3.1 removed. `cmd/gq` remains unimportable (`package main`), but everything it does is now library code.
- `gq.Pipeline`'s zero `Index` selects only the **first** top-level value. Map a nil `*int` input to `gq.IndexAll`, never to 0.
- `gq.Pipeline` returns decode errors unwrapped and sink errors wrapped in `*gq.SinkError`. Handlers must re-add their own `"decoding stream: %w"` context and unwrap sink errors, or error text drifts.
- For `gob_tabular`, the `hetero` mode (first/reject/union/partition) follows the exact semantics documented in the gq README and the `gobspect/tabular` package. `gq.RunTabular` reads the printer's mode and sorts per struct-type partition in `partition` mode — do not sort globally before it.
- `query.Parse` panics on syntactically invalid expressions in the convenience functions (`Get`, `All`). Always use `query.Parse` + `query.AllPath`/`query.GetPath` in tool handlers so errors surface as tool errors, not panics.
- The `version` const in `cmd/gobspect-mcp/main.go` is not derived from the tag, and `TestVersionMatchesGitTag` only catches a mismatch once the tag exists. See "Releasing" above before tagging.
- Always update `skill/SKILL.md` with latest functionality after completing any changes to the code.
- Output size: tools collect results in memory. `output_limit` bounds the response, but `limit` is still the better tool for LLM callers — it bounds the work, not just the text.
