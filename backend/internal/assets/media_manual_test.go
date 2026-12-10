package assets

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"yingce/backend/internal/kernel"
)

func TestManualVideoIngestRetainsImportContract(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		t.Setenv(key, "")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" || r.Header.Get("x-goog-api-key") != "" {
			t.Error("manual import sent provider credentials")
		}
		switch r.URL.Path {
		case "/denied":
			w.WriteHeader(http.StatusForbidden)
		case "/text":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("error"))
		default:
			w.Header().Set("Content-Type", "video/mp4; charset=binary")
			_, _ = w.Write([]byte("video"))
		}
	}))
	defer server.Close()
	ingest := NewMediaIngestor("", 0)
	payload, err := ingest.ReadManualVideo(context.Background(), server.URL, 6)
	if err != nil || payload.MIMEType != "video/mp4" || string(payload.Data) != "video" {
		t.Fatalf("manual payload = %#v, error = %v", payload, err)
	}
	for _, tc := range []struct {
		path   string
		limit  int64
		status int
	}{
		{"/", 5, 400},
		{"/text", 16, 400},
		{"/denied", 16, 502},
	} {
		_, err := ingest.ReadManualVideo(context.Background(), server.URL+tc.path, tc.limit)
		var app *kernel.AppError
		if !errors.As(err, &app) || app.Status != tc.status {
			t.Fatalf("path %s: expected HTTP %d, got %v", tc.path, tc.status, err)
		}
	}
	if _, err := ingest.ReadManualVideo(context.Background(), "file:///video.mp4", 16); err == nil {
		t.Fatal("non-HTTP manual URL accepted")
	}
}

func TestManualVideoTransferErrorRetainsCause(t *testing.T) {
	for _, cause := range []error{io.ErrUnexpectedEOF, context.DeadlineExceeded} {
		original := &url.Error{Op: "Get", URL: "https://provider.invalid/signed?secret=private", Err: cause}
		got := manualVideoTransferError(original, "下载")
		var app *kernel.AppError
		status := 502
		if errors.Is(cause, context.DeadlineExceeded) {
			status = 504
		}
		if !errors.As(got, &app) || app.Status != status || app.Cause != original || !errors.Is(got, cause) {
			t.Fatalf("status/cause chain changed: %v", got)
		}
		var network *url.Error
		if !errors.As(got, &network) || network != original {
			t.Fatal("network error identity lost")
		}
		if got.Error() == original.Error() {
			t.Fatal("public error exposes upstream URL")
		}
	}
}
