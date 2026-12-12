package canvasruntime

// Compile and replay rules for canvas generation commands. The app host owns
// admission, approval, media batches, submission and the current-call node cache.

import (
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/repository"
)

// canvasGenerateDeclaration 是 new --run 展开出的 run @new 在审批期可用的声明：
// 节点还没落库，报价与审批只能基于 new 的类型、标题与正文。
type canvasGenerateDeclaration struct {
	Mode   string
	Title  string
	Prompt string
}

// canvasExpandNewRun 在编译出口把 `new ... --run` 展开成 `new ... && run @new`。
// PrepareApproval 与 Execute 都经同一个 Compile，审批报价与执行因此拿同一份计划。
func canvasExpandNewRun(steps []canvascommand.CompiledStep) []canvascommand.CompiledStep {
	out := make([]canvascommand.CompiledStep, 0, len(steps)+1)
	for _, step := range steps {
		out = append(out, step)
		if step.Name != "new" || !canvasArgsContain(step.Args, "--run") {
			continue
		}
		out = append(out, canvascommand.CompiledStep{
			Name: "run", Args: []string{"@new"}, Source: "run @new",
			Connector: canvascommand.ConnectorAnd, BindPrev: true,
		})
	}
	return out
}

func canvasArgsContain(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

// canvasNewRunDeclaration 从 new op 的源码读出 run @new 的目标声明。
func canvasNewRunDeclaration(command string) (canvasGenerateDeclaration, error) {
	steps, err := canvasCommandCompile(command)
	if err != nil {
		return canvasGenerateDeclaration{}, err
	}
	if len(steps) != 1 || steps[0].Name != "new" {
		return canvasGenerateDeclaration{}, canvasCommandError("command", "invalid_value", "run @new 只能绑定紧邻的一条 new 命令")
	}
	_, workflowID, nodeType, title, inline, err := canvasCommandNewArgs(steps[0].Args)
	if err != nil {
		return canvasGenerateDeclaration{}, err
	}
	if workflowID != "" {
		return canvasGenerateDeclaration{}, canvasCommandError("command", "unsupported", "new --workflow 不支持 --run")
	}
	mode := strings.ToLower(strings.TrimSpace(nodeType))
	if !canvasRunMediaType(mode) {
		return canvasGenerateDeclaration{}, canvasCommandError("command", "invalid_value", fmt.Sprintf("new --run 只支持 image/video/audio，%q 不能直接生成", nodeType))
	}
	prompt := strings.TrimSpace(steps[0].Body)
	if prompt == "" {
		prompt = strings.TrimSpace(inline)
	}
	if prompt == "" {
		return canvasGenerateDeclaration{}, canvasCommandError("command", "required", "new --run 需要 --prompt 或 heredoc 正文作为生成提示词")
	}
	return canvasGenerateDeclaration{Mode: mode, Title: title, Prompt: prompt}, nil
}

// canvasGenerateTargetNodeID 取展开后 run 命令的唯一目标节点：门面已把 @new
// 替换成前序 new 真实产出的 nodeID，因此这里只接受单个位置参数。
func canvasGenerateTargetNodeID(command string) (string, error) {
	steps, err := canvasCommandCompile(command)
	if err != nil {
		return "", err
	}
	if len(steps) != 1 || steps[0].Name != "run" {
		return "", canvasCommandError("command", "invalid_value", "生成端口只接受单条 run 命令")
	}
	for _, arg := range steps[0].Args {
		if !strings.HasPrefix(strings.TrimSpace(arg), "--") {
			return strings.TrimSpace(arg), nil
		}
	}
	return "", canvasCommandError("command", "required", "run 缺少目标节点")
}

func ResolveCreatedNode(repo *repository.Repository, userID, canvasID, command string) (string, error) {
	steps, err := canvasCommandCompile(command)
	if err != nil {
		return "", err
	}
	if len(steps) != 1 || steps[0].Name != "new" {
		return "", errors.New("节点引用只能指向前序 new 命令")
	}
	scopeID, _, nodeType, title, _, err := canvasCommandNewArgs(steps[0].Args)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(title) == "" {
		if descriptor, ok := cloudAgentNodeCapabilityForType(nodeType); ok {
			title = descriptor.Label
		}
	}
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return "", err
	}
	fs := newCanvasCommandFS(canvasID, doc, canvas.Revision)
	for _, entry := range fs.Nodes {
		if entry.Type != nodeType || strings.TrimSpace(stringValue(entry.Node["title"])) != title {
			continue
		}
		if scopeID != "" && entry.ScopeID != scopeID {
			continue
		}
		return entry.ID, nil
	}
	return "", nil
}

func Compile(command string) ([]canvascommand.CompiledStep, error) {
	steps, err := canvasCommandCompileStatements(command)
	if err != nil {
		return nil, err
	}
	return canvasExpandNewRun(compileStepsToDTO(steps)), nil
}

func facadePreviewToApp(preview canvascommand.Preview) (cloudAgentApprovalPreview, error) {
	items := make([]agentadapter.ApprovalItem, 0, len(preview.Items))
	for _, item := range preview.Items {
		items = append(items, agentadapter.ApprovalItem{
			OpID:      item.OpID,
			Operation: item.Operation,
			NodeID:    item.NodeID,
			NodeTitle: item.NodeTitle,
			Summary:   item.Summary,
			Details:   append([]string{}, item.Details...),
			Fields:    append([]string{}, item.Fields...),
		})
	}
	normalized, err := agentadapter.NormalizeApprovalItems(items)
	if err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	out := cloudAgentApprovalPreview{Kind: preview.Kind, Title: preview.Title, Description: preview.Description}
	for _, item := range normalized {
		out.Items = append(out.Items, cloudAgentApprovalPreviewItem{
			OpID:      item.OpID,
			Operation: item.Operation,
			NodeID:    item.NodeID,
			NodeTitle: item.NodeTitle,
			Summary:   item.Summary,
			Details:   append([]string{}, item.Details...),
			Fields:    append([]string{}, item.Fields...),
		})
	}
	return out, nil
}

// --- CompilerPort / CatalogPort：复用 4AI 命令表与编译器 ---

func compileStepsToDTO(steps []canvasCommandStep) []canvascommand.CompiledStep {
	out := make([]canvascommand.CompiledStep, 0, len(steps))
	for _, step := range steps {
		dto := canvascommand.CompiledStep{
			Name:      step.Name,
			Args:      append([]string{}, step.Args...),
			Number:    step.Number,
			Source:    step.Source,
			Body:      step.Body,
			Connector: connectorToString(step.Connector),
			Pipeline:  compileStepsToDTO(step.Pipeline),
		}
		out = append(out, dto)
	}
	return out
}

func connectorToString(connector canvasShellConnector) string {
	switch connector {
	case canvasShellAnd:
		return canvascommand.ConnectorAnd
	case canvasShellOr:
		return canvascommand.ConnectorOr
	case canvasShellSemicolon:
		return canvascommand.ConnectorSemicolon
	default:
		return canvascommand.ConnectorNone
	}
}

func connectorFromString(connector string) canvasShellConnector {
	switch connector {
	case canvascommand.ConnectorAnd:
		return canvasShellAnd
	case canvascommand.ConnectorOr:
		return canvasShellOr
	case canvascommand.ConnectorSemicolon:
		return canvasShellSemicolon
	default:
		return canvasShellNone
	}
}
