package tools_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/codepuke/gobspect"
	"github.com/codepuke/gobspect-mcp/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptrInt(n int) *int       { return &n }
func ptrInt64(n int64) *int64 { return &n }

func TestLimits_Validation(t *testing.T) {
	cases := []struct {
		name    string
		in      tools.DecodeInput
		wantErr string
	}{
		{"read limit zero", tools.DecodeInput{ReadLimit: ptrInt64(0)}, "read_limit must be positive"},
		{"read limit negative", tools.DecodeInput{ReadLimit: ptrInt64(-1)}, "read_limit must be positive"},
		{"read limit over max", tools.DecodeInput{ReadLimit: ptrInt64(1<<30 + 1)}, "exceeds the maximum"},
		{"output limit zero", tools.DecodeInput{OutputLimit: ptrInt(0)}, "output_limit must be positive"},
		{"output limit negative", tools.DecodeInput{OutputLimit: ptrInt(-5)}, "output_limit must be positive"},
		{"output limit under min", tools.DecodeInput{OutputLimit: ptrInt(255)}, "output_limit 255 is below the minimum of 256"},
		{"output limit over max", tools.DecodeInput{OutputLimit: ptrInt(16<<20 + 1)}, "exceeds the maximum"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := tc.in
			in.File = fixturePath("simple_struct.gob")
			_, _, err := tools.HandleDecodeForTest(context.Background(), &mcp.CallToolRequest{}, in)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestLimits_DefaultsAllowNormalInput(t *testing.T) {
	out := callDecode(t, tools.DecodeInput{File: fixturePath("multi_value.gob")})
	assert.Contains(t, out, "alice")
	assert.NotContains(t, out, "truncated")
}

// The read limit applies to the decompressed side, so a compression bomb fails
// instead of expanding into memory. The payload is a valid, highly compressible
// gob stream, so decoding genuinely proceeds until the cap stops it.
func TestLimits_ReadLimitStopsDecompressionBomb(t *testing.T) {
	type row struct {
		ID   int
		Name string
	}
	var raw bytes.Buffer
	enc := gob.NewEncoder(&raw)
	for i := range 200_000 {
		require.NoError(t, enc.Encode(row{ID: i, Name: strings.Repeat("z", 128)}))
	}

	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, err := zw.Write(raw.Bytes())
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	t.Logf("bomb: %d compressed bytes -> %d decompressed", gz.Len(), raw.Len())

	data := base64.StdEncoding.EncodeToString(gz.Bytes())

	// gob_types drains the whole stream but emits only a small type table, so
	// nothing but the read limit can stop it.
	_, _, err = tools.HandleTypesForTest(context.Background(), &mcp.CallToolRequest{},
		tools.TypesInput{Data: data, ReadLimit: ptrInt64(1 << 20)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "limit of 1048576",
		"the read limit, not a parse failure, must be what stops the bomb")

	// The same bomb through gob_decode returns a bounded, truncated response
	// rather than a multi-megabyte one.
	out := callDecode(t, tools.DecodeInput{
		Data:        data,
		ReadLimit:   ptrInt64(1 << 20),
		OutputLimit: ptrInt(64 << 10),
	})
	assert.Contains(t, out, "output truncated")
	assert.LessOrEqual(t, len(out), 64<<10)
}

// Decode truncates between whole values and says so.
func TestLimits_DecodeTruncatesAtRecordBoundary(t *testing.T) {
	type row struct {
		ID   int
		Name string
	}
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	for i := range 200 {
		require.NoError(t, enc.Encode(row{ID: i, Name: strings.Repeat("x", 64)}))
	}

	out := callDecode(t, tools.DecodeInput{
		Data:        base64.StdEncoding.EncodeToString(buf.Bytes()),
		Format:      "json",
		Compact:     true,
		OutputLimit: ptrInt(2000),
	})

	assert.Contains(t, out, "output truncated at 2000 bytes")

	// Every line before the notice must still be a complete JSON document.
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	require.Greater(t, len(lines), 1)
	for _, ln := range lines[:len(lines)-1] {
		assert.True(t, json.Valid([]byte(ln)), "truncated output left an incomplete record: %q", ln)
	}
}

type tabA struct {
	ID   int
	Text string
}

type tabB struct {
	ID    int
	Text  string
	Extra string
}

// Tabular output truncates at the end of a whole record, wherever the limit
// falls: never inside a row, a quoted CSV cell that spans lines, or a UTF-8
// sequence, in every heterogeneous mode. What is kept must be a prefix of the
// whole output that ends where one of its records ends.
func TestLimits_TabularTruncatesAtRecordBoundary(t *testing.T) {
	texts := map[string]string{
		"plain":     strings.Repeat("y", 32),
		"multiline": "first line\nsecond line\nthird",
		"utf8":      strings.Repeat("é€😀", 10),
	}
	for shape, text := range texts {
		var vals []any
		for i := range 150 {
			vals = append(vals, tabA{ID: i, Text: text})
			if i%3 == 0 {
				vals = append(vals, tabB{ID: i, Text: text, Extra: "x"})
			}
		}
		data := encodeGob(t, vals...)

		for _, format := range []string{"csv", "tsv"} {
			for _, hetero := range []string{"first", "union", "partition"} {
				t.Run(shape+"/"+format+"/"+hetero, func(t *testing.T) {
					in := tools.TabularInput{Data: data, Format: format, Hetero: hetero}
					in.OutputLimit = ptrInt(16 << 20)
					full := callTabular(t, in)
					ends := recordEnds(t, full, format)

					for limit := 700; limit <= 760; limit++ {
						in.OutputLimit = ptrInt(limit)
						out := callTabular(t, in)
						notice := truncationNoticeFor(limit)
						require.True(t, strings.HasSuffix(out, notice), "limit %d: no notice at the end: %q", limit, out)
						kept := strings.TrimSuffix(out, notice)

						assert.LessOrEqual(t, len(out), limit, "limit %d: the response, notice included, passes the limit", limit)
						assert.True(t, utf8.ValidString(kept), "limit %d: split a UTF-8 sequence: %q", limit, kept)
						require.True(t, strings.HasPrefix(full, kept), "limit %d: not a prefix of the whole output: %q", limit, kept)
						assert.True(t, ends[len(kept)], "limit %d: cut inside a record: %q", limit, kept)
					}
				})
			}
		}
	}
}

// recordEnds returns the offsets in s at which a record ends, with 0.
func recordEnds(t *testing.T, s, format string) map[int]bool {
	t.Helper()
	ends := map[int]bool{0: true}
	if format == "tsv" {
		for i := range len(s) {
			if s[i] == '\n' {
				ends[i+1] = true
			}
		}
		return ends
	}
	r := csv.NewReader(strings.NewReader(s))
	r.FieldsPerRecord = -1
	for {
		_, err := r.Read()
		if err == io.EOF {
			return ends
		}
		require.NoError(t, err)
		ends[int(r.InputOffset())] = true
	}
}

// wideRecord has enough fields, with long enough names, that its schema
// and its renderings pass the minimum output_limit.
type wideRecord struct {
	AlphaMeasurement, BravoMeasurement, CharlieMeasurement, DeltaMeasurement int
	EchoMeasurement, FoxtrotMeasurement, GolfMeasurement, HotelMeasurement   int
	IndiaMeasurement, JulietMeasurement, KiloMeasurement, LimaMeasurement    int
	MikeMeasurement, NovemberMeasurement, OscarMeasurement, PapaMeasurement  int
	QuebecMeasurement, RomeoMeasurement, SierraMeasurement, TangoMeasurement int
	Labels                                                                   map[string]string
	Children                                                                 []tabA
}

func wideRecords(t *testing.T, n int) string {
	t.Helper()
	var vals []any
	for i := range n {
		m := i + 1 // gob omits zero fields
		vals = append(vals, wideRecord{
			m, m, m, m, m, m, m, m, m, m, m, m, m, m, m, m, m, m, m, m,
			map[string]string{"k": "v"}, []tabA{{ID: m, Text: "child"}},
		})
	}
	return encodeGob(t, vals...)
}

// types and keys return one JSON document, so they refuse rather than truncate.
func TestLimits_JSONToolsRefuseRatherThanTruncate(t *testing.T) {
	t.Run("types", func(t *testing.T) {
		_, _, err := tools.HandleTypesForTest(context.Background(), &mcp.CallToolRequest{},
			tools.TypesInput{Data: wideRecords(t, 1), OutputLimit: ptrInt(256)})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds output_limit")
	})

	t.Run("keys", func(t *testing.T) {
		_, _, err := tools.HandleKeysForTest(context.Background(), &mcp.CallToolRequest{},
			tools.KeysInput{Data: wideRecords(t, 1), OutputLimit: ptrInt(256)})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds output_limit")
	})
}

func TestLimits_SchemaTruncates(t *testing.T) {
	result, _, err := tools.HandleSchemaForTest(context.Background(), &mcp.CallToolRequest{},
		tools.SchemaInput{Data: wideRecords(t, 1), OutputLimit: ptrInt(256)})
	require.NoError(t, err)
	out := result.Content[0].(*mcp.TextContent).Text
	assert.Contains(t, out, "output truncated at 256 bytes")
}

// The truncation notice counts toward output_limit, and a result that fits
// is returned whole: for every limit from well below the whole result's
// length to just past it.
func TestLimits_NoticeFitsInsideOutputLimit(t *testing.T) {
	data := wideRecords(t, 300)
	req := &mcp.CallToolRequest{}
	calls := map[string]func(limit int) (*mcp.CallToolResult, any, error){
		"gob_schema": func(limit int) (*mcp.CallToolResult, any, error) {
			return tools.HandleSchemaForTest(context.Background(), req, tools.SchemaInput{Data: data, OutputLimit: &limit})
		},
		"gob_decode pretty": func(limit int) (*mcp.CallToolResult, any, error) {
			return tools.HandleDecodeForTest(context.Background(), req, tools.DecodeInput{Data: data, OutputLimit: &limit})
		},
		"gob_decode json": func(limit int) (*mcp.CallToolResult, any, error) {
			return tools.HandleDecodeForTest(context.Background(), req, tools.DecodeInput{Data: data, Format: "json", Compact: true, OutputLimit: &limit})
		},
		"gob_decode values smaller than the notice": func(limit int) (*mcp.CallToolResult, any, error) {
			return tools.HandleDecodeForTest(context.Background(), req, tools.DecodeInput{Data: data, Query: "AlphaMeasurement", OutputLimit: &limit})
		},
		"gob_tabular": func(limit int) (*mcp.CallToolResult, any, error) {
			return tools.HandleTabularForTest(context.Background(), req, tools.TabularInput{Data: data, OutputLimit: &limit})
		},
	}

	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			res, _, err := call(16 << 20)
			require.NoError(t, err)
			full := resultText(t, res)
			require.Greater(t, len(full), 256+150, "the test needs a result well past the minimum")

			for limit := len(full) - 150; limit <= len(full)+2; limit++ {
				res, _, err := call(limit)
				require.NoError(t, err)
				out := resultText(t, res)
				if limit >= len(full) {
					assert.Equal(t, full, out, "limit %d: a result of %d bytes fits, so it must come back whole", limit, len(full))
					continue
				}
				assert.LessOrEqual(t, len(out), limit, "limit %d: the response, notice included, passes the limit", limit)
				assert.True(t, strings.HasSuffix(out, truncationNoticeFor(limit)), "limit %d: no notice: %q", limit, out)
			}
		})
	}
}

type listNode struct {
	V    int
	Next *listNode
}

// deepList encodes a linked list depth nodes long. Its rendering grows with
// the square of the depth, because each node is indented one level further.
func deepList(t *testing.T, depth int) string {
	t.Helper()
	var head *listNode
	for range depth {
		head = &listNode{V: 1, Next: head}
	}
	return encodeGob(t, head)
}

// A value larger than output_limit must stop rendering once it passes the
// limit, not be rendered whole and then dropped: a 40 KB stream used to take
// 10 GB to return only the truncation notice.
func TestLimits_DecodeStopsRenderingAtOutputLimit(t *testing.T) {
	cases := []struct {
		format string
		depth  int // renders as 27 MB of pretty text, or 51 MB of JSON
	}{
		{"pretty", 3000},
		{"json", 1000},
	}

	for _, tc := range cases {
		t.Run(tc.format, func(t *testing.T) {
			data := deepList(t, tc.depth)
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			out := callDecode(t, tools.DecodeInput{Data: data, Format: tc.format, OutputLimit: ptrInt(64 << 10)})
			runtime.ReadMemStats(&after)

			assert.Equal(t, truncationNoticeFor(64<<10), out, "the value does not fit, so only the notice is left")
			allocated := after.TotalAlloc - before.TotalAlloc
			assert.Less(t, allocated, uint64(16<<20),
				"allocated %d bytes for a response of %d; the value was rendered past the limit", allocated, len(out))
		})
	}
}

// Every tool stops when its request is cancelled. A context already done
// when the handler starts is the simplest case: nothing may be read.
func TestLimits_CancelledContextStopsEveryTool(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	data := deepList(t, 100)
	req := &mcp.CallToolRequest{}

	calls := map[string]func() error{
		"gob_schema": func() error {
			_, _, err := tools.HandleSchemaForTest(ctx, req, tools.SchemaInput{Data: data})
			return err
		},
		"gob_types": func() error {
			_, _, err := tools.HandleTypesForTest(ctx, req, tools.TypesInput{Data: data})
			return err
		},
		"gob_decode": func() error {
			_, _, err := tools.HandleDecodeForTest(ctx, req, tools.DecodeInput{Data: data})
			return err
		},
		"gob_tabular": func() error {
			_, _, err := tools.HandleTabularForTest(ctx, req, tools.TabularInput{Data: data})
			return err
		},
		"gob_keys": func() error {
			_, _, err := tools.HandleKeysForTest(ctx, req, tools.KeysInput{Data: data})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, call(), context.Canceled)
		})
	}
}

