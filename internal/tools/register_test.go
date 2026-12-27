package tools_test

import (
	"context"
	"testing"

	"github.com/codepuke/gobspect-mcp/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// connect serves the registered tools over an in-memory transport and returns
// a connected client session. Calls through it go through the SDK's argument
// validation, which calling a handler directly skips.
func connect(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()

	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	tools.Register(server)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = serverSession.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// TestRegister_TimeFormat pins which tools take time_format. Schema and type
// metadata hold no time values, and gob_keys lists field names, indices and
// string map keys, none of which a time layout can change, so those three do
// not declare it, and the SDK rejects an argument a tool does not declare.
func TestRegister_TimeFormat(t *testing.T) {
	t.Parallel()
	session := connect(t)

	cases := []struct {
		tool     string
		accepted bool
	}{
		{"gob_schema", false},
		{"gob_types", false},
		{"gob_keys", false},
		{"gob_decode", true},
		{"gob_tabular", true},
	}

	for _, tc := range cases {
		t.Run(tc.tool, func(t *testing.T) {
			res, err := session.CallTool(context.Background(), &mcp.CallToolParams{
				Name: tc.tool,
				Arguments: map[string]any{
					"file":        fixturePath("simple_struct.gob"),
					"time_format": "2006-01-02",
				},
			})
			require.NoError(t, err)
			require.NotEmpty(t, res.Content)
			text := res.Content[0].(*mcp.TextContent).Text

			if tc.accepted {
				assert.False(t, res.IsError, "unexpected tool error: %s", text)
				return
			}
			assert.True(t, res.IsError, "time_format was accepted: %s", text)
			assert.Contains(t, text, "time_format")
		})
	}
}
