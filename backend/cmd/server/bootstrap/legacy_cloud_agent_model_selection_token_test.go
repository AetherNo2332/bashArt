package bootstrap

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	agenttool "yingce/backend/internal/agent/tool"

	"yingce/backend/internal/model"
)

// model_list 的每一项都要带一个服务端签发的 selectionId，并且能解回当前记录身份。
func TestCloudAgentModelListIssuesResolvableSelectionID(t *testing.T) {
	s, _, _ := agentMediaFixture(t)
	catalog, err := s.cloudAgentModelList("user", nil)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Models) == 0 {
		t.Fatal("模型目录为空")
	}
	seen := 0
	for _, item := range decoded.Models {
		token, _ := item["selectionId"].(string)
		if strings.TrimSpace(token) == "" {
			t.Fatalf("目录项缺少 selectionId：%+v", item)
		}
		selection, err := s.resolveCloudAgentSelectionID("user", token)
		if err != nil {
			t.Fatalf("自己签发的 selectionId 解不开：%v", err)
		}
		expected, _ := item["selection"].(map[string]any)
		if selection.ChannelModelID == "" ||
			selection.ChannelID != stringValue(expected["channelId"]) ||
			selection.ChannelModelKey != stringValue(expected["channelModelKey"]) {
			t.Fatalf("selectionId 与 selection 不一致：%+v / %+v", selection, expected)
		}
		seen++
	}
	if seen == 0 {
		t.Fatal("没有校验到任何目录项")
	}
}

// 句柄绑定渠道模型记录身份：同名记录互不串选、改名不改身份、删除后同键重建不能被旧句柄选中。
func TestCloudAgentSelectionRecordIdentity(t *testing.T) {
	s, db, _ := agentMediaFixture(t)
	if err := db.Create(&model.ChannelModel{ID: "video-cm-2", ChannelID: "channel", ModelKey: "seedance-test-2", DisplayName: "视频测试", Capability: "video", Protocol: model.ChannelInterfaceVolcengineArkVideo, CapabilityConfigJSON: "{}", BillingMode: "per_second", PriceConfigured: true, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	first, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: "video-cm"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: "video-cm-2"})
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("不同记录签出了相同句柄")
	}
	one, err := s.resolveCloudAgentSelectionID("user", first)
	if err != nil || one.ChannelModelKey != "seedance-test" {
		t.Fatalf("第一条记录解析错误：%+v %v", one, err)
	}
	two, err := s.resolveCloudAgentSelectionID("user", second)
	if err != nil || two.ChannelModelKey != "seedance-test-2" {
		t.Fatalf("第二条记录解析错误：%+v %v", two, err)
	}
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("display_name", "改名后的视频").Error; err != nil {
		t.Fatal(err)
	}
	if still, err := s.resolveCloudAgentSelectionID("user", first); err != nil || still.ChannelModelID != "video-cm" {
		t.Fatalf("改名改变了记录身份：%+v %v", still, err)
	}
	if err := db.Delete(&model.ChannelModel{}, "id = ?", "video-cm-2").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.resolveCloudAgentSelectionID("user", second); err == nil {
		t.Fatal("已删除记录的旧句柄仍然可用")
	}
	if err := db.Create(&model.ChannelModel{ID: "video-cm-3", ChannelID: "channel", ModelKey: "seedance-test-2", DisplayName: "视频测试", Capability: "video", Protocol: model.ChannelInterfaceVolcengineArkVideo, CapabilityConfigJSON: "{}", BillingMode: "per_second", PriceConfigured: true, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.resolveCloudAgentSelectionID("user", second); err == nil {
		t.Fatal("同键重建的记录被旧句柄选中")
	}
}

// selectionId 是"复制粘贴"契约：被改写、跨用户复用、格式不对都必须拒绝，并在需要时
// 给出可识别的重新查询原因。
func TestCloudAgentSelectionIDRejectsForgeryAndCrossUser(t *testing.T) {
	s, _, _ := agentMediaFixture(t)
	token, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: "video-cm"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.resolveCloudAgentSelectionID("user", token); err != nil {
		t.Fatalf("合法凭证应解开：%v", err)
	}
	payload, signature, _ := strings.Cut(token, ".")
	forgedPayload := payload[:len(payload)-2] + "AA"
	cases := []struct {
		name  string
		token string
		user  string
	}{
		{name: "签名不符", token: payload + "." + signature[:len(signature)-2] + "AA", user: "user"},
		{name: "内容被改写", token: forgedPayload + "." + signature, user: "user"},
		{name: "跨用户复用", token: token, user: "other"},
		{name: "缺少分隔符", token: payload, user: "user"},
		{name: "空凭证", token: "", user: "user"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			_, err := s.resolveCloudAgentSelectionID(item.user, item.token)
			var fieldErr *cloudAgentFieldArgumentError
			if !errors.As(err, &fieldErr) || fieldErr.Field != "selectionId" {
				t.Fatalf("应回 selectionId 字段级错误：%v", err)
			}
		})
	}
}

