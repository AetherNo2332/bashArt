import type { InlineExtension } from "@earendil-works/pi-coding-agent";

/** Go 已渲染的 Run 上下文消息；Node 只搬运正文与来源，不重新渲染。 */
export interface RunContextMessage {
  source: string;
  content: string;
  index: number;
}

export const RUN_CONTEXT_SOURCE = Symbol("agentContextSource");

export const USER_INSTRUCTIONS_SOURCE = "agent_user_instructions";

const PROTECTED_SOURCES = new Set([
  USER_INSTRUCTIONS_SOURCE,
  "execution_snapshot",
  "canvas_catalog",
  "drama_episode",
  "agent_memory_doc",
]);

export function isProtectedRunContextSource(source: string | undefined): boolean {
  return source !== undefined && PROTECTED_SOURCES.has(source);
}

export function runContextSourceOf(message: unknown): string | undefined {
  if (!message || typeof message !== "object") return;
  const symbol = (message as Record<symbol, unknown>)[RUN_CONTEXT_SOURCE];
  if (typeof symbol === "string") return symbol;
  const explicit = (message as { agentContextSource?: unknown }).agentContextSource;
  return typeof explicit === "string" ? explicit : undefined;
}

/**
 * Symbol 必须可枚举：image hook 用对象浅拷贝传播消息，非枚举属性会丢；而
 * JSON.stringify 与 Pi 持久化都不序列化 symbol key，因此不会写进 transcript。
 */
export function withRunContextSource<T extends object>(message: T, source: string): T {
  Object.defineProperty(message, RUN_CONTEXT_SOURCE, {
    value: source,
    enumerable: true,
    configurable: true,
    writable: false,
  });
  return message;
}

function runContextMessage(message: RunContextMessage): Record<string, unknown> {
  return withRunContextSource({ role: "user", content: message.content, timestamp: 0 }, message.source);
}

/**
 * 确定性、无副作用的 provider 视图投影：
 * - 先删掉上次投影或恢复 seed 带进来的受保护来源；
 * - 用户指令固定在最前（image hook 的 canvasContent 恢复消息仍保持队首）；
 * - Run 事实放在当前用户任务之前；若 transcript 以工具回执结束则追加到末尾，
 *   绝不拆开 assistant 工具调用与结果。
 */
export function projectCanonicalRunContext<M extends { role: string }>(
  messages: readonly M[],
  runContext: readonly RunContextMessage[] | undefined,
): M[] | undefined {
  const context = runContext ?? [];
  const instruction = context.filter((message) => message.source === USER_INSTRUCTIONS_SOURCE);
  const facts = context.filter((message) => message.source !== USER_INSTRUCTIONS_SOURCE);
  const visible = messages.filter((message) => !isProtectedRunContextSource(runContextSourceOf(message)));
  if (!instruction.length && !facts.length && visible.length === messages.length) return;
  let projected = visible.slice();
  const headIsImageData = (projected[0] as { canvasContent?: unknown } | undefined)?.canvasContent !== undefined;
  const insertAt = headIsImageData ? 1 : 0;
  projected.splice(insertAt, 0, ...instruction.map((message) => runContextMessage(message) as unknown as M));
  const runFacts = facts.map((message) => runContextMessage(message) as unknown as M);
  if (runFacts.length) {
    const last = projected[projected.length - 1];
    if (last && last.role === "user" && !headIsImageData) {
      projected = [...projected.slice(0, -1), ...runFacts, last];
    } else {
      projected = [...projected, ...runFacts];
    }
  }
  return projected;
}

export function createRunContextExtension(
  runContext: () => readonly RunContextMessage[] | undefined,
): InlineExtension {
  return {
    name: "canvas-run-context",
    hidden: true,
    factory: (pi) => {
      pi.on("context", (event) => {
        const projected = projectCanonicalRunContext(event.messages, runContext());
        return projected ? { messages: projected } : undefined;
      });
    },
  };
}
