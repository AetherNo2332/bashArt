package shortplay

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestTaskMetadataMapOmitsEmptyIdentity(t *testing.T) {
	metadata := TaskMetadata{Source: "shortplay_asset_image", DomainProjectID: "project-1", ShortplayID: "sp-1", JobID: "job-1", AssetID: 3}
	value := metadata.Map()
	if value["source"] != "shortplay_asset_image" || value["shortplayJobId"] != "job-1" || value["assetId"] != 3 {
		t.Fatalf("metadata = %+v", value)
	}
	empty := TaskMetadata{}.Map()
	if len(empty) != 0 {
		t.Fatalf("empty metadata must stay empty, got %+v", empty)
	}
}

func TestExtractTaskInputCarriesSystemPromptAndChannel(t *testing.T) {
	input := ExtractTaskInput(ModelChoice{ChannelID: "channel-1", ModelKey: "model-1"}, TaskMetadata{
		Source: "shortplay_extract", DomainProjectID: "project-1", JobID: "job-1",
	}, "high", 8192)
	if input["mode"] != "text" {
		t.Fatalf("mode = %v", input["mode"])
	}
	config, _ := input["config"].(map[string]any)
	if config["systemPrompt"] != ExtractSystemPrompt || config["channelId"] != "channel-1" || config["model"] != "model-1" {
		t.Fatalf("config = %+v", config)
	}
	options, _ := input["textOptions"].(map[string]any)
	if options["thinkingLevel"] != "high" || options["maxOutputTokens"] != 8192 || options["stream"] != true {
		t.Fatalf("textOptions = %+v", options)
	}
	metadata, _ := input["metadata"].(map[string]any)
	if metadata["shortplayJobId"] != "job-1" {
		t.Fatalf("metadata = %+v", metadata)
	}
}

func TestAssetTaskInputsMergeChannelSelection(t *testing.T) {
	choice := ModelChoice{ChannelID: "channel-1", ModelKey: "model-1"}
	image := AssetImageTaskInput(choice, "画一张图", map[string]any{"count": "1"}, TaskMetadata{
		Source: "shortplay_asset_image", ShortplayID: "sp-1", JobID: "job-1", AssetID: 2,
	})
	if image["mode"] != "image" || image["prompt"] != "画一张图" {
		t.Fatalf("image input = %+v", image)
	}
	config, _ := image["config"].(map[string]any)
	if config["count"] != "1" || config["channelModelKey"] != "model-1" {
		t.Fatalf("image config = %+v", config)
	}
	audio := AssetAudioTaskInput(choice, "低音", TaskMetadata{Source: "shortplay_asset_audio", JobID: "job-2"})
	audioConfig, _ := audio["config"].(map[string]any)
	if audio["mode"] != "audio" || audioConfig["audioFormat"] != "mp3" || audioConfig["model"] != "model-1" {
		t.Fatalf("audio input = %+v", audio)
	}
}

func TestAssetHintsAndEpisodeBindings(t *testing.T) {
	rows := []model.ShortplayAsset{
		{ID: 1, Kind: AssetCharacter, Name: "林默", AliasesJSON: `["小林"]`, EpisodeNumbersJSON: `[1,2]`},
		{ID: 2, Kind: AssetProp, Name: "令牌", EpisodeNumbersJSON: `[2]`},
	}
	hints := AssetHints(rows)
	if len(hints) != 2 || hints[0].Aliases[0] != "小林" {
		t.Fatalf("hints = %+v", hints)
	}
	if ids := EpisodeAssetIDs(rows, 2); len(ids) != 2 || ids[0] != 1 || ids[1] != 2 {
		t.Fatalf("episode ids = %+v", ids)
	}
	if merged := MergeInts([]int{2, 1}, []int{2, 3}); len(merged) != 3 || merged[0] != 1 || merged[2] != 3 {
		t.Fatalf("merged = %+v", merged)
	}
	if encoded := EncodeInts([]int{2, 1}); encoded != "[2,1]" {
		t.Fatalf("encoded = %s", encoded)
	}
}
