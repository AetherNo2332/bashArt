package ecommerceagent

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	catalog "yingce/backend/internal/ecommercecatalog"
)

func TestEcommerceDesignVariationAvoidsTheLastRunOfADirection(t *testing.T) {
	draft := catalog.Draft{ImageType: "detail", Count: 9, Platform: "taobao", CreativeRecommendationID: "rec-" + t.Name(), CreativeDirectionID: "direction-1"}
	first := DesignVariationFor("user", "project", draft, "maternal", "安静治愈", "安静治愈")
	second := DesignVariationFor("user", "project", draft, "maternal", "安静治愈", "安静治愈")
	if len(first.Layouts) != 9 || len(second.Layouts) != 9 {
		t.Fatalf("detail variations need nine layouts: %d %d", len(first.Layouts), len(second.Layouts))
	}
	if first.Signature == second.Signature || first.UIKit == second.UIKit || first.Persona == second.Persona || slices.Equal(first.Layouts, second.Layouts) {
		t.Fatalf("the same direction drew the same design twice:\n%+v\n%+v", first, second)
	}
	other := draft
	other.CreativeDirectionID = "direction-2"
	if recent := ecommerceDesignHistory.recent(ecommerceDesignMemoryKey("user", "project", other)); len(recent) != 0 {
		t.Fatalf("another direction inherited the history: %v", recent)
	}
	draft.ModelEnabled, draft.References = true, []catalog.Reference{{ResourceID: "model", Role: "model"}}
	if withModel := DesignVariationFor("user", "project", draft, "maternal", "", ""); !strings.HasPrefix(withModel.Persona, "用户已上传模特参考图") {
		t.Fatalf("user model reference did not lead the persona: %s", withModel.Persona)
	}
	draft.Instruction = "整套不要人物，只拍商品"
	if quiet := DesignVariationFor("user", "project", draft, "maternal", "", ""); quiet.Persona != "" {
		t.Fatalf("no-people request still cast a persona: %s", quiet.Persona)
	}
}

func TestEcommerceDesignMemoryKeepsRecentRunsOnly(t *testing.T) {
	memory := &ecommerceDesignMemory{runs: map[string][][]string{}}
	for run := 0; run < 5; run++ {
		memory.remember("key", []string{fmt.Sprintf("signature-%d", run)})
	}
	if recent := memory.recent("key"); !slices.Equal(recent, []string{"signature-2", "signature-3", "signature-4"}) {
		t.Fatalf("recent runs = %v", recent)
	}
	for key := 0; key <= ecommerceDesignMemoryKeys; key++ {
		memory.remember(fmt.Sprintf("key-%d", key), []string{"signature"})
	}
	if len(memory.runs) != ecommerceDesignMemoryKeys || len(memory.order) != ecommerceDesignMemoryKeys || memory.recent("key") != nil {
		t.Fatalf("memory grew past its bound: %d keys", len(memory.runs))
	}
}

func TestEcommercePeopleAllowedFollowsTypeAndRequest(t *testing.T) {
	for _, tc := range []struct {
		draft catalog.Draft
		want  bool
	}{
		{catalog.Draft{ImageType: "detail"}, true},
		{catalog.Draft{ImageType: "white"}, false},
		{catalog.Draft{ImageType: "sku"}, false},
		{catalog.Draft{ImageType: "package"}, false},
		{catalog.Draft{ImageType: "detail", Instruction: "整套不要人物，只拍商品"}, false},
		{catalog.Draft{ImageType: "main", Instruction: "No people, product only"}, false},
		{catalog.Draft{ImageType: "set", StylePrompt: "无模特的极简棚拍"}, false},
		{catalog.Draft{ImageType: "scene", TypeOptions: map[string]string{"people": "不出现人物"}}, false},
		{catalog.Draft{ImageType: "detail", Instruction: "适合送给别人。"}, true},
		{catalog.Draft{ImageType: "detail", Instruction: "不要人工合成感"}, true},
	} {
		if got := PeopleAllowed(tc.draft); got != tc.want {
			t.Errorf("%+v: people allowed = %v, want %v", tc.draft, got, tc.want)
		}
	}
}

func TestEcommerceDesignVariationAvoidsRepeatsAcrossProjectsOfOneProduct(t *testing.T) {
	product := catalog.Reference{ResourceID: "bottle-" + t.Name(), Role: "primary"}
	var previous DesignVariation
	seen := map[string]int{}
	for run := 0; run < 6; run++ {
		// Every run is a new project with its own recommendation, so only the
		// product memory links them.
		draft := catalog.Draft{ProductName: "婴儿奶瓶", ImageType: "set", Count: 7, Platform: "taobao", References: []catalog.Reference{product},
			CreativeRecommendationID: fmt.Sprintf("rec-%s-%d", t.Name(), run), CreativeDirectionID: "direction-1"}
		v := DesignVariationFor("user", fmt.Sprintf("project-%s-%d", t.Name(), run), draft, "maternal", "安静治愈 晨光窗边的亚麻与原木托盘", "安静治愈")
		if len(v.Layouts) != 7 || v.UIKit == "" || v.Persona == "" {
			t.Fatalf("run %d drew an incomplete set: %+v", run+1, v)
		}
		layouts := strings.Join(v.Layouts, "\n")
		if first, ok := seen[layouts]; ok {
			t.Fatalf("run %d repeated the layout list of run %d:\n%s", run+1, first+1, layouts)
		}
		seen[layouts] = run
		if run > 0 && (v.UIKit == previous.UIKit || v.Persona == previous.Persona) {
			t.Fatalf("run %d kept the UI kit or persona of run %d:\n%s | %s\n%s | %s", run+1, run, previous.UIKit, previous.Persona, v.UIKit, v.Persona)
		}
		previous = v
	}
}

