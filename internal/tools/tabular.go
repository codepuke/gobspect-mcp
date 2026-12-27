package tools

import (
	"context"
	"errors"
	"fmt"

	"github.com/codepuke/gobspect"
	"github.com/codepuke/gobspect/gq"
	"github.com/codepuke/gobspect/query"
	"github.com/codepuke/gobspect/sortval"
	"github.com/codepuke/gobspect/tabular"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TabularInput is the input for the gob_tabular tool.
type TabularInput struct {
	Data            string `json:"data,omitempty"              jsonschema:"Base64-encoded gob bytes"`
	File            string `json:"file,omitempty"              jsonschema:"Absolute path to a gob file"`
	Query           string `json:"query,omitempty"             jsonschema:"Path expression (e.g. .Items.*)"`
	Format          string `json:"format,omitempty"            jsonschema:"Output format: csv (default) or tsv"`
	Index           *int   `json:"index,omitempty"             jsonschema:"Use only the Nth top-level value (0-based); omit for all"`
	Offset          int    `json:"offset,omitempty"            jsonschema:"Skip the first N results"`
	Limit           int    `json:"limit,omitempty"             jsonschema:"Stop after N results (0 = no limit)"`
	Sort            string `json:"sort,omitempty"              jsonschema:"Comma-separated sort keys: query paths into each result (e.g. Name or Address.Zip; . for a scalar result), each optionally suffixed :asc or :desc"`
	SortDesc        bool   `json:"sort_desc,omitempty"         jsonschema:"Sort keys without an :asc/:desc suffix descending (needs sort)"`
	SortFold        bool   `json:"sort_fold,omitempty"         jsonschema:"Case-insensitive string comparison in sort (needs sort)"`
	SortDropMissing bool   `json:"sort_drop_missing,omitempty" jsonschema:"Exclude rows missing all sort keys (needs sort)"`
	NoHeaders       bool   `json:"no_headers,omitempty"        jsonschema:"Suppress the header row"`
	CSVSafe         bool   `json:"csv_safe,omitempty"          jsonschema:"Prefix cells a spreadsheet would run as formulas (starting with = + - @ tab or CR) with a single quote"`
	Hetero          string `json:"hetero,omitempty"            jsonschema:"Heterogeneous-type handling: first (default), reject, union, or partition"`
	Bytes           string `json:"bytes,omitempty"             jsonschema:"Byte rendering: hex (default), base64, or literal"`
	MaxBytes        *int   `json:"max_bytes,omitempty"         jsonschema:"Truncation limit for byte slices (0 = no limit; default 64)"`
	TimeFormat      string `json:"time_format,omitempty"       jsonschema:"Go time layout for time.Time values (default: RFC3339Nano)"`
	ReadLimit       *int64 `json:"read_limit,omitempty"        jsonschema:"Max decompressed bytes to read from the input (default 16777216, max 1073741824)"`
	OutputLimit     *int   `json:"output_limit,omitempty"      jsonschema:"Max response bytes, truncation notice included (default 1048576, min 256, max 16777216)"`
}

func registerTabular(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "gob_tabular",
		Description: "Decode a gob stream and return values as CSV or TSV rows. Provide data (base64) or file (path). Equivalent to 'gq -format csv/tsv [flags] [query]'.",
	}, handleTabular)
}

