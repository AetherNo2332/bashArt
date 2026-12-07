package app

import (
	"errors"

	"yingce/backend/internal/canvas/storyboard"
)

type cloudAgentStoryboardRowIDError struct {
	error
	InvalidRowIDs   []string
	DuplicateRowIDs []string
}

func (e *cloudAgentStoryboardRowIDError) Unwrap() error { return e.error }

// validateCloudAgentStoryboardRowIDs delegates row identity to the storyboard
// domain and keeps the app-level field error shape for receipts and caching.
func validateCloudAgentStoryboardRowIDs(rows []map[string]any, ids []string, field string) error {
	var rowErr *storyboard.RowIDError
	if err := storyboard.ValidateRowIDs(rows, ids); err != nil {
		if !errors.As(err, &rowErr) {
			return err
		}
		return &cloudAgentStoryboardRowIDError{
			error:         cloudAgentFieldError(field, "invalid_row_ids", "分镜行不存在或重复；按 invalidRowIds/duplicateRowIds 修正，使用最新读取的 rowId；整批未执行"),
			InvalidRowIDs: rowErr.Invalid, DuplicateRowIDs: rowErr.Duplicate,
		}
	}
	return nil
}
