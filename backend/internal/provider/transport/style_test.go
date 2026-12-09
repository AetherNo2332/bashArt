package transport

import (
	"strings"
	"testing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/prompts"
)

func TestResolveGenerationStyleExecutionUsesValidatedPromptAssets(t *testing.T) {
	enabled := true
	profile := prompts.StyleProfileDocument{
		Prompt:          "base style",
		ExecutionPolicy: "compatible-fallback",
		Assets: []prompts.StyleProfileAsset{
			{ID: "prompt-1", Kind: "prompt", Title: "色彩约束", Provider: "builtin", Enabled: &enabled, Status: "validated", PromptFragment: "muted palette", TriggerWords: []string{"soft light"}},
			{ID: "lora-1", Kind: "lora", Title: "东方角色 LoRA", Provider: "liblib", Enabled: &enabled, Status: "validated", SourceID: "model-1"},
		},
	}
	prompt, status, warnings := resolveGenerationStyleExecution(profile, "image-model", "openai-image")
	if prompt != "base style\nmuted palette\nsoft light" {
		t.Fatalf("resolveGenerationStyleExecution() prompt = %q", prompt)
	}
	if status != "degraded" || len(warnings) != 1 || !strings.Contains(warnings[0], "LoRA") {
		t.Fatalf("resolveGenerationStyleExecution() status = %q, warnings = %#v", status, warnings)
	}
}
func TestResolveGenerationStyleExecutionStrictPolicyBlocksUnsupportedAsset(t *testing.T) {
	profile := prompts.StyleProfileDocument{
		Prompt:          "base style",
		ExecutionPolicy: "strict-assets",
		Assets:          []prompts.StyleProfileAsset{{ID: "reference-1", Kind: "reference", Title: "项目参考图", Provider: "project", Status: "validated", ReferenceResourceIDs: []string{"resource-1"}}},
	}
	_, status, warnings := resolveGenerationStyleExecution(profile, "image-model", "openai-image")
	if status != "blocked" || len(warnings) != 1 {
		t.Fatalf("resolveGenerationStyleExecution() status = %q, warnings = %#v", status, warnings)
	}
}
func TestResolveGenerationStyleExecutionSkipsPromptAssetForOtherModel(t *testing.T) {
	profile := prompts.StyleProfileDocument{
		Prompt:          "base style",
		ExecutionPolicy: "compatible-fallback",
		Assets: []prompts.StyleProfileAsset{{
			ID: "template-1", Kind: "template", Title: "专用模板", Provider: "workflow", Status: "validated",
			BaseModels: []string{"supported-model"}, PromptFragment: "must not be injected",
		}},
	}
	prompt, status, warnings := resolveGenerationStyleExecution(profile, "other-model", "openai-image")
	if prompt != "base style" || status != "degraded" || len(warnings) != 1 {
		t.Fatalf("resolveGenerationStyleExecution() prompt = %q, status = %q, warnings = %#v", prompt, status, warnings)
	}
}
func TestApplyGenerationStyleProfileRebuildsStaleClientPlanForResolvedModel(t *testing.T) {
	enabled := true
	profile := prompts.StyleProfileDocument{
		SchemaVersion:   1,
		PresetID:        "style-1",
		Title:           "项目画风",
		Prompt:          "base style",
		ExecutionPolicy: "compatible-fallback",
		Source:          "user",
		Revision:        1,
		Assets: []prompts.StyleProfileAsset{{
			ID: "template-1", Kind: "template", Title: "旧模型模板", Provider: "workflow", Enabled: &enabled, Status: "validated",
			BaseModels: []string{"client-model"}, PromptFragment: "client-only fragment",
		}},
	}
	clientPrompt, clientStatus, _ := resolveGenerationStyleExecution(profile, "client-model", "openai-image")
	input := generation.Input{
		Mode:   "image",
		Prompt: "portrait\n\n【项目画风执行规范】\n" + clientPrompt,
		Config: generation.Config{Model: "resolved-model", InterfaceType: "openai-image"},
		Metadata: map[string]interface{}{
			"styleProfileJson": prompts.MustStyleProfileJSON(profile),
			"styleExecutionPlan": styleExecutionPlanDocument{
				SchemaVersion: 1, ProfilePresetID: profile.PresetID, ProfileRevision: profile.Revision, Mode: "image",
				Model: "client-model", InterfaceType: "openai-image", Status: clientStatus, Prompt: clientPrompt,
			},
		},
	}

	if err := (&StyleApplication{Store: emptyStyleTestStore{}}).Apply("user-1", "", &input); err != nil {
		t.Fatalf("applyGenerationStyleProfile() error = %v", err)
	}
	if input.Prompt != "portrait\n\n【项目画风执行规范】\nbase style" {
		t.Fatalf("applyGenerationStyleProfile() prompt = %q", input.Prompt)
	}
}
func TestEquivalentStyleProfileJSONIgnoresObjectKeyOrder(t *testing.T) {
	equal, err := equivalentStyleProfileJSON(`{"schemaVersion":1,"presetId":"style-1","assets":[]}`, `{"assets":[],"presetId":"style-1","schemaVersion":1}`)
	if err != nil || !equal {
		t.Fatalf("equivalentStyleProfileJSON() equal = %v, err = %v", equal, err)
	}
}

type emptyStyleTestStore struct{}

func (emptyStyleTestStore) TaskProjectStyleProfile(string, string) (string, string, bool, error) {
	return "", "", false, nil
}
