package read

import (
	"errors"
	"testing"
)

func TestAgentReadAuthorizeDirectoryFailsClosed(t *testing.T) {
	if err := AuthorizeDirectory(Directory{}, ""); !errors.Is(err, ErrMissingTool) {
		t.Fatalf("empty tool = %v", err)
	}
	if err := AuthorizeDirectory(Directory{Version: 2}, "read"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unknown tool = %v", err)
	}
	directory := Directory{Version: 2, Tools: map[string]int{"read": 1}, ReadOnly: true, WriteTools: []string{"read"}}
	if err := AuthorizeDirectory(directory, "read"); !errors.Is(err, ErrReadOnlyWrite) {
		t.Fatalf("read-only write = %v", err)
	}
	if err := AuthorizeDirectory(Directory{Version: 2, Tools: map[string]int{"read": 1}}, "read"); err != nil {
		t.Fatalf("admitted tool rejected: %v", err)
	}
	legacy := Directory{Tools: map[string]int{"read": 1}}
	if err := AuthorizeDirectory(legacy, "read"); !errors.Is(err, ErrNoDirectory) {
		t.Fatalf("legacy directory = %v", err)
	}
}

func TestAgentReadAuthorizeAdvertised(t *testing.T) {
	if err := AuthorizeAdvertised(nil, "read"); err != nil {
		t.Fatalf("empty advertisement should fall back: %v", err)
	}
	if err := AuthorizeAdvertised([]string{"read"}, "canvas"); !errors.Is(err, ErrNotAdvertised) {
		t.Fatalf("unadvertised tool = %v", err)
	}
	if err := AuthorizeAdvertised([]string{"read"}, ""); !errors.Is(err, ErrMissingTool) {
		t.Fatalf("empty tool = %v", err)
	}
}

func TestAgentReadCacheKeyNormalizesDefaultPages(t *testing.T) {
	fields := []string{"offset", "connectionOffset"}
	first := CacheKey("canvas_get_state", `{"canvasId":"c"}`, fields)
	second := CacheKey("canvas_get_state", `{"canvasId":"c","offset":0,"connectionOffset":0}`, fields)
	if first != second {
		t.Fatalf("default page keys differ: %q vs %q", first, second)
	}
	if first == CacheKey("canvas_get_state", `{"canvasId":"c","offset":1}`, fields) {
		t.Fatal("different offset shared a cache key")
	}
	if !Cacheable("canvas", []string{"canvas"}) || ReadOnly("canvas", nil) {
		t.Fatal("set membership mismatch")
	}
}

func TestAgentReadPaginate(t *testing.T) {
	page, err := Paginate("abcdef", 2, 2, 8000, 16000)
	if err != nil || page.Content != "cd" || !page.HasMore || page.TotalRunes != 6 {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if _, err := Paginate("abc", -1, 1, 8000, 16000); !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("negative offset = %v", err)
	}
	if _, err := Paginate("abc", 0, 16001, 8000, 16000); !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("oversized limit = %v", err)
	}
	if err := ValidateOffsets(0, 1); err != nil {
		t.Fatalf("valid offsets rejected: %v", err)
	}
	if err := ValidateOffsets(0, -1); !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("negative offset accepted: %v", err)
	}
}
