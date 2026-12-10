package bootstrap

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

func TestEcommerceWorkbenchTasksUseAdminThinkingIntent(t *testing.T) {
	t.Setenv("AI_MODE", "disabled")
	svc, db, _, _ := ecommerceCreationTestService(t)
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	saveEcommerceDirectionsDraft(t, db, project)
	setting := EcommerceOrchestrationSetting{
		Version:  1,
		Vision:   EcommerceOrchestrationRole{Model: EcommerceOrchestrationModel{ChannelModelID: "cm"}, ThinkingLevel: "high"},
		Director: EcommerceOrchestrationRole{Model: EcommerceOrchestrationModel{ChannelModelID: "cm"}, ThinkingLevel: "deep"},
	}
	encoded, err := json.Marshal(setting)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: ecommerceOrchestrationSettingKey, ValueJSON: string(encoded)}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ stage, want string }{
		{"planning", "deep"}, {"product-understanding", "high"}, {"creative-directions", "high"},
	} {
		t.Run(test.stage, func(t *testing.T) {
			req := creationTextRequest()
			req.ProjectID = project.ID
			req.Input["metadata"] = map[string]any{"source": "ecommerce-agent", "stage": test.stage, "ecommerceProjectId": project.ID}
			req.Input["textOptions"] = map[string]any{"stream": false, "thinkingLevel": "off"}
			task, err := svc.CreateTask("user", req)
			if err != nil {
				t.Fatal(err)
			}
			stored, err := svc.repo.TaskForUser("user", task.ID)
			if err != nil {
				t.Fatal(err)
			}
			var input map[string]any
			if err := json.Unmarshal([]byte(stored.InputJSON), &input); err != nil {
				t.Fatal(err)
			}
			options, _ := input["textOptions"].(map[string]any)
			if options["thinkingLevel"] != test.want || options["stream"] != false {
				t.Fatalf("queued stage did not preserve admin intent and stream setting: %#v", options)
			}
		})
	}
}
