package tools

import (
	"errors"
	"fmt"
	"testing"

	"github.com/codepuke/gobspect"
	"github.com/stretchr/testify/assert"
)

func TestWithReadLimitHint(t *testing.T) {
	limitErr := fmt.Errorf("decoding stream: %w", sourceLimitError{limit: 10})
	other := errors.New("decoding stream: unexpected EOF")

	cases := []struct {
		name  string
		err   error
		limit int64
		want  string
	}{
		{"below the maximum", limitErr, 10, "decoding stream: input exceeds read_limit of 10 bytes; raise read_limit (the maximum is 1073741824)"},
		{"at the maximum", limitErr, maxReadLimit, "decoding stream: input exceeds read_limit of 10 bytes; that is the largest read_limit"},
		{"another error", other, 10, "decoding stream: unexpected EOF"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := withReadLimitHint(tc.err, tc.limit)
			assert.EqualError(t, got, tc.want)
			assert.ErrorIs(t, got, tc.err, "the hint must keep the error's chain")
		})
	}
	assert.ErrorIs(t, limitErr, gobspect.ErrReadLimit)
}
