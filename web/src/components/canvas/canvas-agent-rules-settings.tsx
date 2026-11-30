import { CanvasAgentWorkspaceSettings } from "./canvas-agent-workspace-settings";

/**
 * 账户级自由文本系统提示词已退役：这里只保留当前画布的 Workspace 规则，
 * 账户偏好由共享偏好接口单独维护，不再提供第二套全局提示词入口。
 */
export function CanvasAgentRulesSettings({ canvasId }: { canvasId: string }) {
    return (
        <div className="canvas-agent-settings-scroll thin-scrollbar min-h-0 flex-1 overflow-y-auto p-4">
            <CanvasAgentWorkspaceSettings canvasId={canvasId} />
        </div>
    );
}
