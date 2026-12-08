package drama

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func segmentTestCasts() map[string]model.DramaCast {
	return map[string]model.DramaCast{
		"c1":    {ID: "c1", Kind: "character", Name: "甲", Appearance: "短发", VoiceInstructions: "低音"},
		"p1":    {ID: "p1", Kind: "prop", Name: "刀"},
		"sc1":   {ID: "sc1", Kind: "scene", Name: "街"},
		"look1": {ID: "look1", Kind: "character", ParentID: "c1", Name: "甲", LookName: "红衣", Appearance: "红衣"},
	}
}

func TestBuildSegmentDraftsGroupsShots(t *testing.T) {
	settings := Settings{}.Normalized()
	shots := []model.DramaShot{
		{ID: "s1", SegmentIndex: 0, SegmentTitle: "开场", DurationMs: 3000, Position: 0, CastIDsJSON: `["c1"]`, PropIDsJSON: `["p1"]`, SceneCastID: "sc1"},
		{ID: "s2", SegmentIndex: 0, DurationMs: 2000, Position: 1, CastIDsJSON: `["c1"]`},
		{ID: "s3", SegmentIndex: 1, Scene: "客厅", DurationMs: 4000, Position: 2},
	}
	drafts := BuildSegmentDrafts(settings, BibleMeta{}, shots, segmentTestCasts(), nil)
	if len(drafts) != 2 {
		t.Fatalf("drafts = %d, want 2", len(drafts))
	}
	first := drafts[0]
	if first.View.Index != 0 || first.View.Title != "开场" {
		t.Fatalf("first view = %+v", first.View)
	}
	if len(first.View.ShotIDs) != 2 || first.View.ShotIDs[0] != "s1" || first.View.ShotIDs[1] != "s2" {
		t.Fatalf("first shot ids = %v", first.View.ShotIDs)
	}
	if first.View.DurationMs != 5000 {
		t.Fatalf("first duration = %d, want 5000", first.View.DurationMs)
	}
	refs := first.View.Request.References
	if len(refs) != 3 {
		t.Fatalf("references = %+v, want 3", refs)
	}
	if refs[0].CastID != "c1" || refs[1].CastID != "p1" || refs[2].CastID != "sc1" {
		t.Fatalf("reference order = %+v", refs)
	}
	if refs[0].Label != "参考图1" || refs[2].Label != "参考图3" {
		t.Fatalf("reference labels = %+v", refs)
	}
	if first.View.ReferenceMode != "auto" {
		t.Fatalf("reference mode = %q", first.View.ReferenceMode)
	}
	if len(first.Input.Shots) != 2 || first.Input.Count != 2 || first.Input.Index != 0 {
		t.Fatalf("prompt input = %+v", first.Input)
	}
	if first.Input.Independent != settings.ParallelVideo() {
		t.Fatalf("independent = %v, want %v", first.Input.Independent, settings.ParallelVideo())
	}
	if first.Input.AspectRatio != settings.AspectRatio || first.Input.Title != "开场" {
		t.Fatalf("prompt input settings = %+v", first.Input)
	}
	second := drafts[1]
	if second.View.Title != "客厅" || second.View.Index != 1 {
		t.Fatalf("second view = %+v", second.View)
	}
	if len(second.View.Request.References) != 0 {
		t.Fatalf("second references = %+v, want none", second.View.Request.References)
	}
	if second.Input.Index != 1 {
		t.Fatalf("second prompt index = %d, want 1", second.Input.Index)
	}
}

func TestBuildSegmentDraftsUsesLookRows(t *testing.T) {
	settings := Settings{}.Normalized()
	shots := []model.DramaShot{{ID: "s1", SegmentIndex: 0, Position: 0, CastIDsJSON: `["c1"]`, LookCastIDsJSON: `["look1"]`}}
	drafts := BuildSegmentDrafts(settings, BibleMeta{}, shots, segmentTestCasts(), nil)
	refs := drafts[0].View.Request.References
	if len(refs) != 1 || refs[0].CastID != "look1" {
		t.Fatalf("look reference = %+v", refs)
	}
	if refs[0].Name != "甲·红衣" {
		t.Fatalf("look name = %q", refs[0].Name)
	}
	if voice := drafts[0].Input.References[0].Voice; voice != "低音" {
		t.Fatalf("look voice = %q, want parent voice", voice)
	}
}

func TestBuildSegmentDraftsCustomReferences(t *testing.T) {
	settings := Settings{}.Normalized()
	shots := []model.DramaShot{{ID: "s1", SegmentIndex: 0, Position: 0, CastIDsJSON: `["c1"]`, PropIDsJSON: `["p1"]`}}
	rows := []model.DramaSegment{{SegmentIndex: 0, ReferenceCastIDsJSON: `["p1","missing","p1"]`}}
	drafts := BuildSegmentDrafts(settings, BibleMeta{}, shots, segmentTestCasts(), rows)
	view := drafts[0].View
	if view.ReferenceMode != "custom" {
		t.Fatalf("reference mode = %q, want custom", view.ReferenceMode)
	}
	if len(view.Request.References) != 1 || view.Request.References[0].CastID != "p1" {
		t.Fatalf("custom references = %+v", view.Request.References)
	}

	empty := BuildSegmentDrafts(settings, BibleMeta{}, shots, segmentTestCasts(), []model.DramaSegment{{SegmentIndex: 0, ReferenceCastIDsJSON: "[]"}})
	if empty[0].View.ReferenceMode != "custom" || len(empty[0].View.Request.References) != 0 {
		t.Fatalf("empty custom list = %+v", empty[0].View)
	}
}

