package bootstrap

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"yingce/backend/internal/ecommerceagent"
)

func TestEcommerceDirectionsContentTypeAndPlatformAliases(t *testing.T) {
	pair := legacyFixtureEcommerceDraft{ImageType: "set", Count: 2, Platform: "taobao", TypeOptions: map[string]string{"distribution": "主图 1 张、副图 1 张"}}
	if got := ecommerceagent.DirectionsContentType(pair); got != "main-secondary" {
		t.Fatalf("主副图 content type = %s", got)
	}
	if request := ecommerceFastDirectionsRequest(pair); !strings.Contains(request, "内容类型：主副图组合") {
		t.Fatalf("主副图 directions request = %s", request)
	}
	pair.Count = 8
	if got := ecommerceagent.DirectionsContentType(pair); got != "set" {
		t.Fatalf("product set content type = %s", got)
	}
	for _, alias := range []string{"pdd", "pinduoduo", "拼多多"} {
		if p := ecommerceWorkbenchPlatform(legacyFixtureEcommerceDraft{Platform: alias}); p.Label != "拼多多" || p.ForbidTextOnMain || !strings.Contains(strings.Join(p.Rules, "\n"), "待核实") {
			t.Fatalf("%s lost the scoped, unverified 拼多多 profile: %+v", alias, p)
		}
	}
	if p := ecommerceWorkbenchPlatform(legacyFixtureEcommerceDraft{Platform: "tmall"}); p.Label != "天猫" {
		t.Fatalf("tmall lost its independent platform profile: %+v", p)
	}
}

func TestEcommercePlanningBatchPromptSharesTheDrawnOutline(t *testing.T) {
	variation := ecommerceagent.PickDesignVariation(nil, ecommerceagent.VariationInput{ImageType: "detail", Platform: "taobao", Category: "tech", Count: 9, PeopleAllowed: true})
	raw, _ := json.Marshal(map[string]any{"ecommerceDesignVariation": variation})
	var metadata map[string]any
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatal(err)
	}
	outline := ecommerceagent.DetailOutline(metadata, 9)
	if !slices.Equal(outline, variation.Layouts) {
		t.Fatalf("batches did not use the drawn outline: %q", outline)
	}
	if fallback := ecommerceagent.DetailOutline(metadata, 12); !slices.Equal(fallback, ecommerceagent.PlanningOutline(12)) {
		t.Fatal("an outline for another page count was used")
	}
	if fallback := ecommerceagent.DetailOutline(map[string]any{}, 9); !slices.Equal(fallback, ecommerceagent.PlanningOutline(9)) {
		t.Fatal("a task without a variation lost the fixed outline")
	}
	prompt := ecommerceagent.PlanningBatchPrompt("base prompt", outline, [2]int{4, 6})
	for i, page := range outline {
		if !strings.Contains(prompt, fmt.Sprintf("%d. %s", i+1, page)) {
			t.Fatalf("batch prompt lacks page %d", i+1)
		}
	}
	if !strings.HasPrefix(prompt, "base prompt") || !strings.Contains(prompt, "整套共 9 张") || !strings.Contains(prompt, "本次只输出第 4–6 张") || strings.Count(prompt, "（本次撰写）") != 3 {
		t.Fatalf("batch prompt = %s", prompt)
	}
}

func TestEcommercePlanningAppendsADifferentDesignVariationEachRun(t *testing.T) {
	svc, db, _, _ := ecommerceCreationTestService(t)
	t.Setenv("AI_MODE", "mock")
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	draft := legacyFixtureEcommerceDraft{ProductName: "蓝牙耳机", Category: "数码", Instruction: "生成详情页", ImageType: "detail", Count: 9, Platform: "taobao", Ratio: "3:4"}
	raw, _ := json.Marshal(draft)
	if err := db.Model(project).Update("draft_json", string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	response, err := svc.RecommendEcommerceCreativeDirectionsContext(t.Context(), "user", EcommerceCreativeDirectionsRequest{ProjectID: project.ID, ProductName: "蓝牙耳机", Category: "数码", Platform: "taobao", Count: 9, ImageType: "detail"})
	if err != nil {
		t.Fatal(err)
	}
	selection, err := svc.SelectEcommerceCreativeDirection("user", response.RecommendationID, response.Directions[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	draft.CreativeRecommendationID, draft.CreativeDirectionID = response.RecommendationID, selection.DirectionID
	raw, _ = json.Marshal(draft)
	if err := db.Model(project).Update("draft_json", string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	signatures := map[string]bool{}
	for run := 0; run < 2; run++ {
		input := map[string]any{"mode": "text", "metadata": map[string]any{"source": "ecommerce-agent", "stage": "planning", "ecommerceProjectId": project.ID}}
		prompt, err := svc.prepareEcommerceWorkbenchTask("user", input, "最终返回工作台JSON")
		if err != nil {
			t.Fatal(err)
		}
		variation, ok := input["metadata"].(map[string]any)["ecommerceDesignVariation"].(ecommerceagent.DesignVariation)
		if !ok || len(variation.Layouts) != 9 {
			t.Fatalf("planning task lacks a nine-page variation: %+v", input["metadata"])
		}
		block := variation.PromptBlock("detail")
		if !strings.Contains(prompt, block) || strings.LastIndex(prompt, "【按商品选择叙事") < strings.Index(prompt, block) {
			t.Fatal("product-specific planning must constrain the sampled layout kit")
		}
		if !strings.Contains(prompt, "不规定九屏人物数量") || !strings.Contains(prompt, "不强制参数表") || !strings.Contains(prompt, "已选 visualSystem 的字体家族") {
			t.Fatal("planning lost product-specific casting, closing layout or confirmed typography")
		}
		signatures[variation.Signature] = true
	}
	if len(signatures) != 2 {
		t.Fatal("planning the same direction twice drew the same design")
	}
}

// A new project of the same product and style starts from that product's
// recent runs: six consecutive sets never repeat one exact layout list, and
// the UI kit and persona change from one set to the next.
