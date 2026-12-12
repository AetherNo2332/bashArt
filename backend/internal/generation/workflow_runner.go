package generation

import "context"

// WorkflowFunc 把组合根持有的工作流匹配与执行回调适配为窄端口。
// 它不是新的聚合对象，只避免 engine 直接依赖宿主服务。
type WorkflowFunc struct {
	Match func(interfaceType string) bool
	Run   func(ctx context.Context, userID string, input Input) (map[string]interface{}, error)
}

func (w WorkflowFunc) IsWorkflowInterface(interfaceType string) bool {
	return w.Match != nil && w.Match(interfaceType)
}

func (w WorkflowFunc) RunWorkflow(ctx context.Context, userID string, input Input) (map[string]interface{}, error) {
	if w.Run == nil {
		return nil, ErrExecutionUnavailable
	}
	return w.Run(ctx, userID, input)
}

var _ WorkflowRunner = WorkflowFunc{}