func TestEcommerceDesignProductMemoryKeyNamesProductTypeAndStyle(t *testing.T) {
	draft := catalog.Draft{ProductName: " 婴儿 奶瓶 ", ImageType: "set", Count: 2, TypeOptions: map[string]string{"distribution": "主图 1 张、副图 1 张"}}
	if key := ecommerceDesignProductMemoryKey("user", draft, "安静治愈·晨光母婴"); key != "user|product|name:婴儿奶瓶|main-secondary|preset:quiet-healing" {
		t.Fatalf("product-name key = %s", key)
	}
	draft.References = []catalog.Reference{{ResourceID: "style-ref", Role: "style"}, {ResourceID: "bottle", Role: "primary"}}
	if key := ecommerceDesignProductMemoryKey("user", draft, "安静治愈"); key != "user|product|ref:bottle|main-secondary|preset:quiet-healing" {
		t.Fatalf("product-reference key = %s", key)
	}
	if key := ecommerceDesignProductMemoryKey("user", draft, "我的 风格！"); !strings.HasSuffix(key, "|我的风格") {
		t.Fatalf("custom style key = %s", key)
	}
	if key := ecommerceDesignProductMemoryKey("user", catalog.Draft{ImageType: "detail"}, "安静治愈"); key != "" {
		t.Fatalf("an unknown product got a key: %s", key)
	}
	strategy := map[string]any{"direction": map[string]any{"label": "温情陪伴"}, "userStyle": map[string]any{"name": "奶油晨光"}}
	if label := DirectionLabel(strategy, draft); label != "奶油晨光" {
		t.Fatalf("user style label = %s", label)
	}
	delete(strategy, "userStyle")
	if label := DirectionLabel(strategy, draft); label != "温情陪伴" {
		t.Fatalf("direction label = %s", label)
	}
	if label := DirectionLabel(nil, catalog.Draft{Style: "healing"}); label != "healing" {
		t.Fatalf("draft style label = %s", label)
	}
}

func TestDraftMultiVariantNeedsRealVariants(t *testing.T) {
	for _, tc := range []struct {
		draft catalog.Draft
		want  bool
	}{
		{catalog.Draft{}, false},
		{catalog.Draft{Colors: "奶白色"}, false},
		{catalog.Draft{Skus: []catalog.Sku{{ID: "a"}}}, false},
		{catalog.Draft{Instruction: "不要组合，不要多色，只拍这一只奶瓶"}, false},
		{catalog.Draft{Skus: []catalog.Sku{{ID: "a"}, {ID: "b"}}}, true},
		{catalog.Draft{Colors: "奶白色、樱花粉"}, true},
		{catalog.Draft{Colors: "black / white"}, true},
		{catalog.Draft{Colors: "多色可选"}, true},
		{catalog.Draft{Instruction: "做一张套装组合图"}, true},
		{catalog.Draft{Instruction: "三件装一起展示"}, true},
		{catalog.Draft{Instruction: "Show the bundle of two bottles"}, true},
	} {
		if got := DraftMultiVariant(tc.draft); got != tc.want {
			t.Errorf("%+v: multi variant = %v, want %v", tc.draft, got, tc.want)
		}
	}
}

func TestEcommerceDesignMemoryKeepsMoreLayoutListsThanRuns(t *testing.T) {
	memory := &ecommerceDesignMemory{runs: map[string][][]string{}}
	for run := 0; run < 10; run++ {
		memory.remember("key", []string{fmt.Sprintf("signature-%d", run)}, fmt.Sprintf("layouts:%d", run))
	}
	recent := memory.recent("key")
	if !slices.Contains(recent, "signature-9") || slices.Contains(recent, "signature-6") {
		t.Fatalf("entry memory is not the last %d runs: %v", ecommerceDesignMemoryRuns, recent)
	}
	if !slices.Contains(recent, "layouts:2") || slices.Contains(recent, "layouts:1") || !slices.Contains(recent, "layouts:9") {
		t.Fatalf("layout memory is not the last %d runs: %v", ecommerceDesignLayoutRuns, recent)
	}
	for key := 0; key <= ecommerceDesignMemoryKeys; key++ {
		memory.remember(fmt.Sprintf("key-%d", key), []string{"signature"}, "layouts")
	}
	if len(memory.layouts) != ecommerceDesignMemoryKeys || memory.recent("key") != nil {
		t.Fatalf("layout memory grew past its bound: %d keys", len(memory.layouts))
	}
}
