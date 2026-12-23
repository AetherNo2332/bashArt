package sqldb

import (
	"database/sql"
	"errors"
	"testing"
)

func TestNoRowsSentinelKeepsStdlibIdentity(t *testing.T) {
	if !errors.Is(ErrNoRows, sql.ErrNoRows) {
		t.Fatal("errors.Is(ErrNoRows, sql.ErrNoRows) = false, want true")
	}
	if !errors.Is(ErrNoRows, ErrNoRows) {
		t.Fatal("errors.Is(ErrNoRows, ErrNoRows) = false, want true")
	}
	if errors.Is(nil, ErrNoRows) {
		t.Fatal("errors.Is(nil, ErrNoRows) = true, want false")
	}
}

func TestNullAliasesKeepScanValueBehaviour(t *testing.T) {
	var s NullString
	if err := s.Scan("abc"); err != nil || !s.Valid || s.String != "abc" {
		t.Fatalf("NullString.Scan = (%v, %+v), want (nil, {abc true})", err, s)
	}
	v, err := s.Value()
	if err != nil || v != "abc" {
		t.Fatalf("NullString.Value = (%v, %v), want (nil, abc)", err, v)
	}

	var f NullFloat64
	if err := f.Scan(1.25); err != nil || !f.Valid || f.Float64 != 1.25 {
		t.Fatalf("NullFloat64.Scan = (%v, %+v), want (nil, {1.25 true})", err, f)
	}
	v, err = f.Value()
	if err != nil || v != 1.25 {
		t.Fatalf("NullFloat64.Value = (%v, %v), want (nil, 1.25)", err, v)
	}
}
