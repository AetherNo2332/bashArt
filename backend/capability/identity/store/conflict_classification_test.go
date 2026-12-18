package store

import (
	"errors"
	"fmt"
	"testing"

	"bashart/backend/capability/identity/api"
)

type pgViolationError struct {
	state string
	text  string
}

func (e *pgViolationError) Error() string    { return e.text }
func (e *pgViolationError) SQLState() string { return e.state }

type sqliteViolationError struct {
	code int
	text string
}

func (e *sqliteViolationError) Error() string { return e.text }
func (e *sqliteViolationError) Code() int     { return e.code }

// Classification uses the structured driver code only: a driver-text lookalike
// is not a conflict, and non-unique constraints (NOT NULL, CHECK, FOREIGN KEY)
// stay unavailable.
func TestConflictOrUnavailable_UsesStructuredDriverCodes(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{
			name: "postgres unique_violation",
			err:  &pgViolationError{state: "23505", text: "duplicate key value violates unique constraint"},
			want: api.ErrConflict,
		},
		{
			name: "postgres wrapped unique_violation",
			err:  fmt.Errorf("insert user: %w", &pgViolationError{state: "23505", text: "duplicate"}),
			want: api.ErrConflict,
		},
		{
			name: "postgres foreign_key_violation",
			err:  &pgViolationError{state: "23503", text: "violates foreign key constraint"},
			want: api.ErrUnavailable,
		},
		{
			name: "sqlite unique",
			err:  &sqliteViolationError{code: 2067, text: "UNIQUE constraint failed: users.email"},
			want: api.ErrConflict,
		},
		{
			name: "sqlite primary key",
			err:  &sqliteViolationError{code: 1555, text: "UNIQUE constraint failed: users.id"},
			want: api.ErrConflict,
		},
		{
			name: "sqlite not null",
			err:  &sqliteViolationError{code: 1299, text: "NOT NULL constraint failed: users.email"},
			want: api.ErrUnavailable,
		},
		{
			name: "sqlite check",
			err:  &sqliteViolationError{code: 275, text: "CHECK constraint failed: users"},
			want: api.ErrUnavailable,
		},
		{
			name: "text lookalike is not a structured violation",
			err:  errors.New("UNIQUE constraint failed: users.email; duplicate key value violates unique constraint; SQLSTATE 23505"),
			want: api.ErrUnavailable,
		},
		{
			name: "raw connection failure",
			err:  errors.New("sql: database is closed"),
			want: api.ErrUnavailable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := conflictOrUnavailable(tc.err)
			if !errors.Is(err, tc.want) {
				t.Fatalf("conflictOrUnavailable(%v) = %v, want %v", tc.err, err, tc.want)
			}
			if tc.want == api.ErrConflict && errors.Is(err, api.ErrUnavailable) {
				t.Fatalf("unique violation also reported as unavailable: %v", err)
			}
			if tc.want == api.ErrUnavailable && errors.Is(err, api.ErrConflict) {
				t.Fatalf("non-unique failure reported as conflict: %v", err)
			}
		})
	}
}
