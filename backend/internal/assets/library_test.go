package assets

import (
	"strings"
	"testing"
)

func TestNormalizeAssetFolderName(t *testing.T) {
	name, key, err := NormalizeAssetFolderName("  角色卡  ")
	if err != nil || name != "角色卡" || key != "角色卡" {
		t.Fatalf("NormalizeAssetFolderName() = %q, %q, %v", name, key, err)
	}
	name, key, err = NormalizeAssetFolderName("Poster")
	if err != nil || name != "Poster" || key != "poster" {
		t.Fatalf("NormalizeAssetFolderName(case) = %q, %q, %v", name, key, err)
	}
	if _, _, err := NormalizeAssetFolderName("  "); err == nil {
		t.Fatal("NormalizeAssetFolderName(blank) error = nil")
	}
	if _, _, err := NormalizeAssetFolderName(strings.Repeat("字", 41)); err == nil {
		t.Fatal("NormalizeAssetFolderName(41 runes) error = nil")
	}
	if _, _, err := NormalizeAssetFolderName(strings.Repeat("字", 40)); err != nil {
		t.Fatalf("NormalizeAssetFolderName(40 runes) error = %v", err)
	}
}

func TestUniqueNonemptyStrings(t *testing.T) {
	values := UniqueNonemptyStrings([]string{" a ", "", "b", "a"})
	if len(values) != 2 || values[0] != "a" || values[1] != "b" {
		t.Fatalf("UniqueNonemptyStrings() = %#v", values)
	}
	if len(UniqueNonemptyStrings(nil)) != 0 {
		t.Fatal("UniqueNonemptyStrings(nil) != empty")
	}
}

func TestPageHasMore(t *testing.T) {
	cases := []struct {
		total          int64
		page, pageSize int
		want           bool
	}{
		{total: 0, page: 1, pageSize: 40, want: false},
		{total: 40, page: 1, pageSize: 40, want: false},
		{total: 41, page: 1, pageSize: 40, want: true},
		{total: 41, page: 2, pageSize: 40, want: false},
	}
	for _, testCase := range cases {
		if got := PageHasMore(testCase.total, testCase.page, testCase.pageSize); got != testCase.want {
			t.Fatalf("PageHasMore(%d, %d, %d) = %v, want %v", testCase.total, testCase.page, testCase.pageSize, got, testCase.want)
		}
	}
	if MaxAssetPageSize != 120 {
		t.Fatalf("MaxAssetPageSize = %d, want 120", MaxAssetPageSize)
	}
}
