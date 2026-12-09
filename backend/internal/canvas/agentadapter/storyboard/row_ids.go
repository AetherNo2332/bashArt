package storyboard

import (
	"errors"

	"yingce/backend/internal/canvas/storyboard"
)

type RowIDError struct {
	Cause           error
	InvalidRowIDs   []string
	DuplicateRowIDs []string
}

func (e *RowIDError) Error() string { return e.Cause.Error() }

func (e *RowIDError) Unwrap() error { return e.Cause }

// ValidateRowIDs delegates row identity to the storyboard
// domain and keeps the app-level field error shape for receipts and caching.
func (a *Adapter) ValidateRowIDs(rows []map[string]any, ids []string, field string) error {
	var rowErr *storyboard.RowIDError
	if err := storyboard.ValidateRowIDs(rows, ids); err != nil {
		if !errors.As(err, &rowErr) {
			return err
		}
		return &RowIDError{
			Cause:         a.host.FieldError(field, "invalid_row_ids", "分镜行不存在或重复；按 invalidRowIds/duplicateRowIds 修正，使用最新读取的 rowId；整批未执行"),
			InvalidRowIDs: rowErr.Invalid, DuplicateRowIDs: rowErr.Duplicate,
		}
	}
	return nil
}