// 归一化：只给 selectionId 也能通过校验，并且填回当前的渠道与模型键供下游使用。
func TestCloudAgentModelSelectionAcceptsSelectionID(t *testing.T) {
	s, _, _ := agentMediaFixture(t)
	token, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: "video-cm"})
	if err != nil {
		t.Fatal(err)
	}
	var args cloudAgentMediaArgs
	raw := `{"selectionId":"` + token + `"}`
	if err := agenttool.DecodeJSONObject(raw, &args); err != nil {
		t.Fatal(err)
	}
	if err := s.validateCloudAgentModelSelection("user", raw, &args); err != nil {
		t.Fatalf("selectionId 应被接受：%v", err)
	}
	if args.ChannelID != "channel" || args.ChannelModelKey != "seedance-test" || args.LogicalModelID != "" {
		t.Fatalf("selectionId 没有归一化回内部字段：%+v", args)
	}
}

// 旧三字段、旧版本句柄、与 selectionId 混用都必须返回可识别的重新查询原因。
func TestCloudAgentSelectionRejectsInvalidAndLegacy(t *testing.T) {
	s, _, _ := agentMediaFixture(t)
	token, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: "video-cm"})
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`{"logicalModelId":"model"}`,
		`{"channelId":"channel","channelModelKey":"seedance-test"}`,
		`{"channelId":"channel"}`,
	} {
		var args cloudAgentMediaArgs
		if err := agenttool.DecodeJSONObject(raw, &args); err != nil {
			t.Fatal(err)
		}
		err := s.validateCloudAgentModelSelection("user", raw, &args)
		var fieldErr *cloudAgentFieldArgumentError
		if !errors.As(err, &fieldErr) || fieldErr.Issue != "model_query_required" || fieldErr.Field == "" {
			t.Fatalf("%s 应返回 model_query_required：%v", raw, err)
		}
	}
	var legacyArgs cloudAgentMediaArgs
	if err := agenttool.DecodeJSONObject(`{"selectionId":"`+token+`","logicalModelId":"model"}`, &legacyArgs); err != nil {
		t.Fatal(err)
	}
	if err := s.validateCloudAgentModelSelection("user", `{"selectionId":"`+token+`","logicalModelId":"model"}`, &legacyArgs); err == nil {
		t.Fatal("混用旧字段没有被拒绝")
	}
	// v1 句柄：只签渠道键，没有记录身份。
	payload, _ := json.Marshal(map[string]any{"u": "user", "c": "channel", "k": "seedance-test"})
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	signature, err := s.signCloudAgentSelection(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.resolveCloudAgentSelectionID("user", encoded+"."+signature); err == nil || !strings.Contains(cloudAgentSafeToolError(err), "旧版") {
		t.Fatalf("旧版本句柄应要求重新查询：%v", err)
	}
}

// 与旧契约混用、类型不对都必须拒绝（不静默选一个）。
func TestCloudAgentModelSelectionRejectsSelectionIDConflicts(t *testing.T) {
	s, _, _ := agentMediaFixture(t)
	token, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: "video-cm"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		raw   string
		field string
		issue string
	}{
		{name: "与 logicalModelId 混用", raw: `{"selectionId":"` + token + `","logicalModelId":"model"}`, field: "selectionId", issue: "mutually_exclusive"},
		{name: "与 channelId 混用", raw: `{"selectionId":"` + token + `","channelId":"channel"}`, field: "selectionId", issue: "mutually_exclusive"},
		{name: "selectionId 为 null", raw: `{"selectionId":null}`, field: "selectionId", issue: "type_mismatch"},
		{name: "selectionId 被改写", raw: `{"selectionId":"` + token + `x"}`, field: "selectionId", issue: "model_query_required"},
		{name: "selectionId 类型不对", raw: `{"selectionId":7}`},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			call := cloudAgentCall{ID: "selection-call"}
			call.Function.Name, call.Function.Arguments = "generate_media", item.raw
			_, _, err := s.prepareCloudAgentMedia(nil, nil, call)
			var argumentErr *cloudAgentArgumentError
			if !errors.As(err, &argumentErr) {
				t.Fatalf("应是可纠正的参数错误：%v", err)
			}
			if item.field == "" {
				return
			}
			var fieldErr *cloudAgentFieldArgumentError
			if !errors.As(err, &fieldErr) || fieldErr.Field != item.field || fieldErr.Issue != item.issue {
				t.Fatalf("结论 = %v，期望 %s/%s", err, item.field, item.issue)
			}
		})
	}
}
