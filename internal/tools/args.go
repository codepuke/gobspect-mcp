package tools

import (
	"errors"
	"fmt"
)

// Like gq, the tools never ignore an argument silently: a caller who sets one
// expects it to do something, so an argument with no effect is an error, and
// so is a negative count. The messages are gq's, with the tools' parameter
// names.

// checkCounts rejects a negative offset, limit or max_bytes.
func checkCounts(offset, limit int, maxBytes *int) error {
	switch {
	case offset < 0:
		return errors.New("offset must be non-negative")
	case limit < 0:
		return errors.New("limit must be non-negative")
	case maxBytes != nil && *maxBytes < 0:
		return errors.New("max_bytes must be non-negative")
	}
	return nil
}

// checkSortFlags rejects the arguments that modify a sort when there is none.
func checkSortFlags(sort string, desc, fold, dropMissing bool) error {
	if sort != "" {
		return nil
	}
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"sort_desc", desc},
		{"sort_fold", fold},
		{"sort_drop_missing", dropMissing},
	} {
		if f.set {
			return fmt.Errorf("%s has no effect without sort", f.name)
		}
	}
	return nil
}
