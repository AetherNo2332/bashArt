package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

// 单意图查询只暴露选择句柄、公开线路、有效规格与报价；渠道键、供应商键和原始能力树
// 都不进入模型可见结果。
func TestCloudAgentModelQueryContract(t *testing.T) {
	s, _, _ := agentMediaFixture(t)
	result, err := s.cloudAgentModelQuery("user", ModelRequestIntent{Capability: "video"}, map[string]any{}, cloudAgentModelQueryOptions{View: cloudAgentModelViewCandidates, Limit: cloudAgentModelQueryDefaultLimit})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "ok" || len(result.Models) == 0 {
		t.Fatalf("no candidates: %+v", result)
	}
	encoded, _ := json.Marshal(result)
	for _, forbidden := range []string{`"logicalModelId"`, `"channelId"`, `"channelModelKey"`, `"modelKey"`, `"providerModelKey"`, `"priceTiers"`, `"options"`, `"selection":`} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("public result leaked %s: %s", forbidden, encoded)
		}
	}
	candidate := result.Models[0]
	if candidate.SelectionID == "" || candidate.DisplayName == "" || candidate.Quote == nil || candidate.Quote.Status != "available" {
		t.Fatalf("incomplete candidate: %+v", candidate)
	}
	if candidate.RouteLabel != "未命名线路" {
		t.Fatalf("route label must stay neutral without an explicit label: %q", candidate.RouteLabel)
	}
	for key := range candidate.EffectiveSpecs {
		switch key {
		case "size", "quality", "durationSeconds", "videoGenerateAudio", "imageResolution", "imageParameters":
		default:
			t.Fatalf("unexpected public spec key %q", key)
		}
	}
	selection, err := s.resolveCloudAgentSelectionID("user", candidate.SelectionID)
	if err != nil || selection.ChannelModelKey != "seedance-test" {
		t.Fatalf("selection does not resolve to the quoted record: %+v %v", selection, err)
	}
}

// 缺价格档的模型进入淘汰集合，不能伪装成"没有模型"；未授权记录不进入淘汰项。
func TestCloudAgentModelQueryExcludedAndNoMatch(t *testing.T) {
	s, db, _ := agentMediaFixture(t)
	var template model.ChannelModel
	if err := db.First(&template, "id = ?", "video-cm").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModel{ID: "no-tier", ChannelID: "channel", ModelKey: "no-tier", DisplayName: "无价格档", Capability: "video", Protocol: model.ChannelInterfaceVolcengineArkVideo, CapabilityConfigJSON: template.CapabilityConfigJSON, BillingMode: "", PriceConfigured: false, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	result, err := s.cloudAgentModelQuery("user", ModelRequestIntent{Capability: "video"}, map[string]any{}, cloudAgentModelQueryOptions{View: cloudAgentModelViewExcluded, Limit: cloudAgentModelQueryDefaultLimit})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Models) != 0 || len(result.ExcludedModels) == 0 {
		t.Fatalf("excluded view shape: %+v", result)
	}
	foundPriceTier := false
	for _, summary := range result.ExcludedSummary {
		if summary.Kind == "pricing_tier" && summary.Count > 0 {
			foundPriceTier = true
		}
	}
	if !foundPriceTier {
		t.Fatalf("missing pricing_tier summary: %+v", result.ExcludedSummary)
	}
	for _, item := range result.ExcludedModels {
		if item.DisplayName == "" || item.RouteLabel == "" || len(item.Reasons) == 0 {
			t.Fatalf("excluded item without public identity/reason: %+v", item)
		}
	}
	noMatch, err := s.cloudAgentModelQuery("user", ModelRequestIntent{Capability: "audio"}, map[string]any{}, cloudAgentModelQueryOptions{View: cloudAgentModelViewCandidates, Limit: cloudAgentModelQueryDefaultLimit})
	if err != nil {
		t.Fatal(err)
	}
	if noMatch.Status != "no_match" || len(noMatch.Models) != 0 || noMatch.ResolvedIntent.Mode != "audio" {
		t.Fatalf("audio no-match contract: %+v", noMatch)
	}
}

