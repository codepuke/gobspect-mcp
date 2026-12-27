package tools_test

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/codepuke/gobspect-mcp/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleTypes_File(t *testing.T) {
	in := tools.TypesInput{File: fixturePath("simple_struct.gob")}
	result, _, err := tools.HandleTypesForTest(context.Background(), &mcp.CallToolRequest{}, in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := result.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, "SimpleStruct") {
		t.Errorf("expected type name in types output, got: %s", text)
	}
	// Must be valid JSON array.
	if !strings.HasPrefix(strings.TrimSpace(text), "[") {
		t.Errorf("expected JSON array, got: %s", text)
	}
}

func TestHandleTypes_Base64(t *testing.T) {
	in := tools.TypesInput{Data: fixtureBase64(t, "simple_struct.gob")}
	result, _, err := tools.HandleTypesForTest(context.Background(), &mcp.CallToolRequest{}, in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := result.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, "SimpleStruct") {
		t.Errorf("expected type name in types output, got: %s", text)
	}
}

func TestHandleTypes_MultiValue(t *testing.T) {
	in := tools.TypesInput{File: fixturePath("multi_value.gob")}
	result, _, err := tools.HandleTypesForTest(context.Background(), &mcp.CallToolRequest{}, in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := result.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, "SimpleStruct") {
		t.Errorf("expected SimpleStruct in types output, got: %s", text)
	}
}

// gob_types needs only the type definitions, so it must not keep the values
// it decodes: it used to collect them all, taking 1.3 GB where gob_schema
// took 17 MB on a stream of 11 million values. One []int of a million zeros
// is 1 MB of stream and 16 MB of decoded values.
func TestHandleTypes_KeepsNoValues(t *testing.T) {
	data := encodeGob(t, make([]int, 1<<20))

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, _, err := tools.HandleTypesForTest(context.Background(), &mcp.CallToolRequest{}, tools.TypesInput{Data: data})
	runtime.ReadMemStats(&after)
	require.NoError(t, err)

	allocated := after.TotalAlloc - before.TotalAlloc
	assert.Less(t, allocated, uint64(16<<20), "allocated %d bytes: the values were kept", allocated)
}
