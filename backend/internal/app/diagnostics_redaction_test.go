package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const diagnosticRedactionTestURL = "https://fixture-user:fixture-credential@example.org/path?q=query-secret#fragment-secret"

func TestDiagnosticRedactionJSONQuotedHeaderValues(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{name: "cookie string", input: `{"cookie":"a=1"}`, want: `{"cookie":"[REDACTED]"}`},
		{name: "authorization string", input: `{"authorization":"Bearer fixture-auth"}`, want: `{"authorization":"[REDACTED]"}`},
		{name: "escaped value", input: `{"cookie":"a=\"quoted\"; b=2"}`, want: `{"cookie":"[REDACTED]"}`},
		{name: "array value", input: `{"Set-Cookie" : ["sid=fixture-one", "theme=fixture-two"]}`, want: `{"Set-Cookie" : "[REDACTED]"}`},
		{name: "neighbors preserved", input: `{"stage":"fixture-safe","cookie":"a=1","code":"E1"}`, want: `{"stage":"fixture-safe","cookie":"[REDACTED]","code":"E1"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := redactDiagnosticText(tc.input, 2000); got != tc.want {
				t.Fatalf("redactDiagnosticText(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestDiagnosticRedactionMultiValueCookie(t *testing.T) {
	got := redactDiagnosticText("request failed\nCookie: a=1; b=2; theme=dark", 2000)
	for _, leaked := range []string{"a=1", "b=2", "theme=dark"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("multi value cookie leaked %q: %q", leaked, got)
		}
	}
	if !strings.Contains(got, "Cookie=[REDACTED]") {
		t.Fatalf("multi value cookie = %q", got)
	}
	if !strings.Contains(got, "request failed") {
		t.Fatalf("line context lost: %q", got)
	}
}

func TestDiagnosticRedactionDigestAuthorization(t *testing.T) {
	input := `Authorization: Digest username="fixture-user", nonce="fixture-nonce", response="fixture-digest"`
	got := redactDiagnosticText(input, 2000)
	for _, leaked := range []string{"fixture-user", "fixture-nonce", "fixture-digest", "nonce="} {
		if strings.Contains(got, leaked) {
			t.Fatalf("digest authorization leaked %q: %q", leaked, got)
		}
	}
	if got != "Authorization=[REDACTED]" {
		t.Fatalf("digest authorization = %q", got)
	}
}

func TestDiagnosticRedactionURLUserinfo(t *testing.T) {
	got := redactDiagnosticText("request failed "+diagnosticRedactionTestURL, 2000)
	for _, leaked := range []string{"fixture-user", "fixture-credential", "query-secret", "fragment-secret"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("url userinfo leaked %q: %q", leaked, got)
		}
	}
	if strings.Contains(got, "example.org") {
		t.Fatalf("url host survived: %q", got)
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("url was not replaced with the shared placeholder: %q", got)
	}
	if !strings.Contains(got, "request failed") {
		t.Fatalf("line context lost: %q", got)
	}
}

func TestDiagnosticRedactionKeepsProseMentions(t *testing.T) {
	prose := "The cookie banner failed to load. Our support notes say the authorization prompt never appeared, " +
		"so the Cookie policy page stayed open while the browser kept retrying the same request for several minutes."
	if got := redactDiagnosticText(prose, 2000); got != prose {
		t.Fatalf("prose mentioning cookie/authorization was rewritten: %q", got)
	}
}

func TestDiagnosticRedactionIsIdempotent(t *testing.T) {
	inputs := []string{
		`{"cookie":"a=1"}`,
		`{"Set-Cookie":["a","b"],"stage":"ok"}`,
		"Cookie: a=1; b=2",
		`Authorization: Digest username="u", nonce="n", response="r"`,
		diagnosticRedactionTestURL,
		"cookie=a=1",
	}
	for _, input := range inputs {
		once := redactDiagnosticText(input, 2000)
		if twice := redactDiagnosticText(once, 2000); twice != once {
			t.Fatalf("redaction is not idempotent for %q: first %q, second %q", input, once, twice)
		}
	}
}

func TestExportDiagnosticBundleRedactsHeaderShapes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:diagnostics-redaction-enhanced-test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}, &model.TaskLog{}, &model.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	svc := &Service{repo: repository.New(db)}
	bundle, err := svc.ExportDiagnosticBundle("user-1", DiagnosticExportRequest{
		From: now.Add(-2 * time.Minute).Format(time.RFC3339Nano), To: now.Add(time.Minute).Format(time.RFC3339Nano),
		Description: "页面报错 " + diagnosticRedactionTestURL,
		ClientEvents: []DiagnosticClientEvent{{
			ID: "event-1",
			Message: "request failed\nAuthorization: Digest username=\"fixture-user\", nonce=\"fixture-nonce\"\n" +
				"Cookie: fixture-cookie-one; fixture-cookie-two\n" + `{"cookie":"fixture-cookie-three"}`,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	files := readDiagnosticTestZIP(t, bundle.Data)
	var manifest struct {
		RedactionVersion int `json:"redactionVersion"`
	}
	if err := json.Unmarshal([]byte(files["manifest.json"]), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.RedactionVersion != 3 {
		t.Fatalf("redactionVersion = %d, want 3", manifest.RedactionVersion)
	}
	all := files["manifest.json"] + files["client/events.jsonl"]
	for _, leaked := range []string{"fixture-credential", "query-secret", "fragment-secret", "fixture-nonce", "fixture-cookie-one", "fixture-cookie-two", "fixture-cookie-three"} {
		if strings.Contains(all, leaked) {
			t.Fatalf("diagnostic bundle leaked %q: %s", leaked, all)
		}
	}
	if !strings.Contains(files["client/events.jsonl"], "request failed") {
		t.Fatalf("client event context lost: %s", files["client/events.jsonl"])
	}
}
