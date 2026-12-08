import type { CSSProperties, KeyboardEvent } from "react";
import type { AgentReference } from "@/lib/agent/reference";

/** Props protocol shared by agent prompt editor implementations and panel adapters. */
export type AgentPromptEditorProps = {
    visible?: boolean;
    value: string;
    references?: AgentReference[];
    sendOnEnter?: boolean | "both";
    disabled?: boolean;
    onChange: (value: string) => void;
    onSubmit?: (event: { modifier: boolean; ctrlKey: boolean; metaKey: boolean }) => void;
    onKeyDown?: (event: KeyboardEvent<HTMLTextAreaElement>) => void;
    onContentSizeChange?: (height: number) => void;
    className?: string;
    containerClassName?: string;
    style?: CSSProperties;
    placeholder?: string;
    "aria-label"?: string;
    includeAssetLibrary?: boolean;
};