// 只读规划能看到纯查询，但不能借此拿到生成或写工具；模型查询不再跨调用缓存。
func TestCloudAgentModelQueryReadOnly(t *testing.T) {
	req := agentTestRequest()
	req.PermissionMode = "read_only"
	names := map[string]bool{}
	for _, tool := range compileCloudAgentTools(req) {
		function := tool["function"].(map[string]any)
		names[function["name"].(string)] = true
	}
	if !names["model_list"] {
		t.Fatal("read_only lost model_list")
	}
	for _, write := range []string{"generate_media", "generate_media_batch", "canvas_apply_ops", "canvas_undo", "canvas_bind_asset"} {
		if names[write] {
			t.Fatalf("read_only exposed write tool %s", write)
		}
	}
	if cloudAgentReadToolCacheable("model_list") {
		t.Fatal("model_list must query fresh instead of replaying a cached result")
	}
	if !cloudAgentReadToolCacheable("canvas_get_state") || !cloudAgentReadToolCacheable("storyboard") {
		t.Fatal("unrelated read caches must keep their existing behavior")
	}
}

// 详情按句柄展开，且不接受分页参数（视图组合在入口处拒绝）。
func TestCloudAgentModelQueryDetailsAndViewValidation(t *testing.T) {
	s, _, _ := agentMediaFixture(t)
	list, err := s.cloudAgentModelQuery("user", ModelRequestIntent{Capability: "video"}, map[string]any{}, cloudAgentModelQueryOptions{View: cloudAgentModelViewCandidates, Limit: cloudAgentModelQueryDefaultLimit})
	if err != nil || len(list.Models) == 0 {
		t.Fatalf("no candidates: %v %+v", err, list)
	}
	details, err := s.cloudAgentModelQuery("user", ModelRequestIntent{Capability: "video"}, map[string]any{}, cloudAgentModelQueryOptions{View: cloudAgentModelViewDetails, DetailIDs: []string{list.Models[0].SelectionID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(details.Models) != 1 || details.Models[0].Details == nil {
		t.Fatalf("details missing: %+v", details.Models)
	}
	if _, err := parseCloudAgentModelQueryOptions("details", 0, 20, []string{"x"}); err == nil {
		t.Fatal("details view accepted pagination parameters")
	}
	if _, err := parseCloudAgentModelQueryOptions("candidates", 0, 0, []string{"x"}); err == nil {
		t.Fatal("candidates view accepted detail handles")
	}
	if _, err := parseCloudAgentModelQueryOptions("bogus", 0, 0, nil); err == nil {
		t.Fatal("unknown view accepted")
	}
	if _, err := parseCloudAgentModelQueryOptions("candidates", 0, cloudAgentModelQueryMaxLimit+1, nil); err == nil {
		t.Fatal("limit above the documented maximum accepted")
	}
}

// 详情必须只投影启用价档与真实能力分段，而不是顶层 inputs/options。
func TestCloudAgentModelDetailsProjectBillableCombinations(t *testing.T) {
	s, db, _ := agentMediaFixture(t)
	if err := db.Create(&model.ChannelModelPriceTier{ID: "disabled-tier", ChannelModelID: "video-cm", SelectorKey: `{"vquality":"disabled-marker"}`, SelectorJSON: `{"vquality":"disabled-marker"}`, BillingMode: "per_second", UnitPriceMicrocredits: 1, PriceConfigured: true, Enabled: false, Resolution: "disabled-marker"}).Error; err != nil {
		t.Fatal(err)
	}
	list, err := s.cloudAgentModelQuery("user", ModelRequestIntent{Capability: "video"}, map[string]any{}, cloudAgentModelQueryOptions{View: cloudAgentModelViewCandidates, Limit: 20})
	if err != nil || len(list.Models) == 0 {
		t.Fatalf("candidates: %v %+v", err, list)
	}
	details, err := s.cloudAgentModelQuery("user", ModelRequestIntent{Capability: "video"}, map[string]any{}, cloudAgentModelQueryOptions{View: cloudAgentModelViewDetails, DetailIDs: []string{list.Models[0].SelectionID}})
	if err != nil || len(details.Models) != 1 || details.Models[0].Details == nil {
		t.Fatalf("details: %v %+v", err, details)
	}
	detail := details.Models[0].Details
	if len(detail.BillableCombinations) == 0 {
		t.Fatal("billable combinations missing")
	}
	inputs, ok := detail.InputConstraints.(map[string]InputConstraint)
	if !ok || inputs["image"].Max <= 0 {
		t.Fatalf("real reference limits missing: %#v", detail.InputConstraints)
	}
	options, ok := detail.OptionConstraints.(map[string]OptionConstraint)
	if !ok || len(options) == 0 {
		t.Fatalf("real option constraints missing: %#v", detail.OptionConstraints)
	}
	if _, exists := options["videoSeconds"]; !exists {
		t.Fatalf("video duration constraint missing: %#v", options)
	}
	if _, exists := options["vquality"]; !exists {
		if _, sizeExists := options["size"]; !sizeExists {
			t.Fatalf("resolution/ratio constraint missing: %#v", options)
		}
	}
	for _, combination := range detail.BillableCombinations {
		if stringValue(combination["billingMode"]) == "" {
			t.Fatalf("combination without billing mode: %+v", combination)
		}
		if stringValue(combination["resolution"]) == "disabled-marker" {
			t.Fatalf("disabled price tier leaked: %+v", combination)
		}
	}
}

// 组价只按行数换算单行金额，未成功核价的候选使 complete=false，不伪造完整总价。
func TestCloudAgentGroupQuoteRowCount(t *testing.T) {
	catalog := &cloudAgentModelQueryResult{Models: []cloudAgentModelCandidate{{SelectionID: "s1", Quote: &cloudAgentModelQuote{Status: "available", AmountMicrocredits: 100, Estimated: true}}, {SelectionID: "s2"}}}
	group := cloudAgentGroupQuote(catalog, 3)
	if group == nil || group["rowCount"] != 3 || group["complete"] != false {
		t.Fatalf("group quote: %+v", group)
	}
	quotes := group["quotes"].([]map[string]any)
	if len(quotes) != 1 || quotes[0]["amountMicrocredits"] != int64(300) || quotes[0]["estimated"] != true {
		t.Fatalf("row quote: %+v", quotes)
	}
	if cloudAgentGroupQuote(catalog, 0) != nil || cloudAgentGroupQuote(nil, 2) != nil {
		t.Fatal("invalid group quote should be nil")
	}
}

// 改价后同参重查必须反映当前价格档，而不是复用旧结果。
func TestCloudAgentModelQueryReflectsPriceChange(t *testing.T) {
	s, db, _ := agentMediaFixture(t)
	first, err := s.cloudAgentModelQuery("user", ModelRequestIntent{Capability: "video"}, map[string]any{}, cloudAgentModelQueryOptions{View: cloudAgentModelViewCandidates, Limit: 20})
	if err != nil || len(first.Models) == 0 || first.Models[0].Quote == nil {
		t.Fatalf("first query: %v %+v", err, first)
	}
	before := first.Models[0].Quote.AmountMicrocredits
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "video-tier").Update("unit_price_microcredits", 7).Error; err != nil {
		t.Fatal(err)
	}
	second, err := s.cloudAgentModelQuery("user", ModelRequestIntent{Capability: "video"}, map[string]any{}, cloudAgentModelQueryOptions{View: cloudAgentModelViewCandidates, Limit: 20})
	if err != nil || len(second.Models) == 0 || second.Models[0].Quote == nil {
		t.Fatalf("second query: %v %+v", err, second)
	}
	if second.Models[0].Quote.AmountMicrocredits == before {
		t.Fatalf("price change not reflected: %d", before)
	}
}

// 从真实 cloudAgentQueryModels 入口读取分镜多行：相同意图合组、不同时长分组、
// 缺行单独报告，组价按行数换算而不是把单行价格当整批。
func TestCloudAgentModelQueryStoryboardRealEntry(t *testing.T) {
	s, db, _, _ := storyboardMediaFixture(t)
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	nodes, _ := creationObjects(doc["nodes"])
	board := nodes["board"]
	if board == nil {
		t.Fatal("storyboard fixture missing board")
	}
	metadata, _ := board["metadata"].(map[string]any)
	storyboard, _ := metadata["storyboard"].(map[string]any)
	rows, _ := storyboard["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("unexpected fixture rows: %d", len(rows))
	}
	base, _ := rows[0].(map[string]any)
	for _, sample := range []struct {
		id      string
		seconds float64
	}{{"row-5b", 5}, {"row-10", 10}} {
		clone := map[string]any{}
		for key, value := range base {
			clone[key] = value
		}
		clone["id"], clone["durationSeconds"] = sample.id, sample.seconds
		rows = append(rows, clone)
	}
	storyboard["rows"] = rows
	raw, _ := json.Marshal(doc)
	if err := db.Model(canvas).Update("payload_json", string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	out, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"video","storyboardNodeId":"board","storyboardRowIds":["row","row-5b","row-10","missing-row"]}`)
	if err != nil {
		t.Fatalf("real storyboard query failed: %v", err)
	}
	result, _ := out.(map[string]any)
	groups, _ := result["groups"].([]map[string]any)
	if len(groups) != 2 {
		t.Fatalf("expected 5s/10s to form two groups, got %d: %+v", len(groups), groups)
	}
	rowResults, _ := result["rows"].([]any)
	issues, grouped := 0, 0
	for _, item := range rowResults {
		entry, _ := item.(map[string]any)
		if entry["issue"] != nil {
			issues++
			continue
		}
		grouped++
	}
	if issues != 1 || grouped != 3 {
		t.Fatalf("per-row status wrong: issues=%d grouped=%d rows=%+v", issues, grouped, rowResults)
	}
	priced := 0
	for _, group := range groups {
		quote, _ := group["quote"].(map[string]any)
		if quote == nil {
			continue
		}
		priced++
		rowCount := group["rowCount"].(int)
		if quote["rowCount"] != rowCount || quote["complete"] != true {
			t.Fatalf("group quote shape: %+v rowCount=%d", quote, rowCount)
		}
		quotes, _ := quote["quotes"].([]map[string]any)
		if len(quotes) == 0 {
			t.Fatalf("priced group without candidate quotes: %+v", quote)
		}
		for _, item := range quotes {
			if item["amountMicrocredits"].(int64) <= 0 {
				t.Fatalf("non-positive group amount: %+v", item)
			}
		}
	}
	if priced == 0 {
		t.Fatal("no group reached a real quote")
	}
	if result["complete"] != false || result["failedRows"] != 1 || result["requestedRows"] != 4 {
		t.Fatalf("request completeness missing: %+v", result)
	}
	singleOut, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"video","storyboardNodeId":"board","storyboardRowIds":["row-5b"]}`)
	if err != nil {
		t.Fatalf("single-row query failed: %v", err)
	}
	singleGroups, _ := singleOut.(map[string]any)["groups"].([]map[string]any)
	singleCatalog, _ := singleGroups[0]["catalog"].(*cloudAgentModelQueryResult)
	perRow := map[string]int64{}
	for _, model := range singleCatalog.Models {
		if model.Quote != nil {
			perRow[model.SelectionID] = model.Quote.AmountMicrocredits
		}
	}
	twoRows := false
	for _, group := range groups {
		rowCount := group["rowCount"].(int)
		ids, _ := group["rowIds"].([]string)
		if len(ids) != rowCount {
			t.Fatalf("rowIds/rowCount mismatch: %+v", group)
		}
		quote, _ := group["quote"].(map[string]any)
		if rowCount != 2 {
			continue
		}
		twoRows = true
		if quote == nil || quote["complete"] != true || quote["rowCount"] != 2 {
			t.Fatalf("two-row group quote: %+v", group)
		}
		for _, item := range quote["quotes"].([]map[string]any) {
			base, known := perRow[item["selectionId"].(string)]
			if known && item["amountMicrocredits"].(int64) != base*2 {
				t.Fatalf("group amount is not 2x single-row amount: %+v base=%d", item, base)
			}
		}
	}
	if !twoRows {
		t.Fatal("missing two-row group")
	}
	if _, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"video","storyboardNodeId":"board","storyboardRowIds":["row-5b"],"durationSeconds":15}`); err == nil {
		t.Fatal("multi-row query accepted explicit durationSeconds")
	}
	noMatchOut, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"audio"}`)
	if err != nil {
		t.Fatalf("no-match query failed: %v", err)
	}
	if result, ok := noMatchOut.(*cloudAgentModelQueryResult); !ok || result.Status != "no_match" || result.Page == nil {
		t.Fatalf("no-match contract: %#v", noMatchOut)
	}
}
