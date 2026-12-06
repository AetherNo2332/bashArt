package platform

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"testing"
	"unicode/utf8"
)

// 回归测试：截断必须落在 UTF-8 字符边界上，且产出永远是合法 UTF-8，
// 否则调用日志写 PostgreSQL 会报 invalid byte sequence，订单被误标 uncertain。
func TestTruncateAPICallPayloadAlwaysValidUTF8(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"短文本原样返回", "你好，世界"},
		{"纯 ASCII 长文", strings.Repeat("a", maxAPICallPayloadBytes+500)},
		{"中文长文（3 字节字符）", strings.Repeat("测", (maxAPICallPayloadBytes+500)/3)},
		{"emoji 长文（4 字节字符）", strings.Repeat("🎬", (maxAPICallPayloadBytes+500)/4)},
		{"中日韩混排", strings.Repeat("测试テスト", (maxAPICallPayloadBytes+500)/18)},
		{"源报文本身含非法 UTF-8", strings.Repeat("ok", 70000) + "\xff\xfe" + strings.Repeat("尾", 100)},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			got := truncateAPICallPayload(tc.value)
			if !utf8.ValidString(got) {
				t.Fatalf("截断结果含非法 UTF-8")
			}
			if len(tc.value) <= maxAPICallPayloadBytes {
				if got != tc.value {
					t.Fatalf("短文本应原样返回")
				}
				return
			}
			if !strings.HasSuffix(got, fmt.Sprintf("[报文已截断，原始长度 %d 字节]", len(tc.value))) {
				t.Fatalf("缺少截断标记: %q", got[len(got)-60:])
			}
			if len(got) > maxAPICallPayloadBytes+64 {
				t.Fatalf("截断后长度越界: got %d", len(got))
			}
		})
	}
}

func TestSanitizeAPICallPayloadTruncatedJSONIsValidUTF8(t *testing.T) {
	// 中文 prompt + 大报文，走 json.MarshalIndent 格式化后仍超限的路径。
	big := make([]string, 0, 20000)
	for i := 0; i < 20000; i++ {
		big = append(big, `{"prompt":"用参考图画一段夜晚赛博朋克城市的天际线航拍镜头","index":`+fmt.Sprint(i)+`}`)
	}
	data := []byte("[" + strings.Join(big, ",") + "]")
	got := SanitizeAPICallPayload(data, "application/json")
	if !utf8.ValidString(got) {
		t.Fatalf("JSON 载体截断结果含非法 UTF-8")
	}
	if len(data) <= maxAPICallPayloadBytes {
		t.Fatalf("用例应超过截断阈值")
	}
}

func TestSanitizeAPICallPayloadJSONRedactsSecretsAndMarksInlineMedia(t *testing.T) {
	payload := `{
		"model": "video-model",
		"apiKey": "json-api-key-secret",
		"image": "data:image/png;base64,aW1hZ2Utc2VjcmV0",
		"imageBase64": "cmF3LWJhc2U2NC1zZWNyZXQ=",
		"source": "https://user:password@provider.example/v1?token=query-secret"
	}`
	out := SanitizeAPICallPayload([]byte(payload), "application/json")
	for _, leaked := range []string{"json-api-key-secret", "aW1hZ2Utc2VjcmV0", "cmF3LWJhc2U2NC1zZWNyZXQ=", "password", "query-secret"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("JSON payload leaked %q: %s", leaked, out)
		}
	}
	for _, wanted := range []string{"video-model", "[内嵌媒体 image/png", "[内嵌编码数据"} {
		if !strings.Contains(out, wanted) {
			t.Fatalf("JSON payload lost %q: %s", wanted, out)
		}
	}
}

func TestSanitizeAPICallPayloadFormRedactsSensitiveValues(t *testing.T) {
	out := SanitizeAPICallPayload([]byte("token=form-token-secret&api_key=form-key-secret&model=form-model&redirect=https%3A%2F%2Fexample.org%2Fcb"), "application/x-www-form-urlencoded")
	for _, leaked := range []string{"form-token-secret", "form-key-secret"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("form payload leaked %q: %s", leaked, out)
		}
	}
	if !strings.Contains(out, "model=form-model") {
		t.Fatalf("form payload lost safe field: %s", out)
	}
}

func TestSanitizeAPICallPayloadMultipartKeepsMetadataOnly(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("prompt", "keep prompt"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("api_key", "multipart-key-secret"); err != nil {
		t.Fatal(err)
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", `form-data; name="image"; filename="frame.png"`)
	header.Set("Content-Type", "image/png")
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("raw-image-secret")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	out := SanitizeAPICallPayload(body.Bytes(), writer.FormDataContentType())
	for _, leaked := range []string{"multipart-key-secret", "raw-image-secret"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("multipart payload leaked %q: %s", leaked, out)
		}
	}
	for _, wanted := range []string{"frame.png", "keep prompt", "image/png"} {
		if !strings.Contains(out, wanted) {
			t.Fatalf("multipart payload lost %q: %s", wanted, out)
		}
	}
}

func TestRequestPayloadForLogMultipartRedactsAndDoesNotConsumeBody(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("api_key", "request-key-secret"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	raw := append([]byte(nil), body.Bytes()...)
	request, err := http.NewRequest(http.MethodPost, "https://example.org/upload", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(raw)), nil
	}

	out := RequestPayloadForLog(request)
	if strings.Contains(out, "request-key-secret") {
		t.Fatalf("request payload leaked: %s", out)
	}
	if !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("request payload missing redaction marker: %s", out)
	}
}
