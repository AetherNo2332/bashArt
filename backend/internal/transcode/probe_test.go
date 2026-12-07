package transcode

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestParseProbeOutput(t *testing.T) {
	cases := []struct {
		name          string
		raw           string
		width, height int
		durationMs    int64
		aigc          string
	}{
		{"video with tags", `{"streams":[{"width":768,"height":1344}],"format":{"duration":"5.041000","tags":{"AIGC":"{\"Label\":\"1\"}"}}}`, 768, 1344, 5041, `{"Label":"1"}`},
		{"rotated -90 swaps dimensions", `{"streams":[{"width":1920,"height":1080,"side_data_list":[{"rotation":-90}]}],"format":{"duration":"1.0"}}`, 1080, 1920, 1000, ""},
		{"rotated 90 swaps dimensions", `{"streams":[{"width":1920,"height":1080,"side_data_list":[{"rotation":90}]}],"format":{"duration":"1.0"}}`, 1080, 1920, 1000, ""},
		{"rotated 270 swaps dimensions", `{"streams":[{"width":1920,"height":1080,"side_data_list":[{"rotation":270}]}],"format":{"duration":"1.0"}}`, 1080, 1920, 1000, ""},
		{"rotated 180 keeps dimensions", `{"streams":[{"width":1920,"height":1080,"side_data_list":[{"rotation":180}]}],"format":{"duration":"1.0"}}`, 1920, 1080, 1000, ""},
		{"audio only keeps unknown dimensions", `{"streams":[],"format":{"duration":"1.500000","tags":{"aigc":"x"}}}`, 0, 0, 1500, "x"},
		{"unknown duration and absurd size", `{"streams":[{"width":99999,"height":2}],"format":{"duration":"N/A"}}`, 0, 0, 0, ""},
		{"dimension boundary accepted", `{"streams":[{"width":16384,"height":16384}],"format":{"duration":"0.25"}}`, 16384, 16384, 250, ""},
		{"dimension over boundary rejected", `{"streams":[{"width":16385,"height":100}],"format":{"duration":"0.25"}}`, 0, 0, 250, ""},
		{"non finite duration rejected", `{"streams":[],"format":{"duration":"Inf"}}`, 0, 0, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info, err := ParseProbeOutput([]byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if info.Width != tc.width || info.Height != tc.height || info.DurationMs != tc.durationMs {
				t.Fatalf("info = %dx%d %dms, want %dx%d %dms", info.Width, info.Height, info.DurationMs, tc.width, tc.height, tc.durationMs)
			}
			if got := ProbeTag(info.Tags, "AIGC"); got != tc.aigc {
				t.Fatalf("AIGC tag = %q, want %q", got, tc.aigc)
			}
			if info.Dimensions().Valid() != (tc.width > 0 && tc.height > 0) {
				t.Fatalf("Dimensions().Valid() mismatch for %dx%d", info.Width, info.Height)
			}
		})
	}
	if _, err := ParseProbeOutput([]byte("not json")); err == nil {
		t.Fatal("invalid probe output: want error")
	}
}

func TestProbeTagCaseInsensitive(t *testing.T) {
	tags := map[string]string{"aigc": "value", "Title": "clip"}
	if got := ProbeTag(tags, "AIGC"); got != "value" {
		t.Fatalf("AIGC = %q", got)
	}
	if got := ProbeTag(tags, "title"); got != "clip" {
		t.Fatalf("title = %q", got)
	}
	if got := ProbeTag(tags, "missing"); got != "" {
		t.Fatalf("missing = %q", got)
	}
}

func TestProbeFileRejectsEmptyPath(t *testing.T) {
	if _, err := ProbeFile(context.Background(), "  "); !errors.Is(err, errEmptyMediaPath) {
		t.Fatalf("err = %v, want empty path", err)
	}
}

func TestProbeStreamPropagatesOpenError(t *testing.T) {
	want := errors.New("open failed")
	_, err := ProbeStream(context.Background(), SourceOpenerFunc(func(context.Context) (io.ReadCloser, error) {
		return nil, want
	}))
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestProbeStreamRejectsNilOpener(t *testing.T) {
	if _, err := ProbeStream(context.Background(), nil); !errors.Is(err, errSourceUnavailable) {
		t.Fatalf("err = %v, want source unavailable", err)
	}
}

func TestProbeStreamSourceErrorText(t *testing.T) {
	_, err := ProbeStream(context.Background(), SourceOpenerFunc(func(context.Context) (io.ReadCloser, error) {
		return nil, errors.New("对象存储读取失败")
	}))
	if err == nil || !strings.Contains(err.Error(), "对象存储读取失败") {
		t.Fatalf("err = %v", err)
	}
}

type failingReadCloser struct{}

func (failingReadCloser) Read([]byte) (int, error) {
	return 0, errors.New("read failed")
}

func (failingReadCloser) Close() error {
	return nil
}

func TestProbeStreamPropagatesReadError(t *testing.T) {
	want := errors.New("read failed")
	_, err := ProbeStream(context.Background(), SourceOpenerFunc(func(context.Context) (io.ReadCloser, error) {
		return failingReadCloser{}, nil
	}))
	if err == nil || !strings.Contains(err.Error(), want.Error()) {
		t.Fatalf("err = %v", err)
	}
}
