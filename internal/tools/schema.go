package tools

import (
	"context"
	"fmt"

	"github.com/codepuke/gobspect"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SchemaInput is the input for the gob_schema tool.
type SchemaInput struct {
	Data        string `json:"data,omitempty"         jsonschema:"Base64-encoded gob bytes"`
	File        string `json:"file,omitempty"         jsonschema:"Absolute path to a gob file"`
	ReadLimit   *int64 `json:"read_limit,omitempty"   jsonschema:"Max decompressed bytes to read from the input (default 67108864, max 1073741824)"`
	OutputLimit *int   `json:"output_limit,omitempty" jsonschema:"Max response bytes before truncation (default 1048576, max 16777216)"`
}

func registerSchema(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "gob_schema",
		Description: "Print the Go-style type declarations embedded in a gob stream. Provide data (base64) or file (path). Equivalent to 'gq -schema'.",
	}, handleSchema)
}

func handleSchema(ctx context.Context, _ *mcp.CallToolRequest, in SchemaInput) (*mcp.CallToolResult, any, error) {
	readLimit, outputLimit, err := resolveLimits(in.ReadLimit, in.OutputLimit)
	if err != nil {
		return nil, nil, err
	}

	r, err := Resolve(ctx, in.Data, in.File, readLimit)
	if err != nil {
		return nil, nil, err
	}
	defer r.Close()

	ins := gobspect.New(gobspect.WithReadLimit(readLimit))

	schema, err := ins.Stream(r).Schema()
	if err != nil {
		return nil, nil, fmt.Errorf("reading schema: %w", err)
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: capText(schema.String(), outputLimit)}},
	}, nil, nil
}
