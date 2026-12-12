package bootstrap

import (
	"encoding/json"
	"errors"
	"testing"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/model"
)

func TestCloudAgentNodeModelHostMissingContextErrorChain(t *testing.T) {
	models := newCloudAgentNodeModels(nil, nil, "user")
	_, err := models.Resolve("selection-token", "video")
	var field *canvasruntime.FieldArgumentError
	var argument *canvasruntime.ArgumentError
	var app *AppError
	if !errors.As(err, &field) || !errors.As(err, &argument) || !errors.As(err, &app) {
		t.Fatalf("missing-context error chain changed: %v", err)
	}
	if field.Field != "model" || field.Issue != "model_query_required" || app.Status != 400 {
		t.Fatalf("missing-context error metadata changed: %#v %#v", field, app)
	}
}

func TestCloudAgentNodeProjectionHostRejectsMalformedJSON(t *testing.T) {
	host := newCloudAgentNodeProjectionHost(nil, "user")
	for _, raw := range []string{"", "null", "[]", "{", "{} {}"} {
		if _, err := host.VideoAspectRatioWrite(json.RawMessage(raw), 32, 18); err == nil {
			t.Errorf("invalid video node accepted for write: %q", raw)
		}
		if _, _, err := host.VideoAspectRatioRead(json.RawMessage(raw), "32:18"); err == nil {
			t.Errorf("invalid video node accepted for read: %q", raw)
		}
		if _, err := host.ResolveImageParameterValues(json.RawMessage(`[]`), json.RawMessage(raw)); err == nil {
			t.Errorf("invalid image values accepted: %q", raw)
		}
	}
	for _, schema := range []string{"", "null", "{}", "["} {
		if _, err := host.ResolveImageParameterValues(json.RawMessage(schema), json.RawMessage(`{}`)); err == nil {
			t.Errorf("invalid image schema accepted: %q", schema)
		}
	}
}

func TestCloudAgentNodeProjectionHostRawPreservesParameterValidation(t *testing.T) {
	host := newCloudAgentNodeProjectionHost(nil, "user")
	schema := json.RawMessage(`[{"name":"transparentBackground","label":"透明背景","type":"boolean"}]`)
	raw, err := host.ResolveImageParameterValues(schema, json.RawMessage(`{"transparentBackground":true}`))
	if err != nil {
		t.Fatal(err)
	}
	var resolved map[string]any
	if err := json.Unmarshal(raw, &resolved); err != nil || resolved["transparentBackground"] != true {
		t.Fatalf("parameter value changed across serialization: %s %v", raw, err)
	}
	for _, input := range []string{`{"transparentBackground":"invalid"}`, `{"hidden":true}`} {
		if _, err := host.ResolveImageParameterValues(schema, json.RawMessage(input)); err == nil {
			t.Fatalf("invalid parameter bypassed validation: %s", input)
		} else {
			var problem *ModelError
			if !errors.As(err, &problem) || problem.ErrorCode != ErrCodeModelCapabilityNotSupported || problem.Details["issue"] != "unsupported_value" {
				t.Fatalf("parameter error chain lost: %v", err)
			}
		}
	}
}

func TestCloudAgentNodeModelNarrowHostRetainsAdmission(t *testing.T) {
	s, db, _ := agentMediaFixture(t)
	token, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: "video-cm"})
	if err != nil {
		t.Fatal(err)
	}
	models := newCloudAgentNodeModels(s, s.repo, "user")
	record, err := models.Resolve(token, "video")
	if err != nil || record == nil || record.ID != "video-cm" || record.ChannelID != "channel" || record.ModelKey != "seedance-test" {
		t.Fatalf("narrow model identity changed: %#v %v", record, err)
	}
	host := newCloudAgentNodeProjectionHost(s.repo, "user", s)
	raw, err := host.ResolveCapability(canvasruntime.NodeModelSelection{Kind: "channel", ChannelID: "channel", ModelKey: "seedance-test"}, "video")
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Known bool
		Mode  string
		Spec  CapabilitySpec
	}
	if err := json.Unmarshal(raw, &document); err != nil || !document.Known || document.Mode != "video" || document.Spec.Capability != "video" {
		t.Fatalf("authorized capability changed across serialization: %s %v", raw, err)
	}
	if _, err := models.Resolve(token, "image"); err == nil {
		t.Fatal("narrow model host bypassed mode admission")
	} else {
		var field *canvasruntime.FieldArgumentError
		if !errors.As(err, &field) || field.Field != "model" || field.Issue != "capability_mismatch" {
			t.Fatalf("mode error metadata changed: %v", err)
		}
	}
	if _, err := newCloudAgentNodeModels(s, s.repo, "other-user").Resolve(token, "video"); err == nil {
		t.Fatal("narrow model host accepted a foreign selection token")
	} else {
		var field *canvasruntime.FieldArgumentError
		var argument *canvasruntime.ArgumentError
		if !errors.As(err, &field) || !errors.As(err, &argument) || field.Field != "model" || field.Issue != "invalid_value" {
			t.Fatalf("foreign selection error chain changed: %v", err)
		}
	}
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := models.Resolve(token, "video"); err == nil {
		t.Fatal("narrow model host accepted a disabled model")
	} else {
		var field *canvasruntime.FieldArgumentError
		if !errors.As(err, &field) || field.Issue != "model_query_required" {
			t.Fatalf("disabled-model error metadata changed: %v", err)
		}
	}
	if _, err := host.ResolveCapability(canvasruntime.NodeModelSelection{Kind: "channel", ChannelID: "channel", ModelKey: "seedance-test"}, "video"); err == nil {
		t.Fatal("serialized capability bypassed disabled-model admission")
	}
}

func TestCloudAgentNodeProjectionHostUnknownVideoRules(t *testing.T) {
	node := map[string]any{"type": "video"}
	projection := newCanvasNodeFieldProjection(nil, "user")
	got, err := projection.AspectRatioWrite(node, "32:18")
	if err != nil || got != "32:18" {
		t.Fatalf("unknown video model ratio changed: %q %v", got, err)
	}
	if _, ok := projection.AspectRatioRead(node); ok {
		t.Fatal("unset video ratio acquired a readable value")
	}
	node["metadata"] = map[string]any{"size": got}
	if value, ok := projection.AspectRatioRead(node); ok || value != "" {
		t.Fatalf("unknown video model exposed an unverified ratio: %q %v", value, ok)
	}
	node["metadata"] = map[string]any{
		"generationSettings": map[string]any{
			"mode":           "video",
			"modelSelection": map[string]any{"kind": "channel", "channelId": "c", "modelKey": "m"},
		},
	}
	if _, err := projection.AspectRatioWrite(node, "16:9"); err == nil || err.Error() != "模型能力解析服务不可用" {
		t.Fatalf("missing service error changed: %v", err)
	}
}

func TestCloudAgentNodeDeclaredVideoRatioReduction(t *testing.T) {
	// Unlike unknown-model writes, declared video candidates have semantic W:H values.
	capability := canvasVideoCapabilityFromSpec(CapabilitySpec{
		Options: map[string]OptionConstraint{
			"size": {Values: []any{"1280x720", "32:18"}},
		},
	}, nil, nil)
	if len(capability.Ratios) != 1 || capability.Ratios[0] != "16:9" {
		t.Fatalf("declared video ratios changed: %#v", capability.Ratios)
	}
	if got, ok := acceptedSemanticRatio(capability.Ratios, 32, 18); !ok || got != "16:9" {
		t.Fatalf("declared video ratio no longer canonicalizes: %q %v", got, ok)
	}
}
