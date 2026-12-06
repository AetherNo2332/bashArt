import type { SessionScope } from "@/lib/session-scope";
import { isSessionScopeActive } from "@/lib/user-scope";

/**
 * 任务中心异步回调的会话判定。null 表示页面尚未建立会话快照，保持既有行为；
 * 一旦捕获了 scope，切号或重新登录后旧请求的写回必须全部丢弃。
 */
export function isTaskSessionScopeCurrent(scope: SessionScope | null): boolean {
    return scope === null || isSessionScopeActive(scope);
}