func handleTabular(ctx context.Context, _ *mcp.CallToolRequest, in TabularInput) (*mcp.CallToolResult, any, error) {
	readLimit, outputLimit, err := resolveLimits(in.ReadLimit, in.OutputLimit, defaultValueReadLimit)
	if err != nil {
		return nil, nil, err
	}

	format := in.Format
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "tsv" {
		return nil, nil, fmt.Errorf("unknown format %q; use csv or tsv", format)
	}
	if in.Index != nil && *in.Index < 0 {
		return nil, nil, fmt.Errorf("index must be non-negative")
	}
	if err := checkCounts(in.Offset, in.Limit, in.MaxBytes); err != nil {
		return nil, nil, err
	}
	if err := checkSortFlags(in.Sort, in.SortDesc, in.SortFold, in.SortDropMissing); err != nil {
		return nil, nil, err
	}

	heteroMode, ok := tabular.ParseHeterogeneousMode(in.Hetero)
	if !ok {
		return nil, nil, fmt.Errorf("unknown hetero value %q; use first, reject, union, or partition", in.Hetero)
	}

	bytesFormat, ok := gobspect.ParseBytesFormat(in.Bytes)
	if !ok {
		return nil, nil, fmt.Errorf("unknown bytes value %q; use hex, base64, or literal", in.Bytes)
	}

	maxBytes := 64
	if in.MaxBytes != nil {
		maxBytes = *in.MaxBytes
	}

	r, err := Resolve(ctx, in.Data, in.File, readLimit)
	if err != nil {
		return nil, nil, withReadLimitHint(err, readLimit)
	}
	defer r.Close()

	inspOpts := []gobspect.Option{gobspect.WithReadLimit(readLimit)}
	if in.TimeFormat != "" {
		inspOpts = append(inspOpts, gobspect.WithTimeFormat(in.TimeFormat))
	}
	ins := gobspect.New(inspOpts...)

	queryExpr := query.NormalizeQuery(in.Query)
	path, err := query.Parse(queryExpr)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid query expression %q: %w", in.Query, err)
	}

	var spec sortval.SortSpec
	if in.Sort != "" {
		spec, err = sortval.ParseSortSpec(in.Sort, sortval.ParseOptions{Desc: in.SortDesc, Comparer: gobspect.Comparer{Fold: in.SortFold}, DropMissing: in.SortDropMissing})
		if err != nil {
			return nil, nil, err
		}
	}

	tabFormat := tabular.CSV
	if format == "tsv" {
		tabFormat = tabular.TSV
	}

	stream := ins.Stream(r)
	// The printer buffers its output, and in union and partition mode writes
	// rows only at Flush, so this handler never sees where a row ends. The
	// output limit is enforced on the printer's writer instead, and a
	// truncated result trimmed back to the end of a whole record.
	buf := &output{ctx: ctx, limit: outputLimit}
	tp := tabular.NewPrinter(buf,
		tabular.WithFormat(tabFormat),
		tabular.WithFormulaGuard(in.CSVSafe),
		tabular.WithNoHeaders(in.NoHeaders),
		tabular.WithStream(stream),
		tabular.WithBytesFormat(bytesFormat),
		tabular.WithMaxBytes(maxBytes),
		tabular.WithHeterogeneousMode(heteroMode),
	)

	p := gq.Pipeline{
		Path:   path,
		Index:  gq.IndexAll,
		Offset: in.Offset,
		Limit:  in.Limit,
		Sort:   spec,
	}
	if in.Index != nil {
		p.Index = *in.Index
	}

	// RunTabular reads the printer's heterogeneous mode, so a sort in
	// partition mode orders rows within each struct-type partition rather than
	// globally — matching the tables the printer emits.
	if _, err := p.RunTabular(stream, tp); err != nil && !errors.Is(err, errOutputLimit) {
		var sinkErr *gq.SinkError
		if errors.As(err, &sinkErr) {
			return nil, nil, sinkErr.Err
		}
		return nil, nil, withReadLimitHint(fmt.Errorf("decoding stream: %w", err), readLimit)
	}

	if err := tp.Flush(); err != nil && !errors.Is(err, errOutputLimit) {
		return nil, nil, fmt.Errorf("flushing tabular output: %w", err)
	}

	out := buf.buf.String()
	if buf.truncated {
		clamp := clampToCSVRecord
		if tabFormat == tabular.TSV {
			clamp = clampToLine // TSV escapes newlines in cells
		}
		out = truncatedResponse(out, outputLimit, clamp)
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: out}},
	}, nil, nil
}
