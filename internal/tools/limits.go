package tools

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/codepuke/gobspect"
)

// Resource limits. Every tool input is untrusted: the server decompresses
// caller-supplied bytes and returns the whole formatted result as a single MCP
// text response, so both the decoded byte count and the response size need a
// ceiling. Callers may raise either limit up to the hard maximum; zero is not
// accepted, because "unlimited" is exactly the configuration these guard
// against.
//
// The default read limit depends on the tool. gob_decode, gob_tabular and
// gob_keys hold a whole decoded value, and with a sort every result, which
// takes up to about 70 bytes of memory per input byte, so they default to
// 16 MiB. gob_schema and gob_types keep no values, so their memory does not
// grow with the stream, and they default to 64 MiB.
const (
	defaultValueReadLimit  int64 = 16 << 20 // gob_decode, gob_tabular, gob_keys
	defaultSchemaReadLimit int64 = 64 << 20 // gob_schema, gob_types
	maxReadLimit           int64 = 1 << 30  // 1 GiB

	defaultOutputLimit = 1 << 20  // 1 MiB of response text
	minOutputLimit     = 256      // room for the truncation notice and more
	maxOutputLimit     = 16 << 20 // 16 MiB
)

// limitedSource caps the bytes read from a compressed (or raw) input source.
// The read limit proper applies to the decompressed side via
// gobspect.WithReadLimit; this cap bounds the source itself, which matters
// because decompress.Reader buffers zip archives fully in memory. It reports an
// error rather than truncating, so an over-long input never looks like a
// corrupt gob stream.
type limitedSource struct {
	r     io.Reader
	limit int64
	read  int64
}

func (l *limitedSource) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.read += int64(n)
	if l.read > l.limit {
		return n, sourceLimitError{limit: l.limit}
	}
	return n, err
}

// sourceLimitError is the error limitedSource reports. It matches
// gobspect.ErrReadLimit, so a source that passes read_limit is reported like
// a stream that does.
type sourceLimitError struct{ limit int64 }

func (e sourceLimitError) Error() string {
	return fmt.Sprintf("input exceeds read_limit of %d bytes", e.limit)
}

// Is reports whether target is gobspect.ErrReadLimit.
func (e sourceLimitError) Is(target error) bool { return target == gobspect.ErrReadLimit }

// withReadLimitHint adds what to do about it to an error the read limit
// caused, readLimit being the limit in force; any other error it returns
// unchanged.
func withReadLimitHint(err error, readLimit int64) error {
	switch {
	case !errors.Is(err, gobspect.ErrReadLimit):
		return err
	case readLimit >= maxReadLimit:
		return fmt.Errorf("%w; that is the largest read_limit", err)
	default:
		return fmt.Errorf("%w; raise read_limit (the maximum is %d)", err, maxReadLimit)
	}
}

// errOutputLimit stops a pipeline once the response buffer is full. It travels
// back through gq.Pipeline wrapped in a *gq.SinkError, which supports
// errors.Is, and means "stop cleanly" rather than "fail".
var errOutputLimit = errors.New("output limit reached")

// resolveLimits validates the caller-supplied limits and fills in defaults,
// defaultRead for the read limit. A nil pointer means "unset"; an explicit
// zero is rejected, because unlimited is the configuration these limits exist
// to prevent.
func resolveLimits(readLimit *int64, outputLimit *int, defaultRead int64) (int64, int, error) {
	read := defaultRead
	if readLimit != nil {
		read = *readLimit
		switch {
		case read <= 0:
			return 0, 0, fmt.Errorf("read_limit must be positive; unlimited is not supported")
		case read > maxReadLimit:
			return 0, 0, fmt.Errorf("read_limit %d exceeds the maximum of %d", read, maxReadLimit)
		}
	}

	output := defaultOutputLimit
	if outputLimit != nil {
		output = *outputLimit
		switch {
		case output <= 0:
			return 0, 0, fmt.Errorf("output_limit must be positive; unlimited is not supported")
		case output < minOutputLimit:
			return 0, 0, fmt.Errorf("output_limit %d is below the minimum of %d", output, minOutputLimit)
		case output > maxOutputLimit:
			return 0, 0, fmt.Errorf("output_limit %d exceeds the maximum of %d", output, maxOutputLimit)
		}
	}

	return read, output, nil
}

// truncationNotice ends, on its own line, any response cut short by the
// output limit. It counts toward the limit: a truncated response is trimmed
// to leave room for it, and minOutputLimit always does.
func truncationNotice(limit int) string {
	return fmt.Sprintf("... output truncated at %d bytes; narrow the query, lower limit, or raise output_limit\n", limit)
}

// output collects a response under output_limit. A write that would take it
// past the limit stores only what fits and reports errOutputLimit, so a
// renderer writing into it stops there instead of producing text that will
// be thrown away. Every write first checks the request's context, so a
// cancelled request stops at the renderer's next write.
type output struct {
	ctx       context.Context
	buf       bytes.Buffer
	limit     int
	truncated bool
}

// Write reports len(p) even when it stores less, so that intermediate writers
// report errOutputLimit rather than masking it as io.ErrShortWrite — the
// sentinel has to survive for errors.Is to recognize the stop.
func (o *output) Write(p []byte) (int, error) {
	if err := o.ctx.Err(); err != nil {
		return 0, err
	}
	if room := o.limit - o.buf.Len(); room < len(p) {
		o.truncated = true
		if room > 0 {
			o.buf.Write(p[:room])
		}
		return len(p), errOutputLimit
	}
	return o.buf.Write(p)
}

// clampToLine trims s to the last complete line that fits within limit, so a
// truncated response never ends mid-line or inside a UTF-8 sequence.
func clampToLine(s string, limit int) string {
	s = s[:min(len(s), limit)]
	return s[:strings.LastIndexByte(s, '\n')+1]
}

// clampToCSVRecord trims s to the last complete CSV record that fits within
// limit. A quoted cell can hold newlines, so the last newline is not enough:
// the cut is where encoding/csv, reading from the start, last finished a
// record at a newline.
func clampToCSVRecord(s string, limit int) string {
	s = s[:min(len(s), limit)]
	r := csv.NewReader(strings.NewReader(s))
	r.FieldsPerRecord = -1
	r.ReuseRecord = true
	end := 0
	for {
		if _, err := r.Read(); err != nil {
			// io.EOF, or a record the cut left unparseable: an open quote.
			return s[:end]
		}
		off := int(r.InputOffset())
		if s[off-1] != '\n' {
			return s[:end] // the cut fell inside this record's last cell
		}
		end = off
	}
}

// truncatedResponse returns the response for output cut short at limit: s
// trimmed by clamp to what fits beside the truncation notice, then the notice.
func truncatedResponse(s string, limit int, clamp func(s string, limit int) string) string {
	notice := truncationNotice(limit)
	return clamp(s, limit-len(notice)) + notice
}
