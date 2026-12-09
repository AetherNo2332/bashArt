package app

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/policysettings/secret"
)

func injectStep16SecretTestRuntime(t *testing.T, svc *Service) {
	t.Helper()
	if svc.SettingsSecrets != nil {
		return
	}
	if svc.dataDir == "" {
		svc.dataDir = t.TempDir()
	}
	owner, err := secret.New(svc.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	svc.SettingsSecrets = owner
}

func step16ProtectTestInput(svc *Service, input map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	raw, err = svc.ProtectTaskSecretsRaw(raw)
	if err != nil {
		return nil, err
	}
	var protected map[string]any
	err = json.Unmarshal(raw, &protected)
	return protected, err
}
