//go:build unix

package tools_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/codepuke/gobspect-mcp/internal/tools"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// file must name a regular file. A FIFO with no writer blocked the open
// forever, ignoring cancellation, and a path to a pipe the server holds,
// such as /dev/stdin, read the server's own JSON-RPC input.
func TestResolve_RejectsFilesThatAreNotRegular(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	require.NoError(t, syscall.Mkfifo(fifo, 0o600))

	// A pipe with a writer and nothing written: opening it succeeds, and
	// reading it would block.
	pr, pw, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { pr.Close(); pw.Close() })

	cases := []struct {
		name, path, want string
	}{
		{"fifo without a writer", fifo, "is a pipe, not a regular file"},
		{"pipe through /dev/fd", fmt.Sprintf("/dev/fd/%d", pr.Fd()), "is a pipe, not a regular file"},
		{"directory", dir, "is a directory, not a regular file"},
		{"device", "/dev/null", "is a device, not a regular file"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			done := make(chan error, 1)
			go func() {
				r, err := tools.Resolve(context.Background(), "", tc.path, testReadLimit)
				if err == nil {
					r.Close()
				}
				done <- err
			}()
			select {
			case err := <-done:
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.want)
			case <-time.After(5 * time.Second):
				t.Fatalf("Resolve(%q) blocked", tc.path)
			}
		})
	}
}
