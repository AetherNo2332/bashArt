package preset

import (
	"encoding/json"
	"fmt"
	"strings"

	agentprewarm "yingce/backend/internal/agent/prewarm"
)

// FileName 是技能包里可选的配方文件。
const FileName = "presets.json"

// FileVersion 是配方文件版本门：版本号不符整份跳过（回落全量），不做向前兼容猜测。
const FileVersion = 1

// Preset 是一份子工序或主会话配方。Name 是 conversation_create 的 taskProfile
// 取值；MainSession 标记技能对人类新会话的声明。
type Preset struct {
	Name        string              `json:"name"`
	Title       string              `json:"title,omitempty"`
	MainSession bool                `json:"mainSession,omitempty"`
	Tools       []string            `json:"tools"`
	NodeTypes   []string            `json:"nodeTypes,omitempty"`
	Prewarm     []agentprewarm.Tool `json:"prewarm,omitempty"`
}

// File 是一份 presets.json。
type File struct {
	Version int      `json:"version"`
	Presets []Preset `json:"presets"`
}

// ParseFile 解析配方文件；版本不符与语法错误都返回 error，由调用方降级为
// "这份技能没有配方"，不阻断建 run。
func ParseFile(raw string) (File, error) {
	var parsed File
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &parsed); err != nil {
		return File{}, err
	}
	if parsed.Version != FileVersion {
		return File{}, fmt.Errorf("配方文件版本不支持：%d", parsed.Version)
	}
	return parsed, nil
}

// Candidate 是一份已读取、非二进制的配方文件内容及其来源技能。
type Candidate struct {
	SkillID string
	Content string
}

// Resolve 按配方名在候选文件里查找：按候选顺序取第一份同名配方。未命中或任何
// 候选不可解析都返回 reason（供注入消息说明去向），调用方据此回落全量工具。
func Resolve(candidates []Candidate, name string) (resolved *Preset, sourceSkill string, reason string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, "", ""
	}
	if len(candidates) == 0 {
		return nil, "", "本会话没有挂载任何技能（配方只能声明在挂载的技能里）"
	}
	var notes []string
	for _, candidate := range candidates {
		parsed, err := ParseFile(candidate.Content)
		if err != nil {
			notes = append(notes, candidate.SkillID+" 的配方文件无法解析")
			continue
		}
		for index := range parsed.Presets {
			if strings.TrimSpace(parsed.Presets[index].Name) != name {
				continue
			}
			found := parsed.Presets[index]
			return &found, candidate.SkillID, ""
		}
	}
	if len(notes) > 0 {
		return nil, "", strings.Join(notes, "；")
	}
	return nil, "", "挂载技能里没有名为「" + name + "」的配方"
}
