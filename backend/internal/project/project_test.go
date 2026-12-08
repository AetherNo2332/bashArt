package project

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestWorkflowStepStateMachine(t *testing.T) {
	for _, status := range []model.WorkflowStepStatus{
		model.WorkflowStepStatusPending, model.WorkflowStepStatusReady, model.WorkflowStepStatusRunning,
		model.WorkflowStepStatusReview, model.WorkflowStepStatusCompleted, model.WorkflowStepStatusFailed,
		model.WorkflowStepStatusSkipped,
	} {
		if !ValidWorkflowStepStatus(status) {
			t.Fatalf("status %q should be valid", status)
		}
		if !CanTransitionWorkflowStep(status, status) {
			t.Fatalf("status %q should replay onto itself", status)
		}
	}
	if ValidWorkflowStepStatus("archived") {
		t.Fatal("unknown step status should be rejected")
	}
	if CanTransitionWorkflowStep(model.WorkflowStepStatusPending, model.WorkflowStepStatusCompleted) {
		t.Fatal("pending must not jump straight to completed")
	}
	if !CanTransitionWorkflowStep(model.WorkflowStepStatusRunning, model.WorkflowStepStatusReview) {
		t.Fatal("running should allow review")
	}
	if !CanTransitionWorkflowStep(model.WorkflowStepStatusFailed, model.WorkflowStepStatusRunning) {
		t.Fatal("failed should allow restart")
	}
	if WorkflowArtifactType("story") != "" || WorkflowArtifactType(" previz ") != "action_board" {
		t.Fatal("artifact type mapping changed")
	}
	if len(BuiltinShortDramaSteps) != 6 || BuiltinShortDramaSteps[0].Key != "story" {
		t.Fatalf("builtin steps = %+v", BuiltinShortDramaSteps)
	}
}

func TestShotRules(t *testing.T) {
	for _, status := range []string{"draft", "ready", "running", "review", "completed", "failed"} {
		if !ValidShotStatus(status) {
			t.Fatalf("shot status %q should be valid", status)
		}
	}
	if ValidShotStatus("archived") {
		t.Fatal("unknown shot status should be rejected")
	}
	if !ValidShotAssetRole("start_frame") || ValidShotAssetRole("cover") {
		t.Fatal("shot asset role mapping changed")
	}
}

func TestAssignableAssetCategoryKeepsArkServerOnly(t *testing.T) {
	if err := AssignableAssetCategory(model.AssetCategoryCharacter, model.AssetCategoryCharacter); err != nil {
		t.Fatal(err)
	}
	if err := AssignableAssetCategory(model.AssetCategoryArk, model.AssetCategoryCharacter); err == nil {
		t.Fatal("manual ark category should be rejected")
	}
	if err := AssignableAssetCategory(model.AssetCategoryArk, model.AssetCategoryArk); err != nil {
		t.Fatalf("existing ark category should stay valid: %v", err)
	}
	if err := AssignableAssetCategory("unknown", model.AssetCategoryCharacter); err == nil {
		t.Fatal("unknown category should be rejected")
	}
}

func TestAssetFolderTreeRules(t *testing.T) {
	folders := []model.ProjectAssetFolder{
		{ID: "root", ParentID: "", Name: "Root", Position: 0},
		{ID: "child", ParentID: "root", Name: "Child", Position: 0},
		{ID: "leaf", ParentID: "child", Name: "Leaf", Position: 0},
	}
	if err := ValidateAssetFolderParent(folders, "root", "leaf"); err == nil {
		t.Fatal("moving a folder into its descendant should fail")
	}
	if err := ValidateAssetFolderParent(folders, "", "child"); err != nil {
		t.Fatalf("moving a folder under an unrelated parent should pass: %v", err)
	}
	if AssetFolderSubtreeHeight(folders, "root") != 3 || AssetFolderSubtreeHeight(folders, "") != 1 {
		t.Fatal("subtree height changed")
	}
	if !AssetFolderNameExists(folders, "root", "child", "") || AssetFolderNameExists(folders, "root", "child", "child") {
		t.Fatal("sibling name uniqueness changed")
	}
	if AssetFolderNameKey(" Child ") != "child" {
		t.Fatal("name key must trim and lower-case")
	}
	if NextAssetFolderPosition(folders, "root") != 1 || NextAssetFolderPosition(folders, "empty") != 0 {
		t.Fatal("next folder position changed")
	}
	if style, err := ValidateAssetFolderStyle(""); err != nil || style != "glass" {
		t.Fatalf("default style = %q, %v", style, err)
	}
	if _, err := ValidateAssetFolderName(strings.Repeat("名", 61)); err == nil {
		t.Fatal("over-long folder name should fail")
	}
}

func TestCharacterPayloadAndPreview(t *testing.T) {
	definition, err := NormalizedCharacterDefinition(map[string]any{"hair": "black"})
	if err != nil {
		t.Fatal(err)
	}
	if string(definition) != `{"hair":"black"}` {
		t.Fatalf("definition = %s", definition)
	}
	if empty, err := NormalizedCharacterDefinition(nil); err != nil || string(empty) != "{}" {
		t.Fatalf("empty definition = %s, %v", empty, err)
	}
	now := time.Unix(1_700_000_000, 0)
	payload, err := CharacterAssetPayload("asset", "version", "Hero", definition, now, now)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["category"] != string(model.AssetCategoryCharacter) || decoded["primaryVersionId"] != "version" {
		t.Fatalf("payload = %v", decoded)
	}
	if !ValidCharacterRepresentationRole("turnaround_sheet") || ValidCharacterRepresentationRole("cover") {
		t.Fatal("representation role mapping changed")
	}

	preview := strings.Repeat("长", 300)
	storageKey, text, source, duration := AssetPreview(`{"data":{"storageKey":" key ","content":"` + preview + `","source":" upload ","durationMs":12}}`)
	if storageKey != "key" || source != "upload" || duration != 12 || len([]rune(text)) != 241 {
		t.Fatalf("preview = %q %q %d %q", storageKey, source, duration, text)
	}
	if storageKey, text, source, duration := AssetPreview("not-json"); storageKey != "" || text != "" || source != "" || duration != 0 {
		t.Fatal("invalid payload should produce an empty preview")
	}
}

func TestNormalizeDefaultModel(t *testing.T) {
	if value, err := NormalizeDefaultModel(" model-a "); err != nil || value != "model-a" {
		t.Fatalf("model = %q, %v", value, err)
	}
	if _, err := NormalizeDefaultModel(strings.Repeat("x", 501)); err == nil {
		t.Fatal("over-long model reference should fail")
	}
}
