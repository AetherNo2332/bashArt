package report

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/rubric"
)

func sampleRubric(t *testing.T) api.Rubric {
	t.Helper()
	r, err := rubric.ParseVersion(rubric.Default())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func sampleScene() api.SceneJudgement {
	return api.SceneJudgement{Scene: "portrait", Confidence: 0.92, Reason: "人物面部与姿态是画面的核心"}
}

func box(x, y, w, h float64) api.Location {
	return api.Location{Scope: api.LocationBox, Box: &api.Box{X: x, Y: y, Width: w, Height: h}}
}

func sampleReviews() []api.DimensionReview {
	return []api.DimensionReview{
		{Dimension: "composition", Verdict: api.VerdictConcern, Summary: "主体略偏左",
			Strengths: []api.Strength{{Dimension: "composition", Title: "层次清楚", Reason: "前景、中景与背景的层次可辨"}},
			Issues: []api.Finding{{ID: "comp-1", Dimension: "composition", Severity: api.SeverityMajor, Title: "主体偏左",
				Reason: "主体贴近左边缘，右侧留白过大", Evidence: api.EvidenceStrong, Location: box(0.05, 0.2, 0.25, 0.4),
				NextStep: "将主体右移到右侧三分之一线附近", Recheck: "重看主体与右侧留白的比例"}},
		},
		{Dimension: "lighting", Verdict: api.VerdictConcern,
			Issues: []api.Finding{{ID: "light-1", Dimension: "lighting", Severity: api.SeverityMinor, Title: "暗部发灰",
				Reason: "人物暗部对比偏弱", Evidence: api.EvidenceModerate, Location: api.Location{Scope: api.LocationGlobal},
				NextStep: "适当压暗暗部并保留高光", Recheck: "对比修改前后的直方图与暗部细节"}},
		},
		{Dimension: "color", Verdict: api.VerdictPass,
			Strengths: []api.Strength{{Dimension: "color", Title: "色调统一", Reason: "肤色与环境色协调"}},
		},
		{Dimension: "subject", Verdict: api.VerdictFail,
			Issues: []api.Finding{
				{ID: "subj-1", Dimension: "subject", Severity: api.SeverityCritical, Title: "手部结构错误",
					Reason: "右手出现多余手指，破坏主体可信度", Evidence: api.EvidenceStrong, Location: box(0.6, 0.55, 0.15, 0.2),
					NextStep: "局部重绘右手并保持五指结构", Recheck: "放大右手逐指核对数量与关节"},
				{ID: "subj-2", Dimension: "subject", Severity: api.SeverityMinor, Title: "衣料纹理模糊",
					Reason: "袖口纹理疑似模糊，但当前分辨率不足以确认", Evidence: api.EvidenceInsufficient, Location: box(0.3, 0.6, 0.1, 0.1),
					NextStep: "先获取更高清版本再决定是否重绘", Recheck: "用原分辨率局部对比袖口纹理"},
			},
		},
		{Dimension: "integrity", Verdict: api.VerdictPass,
			Strengths: []api.Strength{{Dimension: "integrity", Title: "边缘完整", Reason: "未见明显伪影或意外文字"}},
		},
	}
}

func TestAggregateOrdersAndDerivesReport(t *testing.T) {
	rb := sampleRubric(t)
	intent := api.ReviewIntent{Goal: "让主体更突出", Instructions: "保持写实风格"}
	payload, err := Aggregate(rb, intent, sampleScene(), sampleReviews())
	if err != nil {
		t.Fatalf("aggregate valid sample: %v", err)
	}
	if payload.SchemaVersion != api.ReportSchemaV1 || payload.RubricVersion != rb.Version {
		t.Fatalf("schema/rubric = %q/%q", payload.SchemaVersion, payload.RubricVersion)
	}
	if !reflect.DeepEqual(payload.Intent, intent) {
		t.Fatalf("intent not carried: %+v", payload.Intent)
	}
	if len(payload.Reviews) != 5 {
		t.Fatalf("reviews = %d", len(payload.Reviews))
	}
	order := []string{"subj-1", "comp-1", "light-1", "subj-2"}
	if len(payload.PriorityIssues) != len(order) {
		t.Fatalf("priority issues = %d", len(payload.PriorityIssues))
	}
	for i, id := range order {
		if payload.PriorityIssues[i].ID != id {
			t.Fatalf("priority[%d] = %q, want %q", i, payload.PriorityIssues[i].ID, id)
		}
	}
	var downgraded *api.Finding
	for i := range payload.PriorityIssues {
		if payload.PriorityIssues[i].ID == "subj-2" {
			downgraded = &payload.PriorityIssues[i]
		}
	}
	if downgraded == nil || downgraded.Location.Scope != api.LocationGlobal || downgraded.Location.Box != nil {
		t.Fatalf("insufficient evidence must be downgraded to global: %+v", downgraded)
	}
	if len(payload.Strengths) != 3 {
		t.Fatalf("strengths = %d", len(payload.Strengths))
	}
	if len(payload.Suggestions) != len(payload.PriorityIssues) {
		t.Fatalf("suggestions = %d", len(payload.Suggestions))
	}
	for i, suggestion := range payload.Suggestions {
		issue := payload.PriorityIssues[i]
		if suggestion.IssueID != issue.ID || suggestion.Action != issue.NextStep || suggestion.Recheck != issue.Recheck {
			t.Fatalf("suggestion[%d] = %+v does not match issue %+v", i, suggestion, issue)
		}
	}
	if payload.Summary.Verdict != api.ReportVerdictWeak || payload.Summary.CriticalCount != 1 ||
		payload.Summary.MajorCount != 1 || payload.Summary.MinorCount != 2 {
		t.Fatalf("summary = %+v", payload.Summary)
	}
	if strings.TrimSpace(payload.Summary.Overall) == "" {
		t.Fatal("summary.overall must be set")
	}
	raw, err := Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	back, err := Unmarshal(raw)
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	if !reflect.DeepEqual(back, payload) {
		t.Fatal("payload changed through marshal/unmarshal")
	}
}

func TestSceneJudgementValidation(t *testing.T) {
	rb := sampleRubric(t)
	good, _ := json.Marshal(sampleScene())
	if _, err := DecodeScene(good, rb); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"unknown scene":    `{"scene":"moon","confidence":0.5,"reason":"x"}`,
		"confidence above": `{"scene":"portrait","confidence":1.01,"reason":"x"}`,
		"confidence below": `{"scene":"portrait","confidence":-0.1,"reason":"x"}`,
		"empty reason":     `{"scene":"portrait","confidence":0.5,"reason":" "}`,
		"unknown field":    `{"scene":"portrait","confidence":0.5,"reason":"x","extra":1}`,
		"url reason":       `{"scene":"portrait","confidence":0.5,"reason":"see https://x.example/y"}`,
		"trailing content": `{"scene":"portrait","confidence":0.5,"reason":"x"} {}`,
	}
	for name, raw := range cases {
		if _, err := DecodeScene([]byte(raw), rb); !errors.Is(err, api.ErrInvalidOutput) {
			t.Fatalf("%s: err = %v, want ErrInvalidOutput", name, err)
		}
	}
}

