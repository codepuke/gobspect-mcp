package tools

import (
	"bufio"
	"context"
	"errors"
	"fmt"

	"github.com/codepuke/gobspect"
	"github.com/codepuke/gobspect/gq"
	"github.com/codepuke/gobspect/query"
	"github.com/codepuke/gobspect/sortval"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// DecodeInput is the input for the gob_decode tool.
type DecodeInput struct {
	Data            string `json:"data,omitempty"              jsonschema:"Base64-encoded gob bytes"`
	File            string `json:"file,omitempty"              jsonschema:"Absolute path to a gob file"`
	Query           string `json:"query,omitempty"             jsonschema:"Path expression (e.g. .Field.Sub or .Items.*)"`
	Format          string `json:"format,omitempty"            jsonschema:"Output format: pretty (default) or json"`
	Index           *int   `json:"index,omitempty"             jsonschema:"Return only the Nth top-level value (0-based); omit for all"`
	Offset          int    `json:"offset,omitempty"            jsonschema:"Skip the first N results"`
	Limit           int    `json:"limit,omitempty"             jsonschema:"Stop after N results (0 = no limit)"`
	Sort            string `json:"sort,omitempty"              jsonschema:"Comma-separated sort keys: query paths into each result (e.g. Name or Address.Zip; . for a scalar result), each optionally suffixed :asc or :desc"`
	SortDesc        bool   `json:"sort_desc,omitempty"         jsonschema:"Sort keys without an :asc/:desc suffix descending (needs sort)"`
	SortFold        bool   `json:"sort_fold,omitempty"         jsonschema:"Case-insensitive string comparison in sort (needs sort)"`
	SortDropMissing bool   `json:"sort_drop_missing,omitempty" jsonschema:"Exclude rows missing all sort keys (needs sort)"`
	Raw             bool   `json:"raw,omitempty"               jsonschema:"For string results, omit surrounding quotes (pretty only)"`
	Compact         bool   `json:"compact,omitempty"           jsonschema:"Compact JSON output, without indentation (json only)"`
	NullOnMiss      bool   `json:"null_on_miss,omitempty"      jsonschema:"Emit null instead of an error when the query path is not found (needs query)"`
	LargeInts       string `json:"large_ints,omitempty"        jsonschema:"JSON rendering of integers beyond +/-(2^53-1), which JavaScript rounds: numbers (default) or strings"`
	TimeFormat      string `json:"time_format,omitempty"       jsonschema:"Go time layout for time.Time values (default: RFC3339Nano)"`
	Bytes           string `json:"bytes,omitempty"             jsonschema:"Byte rendering: hex (default), base64, or literal (pretty only)"`
	MaxBytes        *int   `json:"max_bytes,omitempty"         jsonschema:"Truncation limit for byte slices (0 = no limit; default 64; pretty only)"`
	ReadLimit       *int64 `json:"read_limit,omitempty"        jsonschema:"Max decompressed bytes to read from the input (default 16777216, max 1073741824)"`
	OutputLimit     *int   `json:"output_limit,omitempty"      jsonschema:"Max response bytes, truncation notice included (default 1048576, min 256, max 16777216)"`
}

func registerDecode(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "gob_decode",
		Description: "Decode and query a gob stream, returning formatted values. Provide data (base64) or file (path). Equivalent to 'gq [flags] [query]'.",
	}, handleDecode)
}

