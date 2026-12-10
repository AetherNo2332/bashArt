package assets

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMediaStageRejectsNilOwnerBeforeEffects(t *testing.T) {
	var ingest *MediaIngestor
	options := MediaDownloadOptions{
		URL: "https://provider.invalid/media", Mode: "video", Limit: 16,
		MaximumDuration: time.Minute, StallTimeout: time.Second,
		Allocate: func(int64) (*os.File, error) {
			t.Fatal("nil owner called allocator")
			return nil, nil
		},
		Observe: func(*http.Request, time.Time, int, error) {
			t.Fatal("nil owner observed a transfer")
		},
		StatusError: func(int, string, time.Duration) error {
			t.Fatal("nil owner received an HTTP response")
			return errors.New("unexpected response")
		},
	}
	if _, err := ingest.Stage(context.Background(), options); err == nil {
		t.Fatal("nil owner accepted a side-effecting stage")
	}
	if plan := ingest.ProviderPlan(context.Background(), ProviderMediaSource{}, MediaCandidate{}, false, time.Now()); plan.Store == nil {
		t.Fatal("nil-owner pure planning lost mandatory storage semantics")
	}
	if _, err := ingest.ReadManualVideo(context.Background(), options.URL, 16); err == nil {
		t.Fatal("nil owner accepted manual import")
	}
}

func TestMediaStageRejectsNilAllocatedFile(t *testing.T) {
	stall := time.NewTimer(time.Minute)
	defer stall.Stop()
	response := &http.Response{
		ContentLength: 5, Header: http.Header{"Content-Type": {"video/mp4"}},
		Body: io.NopCloser(strings.NewReader("video")),
	}
	defer response.Body.Close()
	options := MediaDownloadOptions{Limit: 16, Allocate: func(int64) (*os.File, error) { return nil, nil }}
	if _, err := stageMediaResponse(context.Background(), options, response, stall); err == nil {
		t.Fatal("allocator returning nil file was accepted")
	}
}