func TestDimensionReviewValidationAndNormalization(t *testing.T) {
	rb := sampleRubric(t)
	base := sampleReviews()[0]
	raw, _ := json.Marshal(base)
	normalized, err := DecodeDimension(raw, rb, "composition")
	if err != nil {
		t.Fatal(err)
	}
	if normalized.Issues[0].Location.Scope != api.LocationBox || normalized.Issues[0].Location.Box == nil {
		t.Fatalf("valid box was lost: %+v", normalized.Issues[0].Location)
	}
	// A box with insufficient evidence is accepted but normalized to global.
	downgrade := sampleReviews()[3]
	raw, _ = json.Marshal(downgrade)
	parsed, err := DecodeDimension(raw, rb, "subject")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, issue := range parsed.Issues {
		if issue.ID == "subj-2" {
			found = true
			if issue.Location.Scope != api.LocationGlobal || issue.Location.Box != nil {
				t.Fatalf("insufficient evidence not downgraded: %+v", issue.Location)
			}
		}
	}
	if !found {
		t.Fatal("subj-2 missing")
	}
}

func TestDimensionReviewRejectsInvalidStructures(t *testing.T) {
	rb := sampleRubric(t)
	mutate := func(fn func(*api.DimensionReview)) api.DimensionReview {
		reviews := sampleReviews()
		fn(&reviews[0])
		return reviews[0]
	}
	cases := map[string]api.DimensionReview{
		"wrong dimension": mutate(func(r *api.DimensionReview) { r.Dimension = "lighting" }),
		"bad verdict":     mutate(func(r *api.DimensionReview) { r.Verdict = "great" }),
		"pass with issue": mutate(func(r *api.DimensionReview) { r.Verdict = api.VerdictPass }),
		"concern no issue": mutate(func(r *api.DimensionReview) {
			r.Issues = nil
		}),
		"box exceeds right": mutate(func(r *api.DimensionReview) { r.Issues[0].Location = box(0.9, 0.1, 0.2, 0.1) }),
		"box exceeds bottom": mutate(func(r *api.DimensionReview) {
			r.Issues[0].Location = box(0.1, 0.95, 0.1, 0.1)
		}),
		"negative box": mutate(func(r *api.DimensionReview) { r.Issues[0].Location = box(-0.1, 0.1, 0.1, 0.1) }),
		"zero width":   mutate(func(r *api.DimensionReview) { r.Issues[0].Location = box(0.1, 0.1, 0, 0.1) }),
		"box missing": mutate(func(r *api.DimensionReview) {
			r.Issues[0].Location = api.Location{Scope: api.LocationBox}
		}),
		"box with global": mutate(func(r *api.DimensionReview) {
			r.Issues[0].Location = api.Location{Scope: api.LocationGlobal, Box: &api.Box{X: 0.1, Y: 0.1, Width: 0.1, Height: 0.1}}
		}),
		"missing next step": mutate(func(r *api.DimensionReview) { r.Issues[0].NextStep = "" }),
		"missing recheck":   mutate(func(r *api.DimensionReview) { r.Issues[0].Recheck = " " }),
		"missing reason":    mutate(func(r *api.DimensionReview) { r.Issues[0].Reason = "" }),
		"bad evidence":      mutate(func(r *api.DimensionReview) { r.Issues[0].Evidence = "maybe" }),
		"bad severity": mutate(func(r *api.DimensionReview) {
			r.Issues[0].Severity = "blocker"
		}),
		"url in reason": mutate(func(r *api.DimensionReview) {
			r.Issues[0].Reason = "打开 https://example.com/x 查看"
		}),
		"duplicate issue id": mutate(func(r *api.DimensionReview) {
			r.Issues = append(r.Issues, r.Issues[0])
		}),
	}
	for name, review := range cases {
		raw, _ := json.Marshal(review)
		if _, err := DecodeDimension(raw, rb, "composition"); !errors.Is(err, api.ErrInvalidOutput) {
			t.Fatalf("%s: err = %v, want ErrInvalidOutput", name, err)
		}
	}
	unknownField := []byte(`{"dimension":"composition","verdict":"pass","strengths":[],"issues":[],"extra":true}`)
	if _, err := DecodeDimension(unknownField, rb, "composition"); !errors.Is(err, api.ErrInvalidOutput) {
		t.Fatalf("unknown field err = %v", err)
	}
}

func TestAggregateRejectsMissingOrExtraDimensionReview(t *testing.T) {
	rb := sampleRubric(t)
	reviews := sampleReviews()
	if _, err := Aggregate(rb, api.ReviewIntent{}, sampleScene(), reviews[:4]); !errors.Is(err, api.ErrInvalidOutput) {
		t.Fatalf("missing review = %v", err)
	}
	if _, err := Aggregate(rb, api.ReviewIntent{}, sampleScene(), append(reviews, reviews[0])); !errors.Is(err, api.ErrInvalidOutput) {
		t.Fatalf("duplicate review = %v", err)
	}
	wrongScene := sampleScene()
	wrongScene.Scene = "landscape"
	if _, err := Aggregate(rb, api.ReviewIntent{}, wrongScene, reviews); !errors.Is(err, api.ErrInvalidOutput) {
		t.Fatalf("scene/review mismatch = %v", err)
	}
}

func TestUnmarshalRejectsBadSchema(t *testing.T) {
	if _, err := Unmarshal([]byte(`{"schema_version":"other","rubric_version":"v","reviews":[]}`)); !errors.Is(err, api.ErrInvalidOutput) {
		t.Fatalf("bad schema err = %v", err)
	}
}