func TestBuildSegmentDraftsAppendsExtraImages(t *testing.T) {
	settings := Settings{}.Normalized()
	shots := []model.DramaShot{{ID: "s1", SegmentIndex: 0, Position: 0, CastIDsJSON: `["c1"]`}}
	rows := []model.DramaSegment{{SegmentIndex: 0, ReferenceImagesJSON: `[{"resourceId":"r1","name":"自定"}]`}}
	drafts := BuildSegmentDrafts(settings, BibleMeta{}, shots, segmentTestCasts(), rows)
	refs := drafts[0].View.Request.References
	if len(refs) != 2 {
		t.Fatalf("references = %+v, want 2", refs)
	}
	if refs[1].ResourceID != "r1" || refs[1].Kind != "image" || refs[1].Label != "参考图2" {
		t.Fatalf("extra reference = %+v", refs[1])
	}
	if detail := drafts[0].Input.References[1].Detail; detail != "用户指定的参考图片" {
		t.Fatalf("extra detail = %q", detail)
	}
}

func TestBuildSegmentViewsPrefersOverride(t *testing.T) {
	settings := Settings{}.Normalized()
	settings.Models.Video = ModelChoice{LogicalModelID: "default-video"}
	shots := []model.DramaShot{{ID: "s1", SegmentIndex: 0, Position: 0}}
	updated := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	rows := []model.DramaSegment{{
		ID: "seg1", SegmentIndex: 0, Revision: 3, UpdatedAt: updated,
		VideoPrompt: "generated", VideoPromptOverride: "manual", PromptStatus: model.DramaMediaReady,
		AudioCastIDsJSON: `["c1"]`, VideoModelJSON: `{"logicalModelId":"segment-video"}`,
	}}
	views := BuildSegmentViews(settings, BibleMeta{}, shots, segmentTestCasts(), rows)
	view := views[0]
	if view.ID != "seg1" || view.Revision != 3 {
		t.Fatalf("view identity = %+v", view)
	}
	if view.UpdatedAt != updated.Format(time.RFC3339) {
		t.Fatalf("updated at = %q", view.UpdatedAt)
	}
	if view.VideoPrompt != "manual" || !view.Custom || view.Generated != "generated" {
		t.Fatalf("prompt merge = %+v", view)
	}
	if view.PromptStatus != model.DramaMediaReady {
		t.Fatalf("prompt status = %q", view.PromptStatus)
	}
	if view.AudioReferenceMode != "custom" {
		t.Fatalf("audio reference mode = %q", view.AudioReferenceMode)
	}
	if view.VideoModel.LogicalModelID != "segment-video" {
		t.Fatalf("video model = %+v", view.VideoModel)
	}

	fallback := BuildSegmentViews(settings, BibleMeta{}, shots, segmentTestCasts(), []model.DramaSegment{{SegmentIndex: 0, VideoPrompt: "generated"}})
	if fallback[0].VideoPrompt != "generated" || fallback[0].Custom {
		t.Fatalf("generated prompt = %+v", fallback[0])
	}
	if fallback[0].PromptStatus != "queued" {
		t.Fatalf("default prompt status = %q", fallback[0].PromptStatus)
	}
	if fallback[0].VideoModel.LogicalModelID != "default-video" {
		t.Fatalf("fallback video model = %+v", fallback[0].VideoModel)
	}
	if fallback[0].AudioReferenceMode != "auto" {
		t.Fatalf("default audio mode = %q", fallback[0].AudioReferenceMode)
	}
}

func TestSegmentVideoChoice(t *testing.T) {
	fallback := ModelChoice{LogicalModelID: "fallback"}
	if got := SegmentVideoChoice(model.DramaSegment{VideoModelJSON: `{"channelId":"c","modelKey":"m"}`}, fallback); got.ChannelID != "c" {
		t.Fatalf("segment choice = %+v", got)
	}
	if got := SegmentVideoChoice(model.DramaSegment{}, fallback); got != fallback {
		t.Fatalf("fallback choice = %+v", got)
	}
	if got := SegmentVideoChoice(model.DramaSegment{VideoModelJSON: "{"}, fallback); got != fallback {
		t.Fatalf("invalid json choice = %+v", got)
	}
}

func TestShotCastIDs(t *testing.T) {
	shot := model.DramaShot{CastIDsJSON: `["c1","c2"]`, PropIDsJSON: `["p1"]`, SceneCastID: "sc1"}
	ids := ShotCastIDs(shot)
	want := []string{"c1", "c2", "p1", "sc1"}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	}
}

func TestStringListEncoding(t *testing.T) {
	if got := EncodeStringList(nil); got != "[]" {
		t.Fatalf("nil list = %q, want []", got)
	}
	round := DecodeStringList(EncodeStringList([]string{"a", "b"}))
	if len(round) != 2 || round[0] != "a" || round[1] != "b" {
		t.Fatalf("round trip = %v", round)
	}
	if DecodeStringList("{bad") != nil {
		t.Fatal("broken list must decode nil")
	}
}

func TestUpdateSegmentRequestHasChanges(t *testing.T) {
	if (UpdateSegmentRequest{}).HasChanges() {
		t.Fatal("empty request must not report changes")
	}
	prompt := "manual"
	empty := []string{}
	images := []model.DramaReferenceImage{}
	cases := []UpdateSegmentRequest{
		{VideoPromptOverride: &prompt},
		{ReferenceCastIDs: &empty},
		{AutoReferences: true},
		{ReferenceImages: &images},
		{AudioCastIDs: &empty},
		{AutoAudioReferences: true},
	}
	for i, req := range cases {
		if !req.HasChanges() {
			t.Fatalf("case %d must report changes", i)
		}
	}
}