// The tools that hold decoded values (gob_decode, gob_tabular, gob_keys)
// default to a 16 MiB read limit, because their memory grows with the
// stream; gob_schema and gob_types keep no values and stay at 64 MiB. A
// stream just over 16 MiB tells them apart.
func TestLimits_DefaultReadLimits(t *testing.T) {
	var raw bytes.Buffer
	require.NoError(t, gob.NewEncoder(&raw).Encode(make([]byte, 16<<20+1)))
	data := base64.StdEncoding.EncodeToString(gzipToBytes(t, raw.Bytes()))
	req := &mcp.CallToolRequest{}

	valueTools := map[string]func() error{
		"gob_decode": func() error {
			_, _, err := tools.HandleDecodeForTest(context.Background(), req, tools.DecodeInput{Data: data})
			return err
		},
		"gob_tabular": func() error {
			_, _, err := tools.HandleTabularForTest(context.Background(), req, tools.TabularInput{Data: data})
			return err
		},
		"gob_keys": func() error {
			_, _, err := tools.HandleKeysForTest(context.Background(), req, tools.KeysInput{Data: data})
			return err
		},
	}
	for name, call := range valueTools {
		t.Run(name, func(t *testing.T) {
			err := call()
			require.Error(t, err)
			assert.Contains(t, err.Error(), "read limit of 16777216 bytes")
		})
	}

	t.Run("gob_schema", func(t *testing.T) {
		_, _, err := tools.HandleSchemaForTest(context.Background(), req, tools.SchemaInput{Data: data})
		assert.NoError(t, err)
	})
	t.Run("gob_types", func(t *testing.T) {
		_, _, err := tools.HandleTypesForTest(context.Background(), req, tools.TypesInput{Data: data})
		assert.NoError(t, err)
	})
}

