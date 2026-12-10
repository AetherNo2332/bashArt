// 兼容层：Context 协议定义已迁至 @/lib/editor/editor-context。
// 这里只做零逻辑 re-export，保留旧 import 路径；Provider 与 hooks 指向同一个
// lib 定义，因此 Context identity 唯一。
export { EditorStoreProvider, useEditorStoreContext, useEditorHostContext } from "@/lib/editor/editor-context";
export type { EditorHostContextValue } from "@/lib/editor/editor-context";
