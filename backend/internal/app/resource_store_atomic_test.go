package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

// 本地资源写入必须原子：传输失败不能毁掉已有文件，也不能留下临时文件。
func TestLocalResourceAtomicWritePreservesExistingOnInterruptedTransfer(t *testing.T) {
	cases := []struct {
		name string
		body io.Reader
		size int64
	}{
		{"短传", strings.NewReader("half"), 8},
		{"多传", strings.NewReader("too long"), 3},
		{"断连", io.MultiReader(strings.NewReader("part"), iotest.ErrReader(errors.New("connection reset"))), 8},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "video.mp4")
			if err := os.WriteFile(dest, []byte("original"), 0o640); err != nil {
				t.Fatal(err)
			}
			if err := writeLocalResourceObject(dest, testCase.body, testCase.size); err == nil {
				t.Fatal("不完整或多出的传输被接受了")
			}
			data, err := os.ReadFile(dest)
			if err != nil || string(data) != "original" {
				t.Fatalf("已有文件被改坏：%q %v", data, err)
			}
			entries, _ := os.ReadDir(dir)
			if len(entries) != 1 {
				t.Fatalf("留下了临时文件：%v", entries)
			}
			// 之后一次完整传输必须能正常替换。
			if err := writeLocalResourceObject(dest, strings.NewReader("complete"), 8); err != nil {
				t.Fatal(err)
			}
			data, _ = os.ReadFile(dest)
			if string(data) != "complete" {
				t.Fatalf("替换后内容=%q", data)
			}
		})
	}
}

func TestLocalResourceAtomicWriteRejectsInvalidSize(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "file.bin")
	for _, size := range []int64{0, -1} {
		if err := writeLocalResourceObject(dest, strings.NewReader("x"), size); err == nil {
			t.Fatalf("size=%d 被接受了", size)
		}
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("声明大小非法时不应创建目标文件")
	}
}

func TestLocalResourceAtomicWriteDoesNotLeaveTempOnSuccess(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "file.bin")
	if err := writeLocalResourceObject(dest, strings.NewReader("payload"), 7); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "file.bin" {
		t.Fatalf("目录内容 = %v，期望只有目标文件", entries)
	}
}
