package logging

import (
	"bytes"
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"yingce/backend/internal/correlation"
)

func setupBuffer(t *testing.T, level slog.Level) *bytes.Buffer {
	t.Helper()
	previous := slog.Default()
	buffer := &bytes.Buffer{}
	Setup(Config{Level: level, SlowRequest: time.Second, SlowSQL: 100 * time.Millisecond, Output: buffer})
	t.Cleanup(func() {
		slog.SetDefault(previous)
		log.SetOutput(os.Stderr)
		log.SetFlags(log.LstdFlags)
	})
	return buffer
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv(EnvLevel, "WARN")
	t.Setenv(EnvFormat, "json")
	t.Setenv(EnvSlowRequest, "0")
	t.Setenv(EnvSlowSQL, "250ms")
	config, err := ConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if config.Level != slog.LevelWarn || !config.JSON || config.SlowRequest != 0 || config.SlowSQL != 250*time.Millisecond {
		t.Fatalf("unexpected config: %+v", config)
	}
	t.Setenv(EnvLevel, "verbose")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("invalid level must be rejected")
	}
}

func TestAccessLogSkipsSuccessfulQueries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	buffer := setupBuffer(t, slog.LevelInfo)
	router := gin.New()
	router.Use(AccessLog(func(path string) string { return strings.ReplaceAll(path, "secret", ":token") }))
	router.GET("/api/items", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.GET("/api/broken", func(c *gin.Context) { c.Status(http.StatusInternalServerError) })
	router.POST("/api/items", func(c *gin.Context) { c.Status(http.StatusCreated) })
	router.POST("/api/runs/:id/heartbeat", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.GET("/api/share/:token", func(c *gin.Context) { c.Status(http.StatusNotFound) })

	serve := func(method, path string) {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, path, nil))
	}
	serve(http.MethodGet, "/api/items")
	serve(http.MethodPost, "/api/runs/r1/heartbeat")
	if buffer.Len() != 0 {
		t.Fatalf("successful queries must not be logged at info level: %s", buffer.String())
	}
	serve(http.MethodPost, "/api/items")
	serve(http.MethodGet, "/api/broken")
	serve(http.MethodGet, "/api/share/secret")
	output := buffer.String()
	for _, want := range []string{"level=INFO", "status=201", "level=ERROR", "status=500", "level=WARN", "path=/api/share/:token"} {
		if !strings.Contains(output, want) {
			t.Fatalf("missing %q in %s", want, output)
		}
	}
	if strings.Contains(output, "secret") {
		t.Fatalf("redacted path leaked: %s", output)
	}
}

func TestAccessLevelSlowRequest(t *testing.T) {
	setupBuffer(t, slog.LevelInfo)
	if got := accessLevel(http.MethodGet, "/api/items", 200, 2*time.Second, false); got != slog.LevelWarn {
		t.Fatalf("slow query should warn, got %v", got)
	}
	if got := accessLevel(http.MethodGet, "/api/agent/runs/:id/events", 200, time.Hour, true); got != slog.LevelDebug {
		t.Fatalf("long-lived streams are not slow requests, got %v", got)
	}
}

func TestAccessLogUsesDurationAndSafeError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	buffer := setupBuffer(t, slog.LevelInfo)
	router := gin.New()
	router.Use(AccessLog(nil))
	router.POST("/api/fail", func(c *gin.Context) {
		c.Status(http.StatusInternalServerError)
		_ = c.Error(errors.New("failed https://user:credential@example.org/path?token=query-secret"))
	})
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/fail", nil))
	output := buffer.String()
	if !strings.Contains(output, FieldDurationMS+"=") {
		t.Fatalf("access log lost duration_ms: %s", output)
	}
	if strings.Contains(output, "latency_ms") {
		t.Fatalf("access log still emits the retired latency_ms field: %s", output)
	}
	for _, leaked := range []string{"credential", "example.org", "query-secret"} {
		if strings.Contains(output, leaked) {
			t.Fatalf("access log error leaked %q: %s", leaked, output)
		}
	}
}

func TestStdlogBridgesToWarn(t *testing.T) {
	buffer := setupBuffer(t, slog.LevelWarn)
	log.Printf("legacy failure: %v", errors.New("boom"))
	if !strings.Contains(buffer.String(), "level=WARN") || !strings.Contains(buffer.String(), "legacy failure: boom") {
		t.Fatalf("std log should reach the unified handler as WARN: %s", buffer.String())
	}
	slog.Info("info line")
	if strings.Contains(buffer.String(), "info line") {
		t.Fatal("info must be filtered at warn level")
	}
}