// An error caused by the read limit says what to do about it, in every tool,
// whether the decoder's limit or the source cap stopped the read.
func TestLimits_ReadLimitErrorsSayRaiseReadLimit(t *testing.T) {
	type row struct {
		ID   int
		Name string
	}
	// Names that do not compress, so that the zip archive, which Resolve
	// reads whole, is itself over the limit.
	rng := rand.New(rand.NewChaCha8([32]byte{}))
	var vals []any
	for i := range 200 {
		vals = append(vals, row{ID: i, Name: fmt.Sprintf("%016x%016x", rng.Uint64(), rng.Uint64())})
	}
	plain := encodeGob(t, vals...)
	raw, err := base64.StdEncoding.DecodeString(plain)
	require.NoError(t, err)
	zipped := base64.StdEncoding.EncodeToString(zipToBytes(t, raw))
	require.Greater(t, len(zipToBytes(t, raw)), 1024)
	limit := ptrInt64(1024)
	req := &mcp.CallToolRequest{}
	const hint = "; raise read_limit (the maximum is 1073741824)"

	for input, data := range map[string]string{"plain": plain, "zip": zipped} {
		calls := map[string]func() error{
			"gob_schema": func() error {
				_, _, err := tools.HandleSchemaForTest(context.Background(), req, tools.SchemaInput{Data: data, ReadLimit: limit})
				return err
			},
			"gob_types": func() error {
				_, _, err := tools.HandleTypesForTest(context.Background(), req, tools.TypesInput{Data: data, ReadLimit: limit})
				return err
			},
			"gob_decode": func() error {
				_, _, err := tools.HandleDecodeForTest(context.Background(), req, tools.DecodeInput{Data: data, ReadLimit: limit, Sort: "ID"})
				return err
			},
			"gob_tabular": func() error {
				_, _, err := tools.HandleTabularForTest(context.Background(), req, tools.TabularInput{Data: data, ReadLimit: limit, Sort: "ID"})
				return err
			},
			"gob_keys": func() error {
				_, _, err := tools.HandleKeysForTest(context.Background(), req, tools.KeysInput{Data: data, ReadLimit: limit, Index: ptrInt(150)})
				return err
			},
		}
		for name, call := range calls {
			t.Run(input+"/"+name, func(t *testing.T) {
				err := call()
				require.Error(t, err)
				assert.ErrorIs(t, err, gobspect.ErrReadLimit)
				assert.True(t, strings.HasSuffix(err.Error(), hint), "no hint: %v", err)
			})
		}
	}
}
