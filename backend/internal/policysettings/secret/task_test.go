package secret

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestTaskSecretBoundaryPreservesNumbersAndOriginalContainers(t *testing.T) {
	owner, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	child := map[string]any{"apiKey": "test-key", "sequence": json.Number("9007199254740993")}
	value := map[string]any{"nested": []any{child}, "name": "system"}
	if err := owner.ProtectTaskSecrets(value); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(child["apiKey"].(string), EncryptedSettingPrefix) {
		t.Fatal("original child was not protected")
	}
	encrypted := child["apiKey"]
	if err := owner.ProtectTaskSecrets(value); err != nil {
		t.Fatal(err)
	}
	if child["apiKey"] != encrypted {
		t.Fatal("task secret was encrypted twice")
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := owner.DecryptTaskInputJSON(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plain, `9007199254740993`) || !strings.Contains(plain, `"apiKey":"test-key"`) {
		t.Fatalf("lossy result: %s", plain)
	}
	if err := owner.DecryptTaskSecrets(value); err != nil {
		t.Fatal(err)
	}
	if child["apiKey"] != "test-key" {
		t.Fatal("original child was not decrypted")
	}
	sentinels := map[string]any{"apiKey": "system", "secretKey": "", "runningHubUploadApiKey": json.Number("7")}
	if err := owner.ProtectTaskSecrets(sentinels); err != nil {
		t.Fatal(err)
	}
	if sentinels["apiKey"] != "system" || sentinels["secretKey"] != "" || sentinels["runningHubUploadApiKey"] != json.Number("7") {
		t.Fatal("task credential sentinel or non-string value changed")
	}
	for _, suffix := range []string{` {}`, ` null`, ` garbage`} {
		if _, err := owner.ProtectTaskSecretsRaw(append(bytes.Clone(raw), suffix...)); err == nil {
			t.Fatalf("accepted trailing data %q", suffix)
		}
	}
}

func TestMissingSecretOwnerFailsClosed(t *testing.T) {
	if _, err := New(""); err == nil {
		t.Fatal("accepted empty data dir")
	}
	var owner *Service
	if _, err := owner.EncryptSettingSecret(""); err == nil {
		t.Fatal("missing owner accepted")
	}
	if err := owner.ProtectTaskSecrets(map[string]any{}); err == nil {
		t.Fatal("missing owner accepted task")
	}
}
