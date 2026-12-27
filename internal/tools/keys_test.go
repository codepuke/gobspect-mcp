package tools_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/codepuke/gobspect"
	"github.com/codepuke/gobspect-mcp/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func callKeys(t *testing.T, in tools.KeysInput) string {
	t.Helper()
	result, _, err := tools.HandleKeysForTest(context.Background(), &mcp.CallToolRequest{}, in)
	if err != nil {
		t.Fatalf("callKeys: %v", err)
	}
	return result.Content[0].(*mcp.TextContent).Text
}

func TestHandleKeys_Struct(t *testing.T) {
	out := callKeys(t, tools.KeysInput{File: fixturePath("simple_struct.gob")})
	if !strings.Contains(out, "ID") || !strings.Contains(out, "Name") {
		t.Errorf("expected field names ID and Name, got: %s", out)
	}
}

func TestHandleKeys_Slice(t *testing.T) {
	out := callKeys(t, tools.KeysInput{File: fixturePath("slice_value.gob")})
	if !strings.Contains(out, "0") || !strings.Contains(out, "1") || !strings.Contains(out, "2") {
		t.Errorf("expected index strings 0,1,2, got: %s", out)
	}
}

func TestHandleKeys_Map(t *testing.T) {
	out := callKeys(t, tools.KeysInput{File: fixturePath("map_value.gob")})
	if !strings.Contains(out, "x") || !strings.Contains(out, "y") {
		t.Errorf("expected map keys x and y, got: %s", out)
	}
}

func TestHandleKeys_NestedPath(t *testing.T) {
	out := callKeys(t, tools.KeysInput{File: fixturePath("nested.gob"), Query: ".Inner"})
	if !strings.Contains(out, "ID") || !strings.Contains(out, "Name") {
		t.Errorf("expected inner struct fields, got: %s", out)
	}
}

func TestHandleKeys_PathNotFound(t *testing.T) {
	_, _, err := tools.HandleKeysForTest(context.Background(), &mcp.CallToolRequest{}, tools.KeysInput{
		File:  fixturePath("simple_struct.gob"),
		Query: ".NoSuchField",
	})
	if err == nil {
		t.Fatal("expected error when path not found")
	}
}

func TestHandleKeys_IndexOutOfBounds(t *testing.T) {
	idx := 99
	_, _, err := tools.HandleKeysForTest(context.Background(), &mcp.CallToolRequest{}, tools.KeysInput{
		File:  fixturePath("simple_struct.gob"),
		Index: &idx,
	})
	if err == nil {
		t.Fatal("expected error for out-of-bounds index")
	}
}

func TestHandleKeys_Index(t *testing.T) {
	idx := 1
	out := callKeys(t, tools.KeysInput{File: fixturePath("multi_value.gob"), Index: &idx})
	// multi_value.gob index 1 is SimpleStruct{ID:1, Name:"alice"}
	if !strings.Contains(out, "ID") || !strings.Contains(out, "Name") {
		t.Errorf("expected SimpleStruct field names, got: %s", out)
	}
}

func TestHandleKeys_NegativeIndex(t *testing.T) {
	idx := -1
	_, _, err := tools.HandleKeysForTest(context.Background(), &mcp.CallToolRequest{},
		tools.KeysInput{File: fixturePath("multi_value.gob"), Index: &idx})
	if err == nil || !strings.Contains(err.Error(), "index must be non-negative") {
		t.Errorf("expected negative-index error, got: %v", err)
	}
}

// Keys that are not valid UTF-8 would all become U+FFFD in JSON, and two such
// keys collide, so they come back Go-quoted; so does a key that begins with
// a double quote, which could otherwise pass for a quoted one. Every other
// key comes back as it is.
func TestHandleKeys_QuotesKeysJSONCannotCarry(t *testing.T) {
	m := map[string]int{
		"plain":     1,
		"\xff":      2,
		"\xfe":      3,
		`"\xff"`:    4,
		"ctrl\x1b":  5,
		"<tag> & é": 6,
	}
	out := callKeys(t, tools.KeysInput{Data: gobBase64(t, m)})

	var got []string
	require.NoError(t, json.Unmarshal([]byte(out), &got), "not a JSON array of strings: %s", out)
	assert.ElementsMatch(t, []string{
		"plain",
		`"\xff"`,
		`"\xfe"`,
		`"\"\\xff\""`,
		"ctrl\x1b",
		"<tag> & é",
	}, got)
}

// The index keys of a slice or array are produced as they are written, not
// built up front: for a long slice the strings cost more than the decoded
// value itself. One []int of a million zeros decodes in about 90 MB of
// allocation; listing its keys took 140 MB more.
func TestHandleKeys_LongSliceCostsNoMoreThanDecoding(t *testing.T) {
	data := encodeGob(t, make([]int, 1<<20))
	raw, err := base64.StdEncoding.DecodeString(data)
	require.NoError(t, err)

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err = gobspect.New().Stream(bytes.NewReader(raw)).Collect()
	runtime.ReadMemStats(&after)
	require.NoError(t, err)
	decoding := after.TotalAlloc - before.TotalAlloc

	runtime.GC()
	runtime.ReadMemStats(&before)
	_, _, err = tools.HandleKeysForTest(context.Background(), &mcp.CallToolRequest{}, tools.KeysInput{Data: data})
	runtime.ReadMemStats(&after)
	require.Error(t, err, "a million keys do not fit in the default output_limit")
	listing := after.TotalAlloc - before.TotalAlloc

	assert.Less(t, listing, decoding+16<<20,
		"gob_keys allocated %d bytes where decoding takes %d: the keys were built up front", listing, decoding)
}

// Index keys come out exactly as a list of every index would: for slices
// and arrays, empty or not, inside an interface or not, and in the size an
// oversized result reports.
func TestHandleKeys_IndexKeys(t *testing.T) {
	type holder struct{ V any }
	gob.Register([]string(nil))
	indices := func(n int) string {
		keys := make([]string, n)
		for i := range keys {
			keys[i] = strconv.Itoa(i)
		}
		b, err := json.Marshal(keys)
		require.NoError(t, err)
		return string(b)
	}

	cases := []struct {
		name  string
		data  string
		query string
		want  string
	}{
		{"slice", gobBase64(t, make([]int, 1000)), "", indices(1000)},
		{"empty slice", gobBase64(t, []int{}), "", `[]`},
		{"array", gobBase64(t, [12]int{}), "", indices(12)},
		{"nested slice", gobBase64(t, struct{ S [][]int }{S: [][]int{{1, 2, 3}}}), "S.0", indices(3)},
		{"slice in an interface", gobBase64(t, holder{V: []string{"a", "b"}}), "V", indices(2)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, callKeys(t, tools.KeysInput{Data: tc.data, Query: tc.query}))
		})
	}

	t.Run("oversized", func(t *testing.T) {
		_, _, err := tools.HandleKeysForTest(context.Background(), &mcp.CallToolRequest{},
			tools.KeysInput{Data: gobBase64(t, make([]int, 100_000)), OutputLimit: ptrInt(1000)})
		require.Error(t, err)
		assert.Equal(t, fmt.Sprintf("output of %d bytes exceeds output_limit of 1000; raise output_limit", len(indices(100_000))), err.Error())
	})
}
