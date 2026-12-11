package generation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCapabilityCatalogEntriesAreComplete(t *testing.T) {
	controls := map[CapabilityOptionControl]bool{}
	for _, control := range CapabilityOptionControls() {
		controls[control] = true
	}
	seen := map[string]bool{}
	for _, option := range CapabilityOptions() {
		if option.Name == "" || option.Task == "" || option.Kind == "" || len(option.Modes) == 0 {
			t.Fatalf("目录条目缺少必填描述: %+v", option)
		}
		if seen[option.Name] {
			t.Fatalf("目录条目重复: %s", option.Name)
		}
		seen[option.Name] = true
		if option.Kind != "string" && option.Kind != "number" && option.Kind != "boolean" {
			t.Fatalf("未知 kind: %+v", option)
		}
		if !controls[option.Control] {
			t.Fatalf("未知 control: %+v", option)
		}
		for _, mode := range option.Modes {
			if mode != "image" && mode != "video" && mode != "audio" {
				t.Fatalf("未知模式 %q: %+v", mode, option)
			}
		}
	}
}

func TestCapabilityCatalogKeepsOnlyFourAudioOptions(t *testing.T) {
	audio := []string{}
	for _, option := range CapabilityOptions() {
		if option.Modes[0] == "audio" {
			audio = append(audio, option.Name)
		}
	}
	want := []string{"audioVoice", "audioFormat", "audioSpeed", "audioInstructions"}
	if len(audio) != len(want) {
		t.Fatalf("音频选项 = %v, want %v", audio, want)
	}
	for index := range want {
		if audio[index] != want[index] {
			t.Fatalf("音频选项 = %v, want %v", audio, want)
		}
	}
	for _, zombie := range []string{"audioLanguage", "audioDialect"} {
		if IsCapabilityOptionFor("audio", zombie) || IsProviderCapabilityOption(zombie) {
			t.Fatalf("僵尸字段 %q 仍被当作能力维度", zombie)
		}
	}
}

func TestCapabilityOptionRoutingDerivesFromCatalog(t *testing.T) {
	// text 维度恒为 false：systemPrompt 是请求内容，不是供应线路能力维度。
	for _, name := range []string{"size", "quality", "audioVoice", "systemPrompt", "fpsBand"} {
		if IsCapabilityOptionFor("text", name) {
			t.Fatalf("text 维度不应声明选项 %q", name)
		}
	}
	// fpsBand 是视频计费档位：参与路由，但不是用户可选合同字段。
	if !IsCapabilityOptionFor("video", "fpsBand") || !IsProviderCapabilityOption("fpsBand") {
		t.Fatal("fpsBand 必须仍参与视频路由")
	}
	option, ok := CapabilityOptionFor("fpsBand")
	if !ok || option.ContractField {
		t.Fatalf("fpsBand 不应进入生成合同: %+v", option)
	}
	// count 与 fpsBand 同构：保留在目录里让路由与参数袋默认值继续成立，但不进合同产物。
	// 删掉目录条目会让 IsCapabilityOptionFor("image", "count") 变 false，创作平台带 count
	// 的请求会被 generation_runtime_rules 的 default 分支硬拒。
	if !IsCapabilityOptionFor("image", "count") || !IsProviderCapabilityOption("count") {
		t.Fatal("count 必须仍参与图片路由")
	}
	countOption, ok := CapabilityOptionFor("count")
	if !ok || countOption.ContractField {
		t.Fatalf("count 不应进入生成合同: %+v", countOption)
	}
	// 模式归属来自目录，而不是调用方另写一份。
	if IsCapabilityOptionFor("image", "audioVoice") || IsCapabilityOptionFor("audio", "size") {
		t.Fatal("模式归属与目录不一致")
	}
	if !IsCapabilityOptionFor("image", "size") || !IsCapabilityOptionFor("video", "size") {
		t.Fatal("size 应同时适用于 image 与 video")
	}
}

