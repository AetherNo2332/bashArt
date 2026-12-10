package storage

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
)

func TestValidStorageGrantSizeBounds(t *testing.T) {
	gb := int64(1) << 30
	valid := []struct {
		name  string
		bytes int64
		days  int
	}{
		{name: "one gigabyte", bytes: gb, days: 0},
		{name: "max days", bytes: 100 * gb, days: MaxStorageGrantDays},
		{name: "max bytes", bytes: MaxStorageGrantBytes, days: 1},
	}
	for _, testCase := range valid {
		if err := ValidStorageGrantSize(testCase.bytes, testCase.days); err != nil {
			t.Fatalf("%s: ValidStorageGrantSize() error = %v", testCase.name, err)
		}
	}
	invalid := []struct {
		name  string
		bytes int64
		days  int
	}{
		{name: "zero bytes", bytes: 0},
		{name: "negative bytes", bytes: -gb},
		{name: "not whole gigabytes", bytes: gb + 1},
		{name: "above max bytes", bytes: MaxStorageGrantBytes + gb},
		{name: "negative days", bytes: gb, days: -1},
		{name: "above max days", bytes: gb, days: MaxStorageGrantDays + 1},
	}
	for _, testCase := range invalid {
		if err := ValidStorageGrantSize(testCase.bytes, testCase.days); err == nil {
			t.Fatalf("%s: ValidStorageGrantSize() error = nil", testCase.name)
		}
	}
}

func TestComputeAccountStorageUsageFailsClosedAfterGrace(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	since := now.Add(-StorageOverLimitGracePeriod - time.Hour)
	usage := ComputeAccountStorageUsage(AccountStorageSnapshot{
		UsedBytes: 11 << 30, BaseBytes: 10 << 30, Now: now,
	})

	if usage.ReadOnly || !usage.OverLimit {
		t.Fatalf("usage without observation = %#v, want over limit but not read only", usage)
	}
	if usage.TotalBytes != 10<<30 {
		t.Fatalf("TotalBytes = %d, want %d", usage.TotalBytes, int64(10)<<30)
	}

	usage = ComputeAccountStorageUsage(AccountStorageSnapshot{
		UsedBytes: 11 << 30, BaseBytes: 10 << 30, OverLimitSince: &since, Now: now,
	})
	if !usage.OverLimit || !usage.ReadOnly {
		t.Fatalf("usage after grace = %#v, want over limit and read only", usage)
	}
	if usage.ReadOnlyAt == nil || !usage.ReadOnlyAt.Equal(since.Add(StorageOverLimitGracePeriod)) {
		t.Fatalf("ReadOnlyAt = %v, want %v", usage.ReadOnlyAt, since.Add(StorageOverLimitGracePeriod))
	}
	if err := StorageReadOnlyError(usage, "10 GB"); err == nil {
		t.Fatal("StorageReadOnlyError() = nil, want read-only error")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonStorageReadOnly {
			t.Fatalf("StorageReadOnlyError() = %#v, want storage read-only reason", err)
		}
	}
}

func TestComputeAccountStorageUsageGraceWindow(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	since := now.Add(-time.Hour)
	usage := ComputeAccountStorageUsage(AccountStorageSnapshot{
		UsedBytes: 11 << 30, BaseBytes: 10 << 30, OverLimitSince: &since, Now: now,
	})
	if !usage.OverLimit || usage.ReadOnly {
		t.Fatalf("usage during grace = %#v, want over limit but writable", usage)
	}
	if err := StorageReadOnlyError(usage, "10 GB"); err != nil {
		t.Fatalf("StorageReadOnlyError() = %v, want nil during grace", err)
	}
}

func TestComputeAccountStorageUsageZeroClockIsReadOnly(t *testing.T) {
	since := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	usage := ComputeAccountStorageUsage(AccountStorageSnapshot{
		UsedBytes: 1, BaseBytes: 0, OverLimitSince: &since,
	})
	if !usage.ReadOnly {
		t.Fatalf("usage with zero clock = %#v, want fail-closed read only", usage)
	}
}

func TestCapStoredFileLimit(t *testing.T) {
	if got := CapStoredFileLimit(-1); got != MaxUserStoredFileBytes {
		t.Fatalf("CapStoredFileLimit(-1) = %d, want %d", got, MaxUserStoredFileBytes)
	}
	if got := CapStoredFileLimit(1 << 20); got != 1<<20 {
		t.Fatalf("CapStoredFileLimit(1MB) = %d, want %d", got, int64(1)<<20)
	}
}
