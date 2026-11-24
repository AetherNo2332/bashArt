package handler

import (
	"strings"
	"testing"
)

func TestResolveUploadIdempotencyKey(t *testing.T) {
	cases := []struct {
		name      string
		jsonKey   string
		headerKey string
		want      string
		wantErr   bool
	}{
		{name: "两个来源都为空", jsonKey: "", headerKey: "", want: ""},
		{name: "只有 JSON 字段", jsonKey: "abc", headerKey: "", want: "abc"},
		{name: "只有请求头", jsonKey: "", headerKey: "abc", want: "abc"},
		{name: "两者一致", jsonKey: "abc", headerKey: "abc", want: "abc"},
		{name: "两者一致但带空白", jsonKey: "  abc  ", headerKey: "\tabc\n", want: "abc"},
		{name: "两者不一致", jsonKey: "abc", headerKey: "xyz", wantErr: true},
		{name: "只有空白视为空", jsonKey: "   ", headerKey: "", want: ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := resolveUploadIdempotencyKey(testCase.jsonKey, testCase.headerKey)
			if testCase.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				if !strings.Contains(err.Error(), "幂等标识不一致") {
					t.Fatalf("error = %v, want a mismatch complaint", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != testCase.want {
				t.Fatalf("key = %q, want %q", got, testCase.want)
			}
		})
	}
}