func handleDecode(ctx context.Context, _ *mcp.CallToolRequest, in DecodeInput) (*mcp.CallToolResult, any, error) {
	readLimit, outputLimit, err := resolveLimits(in.ReadLimit, in.OutputLimit, defaultValueReadLimit)
	if err != nil {
		return nil, nil, err
	}

	format := in.Format
	if format == "" {
		format = "pretty"
	}
	if format != "pretty" && format != "json" {
		return nil, nil, fmt.Errorf("unknown format %q; use pretty or json", format)
	}
	renderFormat, _ := gq.ParseFormat(format)
	if in.LargeInts != "" && in.LargeInts != "numbers" && in.LargeInts != "strings" {
		return nil, nil, fmt.Errorf("unknown large_ints value %q; use numbers or strings", in.LargeInts)
	}
	if in.Index != nil && *in.Index < 0 {
		return nil, nil, fmt.Errorf("index must be non-negative")
	}
	if err := checkCounts(in.Offset, in.Limit, in.MaxBytes); err != nil {
		return nil, nil, err
	}

	bytesFormat, ok := gobspect.ParseBytesFormat(in.Bytes)
	if !ok {
		return nil, nil, fmt.Errorf("unknown bytes value %q; use hex, base64, or literal", in.Bytes)
	}

	// Arguments that apply to one format only.
	for _, a := range []struct {
		name   string
		set    bool
		format string
	}{
		{"bytes", in.Bytes != "", "pretty"},
		{"max_bytes", in.MaxBytes != nil, "pretty"},
		{"raw", in.Raw, "pretty"},
		{"compact", in.Compact, "json"},
		{"large_ints", in.LargeInts != "", "json"},
	} {
		if a.set && format != a.format {
			return nil, nil, fmt.Errorf("%s has no effect with format %s", a.name, format)
		}
	}
	if err := checkSortFlags(in.Sort, in.SortDesc, in.SortFold, in.SortDropMissing); err != nil {
		return nil, nil, err
	}
	// The identity query selects every value whole and can never miss.
	queryExpr := query.NormalizeQuery(in.Query)
	if in.NullOnMiss && queryExpr == "" {
		return nil, nil, errors.New("null_on_miss has no effect without a query expression")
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

	path, err := query.Parse(queryExpr)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid query expression %q: %w", in.Query, err)
	}

	var sortSpec sortval.SortSpec
	if in.Sort != "" {
		sortSpec, err = sortval.ParseSortSpec(in.Sort, sortval.ParseOptions{Desc: in.SortDesc, Comparer: gobspect.Comparer{Fold: in.SortFold}, DropMissing: in.SortDropMissing})
		if err != nil {
			return nil, nil, err
		}
	}

	fmtOpts := []gobspect.FormatOption{
		gobspect.WithBytesFormat(bytesFormat),
		gobspect.WithMaxBytes(maxBytes),
	}

	stream := ins.Stream(r)

	p := gq.Pipeline{
		Path:   path,
		Index:  gq.IndexAll,
		Offset: in.Offset,
		Limit:  in.Limit,
		Sort:   sortSpec,
	}
	if in.Index != nil {
		p.Index = *in.Index
	}

	renderOpts := gq.RenderOptions{
		Format:        renderFormat,
		Raw:           in.Raw,
		Compact:       in.Compact,
		FormatOptions: fmtOpts,
	}
	if in.LargeInts == "strings" {
		renderOpts.JSONOptions = append(renderOpts.JSONOptions, gobspect.WithLargeIntsAsStrings(true))
	}

	// Each result renders straight into the capped response, so a value too
	// big for what is left stops rendering at the limit. A truncated
	// response then ends after the last whole value that leaves room for
	// the notice, at fit. The bufio.Writer is flushed after every value, to
	// find where each one ends.
	out := &output{ctx: ctx, limit: outputLimit}
	bw := bufio.NewWriter(out)
	notice := truncationNotice(outputLimit)
	fit := 0
	matched, err := p.Run(stream, func(v gobspect.Value) error {
		err := gq.Render(bw, v, renderOpts)
		if err == nil {
			err = bw.Flush()
		}
		if err == nil && out.buf.Len()+len(notice) <= outputLimit {
			fit = out.buf.Len()
		}
		return err
	})
	if err != nil && !errors.Is(err, errOutputLimit) {
		// The pipeline returns decode errors unwrapped and sink errors wrapped
		// in SinkError; both need the context the handler has always added.
		var sinkErr *gq.SinkError
		if errors.As(err, &sinkErr) {
			return nil, nil, sinkErr.Err
		}
		return nil, nil, withReadLimitHint(fmt.Errorf("decoding stream: %w", err), readLimit)
	}

	buf := &out.buf
	if out.truncated {
		buf.Truncate(fit)
		buf.WriteString(notice)
	}

	if queryExpr != "" && !matched {
		if in.NullOnMiss {
			buf.WriteString("null\n")
		} else {
			return nil, nil, fmt.Errorf("path %q not found", in.Query)
		}
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: buf.String()}},
	}, nil, nil
}
