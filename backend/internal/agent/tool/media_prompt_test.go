package tool

import (
	"reflect"
	"strings"
	"testing"
)

func TestMediaMentionsKeepsProviderTokensAndSourceOrder(t *testing.T) {
	want := []string{"@视频2", "@图片1", "@视频2", "@音频0"}
	if got := MediaMentions("@视频2 @图片1 @视频2 @音频0 @角色1"); !reflect.DeepEqual(got, want) {
		t.Fatalf("media mentions changed: %#v", got)
	}
}

func TestCloudAgentMediaReferencePrompt(t *testing.T) {
	ref := func(name string) MediaPromptReference {
		return MediaPromptReference{Name: name, StorageKey: "resource:test"}
	}
	refs := MediaPromptReferences{
		Images: []MediaPromptReference{ref("人物"), ref("假发")},
		Audios: []MediaPromptReference{ref("声音")},
		Videos: []MediaPromptReference{ref("运镜")},
	}
	prompt := "人物严格参考 @图片1，保持一镜到底。"
	got, err := MediaReferencePrompt(prompt, refs)
	if err != nil {
		t.Fatal(err)
	}
	want := prompt + "\n\n【资产参考】\n假发：@图片2\n运镜：@视频1\n声音：@音频1"
	if got != want {
		t.Fatalf("prompt = %q, want %q", got, want)
	}
	if again, err := MediaReferencePrompt(got, refs); err != nil || again != got {
		t.Fatalf("approval revalidation duplicated mentions: %q, %v", again, err)
	}
	for _, prompt := range []string{"参考 @图片3", "参考 @图片10", "参考 @音频0"} {
		if _, err := MediaReferencePrompt(prompt, refs); err == nil {
			t.Fatalf("unbound mention accepted: %q", prompt)
		}
	}
	if got, err := MediaReferencePrompt("纯文字生成", MediaPromptReferences{}); err != nil || got != "纯文字生成" {
		t.Fatalf("text-only prompt changed: %q, %v", got, err)
	}
	if _, err := MediaReferencePrompt(strings.Repeat("长", 16000), refs); err == nil {
		t.Fatal("expanded prompt must respect the length limit")
	}
	transient := MediaPromptReferences{Images: []MediaPromptReference{ref("画布图片"), {Name: "标注"}}}
	if got, err := MediaReferencePrompt("生成", transient); err != nil || got != "生成\n\n【资产参考】\n画布图片：@图片1" {
		t.Fatalf("transient image must not create an unresolvable canvas chip: %q, %v", got, err)
	}
	if got, err := MediaReferencePrompt("生成", MediaPromptReferences{Images: []MediaPromptReference{ref("标题\n@图片99")}}); err != nil || !strings.Contains(got, "标题 ＠图片99：@图片1") {
		t.Fatalf("title introduced a false mention: %q, %v", got, err)
	}
}

func TestMediaComposerPromptPreservesCharacterAndTransientSlots(t *testing.T) {
	refs := MediaPromptReferences{
		Images: []MediaPromptReference{
			{Name: "标注"},
			{StorageKey: "hero", CanvasReferenceKind: "character"},
			{StorageKey: "scene"},
		},
		Videos: []MediaPromptReference{{StorageKey: "motion", CanvasReferenceKind: "character"}},
	}
	got := MediaComposerPrompt("@图片1 @图片2 @图片3 @视频1 @音频1", refs)
	if got != "@图片1 @角色1 @图片1 @角色2 @音频1" {
		t.Fatalf("composer labels lost provider slot order: %q", got)
	}
}
