// 节点字段读投影：把生成合同里的「执行形态」投影成 Agent 可读的语义值。
//
// 两个例外必须在这里收口，而不是散落到每个读命令：
//   - aspectRatio：本地合同 options.size 承载比例或精确像素意图。模型只该看到比例：
//     读取 options.size，缺省时回落到旧版 metadata.size；值里带冒号按比例原样返回，
//     是像素则按当前模型 + 当前清晰度档位反查 preset.ratio。像素本身永不进 Agent 面，
//     写投影也只接受比例，不接受像素。
//   - params：图片参数的 schema 只暴露中央策略白名单里的创作参数，binding / pricing /
//     encoding / models 这类渠道与计价字段永远不进 Agent 视界。
//
// 模型能力解析失败时 fail-closed：比例返回空、schema 返回空列表、参数读成 {}。
// 不猜模型、不把像素当比例、不把未声明的参数透传出去。
//
// 4AI 适配：模型展示名不再读任何本地展示名目录，一律从 selectionId 派生——
// 服务端签发、用户绑定、经 model_list 目录解析，见 ModelDisplayName。
package app

import (
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

// canvasNodeFieldProjection 是节点字段读投影的依赖袋。service 可为 nil：此时只做
// 不依赖模型目录的投影（比例字符串原样、params 原样），像素反查与 schema 返回空。
type canvasNodeFieldProjection struct {
	service *Service
	// userID 是 selectionId 的签发主体；只有同用户的凭证才允许解析成展示名。
	userID string
}

// newCanvasNodeFieldProjection 复用既有模型解析方法。没有显式 Service 时用
// &Service{repo: repo}，与云 Agent 读路径的其余部分同源；routeCatalogTTL 给一分钟，
// 避免一次 get_state 对每个节点重载整份目录。
func newCanvasNodeFieldProjection(repo *repository.Repository, userID string, services ...*Service) *canvasNodeFieldProjection {
	var service *Service
	if len(services) > 0 {
		service = services[0]
	}
	if repo != nil {
		bound := &Service{repo: repo, routeCatalogTTL: time.Minute}
		if service != nil {
			bound.pluginRuntime = service.pluginRuntime
		}
		service = bound
	}
	return &canvasNodeFieldProjection{service: service, userID: userID}
}

// ModelDisplayName 把 selectionId 派生成单一模型展示名。
//
// v3 裁决：模型引用完全不重放，4AI 走 selectionId。这里不查任何本地展示名目录，
// 只走服务端签发的凭证解析 + 公共目录反查；签名不符、跨用户、目录变更一律返回空，
// 由调用方 fail-closed 退回原始 selectionId 文本，绝不编造语义名。
func (p *canvasNodeFieldProjection) ModelDisplayName(selectionID string) string {
	if p == nil || p.service == nil || strings.TrimSpace(selectionID) == "" {
		return ""
	}
	selection, err := p.service.resolveCloudAgentSelectionID(p.userID, selectionID)
	if err != nil {
		return ""
	}
	access, err := cloudAgentSelectionAccess(p.service.repo, p.userID)
	if err != nil {
		return ""
	}
	if selection.LogicalModelID != "" {
		models, err := p.service.PublicLogicalModels(access, nil)
		if err != nil {
			return ""
		}
		for _, model := range models {
			if model.ID == selection.LogicalModelID {
				return strings.TrimSpace(model.Name)
			}
		}
		return ""
	}
	catalog, err := p.service.ModelCatalog(access, nil)
	if err != nil {
		return ""
	}
	for _, channel := range catalog.Channels {
		if channel.ID != selection.ChannelID {
			continue
		}
		for _, model := range channel.Models {
			if model.ModelKey == selection.ChannelModelKey {
				return strings.TrimSpace(model.DisplayName)
			}
		}
	}
	return ""
}

// AspectRatioRead 读节点当前画幅的语义比例。
//
// image：options.size 是比例就原样返回；是当前模型当前档位的 preset 像素就反查
// preset.ratio；无模型、无预设或自定义像素返回空（像素不得漏给 Agent）。
// video：只接受当前模型 CapabilitySpec.Options["size"] 声明过的比例，不引入像素。
func (p *canvasNodeFieldProjection) aspectRatioRead(node map[string]any) (string, bool) {
	options, mode := canvasNodeGenerationOptions(node)
	value, _ := canvasNodeStoredSize(node)
	if value == "" || strings.EqualFold(value, "auto") {
		return "", false
	}
	switch mode {
	case "image":
		return p.imageAspectRatioRead(node, options, value, strings.Contains(value, ":"))
	case "video":
		return p.videoAspectRatioRead(node, value)
	}
	return "", false
}

// An empty projection grants a read only when the stored intent is also empty.
// Unknown pixel presets must never acquire replacement permission as "".
func canvasNodeStoredSize(node map[string]any) (string, bool) {
	options, _ := canvasNodeGenerationOptions(node)
	raw, exists := options["size"]
	if !exists {
		meta, _ := node["metadata"].(map[string]any)
		raw, exists = meta["size"]
	}
	if !exists {
		return "", true
	}
	value, valid := raw.(string)
	return strings.TrimSpace(value), valid
}

// ParamSchema 返回当前模型已启用、且被中央策略放行的图片参数。
func (p *canvasNodeFieldProjection) paramSchema(node map[string]any) ([]protocol.ImageParameter, error) {
	return p.imageParamSchema(node)
}

// ParamSchemaJSON 输出稳定 JSON：无参数时恒为 {"parameters":[]}，不输出 null。
func (p *canvasNodeFieldProjection) paramSchemaJSON(node map[string]any) (string, error) {
	return p.imageParamSchemaJSON(node)
}

// ParamRead 读合同里已落库的图片参数对象，并裁到当前模型 + 中央白名单的暴露面。
func (p *canvasNodeFieldProjection) paramRead(node map[string]any) (map[string]any, error) {
	return p.imageParamRead(node)
}

// ParamWrite 按当前模型暴露的参数 schema 校验并归一 params 对象。
func (p *canvasNodeFieldProjection) paramWrite(node map[string]any, values, base map[string]any, pruneHidden bool) (map[string]any, error) {
	return p.imageParamWrite(node, values, base, pruneHidden)
}

// AspectRatioWrite 校验 Agent 写入的画幅比例并返回规范值。
//
// 空值与 auto 表示清空、回落到创建期默认值。image 只接受当前模型 preset / size 声明
// 过的比例，video 只接受 CapabilitySpec.Options["size"] 声明过的比例；两者都不接受
// 像素尺寸——像素是后端按比例 + 清晰度档位换算的执行值，不进入 Agent 面。
func (p *canvasNodeFieldProjection) aspectRatioWrite(node map[string]any, raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" || strings.EqualFold(value, "auto") {
		return "", nil
	}
	width, height, ok := parseAspectRatio(value)
	if !ok {
		return "", fmt.Errorf("画幅比例只接受 16:9 这样的比例，不接受像素尺寸")
	}
	switch canvasNodeGenerationMode(node) {
	case "image":
		return p.imageAspectRatioWrite(node, width, height)
	case "video":
		return p.videoAspectRatioWrite(node, width, height)
	default:
		return "", fmt.Errorf("节点不是生成媒体节点，没有画幅比例字段")
	}
}

// ActiveSpecFields 是节点级字段可见性投影。
//
// 4AI 适配：capability.Field 是唯一字段真源，且不暴露 shortplay 的
// GenerationSpecKey / Field.Spec 维度标记。这里不得另造第二张字段表，
// 故 fail-open 直接返回类型级声明全集；若将来需要在 capability 上补维度
// 标记，应由 capability 自己提供过滤 API，而不是在 app 投影层重建一份。
func (p *canvasNodeFieldProjection) activeSpecFields(descriptor capability.Descriptor, node map[string]any) capability.Fields {
	return descriptor.Fields
}