func TestGormLoggerOnlyLogsFailuresAndSlowQueries(t *testing.T) {
	buffer := setupBuffer(t, slog.LevelInfo)
	logger := GormLogger()
	sql := func() (string, int64) { return "SELECT * FROM users WHERE id = $1", 1 }
	logger.Trace(t.Context(), time.Now(), sql, nil)
	logger.Trace(t.Context(), time.Now(), sql, gorm.ErrRecordNotFound)
	if buffer.Len() != 0 {
		t.Fatalf("successful or not-found queries must not be logged: %s", buffer.String())
	}
	logger.Trace(t.Context(), time.Now().Add(-time.Second), sql, nil)
	logger.Trace(t.Context(), time.Now(), sql, errors.New("deadlock"))
	output := buffer.String()
	if !strings.Contains(output, `msg="sql slow"`) || !strings.Contains(output, `msg="sql failed"`) || !strings.Contains(output, "deadlock") {
		t.Fatalf("slow and failed SQL must be logged: %s", output)
	}
	if !strings.Contains(output, FieldDurationMS+"=") || strings.Contains(output, "latency_ms") {
		t.Fatalf("GORM log must use the frozen duration field: %s", output)
	}
	filter, ok := logger.(gorm.ParamsFilter)
	if !ok {
		t.Fatal("GORM logger must implement ParamsFilter so SQL parameters stay out of logs")
	}
	if _, vars := filter.ParamsFilter(t.Context(), "SELECT 1", "secret"); vars != nil {
		t.Fatal("SQL parameters must be dropped from logs")
	}
}

func TestGormLoggerRedactsErrorAndSQL(t *testing.T) {
	buffer := setupBuffer(t, slog.LevelInfo)
	logger := GormLogger()
	sql := func() (string, int64) {
		return "SELECT * FROM channels WHERE url = 'https://user:credential@example.org/v1?token=sql-secret'", 0
	}
	logger.Trace(t.Context(), time.Now(), sql, errors.New("dial tcp 10.0.0.8:5432: token=error-secret"))
	output := buffer.String()
	for _, leaked := range []string{"credential", "example.org", "sql-secret", "10.0.0.8", "error-secret"} {
		if strings.Contains(output, leaked) {
			t.Fatalf("GORM log leaked %q: %s", leaked, output)
		}
	}
}

func TestSafeErrorUsesProjectionAndRedactsFallback(t *testing.T) {
	message, attrs := SafeError(errors.New("request failed https://user:credential@example.org/path?token=abc123"))
	if strings.Contains(message, "credential") || strings.Contains(message, "example.org") || strings.Contains(message, "abc123") {
		t.Fatalf("SafeError leaked: %s", message)
	}
	if len(attrs) == 0 || !strings.Contains(attrs[0].String(), FieldErrorType) {
		t.Fatalf("SafeError lost error_type: %v", attrs)
	}
	if message, attrs = SafeError(nil); message != "" || attrs != nil {
		t.Fatalf("SafeError(nil) = %q %v", message, attrs)
	}
}

func TestSafeExcerptRedactsBeforeTruncating(t *testing.T) {
	out := SafeExcerpt("prefix https://user:credential@example.org/path?token=abc123 suffix", 12)
	if strings.Contains(out, "credential") || strings.Contains(out, "example.org") || strings.Contains(out, "abc123") {
		t.Fatalf("SafeExcerpt leaked: %s", out)
	}
	if len([]rune(out)) > 12 {
		t.Fatalf("SafeExcerpt exceeded limit: %q", out)
	}
}

func TestRequestAttrsMarksMissingCorrelation(t *testing.T) {
	attrs := RequestAttrs(context.Background())
	if len(attrs) != 1 || attrs[0].Key != FieldCorrelationMissing || !attrs[0].Value.Bool() {
		t.Fatalf("missing correlation attrs = %v", attrs)
	}
	ctx := correlation.WithRequest(context.Background(), correlation.IDs{RequestID: "req-1", TraceID: "trace-1"})
	attrs = RequestAttrs(ctx)
	values := map[string]string{}
	for _, attr := range attrs {
		values[attr.Key] = attr.Value.String()
	}
	if values[FieldRequestID] != "req-1" || values[FieldTraceID] != "trace-1" {
		t.Fatalf("request attrs = %v", attrs)
	}
}

func TestEvery(t *testing.T) {
	key := "test-every-" + time.Now().String()
	if !Every(key, time.Hour) || Every(key, time.Hour) {
		t.Fatal("Every should allow the first call and suppress repeats within the interval")
	}
}
