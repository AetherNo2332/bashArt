// Package rubric owns the immutable rule payload of critique: strict parsing,
// validation and the scene -> specialized dimension selection. It is a pure
// value package with no IO and no dependency on any capability.
package rubric

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"bashart/backend/modules/critique/api"
)

const (
	maxScenes     = 16
	maxDimensions = 12
	maxIDLength   = 64
	maxNameLength = 120
)

// Parse decodes one immutable rubric payload strictly and validates it.
func Parse(payload []byte) (api.Rubric, error) {
	var r api.Rubric
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return api.Rubric{}, fmt.Errorf("%w: rubric: %v", api.ErrInvalid, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return api.Rubric{}, fmt.Errorf("%w: rubric has trailing content", api.ErrInvalid)
	}
	if err := Validate(r); err != nil {
		return api.Rubric{}, err
	}
	return r, nil
}

// ParseVersion checks the persisted version envelope against its payload.
func ParseVersion(rv api.RubricVersion) (api.Rubric, error) {
	if strings.TrimSpace(rv.Version) == "" {
		return api.Rubric{}, fmt.Errorf("%w: rubric version is empty", api.ErrInvalid)
	}
	r, err := Parse(rv.Payload)
	if err != nil {
		return api.Rubric{}, err
	}
	if r.Version != rv.Version {
		return api.Rubric{}, fmt.Errorf("%w: rubric envelope version %q does not match payload version %q",
			api.ErrInvalid, rv.Version, r.Version)
	}
	return r, nil
}

// Validate checks the rubric shape and the single-source dimension references.
func Validate(r api.Rubric) error {
	if r.Format != api.RubricFormatV1 {
		return fmt.Errorf("%w: rubric.format must be %q", api.ErrInvalid, api.RubricFormatV1)
	}
	if err := validVersion(r.Version); err != nil {
		return fmt.Errorf("%w: rubric.version: %v", api.ErrInvalid, err)
	}
	if len(r.Scenes) == 0 || len(r.Scenes) > maxScenes {
		return fmt.Errorf("%w: rubric must declare 1..%d scenes", api.ErrInvalid, maxScenes)
	}
	if len(r.Dimensions) == 0 || len(r.Dimensions) > maxDimensions {
		return fmt.Errorf("%w: rubric must declare 1..%d dimensions", api.ErrInvalid, maxDimensions)
	}
	dims := make(map[string]struct{}, len(r.Dimensions))
	for i, d := range r.Dimensions {
		if err := validID(d.ID); err != nil {
			return fmt.Errorf("%w: dimensions[%d].id: %v", api.ErrInvalid, i, err)
		}
		if _, dup := dims[d.ID]; dup {
			return fmt.Errorf("%w: dimensions[%d] duplicates id %q", api.ErrInvalid, i, d.ID)
		}
		dims[d.ID] = struct{}{}
		if strings.TrimSpace(d.Title) == "" || len([]rune(d.Title)) > maxNameLength {
			return fmt.Errorf("%w: dimensions[%d].title is required and bounded", api.ErrInvalid, i)
		}
	}
	scenes := make(map[string]struct{}, len(r.Scenes))
	for i, s := range r.Scenes {
		if err := validID(s.ID); err != nil {
			return fmt.Errorf("%w: scenes[%d].id: %v", api.ErrInvalid, i, err)
		}
		if _, dup := scenes[s.ID]; dup {
			return fmt.Errorf("%w: scenes[%d] duplicates id %q", api.ErrInvalid, i, s.ID)
		}
		scenes[s.ID] = struct{}{}
		if strings.TrimSpace(s.Title) == "" || len([]rune(s.Title)) > maxNameLength {
			return fmt.Errorf("%w: scenes[%d].title is required and bounded", api.ErrInvalid, i)
		}
		if len(s.Dimensions) == 0 {
			return fmt.Errorf("%w: scenes[%d].dimensions must not be empty", api.ErrInvalid, i)
		}
		seen := make(map[string]struct{}, len(s.Dimensions))
		for j, id := range s.Dimensions {
			if _, ok := dims[id]; !ok {
				return fmt.Errorf("%w: scenes[%d].dimensions[%d] references unknown dimension %q",
					api.ErrInvalid, i, j, id)
			}
			if _, dup := seen[id]; dup {
				return fmt.Errorf("%w: scenes[%d].dimensions[%d] duplicates dimension %q",
					api.ErrInvalid, i, j, id)
			}
			seen[id] = struct{}{}
		}
	}
	return nil
}

