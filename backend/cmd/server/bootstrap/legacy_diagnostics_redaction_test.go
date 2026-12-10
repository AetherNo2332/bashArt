package bootstrap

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

func TestExportDiagnosticBundleRedactsHeaderShapes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:diagnostics-redaction-enhanced-test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}, &model.TaskLog{}, &model.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	svc := injectDiagnosticTestDomain(t, &Host{repo: repository.New(db)})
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
