package bootstrap

import (
	"errors"
	"strings"
	"testing"
)

func askUserFormCall(t *testing.T, arguments string) cloudAgentCall {
	t.Helper()
	call := cloudAgentCall{ID: "ask-form"}
	call.Function.Name = "ask_user"
	call.Function.Arguments = arguments
	return call
}

func TestCloudAgentAskUserFormPayload(t *testing.T) {
	call := askUserFormCall(t, `{"question":"这组海报想要哪种方向？","recordDecision":true,"fields":[`+
		`{"id":"aspectRatio","title":"画幅","type":"segmented","section":"画面","defaultValue":"9:16",`+
		`"options":[{"label":"9:16","detail":"竖版","recommended":true},{"label":"1:1"}]},`+
		`{"id":"note","title":"补充说明","type":"textarea","placeholder":"可留空"}]}`)
	result, err := cloudAgentAskUser(call)
	if err != nil {
		t.Fatal(err)
	}
	body, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("payload = %#v", result)
	}
	if body["kind"] != "form" || body["phase"] != "question" || body["recordDecision"] != true {
		t.Fatalf("form payload = %+v", body)
	}
	if body["round"] != 1 || body["maxRounds"] != cloudAgentAskUserMaxRounds {
		t.Fatalf("round/maxRounds = %v/%v", body["round"], body["maxRounds"])
	}
	if !strings.HasPrefix(stringValue(body["questionId"]), "q-") {
		t.Fatalf("questionId = %v", body["questionId"])
	}
	fields, ok := body["fields"].([]map[string]any)
	if !ok || len(fields) != 2 {
		t.Fatalf("fields = %#v", body["fields"])
	}
	aspect := fields[0]
	if aspect["id"] != "aspectRatio" || aspect["title"] != "画幅" || aspect["type"] != "segmented" ||
		aspect["section"] != "画面" || aspect["defaultValue"] != "9:16" {
		t.Fatalf("aspectRatio = %+v", aspect)
	}
	choices, ok := aspect["options"].([]map[string]any)
	if !ok || len(choices) != 2 || choices[0]["recommended"] != true {
		t.Fatalf("aspectRatio options = %#v", aspect["options"])
	}
	if _, exists := fields[1]["options"]; exists {
		t.Fatalf("文本型字段不得带 options: %+v", fields[1])
	}
}

func TestCloudAgentAskUserChoicePayloadKeepsLegacyShape(t *testing.T) {
	call := askUserFormCall(t, `{"question":"用哪个模型？","options":[{"label":"A"},{"label":"B","detail":"更稳"}]}`)
	result, err := cloudAgentAskUser(call)
	if err != nil {
		t.Fatal(err)
	}
	body := result.(map[string]any)
	if body["kind"] != "choice" || body["question"] != "用哪个模型？" || body["allowFreeform"] != true {
		t.Fatalf("choice payload = %+v", body)
	}
	if _, exists := body["fields"]; exists {
		t.Fatalf("选择形态不得带 fields: %+v", body)
	}
}

func TestCloudAgentAskUserBoundaryDefaults(t *testing.T) {
	const base = `{"question":"继续吗？","options":[{"label":"继续"},{"label":"暂停"}]`
	first, err := cloudAgentAskUser(askUserFormCall(t, base+`}`))
	if err != nil {
		t.Fatal(err)
	}
	questionID := stringValue(first.(map[string]any)["questionId"])
	cases := []struct {
		name, extra, wantReason string
	}{
		{name: "round limit", extra: `,"round":3`, wantReason: "confirmation_round_limit"},
		{name: "repeated point", extra: `,"previousQuestionIds":["` + questionID + `"]`, wantReason: "repeated_confirmation_point"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := cloudAgentAskUser(askUserFormCall(t, base+tc.extra+`}`))
			if err != nil {
				t.Fatal(err)
			}
			body := result.(map[string]any)
			if body["phase"] != "defaulted" || body["defaulted"] != true || body["reason"] != tc.wantReason {
				t.Fatalf("defaulted payload = %+v", body)
			}
		})
	}
}

func TestCloudAgentAskUserFieldErrorsAreFixable(t *testing.T) {
	call := askUserFormCall(t, `{"question":"配置？","fields":[`+
		`{"id":"f","title":"标题","type":"unknown"}]}`)
	_, err := cloudAgentAskUser(call)
	var fieldErr *cloudAgentFieldArgumentError
	if !errors.As(err, &fieldErr) {
		t.Fatalf("err = %v (%T), want field error", err, err)
	}
	if fieldErr.Field != "fields.type" {
		t.Fatalf("field = %q", fieldErr.Field)
	}
}

func TestCloudAgentAskUserRejectsInvalidDefaults(t *testing.T) {
	for _, value := range []string{`[1]`, `[null]`, `true`, `{}`, `[]`, `["A"]`, `"B"`} {
		t.Run(value, func(t *testing.T) {
			_, err := cloudAgentAskUser(askUserFormCall(t, `{"question":"配置？","fields":[{"id":"f","title":"标题","type":"single_select","options":[{"label":"A"}],"defaultValue":`+value+`}]}`))
			if err == nil {
				t.Fatalf("无效默认值获准: %s", value)
			}
		})
	}
}

func TestCloudAgentAskUserQuestionIdentityTracksChoiceContract(t *testing.T) {
	question := func(option string, required bool) string {
		flag := "false"
		if required {
			flag = "true"
		}
		result, err := cloudAgentAskUser(askUserFormCall(t, `{"question":"配置？","fields":[{"id":"f","title":"标题","type":"single_select","required":`+flag+`,"options":[{"label":"`+option+`"}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		return stringValue(result.(map[string]any)["questionId"])
	}
	base := question("A", false)
	if base == question("B", false) || base == question("A", true) {
		t.Fatal("选项/必填约束改变后复用了旧问题 ID")
	}
}
