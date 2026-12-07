package tools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeWebSearchQuery(t *testing.T) {
	if got, err := NormalizeWebSearchQuery("  latest film news  "); err != nil || got != "latest film news" {
		t.Fatalf("query = %q, %v", got, err)
	}
	for index, query := range []string{"", "   ", strings.Repeat("长", 501)} {
		if _, err := NormalizeWebSearchQuery(query); err == nil {
			t.Errorf("query %d must be rejected", index)
		}
	}
	if _, err := NormalizeWebSearchQuery(strings.Repeat("长", 500)); err != nil {
		t.Fatalf("500 runes must be accepted: %v", err)
	}
}

func TestWebSearchStatusError(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
	}{
		{401, "API Key 无效"},
		{403, "API Key 无效"},
		{429, "过于频繁"},
		{432, "额度不足"},
		{433, "额度不足"},
		{500, "暂不可用"},
	} {
		err := WebSearchStatusError(tc.status)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("status %d = %v, want %q", tc.status, err, tc.want)
		}
	}
}

func TestCleanWebSearchSourcesFiltersAndRedacts(t *testing.T) {
	key := "tvly-secret"
	longURL := "https://example.com/" + strings.Repeat("a", 2050)
	sources := []WebSearchSource{
		{Title: "ok", URL: "https://example.com/one", Content: "mentions " + key},
		{Title: "js", URL: "javascript:alert(1)", Content: "bad"},
		{Title: "ftp", URL: "ftp://example.com/file", Content: "bad"},
		{Title: "userinfo", URL: "https://user:pass@example.com/", Content: "bad"},
		{Title: "long", URL: longURL, Content: "bad"},
		{Title: "two", URL: "http://example.com/two", Content: strings.Repeat("x", 2100)},
		{Title: "three", URL: "https://example.com/three", Content: "three"},
		{Title: "four", URL: "https://example.com/four", Content: "four"},
		{Title: "five", URL: "https://example.com/five", Content: "five"},
		{Title: "six", URL: "https://example.com/six", Content: "six"},
	}
	result := CleanWebSearchSources("  film "+key+"  ", key, sources)
	if len(result.Sources) != 5 {
		t.Fatalf("want 5 sources, got %d: %+v", len(result.Sources), result.Sources)
	}
	if strings.Contains(result.Query, key) {
		t.Fatal("query leaks the key")
	}
	for _, source := range result.Sources {
		if strings.Contains(source.Title, key) || strings.Contains(source.Content, key) {
			t.Fatalf("source leaks the key: %+v", source)
		}
		if source.URL == "javascript:alert(1)" || source.URL == longURL {
			t.Fatalf("unsafe source kept: %+v", source)
		}
	}
	if got := utf8.RuneCountInString(result.Sources[1].Content); got != 2001 {
		t.Fatalf("content must be truncated to 2000 runes plus ellipsis, got %d", got)
	}
	if result.Notice == "" {
		t.Fatal("notice missing")
	}
}

func TestSearchWebRequestShapeAndLimits(t *testing.T) {
	var gotAuth, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		_, _ = w.Write([]byte(`{"results":[{"title":"News","url":"https://example.com/news","content":"summary"}]}`))
	}))
	defer server.Close()

	result, err := searchWeb(context.Background(), server.URL, "tvly-key", " query ", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer tvly-key" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(gotBody), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["query"] != "query" || payload["search_depth"] != "basic" || payload["max_results"] != float64(5) || payload["include_images"] != false {
		t.Fatalf("payload = %v", payload)
	}
	if len(result.Sources) != 1 || result.Sources[0].URL != "https://example.com/news" {
		t.Fatalf("result = %+v", result)
	}

	errorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer errorServer.Close()
	if _, err := searchWeb(context.Background(), errorServer.URL, "k", "q", errorServer.Client()); err == nil || !strings.Contains(err.Error(), "频繁") {
		t.Fatalf("status error = %v", err)
	}

	bigServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", (1<<20)+2)))
	}))
	defer bigServer.Close()
	if _, err := searchWeb(context.Background(), bigServer.URL, "k", "q", bigServer.Client()); err == nil || !strings.Contains(err.Error(), "超出限制") {
		t.Fatalf("oversize error = %v", err)
	}

	invalidServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not-json"))
	}))
	defer invalidServer.Close()
	if _, err := searchWeb(context.Background(), invalidServer.URL, "k", "q", invalidServer.Client()); err == nil || !strings.Contains(err.Error(), "格式无效") {
		t.Fatalf("decode error = %v", err)
	}
}
