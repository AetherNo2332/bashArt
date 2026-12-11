package bootstrap

import (
	"strings"
	"testing"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

func TestCloudAgentContextBudgetUsesChannelModelCapability(t *testing.T) {

	s, db, _, _ := creationTestService(t)

	capability := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "text-test")

	capability.Text.ContextWindowTokens = 1_000_000

	capability.Text.MaxOutputTokens = 64_000

	if err := db.Model(&model.ChannelModel{}).Where("id = ?", "cm").Update("capability_config_json", mustEncodeModelCapabilityConfig(t, capability)).Error; err != nil {

		t.Fatal(err)

	}

	budget := s.cloudAgentContextBudgetForRequest(CloudAgentRequest{ChannelID: "channel", ChannelModelKey: "text-test"})

	if budget.Source != "channel-model" || budget.ContextWindowTokens != 1_000_000 || budget.MaxOutputTokens != cloudAgentStepMaxOutputTokens || budget.ReservedOutputTokens != cloudAgentStepMaxOutputTokens {

		t.Fatalf("channel capability budget = %#v", budget)

	}

	if budget.InputBudgetTokens <= 900_000 {

		t.Fatalf("channel capability did not expose the large window: %#v", budget)

	}

}

func TestCloudAgentContextBudgetUsesLogicalRouteSafeIntersection(t *testing.T) {

	capability := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "text-test")

	first := *capability.Text

	first.ContextWindowTokens = 1_000_000

	first.MaxOutputTokens = 64_000

	second := first

	second.ContextWindowTokens = 512_000

	second.MaxOutputTokens = 32_000

	s, db, _, _ := creationTestService(t)

	seedModelRouteFixture(t, s, db, map[string]cachedLogicalModel{

		"logical-text": {

			Routes: []cachedLogicalRoute{

				{CapabilitySpec: CapabilitySpec{Capability: "text"}, ChannelModel: model.ChannelModel{Capability: "text", CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, &generation.ModelCapabilityConfig{Version: 1, Text: &first})}},

				{CapabilitySpec: CapabilitySpec{Capability: "text"}, ChannelModel: model.ChannelModel{Capability: "text", CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, &generation.ModelCapabilityConfig{Version: 1, Text: &second})}},
			},
		},
	})

	budget := s.cloudAgentContextBudgetForRequest(CloudAgentRequest{LogicalModelID: "logical-text"})

	if budget.Source != "logical-route-intersection" || budget.ContextWindowTokens != 512_000 || budget.MaxOutputTokens != cloudAgentStepMaxOutputTokens {

		t.Fatalf("logical route intersection = %#v", budget)

	}

}

func TestFitCloudAgentModelContextUsesTokenBudget(t *testing.T) {

	request := canonicalAgentRequest{Messages: []map[string]any{{"role": "user", "content": strings.Repeat("中文", 5000)}}}

	if err := fitCloudAgentModelContext(&request, 1_000); err == nil {

		t.Fatal("expected token budget error")

	}

	if err := fitCloudAgentModelContext(&request, 20_000); err != nil {

		t.Fatalf("large token budget should pass: %v", err)

	}

}