func TestCapabilityCatalogConstraints(t *testing.T) {
	voice, _ := CapabilityOptionFor("audioVoice")
	if !voice.Constraint.AllowEmpty {
		t.Fatal("audioVoice 必须允许空串（走渠道默认音色）")
	}
	for _, name := range []string{"size", "audioFormat", "audioSpeed", "audioInstructions", "durationSeconds"} {
		option, ok := CapabilityOptionFor(name)
		if !ok {
			t.Fatalf("目录缺少 %s", name)
		}
		if option.Constraint.AllowEmpty {
			t.Fatalf("%s 不应允许空串", name)
		}
	}
	speed, _ := CapabilityOptionFor("audioSpeed")
	if speed.Constraint.Min == nil || *speed.Constraint.Min != 0.25 || speed.Constraint.Max == nil || *speed.Constraint.Max != 4 || speed.Constraint.Step == nil || *speed.Constraint.Step != 0.05 {
		t.Fatalf("audioSpeed 窗口不正确: %+v", speed.Constraint)
	}
	// count 不再是合同字段，但约束仍留在目录里：路由匹配与参数袋默认值回填都读它。
	count, _ := CapabilityOptionFor("count")
	if count.Constraint.Min == nil || *count.Constraint.Min != 1 || count.Constraint.Max == nil || *count.Constraint.Max != 100 || count.Constraint.Step == nil || *count.Constraint.Step != 1 {
		t.Fatalf("count 窗口不正确: %+v", count.Constraint)
	}
	if count.Constraint.AllowEmpty {
		t.Fatalf("count 不应允许空串: %+v", count.Constraint)
	}
	if count.ContractField {
		t.Fatal("count 是画布拆单数，不是生成合同字段")
	}
	// 渠道声明的值域不能冻结进目录。
	for _, name := range []string{"quality", "imageResolution", "audioFormat", "size"} {
		option, _ := CapabilityOptionFor(name)
		if len(option.Constraint.Values) != 0 {
			t.Fatalf("%s 的值域来自渠道能力，不能写进目录: %+v", name, option.Constraint.Values)
		}
	}
}

func TestAudioStaticValueDomainsAreComplete(t *testing.T) {
	assertStrings := func(name string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("%s = %v, want %v", name, got, want)
			}
		}
	}
	assertStrings("OpenAI 音色", OpenAIAudioVoiceIDs(), []string{"alloy", "ash", "ballad", "coral", "echo", "fable", "nova", "onyx", "sage", "shimmer", "verse", "marin", "cedar"})
	assertStrings("OpenAI 格式", OpenAIAudioFormatValues(), []string{"mp3", "wav", "opus", "aac", "flac", "pcm"})
	assertStrings("豆包格式", DoubaoAudioFormatValues(), []string{"mp3", "wav", "ogg_opus", "pcm"})

	voices := DoubaoAudioVoices()
	if len(voices) != 103 {
		t.Fatalf("豆包 1.0 音色表条数 = %d, want 103", len(voices))
	}
	seen := map[string]bool{}
	for index, voice := range voices {
		if voice.Value == "" || voice.Label == "" || voice.Scene == "" || voice.Language == "" {
			t.Fatalf("音色表第 %d 条缺少 value/label/scene/language: %+v", index, voice)
		}
		if seen[voice.Value] {
			t.Fatalf("音色表重复 value: %s", voice.Value)
		}
		seen[voice.Value] = true
	}
	if !seen[DoubaoDefaultAudioVoice()] {
		t.Fatalf("默认音色 %q 不在音色表中", DoubaoDefaultAudioVoice())
	}
	for _, retired := range []string{"zh_female_vv_uranus_bigtts", "zh_female_xiaohe_uranus_bigtts"} {
		if seen[retired] {
			t.Fatalf("2.0 音色 %s 不应进入 seed-audio-1.0 音色表", retired)
		}
	}

	limits := AudioSpeedLimits()
	speed, _ := CapabilityOptionFor("audioSpeed")
	if limits.Min != *speed.Constraint.Min || limits.Max != *speed.Constraint.Max || limits.Step != *speed.Constraint.Step {
		t.Fatalf("语速窗口与目录约束不一致: limits=%+v constraint=%+v", limits, speed.Constraint)
	}
	if limits.Default < limits.Min || limits.Default > limits.Max {
		t.Fatalf("语速默认值越界: %+v", limits)
	}
}

