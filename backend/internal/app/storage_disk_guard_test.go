package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateLocalDiskCapacity(t *testing.T) {
	healthy := SystemPerformanceDisk{
		Available:  true,
		Writable:   true,
		FreeBytes:  uint64(storageDiskReserveBytes) + 10<<20,
		TotalBytes: uint64(storageDiskReserveBytes) + 10<<20,
	}
	cases := []struct {
		name     string
		disk     SystemPerformanceDisk
		incoming int64
		wantErr  bool
	}{
		{name: "空间充足", disk: healthy, incoming: 1 << 20},
		{name: "零字节写入也允许", disk: healthy, incoming: 0},
		{name: "刚好用满可用余量", disk: healthy, incoming: 10 << 20},
		{name: "超出可用余量", disk: healthy, incoming: (10 << 20) + 1, wantErr: true},
		{name: "磁盘信息不可用", disk: SystemPerformanceDisk{}, incoming: 1, wantErr: true},
		{name: "目录不可写", disk: SystemPerformanceDisk{Available: true, Writable: false, FreeBytes: healthy.FreeBytes}, incoming: 1, wantErr: true},
		{name: "剩余空间低于保留量", disk: SystemPerformanceDisk{Available: true, Writable: true, FreeBytes: uint64(storageDiskReserveBytes) - 1}, incoming: 0, wantErr: true},
		{name: "剩余空间刚好等于保留量", disk: SystemPerformanceDisk{Available: true, Writable: true, FreeBytes: uint64(storageDiskReserveBytes)}, incoming: 0},
		{name: "负数写入", disk: healthy, incoming: -1, wantErr: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := validateLocalDiskCapacity(testCase.disk, testCase.incoming)
			if testCase.wantErr {
				if err == nil {
					t.Fatal("expected a capacity error")
				}
				appError, ok := err.(*AppError)
				if !ok {
					t.Fatalf("error = %T, want *AppError", err)
				}
				// 磁盘不足是「稍后重试」类错误，必须是 503 而不是 500。
				if appError.Status != 503 {
					t.Fatalf("status = %d, want 503", appError.Status)
				}
				if appError.Message == "" {
					t.Fatal("error message must be user visible")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidateLocalDiskCapacityAcceptsUnknownFreeSpaceOnlyWhenReported(t *testing.T) {
	// collectSystemDisk 在部分平台上返回零值（Available=false），此时必须拒绝而不是放行。
	if err := validateLocalDiskCapacity(SystemPerformanceDisk{}, 0); err == nil {
		t.Fatal("unknown disk state was treated as writable")
	}
}

func TestRequireLocalDiskCapacityUsesRealDisk(t *testing.T) {
	dir := t.TempDir()
	// 低于保留量的小写入在任意真实磁盘上都应通过。
	if err := requireLocalDiskCapacity(dir, 1); err != nil {
		t.Fatalf("small write rejected on a real disk: %v", err)
	}
	// 远超任何磁盘容量的写入必须被拒绝。
	if err := requireLocalDiskCapacity(dir, 1<<62); err == nil {
		t.Fatal("absurdly large write was accepted")
	}
}

func TestStorageDiskReserveIsOneGibibyte(t *testing.T) {
	if storageDiskReserveBytes != 1<<30 {
		t.Fatalf("reserve = %d, want 1 GiB", storageDiskReserveBytes)
	}
}

func TestRequireLocalDiskCapacityFailsWhenPathIsNotADirectory(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	// 路径不可采集时必须 fail-closed，而不是当作空间充足。
	if err := requireLocalDiskCapacity(file, 1); err == nil {
		t.Fatal("non-directory path was treated as writable")
	}
}
