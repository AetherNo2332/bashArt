package http_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// readSSEFrame parses one Server-Sent Events frame (id / event / data lines up
// to the blank terminator).
func readSSEFrame(t *testing.T, reader *bufio.Reader) map[string]string {
	t.Helper()
	type result struct {
		frame map[string]string
		err   error
	}
	done := make(chan result, 1)
	go func() {
		frame := map[string]string{}
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				done <- result{err: err}
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				if len(frame) == 0 {
					continue
				}
				done <- result{frame: frame}
				return
			}
			if strings.HasPrefix(line, ":") {
				continue
			}
			key, value, found := strings.Cut(line, ": ")
			if !found {
				key, value = strings.TrimSuffix(line, ":"), ""
			}
			if key == "data" && frame[key] != "" {
				frame[key] += "\n" + value
			} else {
				frame[key] = value
			}
		}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("读取 SSE 帧失败: %v", r.err)
		}
		return r.frame
	case <-time.After(4 * time.Second):
		t.Fatal("等待 SSE 帧超时")
		return nil
	}
}

func decodeChangeFrame(t *testing.T, frame map[string]string) map[string]any {
	t.Helper()
	if frame["event"] != "change" {
		t.Fatalf("event = %q, want change", frame["event"])
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(frame["data"]), &payload); err != nil {
		t.Fatalf("SSE data 不是 JSON: %v data=%s", err, frame["data"])
	}
	return payload
}

func TestCanvasHTTP_ChangesSSEStream(t *testing.T) {
	s := newTestServer(t)

	rec := s.do(http.MethodPost, "/api/canvases", `{"title":"SSE 画布"}`)
	expectStatus(t, rec, http.StatusCreated)
	canvasID := decodeMap(t, rec)["canvasId"].(string)
	base := "/api/canvases/" + canvasID
	rec = s.do(http.MethodPost, base+"/commands",
		`{"surface":"user","opId":"op-sse-1","baseRevision":0,"creates":[{"type":"text","fields":{"content":"hi","x":0,"y":0}}]}`)
	expectStatus(t, rec, http.StatusOK)

	srv := httptest.NewUnstartedServer(s.handler)
	srv.Config.WriteTimeout = 200 * time.Millisecond
	srv.Start()
	t.Cleanup(srv.Close)

	// 1) after=rev:0 replays rev 1 then sends the watermark frame at head 1.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+base+"/changes?after="+url.QueryEscape("rev:0"), nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := srv.Client().Do(request)
	if err != nil {
		t.Fatalf("打开 SSE 失败: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", response.StatusCode)
	}
	if ct := response.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if response.Header.Get("Cache-Control") != "no-cache" || response.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("SSE 头不完整: %v", response.Header)
	}
	reader := bufio.NewReader(response.Body)
	time.Sleep(2 * srv.Config.WriteTimeout)
	replay := readSSEFrame(t, reader)
	if replay["id"] != "rev:1" {
		t.Fatalf("replay id = %q, want rev:1", replay["id"])
	}
	replayBody := decodeChangeFrame(t, replay)
	if replayBody["revision"].(float64) != 1 || replayBody["final"] != true {
		t.Fatalf("replay payload = %v", replayBody)
	}
	if ops := replayBody["ops"].([]any); len(ops) != 1 || replayBody["surface"] != "user" {
		t.Fatalf("replay ops = %v", replayBody)
	}
	watermark := readSSEFrame(t, reader)
	watermarkBody := decodeChangeFrame(t, watermark)
	if watermark["id"] != "rev:1" || watermarkBody["revision"].(float64) != 1 || len(watermarkBody["ops"].([]any)) != 0 {
		t.Fatalf("watermark frame = %v body=%v", watermark, watermarkBody)
	}
	_ = ctx

	// 2) Last-Event-ID resumes from the delivered cursor: no replay, immediate
	// watermark at head 1. (No "after" query parameter is sent.)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	request2, err := http.NewRequestWithContext(ctx2, http.MethodGet, srv.URL+base+"/changes", nil)
	if err != nil {
		t.Fatal(err)
	}
	request2.Header.Set("Last-Event-ID", "rev:1")
	response2, err := srv.Client().Do(request2)
	if err != nil {
		t.Fatalf("打开续读 SSE 失败: %v", err)
	}
	defer func() { _ = response2.Body.Close() }()
	if response2.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response2.Body)
		t.Fatalf("续读 status = %d body=%s", response2.StatusCode, body)
	}
	reader2 := bufio.NewReader(response2.Body)
	first := readSSEFrame(t, reader2)
	firstBody := decodeChangeFrame(t, first)
	if first["id"] != "rev:1" || firstBody["revision"].(float64) != 1 || len(firstBody["ops"].([]any)) != 0 {
		t.Fatalf("续读首帧应为水位帧而非重放: %v body=%v", first, firstBody)
	}

}
