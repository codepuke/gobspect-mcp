package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/codepuke/gobspect"
	"github.com/codepuke/gobspect/query"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// KeysInput is the input for the gob_keys tool.
type KeysInput struct {
	Data        string `json:"data,omitempty"        jsonschema:"Base64-encoded gob bytes"`
	File        string `json:"file,omitempty"        jsonschema:"Absolute path to a gob file"`
	Query       string `json:"query,omitempty"       jsonschema:"Path expression to navigate to before listing keys"`
	Index       *int   `json:"index,omitempty"       jsonschema:"Use only the Nth top-level value (0-based); omit for first"`
	ReadLimit   *int64 `json:"read_limit,omitempty"   jsonschema:"Max decompressed bytes to read from the input (default 16777216, max 1073741824)"`
	OutputLimit *int   `json:"output_limit,omitempty" jsonschema:"Max response bytes, truncation notice included (default 1048576, min 256, max 16777216)"`
}

func registerKeys(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "gob_keys",
		Description: "Return the navigable keys at a path in a gob stream as a JSON array. For structs: field names. For slices/arrays: index strings. For maps: string keys. Provide data (base64) or file (path).",
	}, handleKeys)
}

func handleKeys(ctx context.Context, _ *mcp.CallToolRequest, in KeysInput) (*mcp.CallToolResult, any, error) {
	readLimit, outputLimit, err := resolveLimits(in.ReadLimit, in.OutputLimit, defaultValueReadLimit)
	if err != nil {
		return nil, nil, err
	}

	r, err := Resolve(ctx, in.Data, in.File, readLimit)
	if err != nil {
		return nil, nil, withReadLimitHint(err, readLimit)
	}
	defer r.Close()

	// No time_format: keys are field names, indices and string map keys, and
	// filters compare strings and numbers only, so a time layout cannot
	// change the result.
	ins := gobspect.New(gobspect.WithReadLimit(readLimit))

	queryExpr := query.NormalizeQuery(in.Query)
	path, err := query.Parse(queryExpr)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid query expression %q: %w", in.Query, err)
	}

	// Find the target top-level value (default: first = index 0).
	targetIdx := 0
	if in.Index != nil {
		if *in.Index < 0 {
			return nil, nil, fmt.Errorf("index must be non-negative")
		}
		targetIdx = *in.Index
	}

	stream := ins.Stream(r)
	idx := 0
	var target gobspect.Value
	for v, err := range stream.Values() {
		if err != nil {
			return nil, nil, withReadLimitHint(fmt.Errorf("decoding stream: %w", err), readLimit)
		}
		if idx == targetIdx {
			target = v
			break
		}
		idx++
	}
	if target == nil {
		return nil, nil, fmt.Errorf("stream has no value at index %d", targetIdx)
	}

	node, ok := query.GetPath(target, path)
	if !ok {
		return nil, nil, fmt.Errorf("path %q not found or node has no navigable keys", in.Query)
	}

	list := keyList{limit: outputLimit}
	if n, ok := elemCount(node); ok {
		// A slice's or array's keys are its indices, made as they are
		// written: built up front, the strings of a long slice would take
		// more memory than the decoded slice itself.
		var key []byte
		for i := range n {
			key = append(strconv.AppendInt(append(key[:0], '"'), int64(i), 10), '"')
			list.add(key)
		}
	} else {
		// The zero Path is the identity, so this lists node's own keys.
		keys, ok := query.KeysPath(node, query.Path{})
		if !ok {
			return nil, nil, fmt.Errorf("path %q not found or node has no navigable keys", in.Query)
		}
		for _, k := range keys {
			key, err := json.Marshal(keyText(k))
			if err != nil {
				return nil, nil, fmt.Errorf("marshaling keys: %w", err)
			}
			list.add(key)
		}
	}
	text, err := list.text()
	if err != nil {
		return nil, nil, err
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}, nil, nil
}

// elemCount reports the number of elements of a slice or array value,
// through any interfaces it sits in, and whether v is one.
func elemCount(v gobspect.Value) (int, bool) {
	switch u := gobspect.Unwrap(v).(type) {
	case gobspect.SliceValue:
		return len(u.Elems), true
	case gobspect.ArrayValue:
		return len(u.Elems), true
	}
	return 0, false
}

// keyList writes keys as one JSON array. A truncated JSON document would not
// parse, so a list over limit is refused rather than cut; its size is still
// counted to the end, for the error, but no more of it is kept than fits.
type keyList struct {
	out   bytes.Buffer
	n     int // keys added
	size  int // bytes of the whole array, brackets included
	limit int
}

// add appends key, a JSON string.
func (l *keyList) add(key []byte) {
	if l.n == 0 {
		l.size = len("[]")
		l.out.WriteByte('[')
	} else {
		l.size++ // the comma
	}
	l.size += len(key)
	if l.size <= l.limit {
		if l.n > 0 {
			l.out.WriteByte(',')
		}
		l.out.Write(key)
	}
	l.n++
}

// text returns the array, or an error if it does not fit in the limit.
func (l *keyList) text() (string, error) {
	if l.n == 0 {
		return "[]", nil
	}
	if l.size > l.limit {
		return "", fmt.Errorf("output of %d bytes exceeds output_limit of %d; raise output_limit", l.size, l.limit)
	}
	l.out.WriteByte(']')
	return l.out.String(), nil
}

// keyText is how gob_keys writes a key. JSON strings hold only valid UTF-8,
// so a key that is not would come back with U+FFFD in place of its bad
// bytes, and two such keys would collide; it is Go-quoted instead. So is a
// key that begins with a double quote, so that no key written as it is can
// pass for a quoted one. Every other key is written as it is.
func keyText(k string) string {
	if !utf8.ValidString(k) || strings.HasPrefix(k, `"`) {
		return strconv.Quote(k)
	}
	return k
}
