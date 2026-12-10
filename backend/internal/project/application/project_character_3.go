package application

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
)

func (s *Runtime) characterCardVersion(userID string, version *model.AssetVersion) (CharacterCardSummary, error) {
	return ReadCharacterCardVersion(s.store, userID, version)
}

func (s *Runtime) characterAssetDetail(userID string, asset *model.Asset) (CharacterAssetSummary, error) {
	if asset == nil || asset.Category != model.AssetCategoryCharacter || asset.Kind != "entity" {
		return CharacterAssetSummary{}, kernel.BadAuthRequest("角色资产不可用")
	}
	versions, err := s.store.AssetVersions(asset.ID)
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	card, err := s.characterCard(userID, asset)
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	storageKey, previewText, source, durationMs := projectmod.AssetPreview(asset.PayloadJSON)
	return CharacterAssetSummary{Asset: ProjectAssetSummary{ID: asset.ID, Title: asset.Title, MediaType: asset.Kind, Category: asset.Category, Status: asset.Status, PrimaryVersionID: asset.PrimaryVersionID, VersionCount: len(versions), Usages: []string{}, StorageKey: storageKey, PreviewText: previewText, DurationMs: durationMs, UpdatedAt: asset.UpdatedAt, Source: source, Character: &card}, Character: card}, nil
}

func (s *Runtime) characterRepresentationsForResources(userID, taskID, imageResourceID string, now time.Time) ([]model.AssetRepresentation, error) {
	imageResourceID = strings.TrimSpace(imageResourceID)
	if imageResourceID == "" {
		return nil, nil
	}
	resource, err := s.store.ResourceForUser(userID, imageResourceID)
	if err != nil || resource == nil || resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
		return nil, kernel.WrapAppError(400, "角色形象资源不可用", err)
	}
	metadata, _ := json.Marshal(map[string]any{"source": "character_image"})
	return []model.AssetRepresentation{
		{ID: kernel.NewID(), TaskID: taskID, ResourceID: imageResourceID, MediaType: "image", Role: "turnaround_sheet", MetadataJSON: string(metadata), CreatedAt: now},
		{ID: kernel.NewID(), TaskID: taskID, ResourceID: imageResourceID, MediaType: "image", Role: "primary", MetadataJSON: string(metadata), CreatedAt: now},
	}, nil
}

func (s *Runtime) characterRepresentationsForInputs(userID string, inputs []CharacterRepresentationInput, taskID string, now time.Time) ([]model.AssetRepresentation, error) {
	if len(inputs) == 0 || len(inputs) > 8 {
		return nil, kernel.BadAuthRequest("角色形象数量必须在 1 到 8 之间")
	}
	roles := make(map[string]struct{}, len(inputs))
	result := make([]model.AssetRepresentation, 0, len(inputs))
	for _, input := range inputs {
		role := strings.TrimSpace(input.Role)
		if !projectmod.ValidCharacterRepresentationRole(role) {
			return nil, kernel.BadAuthRequest("不支持的角色形象视角")
		}
		if _, exists := roles[role]; exists {
			return nil, kernel.BadAuthRequest("同一角色形象视角不能重复")
		}
		roles[role] = struct{}{}
		resourceID := strings.TrimSpace(input.ResourceID)
		resource, err := s.store.ResourceForUser(userID, resourceID)
		if err != nil || resource == nil || resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
			return nil, kernel.WrapAppError(400, "角色形象资源不可用", err)
		}
		metadata, marshalErr := json.Marshal(input.Metadata)
		if marshalErr != nil {
			return nil, kernel.BadAuthRequest("角色形象元数据格式无效")
		}
		origin := map[string]any{}
		_ = decodeJSON(metadata, &origin)
		if sourceID, canvasID := kernel.StringValue(origin["sourceNodeId"]), kernel.StringValue(origin["sourceCanvasId"]); sourceID != "" || canvasID != "" {
			if err := s.host.ValidateCharacterRepresentationOrigin(userID, canvasID, sourceID, resourceID); err != nil {
				return nil, err
			}
		}
		result = append(result, model.AssetRepresentation{ID: kernel.NewID(), TaskID: taskID, ResourceID: resourceID, MediaType: "image", Role: role, MetadataJSON: string(metadata), CreatedAt: now})
	}
	return result, nil
}

func (s *Runtime) characterVoiceForResource(userID, resourceID, voiceName, instructions string, now time.Time) (*model.CharacterVoiceBinding, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return nil, nil
	}
	resource, err := s.store.ResourceForUser(userID, resourceID)
	if err != nil || resource == nil || resource.Kind != "audio" || resource.Status != model.ResourceStatusReady || !isSupportedVoiceSampleMimeType(resource.MimeType) {
		return nil, kernel.WrapAppError(400, "请选择已上传完成的支持格式音频：MP3、WAV、M4A/AAC、FLAC、OGG/Opus 或 WebM", err)
	}
	profile, profileErr := s.store.VoiceProfileBySampleResource(userID, resourceID)
	if profileErr == nil {
		if err := s.renameSampleVoiceProfile(userID, profile, voiceName); err != nil {
			return nil, err
		}
	}
	if profileErr != nil {
		if !errors.Is(profileErr, ErrNotFound) {
			return nil, profileErr
		}
		voiceName = strings.TrimSpace(voiceName)
		if voiceName == "" {
			voiceName = "上传声音 · " + resourceID[:min(8, len(resourceID))]
		}
		profile = &model.VoiceProfile{ID: kernel.NewID(), UserID: userID, Name: voiceName, Provider: "user_upload", VoiceKey: "sample:" + resourceID, Language: "按样本使用", Timbre: "用户上传样本", SampleResourceID: resourceID, CompatibleModelsJSON: "[]", Status: "active", CreatedAt: now, UpdatedAt: now}
		if err := s.store.CreateVoiceProfile(profile); err != nil {
			return nil, err
		}
	}
	return &model.CharacterVoiceBinding{ID: kernel.NewID(), VoiceProfileID: profile.ID, Instructions: strings.TrimSpace(instructions), CreatedAt: now, UpdatedAt: now}, nil
}

func (s *Runtime) renameSampleVoiceProfile(userID string, profile *model.VoiceProfile, voiceName string) error {
	voiceName = kernel.TruncateRunes(strings.TrimSpace(voiceName), 160)
	if profile == nil || profile.Provider != "user_upload" || voiceName == "" || voiceName == profile.Name {
		return nil
	}
	if err := s.store.RenameVoiceProfile(userID, profile.ID, voiceName); err != nil {
		return err
	}
	profile.Name = voiceName
	return nil
}

func (s *Runtime) characterVoiceForProfile(userID, profileID, instructions string, now time.Time) (*model.CharacterVoiceBinding, error) {
	profile, err := s.store.VoiceProfileForUser(userID, strings.TrimSpace(profileID))
	if err != nil || profile == nil || profile.Status != "active" {
		return nil, kernel.WrapAppError(400, "选择的声音素材不可用", err)
	}
	return &model.CharacterVoiceBinding{ID: kernel.NewID(), VoiceProfileID: profile.ID, Instructions: strings.TrimSpace(instructions), CreatedAt: now, UpdatedAt: now}, nil
}