// TestAudioValueDomainsMatchGeneratedTypeScript 锁定后端目录值 = 前端生成物值。
// 生成物由 canvas/contract 的 go generate 产出；跳过它直接改前端常量会被这里拦住。
func TestAudioValueDomainsMatchGeneratedTypeScript(t *testing.T) {
	path := filepath.Join("..", "..", "..", "web", "src", "lib", "canvas", "generation-contract.generated.ts")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取生成物失败（先运行 go generate ./internal/canvas/contract）: %v", err)
	}
	source := string(content)
	arrayOf := func(name string) []string {
		t.Helper()
		marker := "export const " + name + " = "
		start := strings.Index(source, marker)
		if start < 0 {
			t.Fatalf("生成物缺少 %s", name)
		}
		start += len(marker)
		end := strings.Index(source[start:], " as const;")
		if end < 0 {
			t.Fatalf("%s 不是 as const 数组", name)
		}
		var values []string
		if err := json.Unmarshal([]byte(source[start:start+end]), &values); err != nil {
			t.Fatalf("解析 %s 失败: %v", name, err)
		}
		return values
	}
	assertSame := func(name string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("生成物 %s = %v, 目录 = %v", name, got, want)
		}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("生成物 %s = %v, 目录 = %v", name, got, want)
			}
		}
	}
	assertSame("OPENAI_AUDIO_VOICE_IDS", arrayOf("OPENAI_AUDIO_VOICE_IDS"), OpenAIAudioVoiceIDs())
	assertSame("OPENAI_AUDIO_FORMAT_VALUES", arrayOf("OPENAI_AUDIO_FORMAT_VALUES"), OpenAIAudioFormatValues())
	assertSame("DOUBAO_AUDIO_FORMAT_VALUES", arrayOf("DOUBAO_AUDIO_FORMAT_VALUES"), DoubaoAudioFormatValues())

	marker := "export const DOUBAO_AUDIO_VOICES: AudioVoiceOption[] = "
	start := strings.Index(source, marker)
	if start < 0 {
		t.Fatal("生成物缺少 DOUBAO_AUDIO_VOICES")
	}
	start += len(marker)
	end := strings.Index(source[start:], ";\n")
	if end < 0 {
		t.Fatal("DOUBAO_AUDIO_VOICES 缺少结束分号")
	}
	var voices []DoubaoAudioVoice
	if err := json.Unmarshal([]byte(source[start:start+end]), &voices); err != nil {
		t.Fatalf("解析 DOUBAO_AUDIO_VOICES 失败: %v", err)
	}
	want := DoubaoAudioVoices()
	if len(voices) != len(want) {
		t.Fatalf("生成物音色表条数 = %d, 目录 = %d", len(voices), len(want))
	}
	for index := range want {
		if voices[index] != want[index] {
			t.Fatalf("生成物音色表第 %d 条 = %+v, 目录 = %+v", index, voices[index], want[index])
		}
	}
	limitMarker := "export const AUDIO_SPEED_LIMITS = "
	limitStart := strings.Index(source, limitMarker)
	if limitStart < 0 {
		t.Fatal("生成物缺少 AUDIO_SPEED_LIMITS")
	}
	limitStart += len(limitMarker)
	limitEnd := strings.Index(source[limitStart:], " as const;")
	if limitEnd < 0 {
		t.Fatal("AUDIO_SPEED_LIMITS 不是 as const 对象")
	}
	var generated AudioSpeedLimitsSpec
	if err := json.Unmarshal([]byte(source[limitStart:limitStart+limitEnd]), &generated); err != nil {
		t.Fatalf("解析 AUDIO_SPEED_LIMITS 失败: %v", err)
	}
	if generated != AudioSpeedLimits() {
		t.Fatalf("生成物语速窗口 = %+v, 目录 = %+v", generated, AudioSpeedLimits())
	}
	if !strings.Contains(source, "\""+DoubaoDefaultAudioVoice()+"\"") {
		t.Fatalf("生成物缺少默认音色 %q", DoubaoDefaultAudioVoice())
	}
}

func TestAudioStaticValueDomainAccessorsReturnCopies(t *testing.T) {
	ids := OpenAIAudioVoiceIDs()
	ids[0] = "mutated"
	if OpenAIAudioVoiceIDs()[0] == "mutated" {
		t.Fatal("音色 ID 访问器返回了内部切片")
	}
	voices := DoubaoAudioVoices()
	voices[0].Label = "mutated"
	if DoubaoAudioVoices()[0].Label == "mutated" {
		t.Fatal("音色表访问器返回了内部切片")
	}
}
