// Package tools implements the five gobspect MCP tool handlers.
package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/codepuke/gobspect/decompress"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Resolve decodes base64 data or opens the named file and returns a ReadCloser
// over the raw gob bytes. Exactly one of data or file must be non-empty.
//
// Compression is detected by sniffing the input's leading magic bytes, never by
// file extension, so gzip, zstd, xz, bzip2, and single-entry zip inputs are
// decompressed transparently on both paths and anything else passes through
// unchanged. readLimit caps the bytes read from the source; it bounds the
// in-memory buffering that zip input requires. Every read, of the source and
// of the decompressed stream, first checks ctx, so a cancelled request stops
// reading.
//
// Caller must close the returned reader.
func Resolve(ctx context.Context, data, file string, readLimit int64) (io.ReadCloser, error) {
	if data != "" && file != "" {
		return nil, fmt.Errorf("provide either data or file, not both")
	}
	if data == "" && file == "" {
		return nil, fmt.Errorf("provide either data or file")
	}

	if data != "" {
		b, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			b, err = base64.RawStdEncoding.DecodeString(data)
			if err != nil {
				return nil, fmt.Errorf("decoding base64 data: %w", err)
			}
		}
		dr, err := decompress.Reader(ctxReader{ctx: ctx, r: &limitedSource{r: bytes.NewReader(b), limit: readLimit}})
		if err != nil {
			return nil, err
		}
		return composite{r: ctxReader{ctx: ctx, r: dr}, closers: []io.Closer{dr}}, nil
	}

	// The server's working directory is wherever its client started it, which
	// a caller cannot know, so a relative path has no meaning here.
	if !filepath.IsAbs(file) {
		return nil, fmt.Errorf("file must be an absolute path; got %q", file)
	}
	f, err := openRegular(file)
	if err != nil {
		return nil, err
	}
	dr, err := decompress.Reader(ctxReader{ctx: ctx, r: &limitedSource{r: f, limit: readLimit}})
	if err != nil {
		f.Close()
		return nil, err
	}
	// decompress.Reader never closes its source, so the file stays ours.
	return composite{r: ctxReader{ctx: ctx, r: dr}, closers: []io.Closer{dr, f}}, nil
}

// openRegular opens name for reading, and accepts it only if it is a regular
// file. Anything else can hang the server or read what is not a gob file: a
// FIFO blocks the open until some writer appears, and a path to a pipe the
// server holds, such as /dev/stdin, would read its own JSON-RPC input. The
// open is non-blocking, so a FIFO cannot hold it up, and the check is made on
// the opened file, so the path cannot be swapped between check and open.
// Reads from a regular file never block, so the flag changes nothing after.
func openRegular(name string) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("opening file: %w", err)
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("opening file: %w", err)
	}
	if mode := fi.Mode(); !mode.IsRegular() {
		f.Close()
		return nil, fmt.Errorf("opening file: %s is %s, not a regular file", name, fileKind(mode))
	}
	return f, nil
}

// fileKind names the kind of file a non-regular mode describes.
func fileKind(mode fs.FileMode) string {
	switch {
	case mode.IsDir():
		return "a directory"
	case mode&fs.ModeNamedPipe != 0:
		return "a pipe" // a FIFO, or a pipe reached through /dev/fd or /proc
	case mode&fs.ModeSocket != 0:
		return "a socket"
	case mode&fs.ModeDevice != 0:
		return "a device"
	default:
		return "a special file"
	}
}

// ctxReader reads from r until ctx is done, then reports ctx's error.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// composite reads from r and closes every closer in order, reporting the first
// error encountered.
type composite struct {
	r       io.Reader
	closers []io.Closer
}

func (c composite) Read(p []byte) (int, error) { return c.r.Read(p) }

func (c composite) Close() error {
	var first error
	for _, cl := range c.closers {
		if err := cl.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Register adds all gobspect-mcp tools to s.
func Register(s *mcp.Server) {
	registerSchema(s)
	registerTypes(s)
	registerDecode(s)
	registerKeys(s)
	registerTabular(s)
}