// ForScene returns the ordered specialized dimensions selected for a scene.
func ForScene(r api.Rubric, sceneID string) ([]api.DimensionSpec, error) {
	byID := make(map[string]api.DimensionSpec, len(r.Dimensions))
	for _, d := range r.Dimensions {
		byID[d.ID] = d
	}
	for _, s := range r.Scenes {
		if s.ID != sceneID {
			continue
		}
		out := make([]api.DimensionSpec, 0, len(s.Dimensions))
		for _, id := range s.Dimensions {
			d, ok := byID[id]
			if !ok {
				return nil, fmt.Errorf("%w: scene %q references unknown dimension %q", api.ErrInvalid, sceneID, id)
			}
			out = append(out, d)
		}
		return out, nil
	}
	return nil, fmt.Errorf("%w: unknown scene %q", api.ErrInvalid, sceneID)
}

// DimensionIDs returns the ordered dimension ids selected for a scene.
func DimensionIDs(r api.Rubric, sceneID string) ([]string, error) {
	dims, err := ForScene(r, sceneID)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(dims))
	for _, d := range dims {
		out = append(out, d.ID)
	}
	return out, nil
}

func validID(id string) error {
	if id == "" || len(id) > maxIDLength {
		return fmt.Errorf("must be 1..%d characters", maxIDLength)
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' && r != '_' && r != '.' {
			return fmt.Errorf("must use lowercase letters, digits, '-', '_' or '.'")
		}
	}
	return nil
}

// validVersion accepts the namespaced version vocabulary ("critique-rubric/v1")
// in addition to the identifier characters.
func validVersion(version string) error {
	if version == "" || len(version) > maxIDLength {
		return fmt.Errorf("must be 1..%d characters", maxIDLength)
	}
	for _, r := range version {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' && r != '_' && r != '.' && r != '/' {
			return fmt.Errorf("must use lowercase letters, digits, '-', '_', '.' or '/'")
		}
	}
	return nil
}

// Default is the versioned rule set seeded through CritiqueStore.PutRubric.
func Default() api.RubricVersion {
	r := api.Rubric{
		Format:  api.RubricFormatV1,
		Version: api.DefaultRubricVersion,
		Scenes: []api.SceneSpec{
			{ID: "portrait", Title: "人物肖像", Description: "以人物、姿态或面部表达为核心的图片", Dimensions: []string{"composition", "lighting", "color", "subject", "integrity"}},
			{ID: "landscape", Title: "自然环境", Description: "以风景、建筑、环境氛围为核心的图片", Dimensions: []string{"composition", "lighting", "color", "integrity"}},
			{ID: "product", Title: "商品静物", Description: "以商品、静物或产品展示为核心的图片", Dimensions: []string{"composition", "lighting", "color", "integrity"}},
			{ID: "illustration", Title: "插画概念", Description: "以插画、概念设计或风格化视觉为核心的图片", Dimensions: []string{"composition", "color", "subject", "integrity"}},
			{ID: "general", Title: "通用图片", Description: "无法归入以上类别或场景信息不足的图片", Dimensions: []string{"composition", "lighting", "color", "subject", "integrity"}},
		},
		Dimensions: []api.DimensionSpec{
			{ID: "composition", Title: "构图", Guidance: "检查视觉重心、主体位置、画幅平衡、引导线与留白，指出最强与最弱的构图选择。",
				Checks: []string{"主体是否位于有效的视觉重心", "前景、中景、背景层次是否清楚", "留白与裁切是否服务于创作意图"}},
			{ID: "lighting", Title: "光影", Guidance: "检查曝光、光比、光源方向、阴影与高光，以及光影是否服务于主体和氛围。",
				Checks: []string{"曝光与动态范围是否合理", "光源方向是否一致、可信", "阴影与高光是否保留细节"}},
			{ID: "color", Title: "色彩", Guidance: "检查色彩搭配、饱和度、明度对比和色调统一性，是否出现脏色或明显偏色。",
				Checks: []string{"主色与辅色是否协调", "饱和度与明度对比是否合适", "色调是否统一并服务场景氛围"}},
			{ID: "subject", Title: "主体", Guidance: "检查主体焦点、结构、材质、比例与细节的一致性，是否能一眼读出主题。",
				Checks: []string{"主体是否清晰可辨", "结构、比例与材质是否可信", "细节是否支撑主题表达"}},
			{ID: "integrity", Title: "完整性", Guidance: "检查生成瑕疵、畸变、错误文字、异常肢体与无意重复等影响成片完整性的问题。",
				Checks: []string{"是否存在畸变、伪影或意外元素", "文字、标识与重复纹理是否自然", "画面边缘与接缝是否完整"}},
		},
	}
	payload, _ := json.Marshal(r)
	return api.RubricVersion{Version: api.DefaultRubricVersion, Payload: payload}
}
