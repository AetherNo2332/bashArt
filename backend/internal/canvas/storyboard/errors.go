package storyboard

import "fmt"

// FieldError names the request field a rule rejected so adapters can render the
// field-specific reason and message without parsing text.
type FieldError struct {
	Field   string
	Reason  string
	Message string
}

func (e *FieldError) Error() string { return e.Message }

func fieldError(field, reason, message string) error {
	return &FieldError{Field: field, Reason: reason, Message: message}
}

// RowIDError lists unknown and duplicated row identifiers in request order.
type RowIDError struct {
	Invalid   []string
	Duplicate []string
}

func (e *RowIDError) Error() string {
	return fmt.Sprintf("storyboard row ids invalid=%v duplicate=%v", e.Invalid, e.Duplicate)
}
